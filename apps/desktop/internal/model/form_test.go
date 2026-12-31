package model_test

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

var (
	name, controlURL    = Field{Kind: NameField}, Field{Kind: ControlURLField}
	networkName, secret = Field{Kind: NetworkNameField}, Field{Kind: SecretField}
	address, hostName   = Field{Kind: AddressField}, Field{Kind: HostNameField}
)

func node(id int) Field { return Field{Kind: NodeField, Node: id} }

// mistakes are those of all fields that the user sees.
func mistakes(f Form) map[Field]Mistake {
	found := map[Field]Mistake{}
	for _, field := range f.Fields() {
		if m := f.Mistake(field); m != (Mistake{}) {
			found[field] = m
		}
	}
	return found
}

func wantMistakes(t *testing.T, f Form, want map[Field]Mistake) {
	t.Helper()
	if got := mistakes(f); !maps.Equal(got, want) {
		t.Errorf("mistakes %+v, want %+v", got, want)
	}
}

// What the daemon takes and what not is tested in internal/config. This is what
// the user reads about it.
func TestMistakes(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	workshop := func() Form { return SettingsForm("workshop", fixtures.WorkshopSettings()) }
	home := func() Form { return SettingsForm("home", Settings{Tailscale: &TailscaleSettings{}}) }
	for _, test := range []struct {
		form  func() Form
		field Field
		want  Mistake
		texts []string
	}{
		{fixtures.EasyTierForm, name, Mistake{}, []string{"friends", "a-b", "x1", "0", long(63), " friends "}},
		{fixtures.EasyTierForm, name, Mistake{Kind: Missing}, []string{"", " "}},
		{fixtures.EasyTierForm, name, Mistake{Kind: Characters}, []string{"Home", "a_b", "a.b", "a b", "é", "-A"}},
		{fixtures.EasyTierForm, name, Mistake{Kind: HyphenAtEnd}, []string{"-a", "a-", "-"}},
		{fixtures.EasyTierForm, name, Mistake{Kind: TooLong, Limit: 63}, []string{long(64)}},
		{fixtures.EasyTierForm, name, Mistake{Kind: Reserved}, []string{"com", "work", "xn--p1ai", "local"}},
		{fixtures.EasyTierForm, name, Mistake{Kind: Taken}, []string{"corp", "corp "}},

		{fixtures.EasyTierForm, networkName, Mistake{Kind: Missing}, []string{"", "\n"}},
		{fixtures.EasyTierForm, networkName, Mistake{}, []string{" ", "Überall"}},
		{fixtures.EasyTierForm, networkName, Mistake{Kind: Malformed}, []string{"a\x7f"}},
		{fixtures.EasyTierForm, secret, Mistake{Kind: Missing}, []string{""}},
		{workshop, secret, Mistake{}, []string{"", " "}},

		{home, controlURL, Mistake{}, []string{"", " ", "https://hs.example.com", "http://127.0.0.1:8080", " https://hs.example.com/ "}},
		{home, controlURL, Mistake{Kind: Malformed}, []string{"hs.example.com", "ftp://hs.example.com", "https://", "https://hs.example.com:x"}},
		{home, controlURL, Mistake{Kind: InNetwork, Network: "corp"}, []string{"https://hs.corp", "https://HS.CORP.:8443"}},

		{fixtures.EasyTierForm, node(0), Mistake{}, []string{"udp://192.0.2.1:65535", "TCP://n.example.com:1", " tcp://n.example.com:1\n"}},
		{fixtures.EasyTierForm, node(0), Mistake{Kind: Missing}, []string{"", " "}},
		{fixtures.EasyTierForm, node(0), Mistake{Kind: Malformed}, []string{"tcp://node.example.com", "node.example.com:11010", "wss://n.example.com:443", "tcp://n.example.com:1/"}},
		{fixtures.EasyTierForm, node(0), Mistake{Kind: InNetwork, Network: "corp"}, []string{"tcp://node.corp:1", "udp://corp:1"}},

		{fixtures.EasyTierForm, address, Mistake{Kind: Missing}, []string{"", " "}},
		{fixtures.EasyTierForm, address, Mistake{Kind: Malformed}, []string{"10.144.144.5", "fd00::1/64", "::ffff:10.0.0.1/120", "010.0.0.1/24", "lab/24", "10.0.0.1/33"}},
		{fixtures.EasyTierForm, address, Mistake{Kind: PrefixLength}, []string{"10.0.0.1/32", "10.0.0.1/7"}},
		{fixtures.EasyTierForm, address, Mistake{Kind: Unusable}, []string{"0.0.0.1/8", "127.0.0.2/24", "169.1.1.1/8", "224.0.0.1/24"}},
		// The configuration file can give Polynet another range for itself, so only
		// the daemon knows whether it has these.
		{fixtures.EasyTierForm, address, Mistake{}, []string{"10.0.0.1/31", " 10.0.0.0/8 ", "198.19.0.5/24", "198.18.0.1/15", "198.1.1.1/8"}},

		{home, hostName, Mistake{}, []string{"", "MyPC", long(63)}},
		{home, hostName, Mistake{Kind: Characters}, []string{"my.pc", "my pc", "pç"}},
		{home, hostName, Mistake{Kind: HyphenAtEnd}, []string{"-pc", "PC-"}},
		{home, hostName, Mistake{Kind: TooLong, Limit: 63}, []string{long(64)}},
		{workshop, hostName, Mistake{}, []string{"", "MyPC", long(32)}},
		{workshop, hostName, Mistake{Kind: TooLong, Limit: 32}, []string{long(33)}},
	} {
		for _, text := range test.texts {
			f := test.form()
			f.Set(test.field, text)
			f.Check([]string{"home", "corp", "workshop-2"})
			want := map[Field]Mistake{}
			if test.want != (Mistake{}) {
				want[test.field] = test.want
			}
			if got := mistakes(f); !maps.Equal(got, want) {
				t.Errorf("%q in %+v: mistakes %+v, want %+v", text, test.field, got, want)
			}
		}
	}
}

func TestSameNodes(t *testing.T) {
	for url, same := range map[string]bool{
		"tcp://a.example.com:1": true, "tCp://a.example.com:1": true,
		"tcp://A.example.com:1": false, "tcp://a.example.com:2": false, "udp://a.example.com:1": false,
	} {
		f := fixtures.EasyTierForm()
		f.Set(node(0), "tcp://a.example.com:1")
		f.AddNode() // stays empty
		second := f.AddNode()
		f.Set(second, url)
		f.Check(nil)
		want := map[Field]Mistake{}
		if same {
			want[second] = Mistake{Kind: Duplicate}
		}
		wantMistakes(t, f, want)
		// Another first node is as good as another second one.
		f.Set(node(0), "tcp://b.example.com:1")
		wantMistakes(t, f, nil)
	}
}

func TestEverythingIsMissingOnlyWhenItIsSent(t *testing.T) {
	f := NewForm(EasyTier)
	for _, field := range f.Fields() {
		f.CheckField(field, nil)
	}
	wantMistakes(t, f, nil)
	f.Check(nil)
	for _, field := range f.Fields() {
		if f.Mistake(field).Kind != Missing {
			t.Errorf("%+v: %+v", field, f.Mistake(field))
		}
	}
	if first, _ := f.FirstMistake(); first != name {
		t.Errorf("first %+v", first)
	}
}

func TestAFieldIsCheckedWhenTheUserLeavesIt(t *testing.T) {
	f := fixtures.EasyTierForm()
	f.Set(address, "10.200.0.5")
	f.Set(name, "Workshop")
	wantMistakes(t, f, nil)
	f.CheckField(address, nil)
	wantMistakes(t, f, map[Field]Mistake{address: {Kind: Malformed}})
	f.CheckField(name, nil)
	f.Set(address, "10.200.0.5/")
	wantMistakes(t, f, map[Field]Mistake{name: {Kind: Characters}})
	f.Set(name, "workshop")
	wantMistakes(t, f, nil)
}

// Another control server may be the way out.
func TestTheNameIsFineAgainAfterAnotherServer(t *testing.T) {
	f := fixtures.TailscaleForm("friends")
	f.Set(controlURL, "https://hs.friends")
	f.Check([]string{"home"})
	wantMistakes(t, f, map[Field]Mistake{name: {Kind: HidesServer}})
	f.Set(controlURL, "https://hs.example.com")
	wantMistakes(t, f, nil)

	f = fixtures.EasyTierForm()
	f.Set(f.AddNode(), "tcp://node.workshop:1")
	f.Check(nil)
	wantMistakes(t, f, map[Field]Mistake{name: {Kind: HidesServer}})
	f.RemoveNode(1)
	wantMistakes(t, f, nil)
}

func TestTheOtherKind(t *testing.T) {
	f := fixtures.EasyTierForm()
	f.SetKind(Tailscale)
	f.Set(controlURL, "hs")
	f.Check(nil)
	wantMistakes(t, f, map[Field]Mistake{controlURL: {Kind: Malformed}})
	// A mistake in a field that the user does not see would keep them from going on.
	f.SetKind(EasyTier)
	if field, ok := f.FirstMistake(); ok {
		t.Errorf("there is a mistake in %+v", field)
	}
	want := fixtures.WorkshopSettings()
	want.EasyTier.Secret = "correct-horse"
	if f.Changes(want) || f.Network() != "workshop" {
		t.Error("it did not keep what was filled in")
	}
}

func TestWhatIsSent(t *testing.T) {
	f := fixtures.EasyTierForm()
	f.AddNode()
	f.Set(f.AddNode(), " udp://203.0.113.9:11010\n")
	f.Set(address, " 10.200.0.5/24 ")
	f.Set(secret, " with spaces \n")
	f.Set(name, " workshop")
	f.Check(nil)
	wantMistakes(t, f, nil)
	want := fixtures.WorkshopSettings()
	want.EasyTier.Nodes = append(want.EasyTier.Nodes, "udp://203.0.113.9:11010")
	want.EasyTier.Secret = " with spaces "
	if f.Changes(want) || f.Network() != "workshop" {
		t.Error("something else is sent") // not what, because of the password
	}
}

func TestSettingsForm(t *testing.T) {
	for _, s := range []Settings{
		{Tailscale: &TailscaleSettings{ControlURL: "https://hs.example.com", HostName: "my-pc"}},
		{EasyTier: &EasyTierSettings{
			NetworkName: "my-lab", Nodes: []string{"tcp://a.example.com:1", "tcp://b.example.com:1"}, Address: "10.0.0.1/24", HostName: "pc",
			AcceptRoutes: true, PublicRoutes: []string{"203.0.113.0/24"}, // which the user does not see
		}},
	} {
		f := SettingsForm("lab", s)
		if f.Changes(s) || f.Network() != "lab" || f.IsNew() {
			t.Errorf("form of %+v: %+v", s, f.Settings())
		}
		f.SetAcceptRoutes(!f.AcceptRoutes())
		if !f.Changes(s) {
			t.Error("the switch changes nothing")
		}
	}
}

func TestNodes(t *testing.T) {
	f := fixtures.EasyTierForm()
	f.RemoveNode(0)
	if !slices.Equal(f.Nodes(), []int{0}) {
		t.Errorf("the last node is gone: %v", f.Nodes())
	}
	f.AddNode()
	f.RemoveNode(0)
	if !slices.Equal(f.Nodes(), []int{1}) || f.Value(node(1)) != "" {
		t.Errorf("nodes %v", f.Nodes())
	}
}

func TestChangesTailnet(t *testing.T) {
	for _, test := range []struct {
		old, now string
		want     bool
	}{
		{"", "https://hs.example.com", true},
		{"https://hs.example.com", "https://HS.example.com/", false},
		{"https://hs.example.com", "https://hs.example.org", true},
		{"", "https://controlplane.tailscale.com", false},
	} {
		old := Settings{Tailscale: &TailscaleSettings{ControlURL: test.old}}
		f := SettingsForm("home", old)
		f.Set(controlURL, test.now)
		if f.ChangesTailnet(old) != test.want {
			t.Errorf("from %q to %q: %v", test.old, test.now, !test.want)
		}
	}
	workshop := SettingsForm("workshop", fixtures.WorkshopSettings())
	if workshop.ChangesTailnet(fixtures.WorkshopSettings()) {
		t.Error("an EasyTier network is another tailnet")
	}
}

func invalid(field, reason string) Problem {
	return Problem{Code: problem.InvalidConfig, Params: map[string]string{problem.ParamField: field, problem.ParamReason: reason}}
}

func refusal(ps ...Problem) *DaemonError { return &DaemonError{Kind: Refused, Problems: ps} }

// Everything that the daemon can say about a network that the user joins, also
// what the app should have found.
func TestRefusals(t *testing.T) {
	tailnet := func() Form { return fixtures.TailscaleForm("friends") }
	easyTier := func() Form {
		f := fixtures.EasyTierForm()
		f.AddNode() // is not sent, so the daemon counts without it
		f.Set(f.AddNode(), "udp://203.0.113.9:11010")
		return f
	}
	lab := func() Form { return SettingsForm("lab", fixtures.WorkshopSettings()) }
	inNetwork := func(f Form, field Field, server string) func() Form {
		return func() Form { f.Set(field, server); return f }
	}
	for _, test := range []struct {
		form    func() Form
		setting string
		reason  string
		field   Field
		want    Mistake
	}{
		// The new network comes after those that are there.
		{easyTier, "networks[2].name", "missing", name, Mistake{Kind: Missing}},
		{easyTier, "networks[2].name", "invalid", name, Mistake{Kind: Malformed}},
		{easyTier, "networks[2].name", "reserved_name", name, Mistake{Kind: Reserved}},
		{easyTier, "networks[2].name", "duplicate", name, Mistake{Kind: Taken}},
		{easyTier, "networks[2].name", "has_server", name, Mistake{Kind: HidesServer}},
		{easyTier, "networks[2].easytier.networkName", "missing", networkName, Mistake{Kind: Missing}},
		{easyTier, "networks[2].easytier.networkSecret", "missing", secret, Mistake{Kind: Missing}},
		{easyTier, "networks[2].easytier.peers", "missing", node(0), Mistake{Kind: Missing}},
		{easyTier, "networks[2].easytier.peers[0]", "missing", node(0), Mistake{Kind: Missing}},
		{easyTier, "networks[2].easytier.peers[1]", "invalid", node(2), Mistake{Kind: Malformed}},
		{easyTier, "networks[2].easytier.peers[1]", "duplicate", node(2), Mistake{Kind: Duplicate}},
		{easyTier, "networks[2].easytier.ipv4", "invalid", address, Mistake{Kind: UsedByPolynet}},
		{easyTier, "networks[2].easytier.ipv4", "too_blue", address,
			Mistake{Kind: UnknownMistake, Detail: "invalid_config field=networks[2].easytier.ipv4 reason=too_blue"}},
		{tailnet, "networks[2].tailscale.controlUrl", "invalid", controlURL, Mistake{Kind: Malformed}},
		{lab, "networks[1].easytier.hostname", "invalid", hostName, Mistake{Kind: Malformed}},
		// The daemon says that about the name of the other network, but the user can
		// only change the server that they have just entered.
		{inNetwork(tailnet(), controlURL, "https://hs.lab"), "networks[1].name", "has_server", controlURL, Mistake{Kind: InNetwork, Network: "lab"}},
		{inNetwork(easyTier(), node(2), "tcp://node.LAB:11010"), "networks[1].name", "has_server", node(2), Mistake{Kind: InNetwork, Network: "lab"}},
		{inNetwork(lab(), node(0), "tcp://node.lab:11010"), "networks[1].name", "has_server", node(0), Mistake{Kind: InNetwork, Network: "lab"}},
	} {
		f := test.form()
		f.Refuse(refusal(invalid(test.setting, test.reason)), []string{"home", "lab"})
		if got := mistakes(f); !maps.Equal(got, map[Field]Mistake{test.field: test.want}) || f.Failure() != nil {
			t.Errorf("%s %s: mistakes %+v, failure %v; want %+v: %+v", test.setting, test.reason, got, f.Failure(), test.field, test.want)
		}
	}

	f := tailnet()
	f.Refuse(refusal(Problem{Code: problem.NetworkExists, Params: map[string]string{problem.ParamNetwork: "friends"}}), nil)
	wantMistakes(t, f, map[Field]Mistake{name: {Kind: Taken}})
}

// What is wrong with other networks is not in the form, even if one has the
// name that the user has just entered.
func TestRefusalsAboutNoField(t *testing.T) {
	other := invalid("networks[0].easytier.ipv4", "invalid")
	for _, err := range []*DaemonError{
		{Kind: Unreachable}, refusal(other), refusal(), refusal(Problem{Code: problem.PermissionDenied}), refusal(invalid("networks[1].easytier.publicRoutes[0]", "invalid")),
	} {
		for change, do := range map[string]func(f *Form){
			"text": func(f *Form) { f.Set(name, "workshops") }, "kind": func(f *Form) { f.SetKind(Tailscale) },
			"switch": func(f *Form) { f.SetAcceptRoutes(false) }, "node": func(f *Form) { f.AddNode() },
		} {
			f := fixtures.EasyTierForm()
			f.Refuse(err, []string{"workshop"})
			wantMistakes(t, f, nil)
			if !reflect.DeepEqual(f.Failure(), err) {
				t.Errorf("failure %v, want %v", f.Failure(), err)
			}
			if do(&f); f.Failure() != nil {
				t.Errorf("%v is still there after a change (%s)", err, change)
			}
		}
	}

	f := fixtures.EasyTierForm()
	f.Refuse(refusal(invalid("networks[1].name", "reserved_name"), other), []string{"lab"})
	wantMistakes(t, f, map[Field]Mistake{name: {Kind: Reserved}})
	if want := refusal(other); !reflect.DeepEqual(f.Failure(), want) {
		t.Errorf("failure %v, want %v", f.Failure(), want)
	}
}

// The password is only where it has to be.
func TestNothingPrintsThePassword(t *testing.T) {
	f := fixtures.EasyTierForm()
	s := f.Settings()
	if s.EasyTier.Secret != "correct-horse" {
		t.Fatal("it is not sent")
	}
	for _, reason := range []string{"missing", "invalid", "duplicate", "too_blue"} {
		f.Refuse(refusal(invalid("networks[0].easytier.networkSecret", reason)), nil)
		if f.Mistake(secret) == (Mistake{}) {
			t.Errorf("%s: no mistake", reason)
		}
		for i, v := range []any{f, &f, struct{ form Form }{f}, []Form{f}, mistakes(f), s, s.EasyTier, *s.EasyTier, []EasyTierSettings{*s.EasyTier}} {
			for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
				if strings.Contains(fmt.Sprintf(verb, v), "correct-horse") {
					t.Errorf("%s prints it (%d, %s)", verb, i, reason)
				}
			}
		}
		f = fixtures.EasyTierForm()
	}
	f.Forget()
	if f.Value(secret) != "" || f.Settings().EasyTier.Secret != "" {
		t.Error("it is still there")
	}
}
