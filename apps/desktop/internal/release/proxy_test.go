package release

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func mustParse(t *testing.T, address string) *url.URL {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestFindProxy(t *testing.T) {
	for servers, want := range map[string]string{
		"": "", " ; ": "",
		"127.0.0.1:7890":             "http://127.0.0.1:7890",
		"localhost:7890":             "http://localhost:7890",
		"[::1]:7890":                 "http://[::1]:7890",
		"proxy.example.com":          "http://proxy.example.com",
		"http://127.0.0.1:7890":      "http://127.0.0.1:7890",
		"http://127.0.0.1:7890/":     "http://127.0.0.1:7890/",
		"https://127.0.0.1:7890":     "https://127.0.0.1:7890",
		"user:secret@127.0.0.1:7890": "http://user:secret@127.0.0.1:7890",

		"http=127.0.0.1:1;https=127.0.0.1:2;ftp=127.0.0.1:3;socks=127.0.0.1:4": "http://127.0.0.1:2",
		"http=127.0.0.1:1 https=127.0.0.1:2":                                   "http://127.0.0.1:2",
		"HTTPS=127.0.0.1:2":                                                    "http://127.0.0.1:2",
		"https=http://127.0.0.1:2":                                             "http://127.0.0.1:2",
		"127.0.0.1:1;https=127.0.0.1:2":                                        "http://127.0.0.1:2",
		"https=127.0.0.1:2;127.0.0.1:1":                                        "http://127.0.0.1:2",
		"http=127.0.0.1:1;127.0.0.1:2":                                         "http://127.0.0.1:2",
		"127.0.0.1:1;127.0.0.1:2":                                              "http://127.0.0.1:1",
		"http=127.0.0.1:1":                                                     "",
		"socks=127.0.0.1:4":                                                    "",
		"http=127.0.0.1:1;socks=127.0.0.1:4":                                   "",

		// None of these is an address.
		":7890": "", "https=": "", "=": "", "http://": "", "127.0.0.1:port": "", "127.0.0.1:99999": "", "127.0.0.1:-1": "",
		"socks5://127.0.0.1:4": "", "file:///etc/hosts": "", "http://127.0.0.1:1/proxy.pac": "", "%zz": "", "http://[::1": "", "https=:2;127.0.0.1:1": "",
	} {
		got := ""
		if u := (manualProxy{servers: servers}).find(mustParse(t, list)); u != nil {
			got = u.String()
		}
		if got != want {
			t.Errorf("%q: proxy %q, want %q", servers, got, want)
		}
	}
}

func TestProxyExceptions(t *testing.T) {
	const github = "https://github.com/a"
	// What Clash and the like fill in.
	usual := "localhost;127.*;10.*;172.16.*;192.168.*;<local>"
	for _, test := range []struct {
		except, to string
		direct     bool
	}{
		{"", github, false}, {usual, github, false}, {";; ;", github, false},
		{usual, "https://localhost/a", true}, {usual, "https://127.0.0.1:8443/a", true}, {usual, "https://192.168.1.2/a", true},
		{usual, "https://intranet/a", true}, {"<local>", "https://intranet.example.com/a", false}, {"<LOCAL>", "https://intranet/a", true},
		{"<local>", "https://[2001:db8::1]/a", false}, {"localhost", "https://intranet/a", false},

		{"github.com", github, true}, {"GitHub.com", github, true}, {"github.com", "https://GITHUB.com/a", true},
		{"a.example.com github.com", github, true}, {"a.example.com;github.com", github, true}, {"*", github, true},
		{"*.github.com", github, false}, {"*.github.com", "https://www.github.com/a", true}, {"*hub*", github, true}, {"git*", github, true},
		{"github", github, false}, {"hub.com", github, false}, {"github.com", "https://github.com.example.com/a", false},
		{"github.com", "https://githubxcom/a", false}, {"(github.com", github, false}, {"[a-z]*", github, false},
		{"github.com:443", github, true}, {"github.com:80", github, false}, {"github.com:8443", "https://github.com:8443/a", true},
		{"https://github.com", github, true}, {"https://*.com", github, true}, {"http://github.com", github, false},
		{"[2001:db8::1]:443", "https://[2001:db8::2]/a", false}, {"<-loopback>", github, false},
	} {
		p := manualProxy{servers: "127.0.0.1:7890", except: test.except}
		if u := p.find(mustParse(t, test.to)); (u == nil) != test.direct {
			t.Errorf("without a proxy to %q, %s: proxy %v", test.except, test.to, u)
		}
	}
}

// A proxy in the environment comes first, with its own exceptions. Go reads it only
// once, so each has a process of its own.
func TestProxyInTheEnvironment(t *testing.T) {
	const variable = "POLYNET_TEST_PROXY"
	if want, child := os.LookupEnv(variable); child {
		u, err := manualProxy{servers: "127.0.0.1:7890"}.choose(&http.Request{URL: mustParse(t, "https://www.example.com/a")})
		got := ""
		if u != nil {
			got = u.String()
		}
		if got != want || err != nil {
			t.Errorf("proxy %q, %v; want %q", got, err, want)
		}
		return
	}
	for name, test := range map[string]struct {
		env  []string
		want string
	}{
		"none":            {nil, "http://127.0.0.1:7890"},
		"one":             {[]string{"HTTPS_PROXY=proxy.example.com:8080"}, "http://proxy.example.com:8080"},
		"in small":        {[]string{"https_proxy=proxy.example.com:8080"}, "http://proxy.example.com:8080"},
		"with exceptions": {[]string{"HTTPS_PROXY=proxy.example.com:8080", "NO_PROXY=.example.com"}, ""},
		"another":         {[]string{"HTTP_PROXY=proxy.example.com:8080"}, "http://127.0.0.1:7890"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(os.Args[0], "-test.run=^TestProxyInTheEnvironment$")
			cmd.Env = append(os.Environ(), "HTTP_PROXY=", "http_proxy=", "HTTPS_PROXY=", "https_proxy=", "NO_PROXY=", "no_proxy=", variable+"="+test.want)
			cmd.Env = append(cmd.Env, test.env...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}

// tunnel is a proxy like the ones on people's computers, and notes what it is asked
// for.
type tunnel struct {
	*httptest.Server
	to    string // where it really leads, if not to where it is asked for
	login string // that it wants, as in an address

	mu    sync.Mutex
	asked []string
}

func (p *tunnel) address() string { return p.Listener.Addr().String() }

func (p *tunnel) requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked
}

func dig(t *testing.T) *tunnel {
	p := &tunnel{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.asked = append(p.asked, r.Method+" "+r.Host+" for "+r.UserAgent())
		p.mu.Unlock()
		if r.Method != http.MethodConnect { // it has read what was asked, and says what it likes
			io.WriteString(w, feed(item("6.6.6")))
			return
		}
		r.Header.Set("Authorization", r.Header.Get("Proxy-Authorization"))
		if name, password, _ := r.BasicAuth(); p.login != "" && name+":"+password != p.login {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		to := p.to
		if to == "" {
			to = r.Host
		}
		there, err := net.Dial("tcp", to)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer there.Close()
		here, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer here.Close()
		io.WriteString(here, "HTTP/1.1 200 Connection established\r\n\r\n")
		go func() { io.Copy(there, here); there.Close() }()
		io.Copy(here, there)
	}))
	t.Cleanup(p.Close)
	return p
}

// A proxy changes how the list comes, but not what is accepted.
func TestLatestThroughAProxy(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("https_proxy", "")
	plain := httptest.NewServer(text(feed(item("0.2.0"))))
	defer plain.Close()
	plainAddress := plain.Listener.Addr().String()

	for name, test := range map[string]struct {
		change  func(s *source, p *tunnel)
		answer  http.HandlerFunc // a good list if nil
		want    Version          // the zero one for an error
		tunnels int              // how often the proxy is asked for the way to GitHub
	}{
		"a list":              {nil, nil, Version{0, 2, 0}, 1},
		"away from https":     {nil, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain.URL, http.StatusFound) }, Version{}, 1},
		"a list with http":    {func(s *source, _ *tunnel) { s.list = plain.URL }, nil, Version{}, 0},
		"a proxy that lies":   {func(_ *source, p *tunnel) { p.to = plainAddress }, nil, Version{}, 1},
		"an exception":        {func(s *source, _ *tunnel) { s.proxy.except = "127.*" }, nil, Version{0, 2, 0}, 0},
		"the right login":     {func(s *source, p *tunnel) { p.login = "user:secret"; s.proxy.servers = "user:secret@" + p.address() }, nil, Version{0, 2, 0}, 1},
		"a wrong login":       {func(s *source, p *tunnel) { p.login = "user:other"; s.proxy.servers = "user:secret@" + p.address() }, nil, Version{}, 1},
		"a proxy that is off": {func(s *source, p *tunnel) { s.proxy.servers = "user:secret@" + p.address(); p.Close() }, nil, Version{}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			answer := test.answer
			if answer == nil {
				answer = text(feed(item("0.2.0")))
			}
			g, p := serve(t, answer), dig(t)
			s := source{g.URL, 10 * time.Second, g.Client().Transport.(*http.Transport), manualProxy{servers: "http=127.0.0.1:1;https=" + p.address()}}
			if test.change != nil {
				test.change(&s, p)
			}
			v, err := s.latest(t.Context(), Version{0, 1, 0})
			if v != test.want || (err == nil) != (test.want != Version{}) {
				t.Errorf("%v, %v; want %v", v, err, test.want)
			}
			if err != nil && (strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "user")) {
				t.Errorf("the error has the login in it: %v", err)
			}
			want := slices.Repeat([]string{"CONNECT " + g.Listener.Addr().String() + " for Polynet/0.1.0"}, test.tunnels)
			if got := p.requests(); !slices.Equal(got, want) {
				t.Errorf("the proxy was asked for %q, want %q", got, want)
			}
		})
	}
}

// It uses the settings of now, not those of the time before.
func TestProxyThatIsTurnedOff(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("https_proxy", "")
	g, p := serve(t, text(feed(item("0.2.0")))), dig(t)
	for _, servers := range []string{p.address(), "", p.address()} {
		s := source{g.URL, 10 * time.Second, g.Client().Transport.(*http.Transport), manualProxy{servers: servers}}
		if v, err := s.latest(t.Context(), Version{0, 1, 0}); err != nil || v != (Version{0, 2, 0}) {
			t.Errorf("with %q: %v, %v", servers, v, err)
		}
	}
	if n := len(p.requests()); n != 2 {
		t.Errorf("the proxy was asked %d times", n)
	}
}
