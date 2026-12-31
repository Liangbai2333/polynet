package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/logs"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/networktest"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// testSecret is the EasyTier secret in every test file; no error or log may
// contain it.
const testSecret = "core-test-secret-5d1e"

// harness runs a Core with fake networks: tailnets are LoginNetworks,
// EasyTier networks plain Networks.
type harness struct {
	t     *testing.T
	c     *Core
	paths config.Paths
	log   *logs.Log

	mu      sync.Mutex
	made    map[string][]*networktest.Network // every network created, by name
	logins  map[*networktest.Network]*networktest.LoginNetwork
	senders map[*networktest.Network]*sendNetwork // when forwarding
	events  []string                              // network calls and host closing, in order
	newErr  map[string]error
	onMade  func(name string, n *networktest.Network)
	hostErr error

	logRead int // how many entries switches has read
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWith(t, Options{})
}

// newHarnessWith is newHarness with more options.
func newHarnessWith(t *testing.T, opts Options) *harness {
	t.Helper()
	return newHarnessIn(t, t.TempDir(), opts)
}

// newHarnessIn is newHarnessWith with the files in dir.
func newHarnessIn(t *testing.T, dir string, opts Options) *harness {
	t.Helper()
	h := &harness{
		t: t,
		paths: config.Paths{
			Config: filepath.Join(dir, "config.json"),
			State:  filepath.Join(dir, "state"),
			Log:    filepath.Join(dir, "polynet.log"),
		},
		made:    make(map[string][]*networktest.Network),
		logins:  make(map[*networktest.Network]*networktest.LoginNetwork),
		senders: make(map[*networktest.Network]*sendNetwork),
		newErr:  make(map[string]error),
	}
	log, err := logs.Open(logs.Options{Path: h.paths.Log, Level: slog.LevelDebug})
	if err != nil {
		t.Fatal(err)
	}
	h.log = log
	opts.Paths, opts.Log, opts.Version = h.paths, log, "test-version"
	h.c = New(opts)
	h.c.newNetwork = h.newNetwork
	h.c.opts.DeviceName = func() (string, error) { return "test-mac.local", nil }
	h.c.lookup = func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no DNS in this test") }
	h.c.closeHost = func(context.Context) error {
		h.event("close host")
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.hostErr
	}
	t.Cleanup(func() {
		h.c.Close(context.Background())
		log.Close()
		if logged := readFile(t, h.paths.Log); strings.Contains(logged, testSecret) {
			t.Errorf("the log contains the secret:\n%s", logged)
		}
	})
	return h
}

func (h *harness) newNetwork(n config.Network, port *router.Port) (network.Network, error) {
	h.mu.Lock()
	err := h.newErr[n.Name]
	h.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var nw network.Network
	var fake *networktest.Network
	var login *networktest.LoginNetwork
	if n.Tailscale != nil {
		login = networktest.NewLogin(n.Name)
		fake, nw = login.Network, login
	} else {
		fake = networktest.New(n.Name)
		nw = fake
	}
	if port != nil {
		s := newSendNetwork(fake, n, h.c.env(port))
		nw = s
		if login != nil {
			nw = sendTailnet{s, login}
		}
		h.mu.Lock()
		h.senders[fake] = s
		h.mu.Unlock()
	}
	if login != nil {
		h.mu.Lock()
		h.logins[fake] = login
		h.mu.Unlock()
	}
	fake.OnCall(func(c networktest.Call) { h.event(c.Method + " " + n.Name) })
	h.mu.Lock()
	h.made[n.Name] = append(h.made[n.Name], fake)
	f := h.onMade
	h.mu.Unlock()
	if f != nil {
		f(n.Name, fake)
	}
	return nw, nil
}

func (h *harness) event(e string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, e)
}

// takeEvents returns the events since the last call.
func (h *harness) takeEvents() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	e := h.events
	h.events = nil
	return e
}

// net returns the latest network created with name.
func (h *harness) net(name string) *networktest.Network {
	h.t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	made := h.made[name]
	if len(made) == 0 {
		h.t.Fatalf("no network %s was created", name)
	}
	return made[len(made)-1]
}

func (h *harness) login(name string) *networktest.LoginNetwork {
	h.t.Helper()
	n := h.net(name)
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.logins[n]
}

// write replaces the configuration file.
func (h *harness) write(content string) {
	h.t.Helper()
	if err := os.WriteFile(h.paths.Config, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// start writes content and starts the core with it.
func (h *harness) start(content string) {
	h.t.Helper()
	h.write(content)
	cfg, err := config.Load(h.paths.Config)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := h.c.Start(context.Background(), cfg); err != nil {
		h.t.Fatal(err)
	}
}

// logged returns how many messages with text the log has.
func (h *harness) logged(text string) int {
	n := 0
	for _, e := range h.log.Recent(10000) {
		if strings.Contains(e.Message, text) {
			n++
		}
	}
	return n
}

// names returns the names in Status, in order.
func (h *harness) names() []string {
	var names []string
	for _, n := range h.c.Status().Networks {
		names = append(names, n.Name)
	}
	return names
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Configuration file pieces.
func ts(name string) string { return tsHost(name, "") }

func tsHost(name, hostname string) string {
	return fmt.Sprintf(`{"name": %q, "tailscale": {"hostname": %q}}`, name, hostname)
}

func et(name string) string { return etIPv4(name, "10.0.0.1/24") }

func etIPv4(name, ipv4 string) string {
	return fmt.Sprintf(`{"name": %q, "easytier": {"networkName": "n", "networkSecret": %q, "peers": ["tcp://127.0.0.1:1"], "ipv4": %q}}`, name, testSecret, ipv4)
}

func file(nets ...string) string {
	return `{"networks": [` + strings.Join(nets, ",\n") + `]}`
}

func problemOf(t *testing.T, err error) problem.Problem {
	t.Helper()
	var pe *problem.Error
	if !errors.As(err, &pe) || len(pe.Problems) != 1 {
		t.Fatalf("error %v, want one problem", err)
	}
	return pe.Problems[0]
}

func TestStart(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("home"), et("lab"), ts("work-vpn")))

	if got, want := h.takeEvents(), []string{"Start home", "Start lab", "Start work-vpn"}; !slices.Equal(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
	h.net("lab").SetStatus(network.Status{State: network.Connected, Self: network.Self{Name: "me"}})
	s := h.c.Status()
	if s.Version != "test-version" || s.StartedAt.IsZero() {
		t.Errorf("status version %q, started %v", s.Version, s.StartedAt)
	}
	want := []ipc.NetworkStatus{
		{Name: "home", Kind: network.KindTailscale},
		{Name: "lab", Kind: network.KindEasyTier, Status: network.Status{State: network.Connected, Self: network.Self{Name: "me"}}},
		{Name: "work-vpn", Kind: network.KindTailscale},
	}
	if fmt.Sprint(s.Networks) != fmt.Sprint(want) {
		t.Errorf("networks\n%+v\nwant\n%+v", s.Networks, want)
	}
}

// TestApply checks which networks a new configuration stops, starts and
// restarts.
func TestApply(t *testing.T) {
	for _, tt := range []struct {
		name     string
		old, new string
		events   []string // after Reload, sorted
		order    []string // in Status
	}{
		{"unchanged", file(ts("a"), et("b")), file(ts("a"), et("b")), nil, []string{"a", "b"}},
		{
			"comments and formatting only",
			file(ts("a"), et("b")),
			"// Hand-edited\n{\n  \"networks\": [\n    " + ts("a") + ", // home\n    " + et("b") + ",\n  ],\n}\n",
			nil, []string{"a", "b"},
		},
		{"removed", file(ts("a"), et("b"), ts("c")), file(ts("a"), ts("c")), []string{"Close b"}, []string{"a", "c"}},
		{"added", file(ts("a")), file(et("b"), ts("a"), ts("c")), []string{"Start b", "Start c"}, []string{"b", "a", "c"}},
		{"hostname changed", file(ts("a"), et("b")), file(tsHost("a", "mac"), et("b")), []string{"Close a", "Start a"}, []string{"a", "b"}},
		{"address changed", file(ts("a"), et("b")), file(ts("a"), etIPv4("b", "10.0.0.2/24")), []string{"Close b", "Start b"}, []string{"a", "b"}},
		{"kind changed", file(ts("a"), et("b")), file(et("a"), et("b")), []string{"Close a", "Start a"}, []string{"a", "b"}},
		{"reordered", file(ts("a"), et("b"), ts("c")), file(ts("c"), ts("a"), et("b")), nil, []string{"c", "a", "b"}},
		{
			"everything at once",
			file(ts("a"), et("b"), ts("c"), et("d")),
			file(et("d"), tsHost("c", "x"), ts("e"), ts("a")),
			[]string{"Close b", "Close c", "Start c", "Start e"},
			[]string{"d", "c", "e", "a"},
		},
		{"all removed", file(ts("a"), et("b")), `{}`, []string{"Close a", "Close b"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.start(tt.old)
			h.takeEvents()
			h.write(tt.new)
			if err := h.c.Reload(context.Background()); err != nil {
				t.Fatal(err)
			}
			events := h.takeEvents()
			// Closing happens all at once, so only the order of each
			// network's own events is fixed.
			for _, name := range []string{"a", "b", "c", "d", "e"} {
				var mine []string
				for _, e := range events {
					if strings.HasSuffix(e, " "+name) {
						mine = append(mine, e)
					}
				}
				if len(mine) == 2 && mine[0] != "Close "+name {
					t.Errorf("events of %s: %q, want Close first", name, mine)
				}
			}
			slices.Sort(events)
			if !slices.Equal(events, tt.events) {
				t.Errorf("events %q, want %q", events, tt.events)
			}
			if got := h.names(); !slices.Equal(got, tt.order) {
				t.Errorf("networks %q, want %q", got, tt.order)
			}
			// Every network in Status is the running one.
			for _, n := range tt.order {
				if h.net(n).Closed() {
					t.Errorf("network %s is closed", n)
				}
			}
		})
	}
}

// TestApplyStartsInOrder checks that new networks start in configuration
// order, after the networks that go away have stopped.
func TestApplyStartsInOrder(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a"), ts("b")))
	h.takeEvents()
	h.write(file(ts("d"), tsHost("a", "x"), ts("c")))
	if err := h.c.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	events := h.takeEvents()
	closes, starts := events[:2], events[2:]
	slices.Sort(closes)
	if !slices.Equal(closes, []string{"Close a", "Close b"}) || !slices.Equal(starts, []string{"Start d", "Start a", "Start c"}) {
		t.Errorf("events %q, want closing a and b, then starting d, a, c", events)
	}
}

func TestOperators(t *testing.T) {
	h := newHarness(t)
	h.start(`{"operators": ["alice"], "networks": [` + ts("a") + `]}`)
	if got := h.c.Operators(); !slices.Equal(got, []string{"alice"}) {
		t.Errorf("operators %q", got)
	}
	h.c.Operators()[0] = "mallory" // a copy
	h.takeEvents()
	h.write(`{"operators": ["bob", "carol"], "networks": [` + ts("a") + `]}`)
	if err := h.c.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := h.c.Operators(); !slices.Equal(got, []string{"bob", "carol"}) {
		t.Errorf("operators after reload %q", got)
	}
	if e := h.takeEvents(); len(e) != 0 {
		t.Errorf("changing operators restarted networks: %q", e)
	}
	if err := h.c.AddNetwork(context.Background(), config.Network{Name: "b", Tailscale: &config.Tailscale{}}); err != nil {
		t.Fatal(err)
	}
	if got := h.c.Operators(); !slices.Equal(got, []string{"bob", "carol"}) {
		t.Errorf("operators after AddNetwork %q", got)
	}
}

// receive waits up to a second for a signal on ch.
func receive(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	case <-time.After(time.Second):
		return false
	}
}

// pending reports whether ch has a signal, without waiting for one.
func pending(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestSubscribe(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a"), et("b")))
	fast, cancelFast := h.c.SubscribeStatus()
	slow, cancelSlow := h.c.SubscribeStatus()
	defer cancelSlow()

	// A network's change reaches every subscriber.
	h.net("b").SetStatus(network.Status{State: network.Connecting})
	if !receive(fast) {
		t.Fatal("no signal after a network changed")
	}
	// Changes coalesce, and a subscriber that never reads does not hold up
	// the others.
	for i := range 100 {
		h.net("a").SetStatus(network.Status{State: network.Connected, Self: network.Self{Name: fmt.Sprint(i)}})
		if !receive(fast) {
			t.Fatalf("no signal after change %d", i)
		}
	}
	if !pending(slow) || pending(slow) {
		t.Error("the slow subscriber should hold exactly one signal")
	}

	// Adding, removing and reordering networks signal too.
	for _, content := range []string{
		file(ts("a"), et("b"), ts("c")), // added
		file(ts("c"), ts("a"), et("b")), // reordered
		file(ts("c"), et("b")),          // removed
	} {
		h.write(content)
		pending(fast)
		if err := h.c.Reload(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !pending(fast) {
			t.Errorf("no signal after reloading %s", content)
		}
	}

	// After cancel, nothing more arrives.
	cancelFast()
	pending(fast)
	h.net("b").SetStatus(network.Status{State: network.Connected})
	if receive(fast) {
		t.Error("signal after cancel")
	}
}

// block makes the next Logout of the tailnet name wait until the returned
// function is called, and reports on the returned channel when it began.
func block(h *harness, name string) (began <-chan struct{}, release func()) {
	b := make(chan struct{})
	r := make(chan struct{})
	h.login(name).SetLogout(func(context.Context) error {
		close(b)
		<-r
		return nil
	})
	return b, sync.OnceFunc(func() { close(r) })
}

// TestStatusDoesNotWait checks that Status, Operators and subscriptions
// work while an operation is in progress.
func TestFailedUpdate(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a")))
	ch, cancel := h.c.SubscribeStatus()
	defer cancel()
	for _, f := range []*ipc.FailedUpdate{{Version: "v0.2.0"}, nil} {
		for pending(ch) { // from the networks
		}
		h.c.SetFailedUpdate(f)
		if !receive(ch) {
			t.Error("no signal")
		}
		if got := h.c.Status().FailedUpdate; got != f {
			t.Errorf("failed update = %+v, want %+v", got, f)
		}
	}
}

func TestStatusDoesNotWait(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a"), et("b")))
	began, release := block(h, "a")
	defer release()
	done := make(chan error, 1)
	go func() { done <- h.c.RemoveNetwork(context.Background(), "a") }()
	<-began

	ch, cancel := h.c.SubscribeStatus()
	defer cancel()
	h.net("b").SetStatus(network.Status{State: network.Connected})
	if !receive(ch) {
		t.Error("no signal during an operation")
	}
	if s := h.c.Status(); len(s.Networks) != 2 || s.Networks[1].State != network.Connected {
		t.Errorf("status during an operation: %+v", s.Networks)
	}
	h.c.Operators()
	h.c.Logs(10, false)
	if err := h.c.Login(context.Background(), "b", ""); problemOf(t, err).Code != problem.LoginNotSupported {
		t.Errorf("login during an operation: %v", err)
	}

	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := h.names(); !slices.Equal(got, []string{"b"}) {
		t.Errorf("networks %q", got)
	}
}

// TestOperationsSerialized checks that AddNetwork, RemoveNetwork and
// Reload wait for each other.
func TestOperationsSerialized(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a"), et("b")))
	began, release := block(h, "a")
	defer release()
	removed := make(chan error, 1)
	go func() { removed <- h.c.RemoveNetwork(context.Background(), "a") }()
	<-began

	others := make(chan string, 3)
	go func() {
		h.c.Reload(context.Background())
		others <- "reload"
	}()
	go func() {
		h.c.AddNetwork(context.Background(), config.Network{Name: "c", Tailscale: &config.Tailscale{}})
		others <- "add"
	}()
	go func() {
		h.c.RemoveNetwork(context.Background(), "b")
		others <- "remove"
	}()
	select {
	case op := <-others:
		t.Fatalf("%s finished while RemoveNetwork was in progress", op)
	case <-time.After(200 * time.Millisecond):
	}
	release()
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	for range 3 {
		<-others
	}
	if got := h.names(); !slices.Equal(got, []string{"c"}) {
		t.Errorf("networks %q, want [c]", got)
	}
}

func TestAddNetwork(t *testing.T) {
	h := newHarness(t)
	h.start("// my networks\n" + file(ts("a")))
	h.takeEvents()
	n := config.Network{Name: "lab", EasyTier: &config.EasyTier{
		NetworkName: "lab", NetworkSecret: testSecret, Peers: []string{"tcp://127.0.0.1:1"}, IPv4: "10.0.0.1/24",
	}}
	if err := h.c.AddNetwork(context.Background(), n); err != nil {
		t.Fatal(err)
	}
	if got := h.takeEvents(); !slices.Equal(got, []string{"Start lab"}) {
		t.Errorf("events %q", got)
	}
	if got := h.names(); !slices.Equal(got, []string{"a", "lab"}) {
		t.Errorf("networks %q", got)
	}
	cfg, err := config.Load(h.paths.Config)
	if err != nil || len(cfg.Networks) != 2 || cfg.Networks[1].EasyTier.NetworkSecret != testSecret {
		t.Errorf("file after AddNetwork: %+v, %v", cfg, err)
	}
	if !strings.HasPrefix(readFile(t, h.paths.Config), "// my networks\n") {
		t.Error("AddNetwork lost the comment")
	}
}

// TestCanceledRequest checks that networks start even if the request that
// changed the file is canceled: the file has changed already.
func TestCanceledRequest(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a")))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := h.c.AddNetwork(ctx, config.Network{Name: "b", Tailscale: &config.Tailscale{}}); err != nil {
		t.Fatal(err)
	}
	h.write(file(ts("a"), ts("b"), ts("c")))
	if err := h.c.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	for _, n := range h.c.Status().Networks {
		if n.State == network.Failed {
			t.Errorf("%s failed: %v", n.Name, n.Problems)
		}
	}
	if got := h.names(); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("networks %q", got)
	}
}

// TestAddNetworkAppliesFile checks that AddNetwork applies hand edits
// made since the last reload too.
func TestAddNetworkAppliesFile(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a"), et("b")))
	h.takeEvents()
	h.write(file(et("b"), tsHost("a", "x")))
	if err := h.c.AddNetwork(context.Background(), config.Network{Name: "c", Tailscale: &config.Tailscale{}}); err != nil {
		t.Fatal(err)
	}
	if got := h.takeEvents(); !slices.Equal(got, []string{"Close a", "Start a", "Start c"}) {
		t.Errorf("events %q", got)
	}
	if got := h.names(); !slices.Equal(got, []string{"b", "a", "c"}) {
		t.Errorf("networks %q", got)
	}
}

func TestAddNetworkErrors(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a")))
	h.takeEvents()

	err := h.c.AddNetwork(context.Background(), config.Network{Name: "a", Tailscale: &config.Tailscale{}})
	if p := problemOf(t, err); p.Code != problem.NetworkExists || p.Params[problem.ParamNetwork] != "a" {
		t.Errorf("duplicate: %v", err)
	}
	err = h.c.AddNetwork(context.Background(), config.Network{Name: "b", Tailscale: &config.Tailscale{Hostname: "not valid"}})
	if p := problemOf(t, err); p.Code != problem.InvalidConfig || p.Params[problem.ParamField] != "networks[1].tailscale.hostname" {
		t.Errorf("invalid: %v", err)
	}
	if e := h.takeEvents(); len(e) != 0 || !slices.Equal(h.names(), []string{"a"}) {
		t.Errorf("a failed AddNetwork changed something: events %q, networks %q", e, h.names())
	}
}

// TestFileWriteFails checks that an operation that cannot write the
// configuration file changes nothing: the file, the networks or their
// switches. Its error is an internal one that does not quote the
// configuration.
func TestFileWriteFails(t *testing.T) {
	n := config.Network{Name: "lab", EasyTier: &config.EasyTier{
		NetworkName: "lab", NetworkSecret: testSecret, Peers: []string{"tcp://127.0.0.1:1"}, IPv4: "10.0.0.1/24",
	}}
	for dirName, restrict := range map[string]func(testing.TB, string) func(){
		"the directory cannot change":  filestest.ReadOnly,
		"the directory cannot be read": filestest.Unreadable, // so it cannot be synced
	} {
		t.Run(dirName, func(t *testing.T) {
			h := newHarnessWith(t, Options{TUN: newFakeTUN(), LocalAddr: testLocal, FakeipRange: testFakeips})
			ports := make(map[string]*router.Port)
			h.c.newNetwork = func(n config.Network, port *router.Port) (network.Network, error) {
				ports[n.Name] = port
				return h.newNetwork(n, port)
			}
			content := file(open(ts("a")), et("b"))
			h.start(content)
			h.takeEvents()
			restrict(t, filepath.Dir(h.paths.Config))

			for _, op := range []struct {
				name string
				f    func() error
			}{
				{"add", func() error { return h.c.AddNetwork(context.Background(), n) }},
				{"remove", func() error { return h.c.RemoveNetwork(context.Background(), "a") }},
				{"inbound on", func() error { return h.c.SetInbound(context.Background(), "b", true) }},
				{"inbound off", func() error { return h.c.SetInbound(context.Background(), "a", false) }},
				{"pause", func() error { return h.c.SetPaused(context.Background(), "a", true) }},
				{"update", func() error {
					n := config.Network{Name: "b", EasyTier: new(*n.EasyTier)}
					n.EasyTier.NetworkSecret += "-2"
					return h.c.UpdateNetwork(context.Background(), n)
				}},
				{"another control server", func() error {
					n := config.Network{Name: "a", Tailscale: &config.Tailscale{ControlURL: "https://hs.test"}}
					return h.c.UpdateNetwork(context.Background(), n)
				}},
			} {
				err := op.f()
				var pe *problem.Error
				if err == nil || errors.As(err, &pe) {
					t.Errorf("%s: error %v, want an internal error", op.name, err)
				} else if strings.Contains(err.Error(), testSecret) || !errors.Is(err, fs.ErrPermission) {
					t.Errorf("%s: error %q", op.name, err)
				}
				if got := readFile(t, h.paths.Config); got != content {
					t.Errorf("%s: the file is\n%s", op.name, got)
				}
				if e := h.takeEvents(); len(e) != 0 || !slices.Equal(h.names(), []string{"a", "b"}) {
					t.Errorf("%s: events %q, networks %q", op.name, e, h.names())
				}
				h.checkInbound(op.name, "a")
				for name, port := range ports {
					port.WithInbound(func(open bool) {
						if open != (name == "a") {
							t.Errorf("%s: %s lets connections in: %v", op.name, name, open)
						}
					})
				}
			}
		})
	}
}

func TestFileError(t *testing.T) {
	quoting := fmt.Errorf("hujson: invalid literal %q", testSecret)
	if err := fileError("adding", quoting); strings.Contains(err.Error(), testSecret) || !strings.Contains(err.Error(), "unexpected *errors.errorString") {
		t.Errorf("fileError(quoting) = %q", err)
	}
	_, statErr := os.Stat("/nonexistent/polynet")
	if err := fileError("reading", statErr); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "/nonexistent/polynet") {
		t.Errorf("fileError(path error) = %q", err)
	}
	pe := problem.New(problem.NetworkExists, nil)
	if err := fileError("adding", fmt.Errorf("wrapped: %w", pe)); err != error(pe) {
		t.Errorf("fileError(problem) = %v, want the problem itself", err)
	}
}

func TestRemoveNetwork(t *testing.T) {
	h := newHarness(t)
	h.start("// keep me\n" + file(ts("a"), et("b"), ts("c")))
	for _, name := range []string{"a", "b", "c"} {
		if err := os.MkdirAll(filepath.Join(h.paths.NetworkState(name), "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h.takeEvents()

	// A tailnet is logged out, then closed.
	if err := h.c.RemoveNetwork(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	if got := h.takeEvents(); !slices.Equal(got, []string{"Logout a", "Close a"}) {
		t.Errorf("events %q, want logout then close", got)
	}
	// An EasyTier network is just closed.
	if err := h.c.RemoveNetwork(context.Background(), "b"); err != nil {
		t.Fatal(err)
	}
	if got := h.takeEvents(); !slices.Equal(got, []string{"Close b"}) {
		t.Errorf("events %q", got)
	}
	for _, name := range []string{"a", "b"} {
		if _, err := os.Stat(h.paths.NetworkState(name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("state of %s: %v, want it deleted", name, err)
		}
	}
	if _, err := os.Stat(h.paths.NetworkState("c")); err != nil {
		t.Errorf("state of c: %v", err)
	}
	if got := h.names(); !slices.Equal(got, []string{"c"}) {
		t.Errorf("networks %q", got)
	}
	content := readFile(t, h.paths.Config)
	if !strings.HasPrefix(content, "// keep me\n") || strings.Contains(content, `"a"`) || strings.Contains(content, `"b"`) {
		t.Errorf("file after removing:\n%s", content)
	}

	err := h.c.RemoveNetwork(context.Background(), "a")
	if p := problemOf(t, err); p.Code != problem.NetworkNotFound || p.Params[problem.ParamNetwork] != "a" {
		t.Errorf("removing again: %v", err)
	}
}

// TestRemoveNetworkLogoutFails checks that the network goes away even if
// logging out fails or takes too long.
func TestRemoveNetworkLogoutFails(t *testing.T) {
	defer func(d time.Duration) { logoutTimeout = d }(logoutTimeout)
	logoutTimeout = 200 * time.Millisecond

	h := newHarness(t)
	h.start(file(ts("a"), ts("b")))
	h.login("a").SetLogoutError(errors.New("control server unreachable"))
	h.login("b").SetLogout(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	for _, name := range []string{"a", "b"} {
		os.MkdirAll(h.paths.NetworkState(name), 0o700)
		start := time.Now()
		if err := h.c.RemoveNetwork(context.Background(), name); err != nil {
			t.Fatalf("remove %s: %v", name, err)
		}
		if d := time.Since(start); d > 5*logoutTimeout {
			t.Errorf("remove %s took %v", name, d)
		}
		if !h.net(name).Closed() {
			t.Errorf("%s not closed", name)
		}
		if _, err := os.Stat(h.paths.NetworkState(name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("state of %s: %v", name, err)
		}
	}
	if len(h.names()) != 0 {
		t.Errorf("networks %q", h.names())
	}
}

func TestRemoveNetworkStateNotDeleted(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a")))
	inner := filepath.Join(h.paths.NetworkState("a"), "inner")
	if err := os.MkdirAll(filepath.Join(inner, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	filestest.ReadOnly(t, inner)
	err := h.c.RemoveNetwork(context.Background(), "a")
	var pe *problem.Error
	if err == nil || errors.As(err, &pe) || !strings.Contains(err.Error(), inner) {
		t.Errorf("error %v, want an internal error naming the directory", err)
	}
	if len(h.names()) != 0 {
		t.Errorf("networks %q", h.names())
	}
}

func TestReloadInvalid(t *testing.T) {
	h := newHarness(t)
	h.start(`{"operators": ["alice"], "networks": [` + ts("a") + "," + et("b") + `]}`)
	h.takeEvents()
	for _, content := range []string{
		`{"operators": ["bob"], "networks": [` + ts("a") + `]`,                   // syntax
		`{"operators": ["bob"], "networks": [{"name": "com", "tailscale": {}}]}`, // validation
		`{"networks": [` + ts("a") + `], "unknown": 1}`,
	} {
		h.write(content)
		err := h.c.Reload(context.Background())
		if p := problemOf(t, err); p.Code != problem.InvalidConfig {
			t.Errorf("reload of %s: %v", content, err)
		}
		if e := h.takeEvents(); len(e) != 0 {
			t.Errorf("an invalid file changed networks: %q", e)
		}
		if got := h.names(); !slices.Equal(got, []string{"a", "b"}) {
			t.Errorf("networks %q", got)
		}
		if got := h.c.Operators(); !slices.Equal(got, []string{"alice"}) {
			t.Errorf("operators %q", got)
		}
	}
}

func TestLoginLogout(t *testing.T) {
	h := newHarness(t)
	h.mu.Lock()
	h.newErr["broken"] = errors.New("tailscale: Config.Hostname is empty")
	h.newErr["broken-et"] = errors.New("easytier: invalid config")
	h.mu.Unlock()
	h.start(file(ts("home"), et("lab"), ts("broken"), et("broken-et")))

	ctx := context.Background()
	if err := h.c.Login(ctx, "home", "tskey-123"); err != nil {
		t.Fatal(err)
	}
	if err := h.c.Logout(ctx, "home"); err != nil {
		t.Fatal(err)
	}
	calls := h.net("home").Calls()
	if want := []networktest.Call{{Method: "Start"}, {Method: "Login", AuthKey: "tskey-123"}, {Method: "Logout"}}; !slices.Equal(calls, want) {
		t.Errorf("calls %+v, want %+v", calls, want)
	}
	loginErr := errors.New("login refused")
	h.login("home").SetLoginError(loginErr)
	h.login("home").SetLogoutError(loginErr)
	if err := h.c.Login(ctx, "home", ""); err != loginErr {
		t.Errorf("Login error %v, want the network's", err)
	}
	if err := h.c.Logout(ctx, "home"); err != loginErr {
		t.Errorf("Logout error %v, want the network's", err)
	}

	for _, tt := range []struct {
		name string
		code problem.Code
	}{
		{"nowhere", problem.NetworkNotFound},
		{"lab", problem.LoginNotSupported},
		{"broken-et", problem.LoginNotSupported},
		{"broken", problem.NetworkStartFailed},
	} {
		for op, f := range map[string]func() error{
			"login":  func() error { return h.c.Login(ctx, tt.name, "") },
			"logout": func() error { return h.c.Logout(ctx, tt.name) },
		} {
			p := problemOf(t, f())
			if p.Code != tt.code || p.Params[problem.ParamNetwork] != tt.name {
				t.Errorf("%s %s: %v, want %s", op, tt.name, p, tt.code)
			}
		}
	}
}

// TestLoginNeedsAuthenticator checks that a tailnet that does not
// implement network.Authenticator gives login_not_supported.
func TestLoginNeedsAuthenticator(t *testing.T) {
	h := newHarness(t)
	h.c.newNetwork = func(n config.Network, _ *router.Port) (network.Network, error) {
		return networktest.New(n.Name), nil
	}
	h.start(file(ts("home")))
	if p := problemOf(t, h.c.Login(context.Background(), "home", "")); p.Code != problem.LoginNotSupported {
		t.Errorf("login: %v", p)
	}
	if p := problemOf(t, h.c.Logout(context.Background(), "home")); p.Code != problem.LoginNotSupported {
		t.Errorf("logout: %v", p)
	}
}

func TestStartFailures(t *testing.T) {
	h := newHarness(t)
	h.mu.Lock()
	h.newErr["a"] = errors.New("easytier: invalid config: hostname is empty")
	h.onMade = func(name string, n *networktest.Network) {
		switch name {
		case "b":
			n.SetStartError(errors.New("already started"))
		case "c":
			p := problem.Problem{Code: problem.NetworkStartFailed, Params: map[string]string{problem.ParamNetwork: "c", problem.ParamDetail: "state directory"}}
			n.SetStatus(network.Status{State: network.Failed, Problems: []problem.Problem{p}})
			n.SetStartError(&problem.Error{Problems: []problem.Problem{p}})
		}
	}
	h.mu.Unlock()
	h.start(file(et("a"), et("b"), ts("c"), et("d")))

	s := h.c.Status()
	want := []struct {
		state  network.State
		detail string
	}{
		{network.Failed, "easytier: invalid config: hostname is empty"},
		{network.Failed, "already started"},
		{network.Failed, "state directory"},
		{network.Stopped, ""},
	}
	if len(s.Networks) != len(want) {
		t.Fatalf("networks %+v", s.Networks)
	}
	for i, w := range want {
		n := s.Networks[i]
		if n.State != w.state {
			t.Errorf("%s: state %v, want %v", n.Name, n.State, w.state)
		}
		if w.detail == "" {
			if len(n.Problems) != 0 {
				t.Errorf("%s: problems %v", n.Name, n.Problems)
			}
			continue
		}
		want := problem.Problem{Code: problem.NetworkStartFailed, Params: map[string]string{problem.ParamNetwork: n.Name, problem.ParamDetail: w.detail}}
		if len(n.Problems) != 1 || n.Problems[0].String() != want.String() {
			t.Errorf("%s: problems %v, want %v", n.Name, n.Problems, want)
		}
	}

	// A failed network can be removed, and others still work.
	if err := h.c.RemoveNetwork(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	if got := h.names(); !slices.Equal(got, []string{"b", "c", "d"}) {
		t.Errorf("networks %q", got)
	}
}

func TestClose(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a"), et("b"), ts("c")))
	ch, cancel := h.c.SubscribeStatus()
	defer cancel()
	h.takeEvents()
	if err := h.c.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	events := h.takeEvents()
	if len(events) != 4 || events[3] != "close host" {
		t.Fatalf("events %q, want the networks closed, then the host", events)
	}
	slices.Sort(events[:3])
	if !slices.Equal(events[:3], []string{"Close a", "Close b", "Close c"}) {
		t.Errorf("events %q", events)
	}
	if !pending(ch) {
		t.Error("no signal after Close")
	}
	if n := h.c.Status().Networks; len(n) != 0 {
		t.Errorf("networks after Close: %+v", n)
	}

	ctx := context.Background()
	for name, err := range map[string]error{
		"start":   h.c.Start(ctx, &config.Config{}),
		"add":     h.c.AddNetwork(ctx, config.Network{Name: "d", Tailscale: &config.Tailscale{}}),
		"remove":  h.c.RemoveNetwork(ctx, "a"),
		"inbound": h.c.SetInbound(ctx, "a", true),
		"pause":   h.c.SetPaused(ctx, "a", true),
		"update":  h.c.UpdateNetwork(ctx, config.Network{Name: "a", Tailscale: &config.Tailscale{Hostname: "mac"}}),
		"reload":  h.c.Reload(ctx),
	} {
		if err != errClosed {
			t.Errorf("%s after Close: %v", name, err)
		}
	}
	if err := h.c.Close(ctx); err != nil {
		t.Errorf("second Close: %v", err)
	}
	if e := h.takeEvents(); len(e) != 0 {
		t.Errorf("events after Close: %q", e)
	}
	cfg, err := config.Load(h.paths.Config)
	if err != nil || len(cfg.Networks) != 3 || cfg.Networks[0].Tailscale.Hostname != "" {
		t.Errorf("the file changed after Close: %+v, %v", cfg, err)
	}
}

func TestCloseHostError(t *testing.T) {
	h := newHarness(t)
	h.start(file(et("a")))
	h.mu.Lock()
	h.hostErr = context.DeadlineExceeded
	h.mu.Unlock()
	if err := h.c.Close(context.Background()); err != context.DeadlineExceeded {
		t.Errorf("Close: %v", err)
	}
	if !h.net("a").Closed() {
		t.Error("network not closed")
	}
}

func TestLogs(t *testing.T) {
	h := newHarness(t)
	logger := h.log.Logger()
	logger.Info("first", "network", "home")
	logger.Warn("second")

	recent, next, cancel := h.c.Logs(2, false)
	cancel()
	if next != nil || len(recent) != 2 || recent[0].Message != "first" || recent[0].Attrs["network"] != "home" || recent[1].Level != slog.LevelWarn {
		t.Errorf("Logs(2, false) = %+v, %v", recent, next)
	}

	recent, next, cancel = h.c.Logs(1, true)
	if len(recent) != 1 || recent[0].Message != "second" {
		t.Errorf("recent %+v", recent)
	}
	logger.Info("third", "network", "lab")
	select {
	case e := <-next:
		if e.Message != "third" || e.Attrs["network"] != "lab" {
			t.Errorf("followed %+v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("follow received nothing")
	}
	cancel()
	cancel()
	logger.Info("fourth")
	select {
	case e := <-next:
		t.Errorf("received %+v after cancel", e)
	case <-time.After(100 * time.Millisecond):
	}
}
