package model

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/problem"
)

type FieldKind int

const (
	NameField FieldKind = iota + 1 // what the network is called on this computer
	ControlURLField
	NetworkNameField
	SecretField
	NodeField
	AddressField
	HostNameField
)

// Field is one that the user can fill in. The zero Field is none.
type Field struct {
	Kind FieldKind
	Node int // which one, for a NodeField: one of Form.Nodes
}

// Form is what the user fills in to join a network or to change its settings,
// and what is wrong with it (PolynetModel/NetworkForm.swift).
//
// A mistake goes away as soon as the user changes the field that it is about.
type Form struct {
	kind Kind
	// Nodes are the lines for the nodes of an EasyTier network, from top to
	// bottom. Lines that are left empty do not count.
	nodes        []int
	acceptRoutes bool
	values       map[Field]string // but not the password
	// secret is a pointer because fmt prints only where that leads, whatever it is
	// that is printed. So the password does not get into a log by accident.
	secret   *string
	mistakes map[Field]Mistake
	failure  *DaemonError

	existing string // the network whose settings change; empty for a new one
	// publicRoutes are not shown, but saving must not lose them.
	publicRoutes []string
	nextNode     int
}

// NewForm is an empty form for a new network.
func NewForm(k Kind) Form {
	return Form{kind: k, nodes: []int{0}, nextNode: 1, acceptRoutes: true, values: map[Field]string{}, mistakes: map[Field]Mistake{}}
}

// SettingsForm has the settings of a network that is there.
func SettingsForm(network string, s Settings) Form {
	f := NewForm(Tailscale)
	f.existing = network
	if t := s.Tailscale; t != nil {
		f.acceptRoutes = t.AcceptRoutes
		f.values[Field{Kind: ControlURLField}], f.values[Field{Kind: HostNameField}] = t.ControlURL, t.HostName
		return f
	}
	e := s.EasyTier
	f.kind, f.acceptRoutes, f.publicRoutes = EasyTier, e.AcceptRoutes, e.PublicRoutes
	f.values[Field{Kind: NetworkNameField}], f.values[Field{Kind: AddressField}] = e.NetworkName, e.Address
	f.values[Field{Kind: HostNameField}] = e.HostName
	for i, node := range e.Nodes {
		if i > 0 {
			f.AddNode()
		}
		f.values[Field{NodeField, i}] = node
	}
	return f
}

func (f *Form) Kind() Kind         { return f.kind }
func (f *Form) IsNew() bool        { return f.existing == "" }
func (f *Form) Nodes() []int       { return f.nodes }
func (f *Form) AcceptRoutes() bool { return f.acceptRoutes }

// Failure is why the daemon refused the whole, if that is about none of the
// fields.
func (f *Form) Failure() *DaemonError { return f.failure }

// Value is what is in a field.
func (f *Form) Value(field Field) string {
	if field.Kind != SecretField {
		return f.values[field]
	}
	if f.secret == nil {
		return ""
	}
	return *f.secret
}

// Mistake is what is wrong with a field, if anything is.
func (f *Form) Mistake(field Field) Mistake { return f.mistakes[field] }

// Fields are those that the user sees, from top to bottom.
func (f *Form) Fields() []Field {
	var fields []Field
	add := func(kinds ...FieldKind) {
		for _, k := range kinds {
			fields = append(fields, Field{Kind: k})
		}
	}
	if f.IsNew() {
		add(NameField)
	}
	if f.kind == Tailscale {
		add(ControlURLField)
	} else {
		add(NetworkNameField, SecretField)
		for _, id := range f.nodes {
			fields = append(fields, Field{NodeField, id})
		}
		add(AddressField)
	}
	if !f.IsNew() {
		add(HostNameField)
	}
	return fields
}

// FirstMistake is the first field that has one. Without one, nothing keeps the
// form from being sent.
func (f *Form) FirstMistake() (field Field, ok bool) {
	for _, field := range f.Fields() {
		if f.mistakes[field] != (Mistake{}) {
			return field, true
		}
	}
	return Field{}, false
}

// SetKind changes which kind of network it is about. What was filled in for the
// other kind stays.
func (f *Form) SetKind(k Kind) {
	if f.kind != k {
		f.kind, f.failure = k, nil
	}
}

func (f *Form) SetAcceptRoutes(accept bool) {
	if f.acceptRoutes != accept {
		f.acceptRoutes, f.failure = accept, nil
	}
}

// Set fills in a field.
func (f *Form) Set(field Field, value string) {
	if f.Value(field) == value {
		return
	}
	if field.Kind == SecretField {
		f.secret = &value
	} else {
		f.values[field] = value
	}
	f.failure = nil
	delete(f.mistakes, field)
	if field.Kind == NodeField {
		f.nodesChanged()
	}
	if field.Kind == ControlURLField || field.Kind == NodeField {
		f.serversChanged()
	}
}

// Forget takes the password out of the form, once nobody needs it any more.
func (f *Form) Forget() { f.secret = nil }

// AddNode adds an empty line for a node and returns its field.
func (f *Form) AddNode() Field {
	field := Field{NodeField, f.nextNode}
	f.nextNode++
	f.nodes = append(slices.Clone(f.nodes), field.Node)
	f.failure = nil
	f.nodesChanged()
	return field
}

// RemoveNode takes away the line of a node, but not the last one.
func (f *Form) RemoveNode(id int) {
	if len(f.nodes) == 1 {
		return
	}
	f.nodes = slices.DeleteFunc(slices.Clone(f.nodes), func(other int) bool { return other == id })
	f.failure = nil
	f.nodesChanged()
	f.serversChanged()
}

// nodesChanged: a mistake that is also about the other lines may be none now.
func (f *Form) nodesChanged() {
	maps.DeleteFunc(f.mistakes, func(field Field, m Mistake) bool {
		return field.Kind == NodeField && (m.Kind == Duplicate || m.Kind == Missing)
	})
}

// serversChanged: another server may not be in the domain that the name stands
// for.
func (f *Form) serversChanged() {
	if name := (Field{Kind: NameField}); f.mistakes[name].Kind == HidesServer {
		delete(f.mistakes, name)
	}
}

// Network is the name of the network that the form is about.
func (f *Form) Network() string {
	if f.IsNew() {
		return f.sent(Field{Kind: NameField})
	}
	return f.existing
}

// sent is what the daemon gets of a field. Spaces around a value are never
// meant, and come from copying it. In the network name and the password they may
// be, so only line breaks go.
func (f *Form) sent(field Field) string {
	if field.Kind == NetworkNameField || field.Kind == SecretField {
		return strings.Trim(f.Value(field), "\r\n")
	}
	return strings.TrimSpace(f.Value(field))
}

// sentNodes are the lines for nodes that are not empty, as the daemon counts
// them.
func (f *Form) sentNodes() []int {
	return slices.DeleteFunc(slices.Clone(f.nodes), func(id int) bool { return f.sent(Field{NodeField, id}) == "" })
}

// Settings are what the daemon gets.
func (f *Form) Settings() Settings {
	host := f.sent(Field{Kind: HostNameField})
	if f.kind == Tailscale {
		return Settings{Tailscale: &TailscaleSettings{ControlURL: f.sent(Field{Kind: ControlURLField}), HostName: host, AcceptRoutes: f.acceptRoutes}}
	}
	var nodes []string
	for _, id := range f.sentNodes() {
		nodes = append(nodes, f.sent(Field{NodeField, id}))
	}
	return Settings{EasyTier: &EasyTierSettings{
		NetworkName: f.sent(Field{Kind: NetworkNameField}), Secret: f.sent(Field{Kind: SecretField}), Nodes: nodes,
		Address: f.sent(Field{Kind: AddressField}), HostName: host, AcceptRoutes: f.acceptRoutes, PublicRoutes: f.publicRoutes,
	}}
}

// Changes says whether sending the form would change these settings.
func (f *Form) Changes(s Settings) bool { return !reflect.DeepEqual(f.Settings(), s) }

// ChangesTailnet says whether the form has another control server than these
// settings. That is another tailnet, so the user has to log in again.
func (f *Form) ChangesTailnet(s Settings) bool {
	now := f.Settings()
	return s.Tailscale != nil && now.Tailscale != nil && s.Tailscale.config().ControlServer() != now.Tailscale.config().ControlServer()
}

func (s *TailscaleSettings) config() *config.Tailscale {
	return &config.Tailscale{ControlURL: s.ControlURL, Hostname: s.HostName}
}

func (s *EasyTierSettings) config() *config.EasyTier {
	return &config.EasyTier{NetworkName: s.NetworkName, NetworkSecret: s.Secret, Peers: s.Nodes, IPv4: s.Address, Hostname: s.HostName}
}

// Format hides the password from whatever prints the settings.
func (s EasyTierSettings) Format(f fmt.State, verb rune) {
	type plain EasyTierSettings // without this method
	if s.Secret != "" {
		s.Secret = "<redacted>"
	}
	fmt.Fprintf(f, fmt.FormatString(f, verb), plain(s))
}

type MistakeKind int

const (
	Missing MistakeKind = iota + 1
	// Malformed: not what the field needs. It should show an example.
	Malformed
	// Characters: a name with something else than letters, digits and hyphens.
	Characters
	HyphenAtEnd
	TooLong // for a name: it can have Limit characters
	// Taken: another network has the name.
	Taken
	// Reserved: the name is a public domain, like "com", or has a meaning, like
	// "local".
	Reserved
	// HidesServer: a server that a network needs is in the domain that the name
	// stands for, so nobody could find it any more.
	HidesServer
	// InNetwork: the same, but it is the server that was entered, and the domain
	// is that of Network, which is there already.
	InNetwork
	// Duplicate: the same node is in a line above.
	Duplicate
	// PrefixLength: the network would be too large, or have no room for other
	// devices.
	PrefixLength
	// Unusable: no device can have the address.
	Unusable
	// UsedByPolynet: Polynet has the range of the address for itself.
	UsedByPolynet
	// UnknownMistake: for a reason that this version of the app does not know.
	// Detail is what the daemon says.
	UnknownMistake
)

// Mistake is why a field cannot stay as it is. The zero Mistake is none.
type Mistake struct {
	Kind    MistakeKind
	Limit   int
	Network string
	Detail  string
}

// Check checks everything that the user sees. Networks are those that are there,
// in the order of the configuration.
func (f *Form) Check(networks []string) { f.failure, f.mistakes = nil, f.find(networks) }

// CheckField checks a field that the user has left. An empty one is not a
// mistake yet: the user may come back to it.
func (f *Form) CheckField(field Field, networks []string) {
	if f.sent(field) == "" {
		return
	}
	if m, ok := f.find(networks)[field]; ok {
		f.mistakes[field] = m
	} else {
		delete(f.mistakes, field)
	}
}

// find finds the mistakes with the rules of the daemon, so that they show before
// anything is sent. What only the daemon knows, such as the servers of the other
// networks, it says later.
func (f *Form) find(networks []string) map[Field]Mistake {
	var c config.Config
	for _, name := range networks {
		c.Networks = append(c.Networks, config.Network{Name: name, Tailscale: &config.Tailscale{}})
	}
	n := config.Network{Name: f.Network()}
	if s := f.Settings(); s.Tailscale != nil {
		n.Tailscale = s.Tailscale.config()
	} else {
		n.EasyTier = s.EasyTier.config()
		c.FakeipRange = rangeElsewhere(n.EasyTier.IPv4)
		if !f.IsNew() && n.EasyTier.NetworkSecret == "" {
			n.EasyTier.NetworkSecret = "the same as before"
		}
	}
	// One that is there already is in it twice. That is only wrong with its name,
	// which is not in the form then.
	c.Networks = append(c.Networks, n)
	found := map[Field]Mistake{}
	if e, ok := errors.AsType[*problem.Error](c.Validate()); ok {
		f.place(e.Problems, networks, found)
	}
	return found
}

// rangeElsewhere is a range for Polynet itself that this address is not in. The
// configuration file can change the range, so only the daemon knows which one it
// is.
func rangeElsewhere(address string) string {
	if p, err := netip.ParsePrefix(address); err == nil && p.Overlaps(netip.MustParsePrefix(config.DefaultFakeipRange)) {
		return "10.0.0.0/24"
	}
	return config.DefaultFakeipRange
}

// Refuse puts what the daemon refused under the fields that it is about, and the
// rest into Failure. Networks are those that were there before.
func (f *Form) Refuse(err *DaemonError, networks []string) {
	if err.Kind != Refused {
		f.failure = err
		return
	}
	address := Field{Kind: AddressField}
	known := f.find(networks)[address]
	others := f.place(err.Problems, networks, f.mistakes)
	if f.mistakes[address].Kind == Unusable && known == (Mistake{}) {
		f.mistakes[address] = Mistake{Kind: UsedByPolynet} // nothing else can be wrong with it
	}
	if _, mistaken := f.FirstMistake(); len(others) > 0 || !mistaken {
		f.failure = &DaemonError{Kind: Refused, Problems: others}
	}
}

// place adds the mistakes that problems are about, one for each field, and
// returns the problems that are about none that the user sees.
func (f *Form) place(ps []Problem, networks []string, into map[Field]Mistake) (others []Problem) {
	fields := f.Fields()
	for _, p := range ps {
		field, m := f.mistake(p, networks)
		if !slices.Contains(fields, field) {
			others = append(others, p)
		} else if into[field] == (Mistake{}) {
			into[field] = m
		}
	}
	return others
}

var networkSetting = regexp.MustCompile(`^networks\[(\d+)\]\.(.+)$`)

// mistake is what a problem says about the form, and about which field. None if
// it is about something else.
func (f *Form) mistake(p Problem, networks []string) (Field, Mistake) {
	if p.Code == problem.NetworkExists {
		return Field{Kind: NameField}, Mistake{Kind: Taken}
	}
	at := networkSetting.FindStringSubmatch(p.Params[problem.ParamField])
	if p.Code != problem.InvalidConfig || at == nil {
		return Field{}, Mistake{}
	}
	owner, reason := f.Network(), p.Params[problem.ParamReason]
	other := false
	if i, err := strconv.Atoi(at[1]); err == nil && i < len(networks) {
		owner, other = networks[i], networks[i] != f.existing
	}
	switch {
	case (other || !f.IsNew()) && at[2] == "name" && reason == problem.ReasonHasServer:
		// The name is fine where it is. The server that the user has just entered is
		// in the domain of that network.
		return f.serverIn(owner), Mistake{Kind: InNetwork, Network: owner}
	case other:
		return Field{}, Mistake{}
	}
	field := f.field(at[2])
	switch {
	case reason == problem.ReasonMissing:
		return field, Mistake{Kind: Missing}
	case reason == problem.ReasonInvalid:
		return field, f.invalid(field)
	case reason == problem.ReasonDuplicate && field.Kind == NameField:
		return field, Mistake{Kind: Taken}
	case reason == problem.ReasonDuplicate && field.Kind == NodeField:
		return field, Mistake{Kind: Duplicate}
	case reason == problem.ReasonReservedName:
		return field, Mistake{Kind: Reserved}
	case reason == problem.ReasonHasServer:
		return field, Mistake{Kind: HidesServer}
	}
	return field, Mistake{Kind: UnknownMistake, Detail: p.String()}
}

// field is the one for a setting, like "easytier.peers[1]".
func (f *Form) field(setting string) Field {
	setting, index, listed := strings.Cut(strings.TrimSuffix(setting, "]"), "[")
	kind := map[string]FieldKind{
		"name": NameField, "tailscale.controlUrl": ControlURLField, "tailscale.hostname": HostNameField,
		"easytier.networkName": NetworkNameField, "easytier.networkSecret": SecretField, "easytier.peers": NodeField,
		"easytier.ipv4": AddressField, "easytier.hostname": HostNameField,
	}[setting]
	if kind != NodeField {
		return Field{Kind: kind}
	}
	nodes := f.sentNodes()
	if i, err := strconv.Atoi(index); listed && err == nil && i < len(nodes) {
		return Field{NodeField, nodes[i]}
	}
	return Field{NodeField, f.nodes[0]}
}

// serverIn is the field with the server that is in the domain of a network.
func (f *Form) serverIn(network string) Field {
	if f.kind == Tailscale {
		return Field{Kind: ControlURLField}
	}
	for _, id := range f.sentNodes() {
		field := Field{NodeField, id}
		one := config.Network{EasyTier: &config.EasyTier{Peers: []string{f.sent(field)}}}
		for _, host := range one.ServerHosts() {
			if host == network || strings.HasSuffix(host, "."+network) {
				return field
			}
		}
	}
	return Field{NodeField, f.nodes[0]}
}

// invalid says what it is that the daemon does not take in a field.
func (f *Form) invalid(field Field) Mistake {
	value := f.sent(field)
	switch field.Kind {
	case NameField:
		return invalidLabel(value, "abcdefghijklmnopqrstuvwxyz0123456789-", 63)
	case HostNameField:
		limit := 63
		if f.kind == EasyTier {
			limit = 32
		}
		return invalidLabel(strings.ToLower(value), "abcdefghijklmnopqrstuvwxyz0123456789-", limit)
	case AddressField:
		p, err := netip.ParsePrefix(value)
		switch {
		case err != nil || !p.Addr().Is4():
			return Mistake{Kind: Malformed}
		case p.Bits() < 8 || p.Bits() > 31:
			return Mistake{Kind: PrefixLength}
		}
		return Mistake{Kind: Unusable}
	}
	return Mistake{Kind: Malformed}
}

// invalidLabel is what is wrong with a name that is not a DNS label of these
// characters.
func invalidLabel(name, allowed string, limit int) Mistake {
	switch {
	case strings.Trim(name, allowed) != "":
		return Mistake{Kind: Characters}
	case strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-"):
		return Mistake{Kind: HyphenAtEnd}
	case len(name) > limit:
		return Mistake{Kind: TooLong, Limit: limit}
	}
	return Mistake{Kind: Malformed}
}
