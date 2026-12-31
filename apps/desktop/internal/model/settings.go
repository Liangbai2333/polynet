package model

// Settings are those of one network that the user can change. One of the two is
// set.
type Settings struct {
	Tailscale *TailscaleSettings
	EasyTier  *EasyTierSettings
}

type TailscaleSettings struct {
	ControlURL string // empty for Tailscale's own
	HostName   string // empty for this computer's name
	// AcceptRoutes says whether to reach the LANs behind the devices.
	AcceptRoutes bool
}

type EasyTierSettings struct {
	NetworkName string
	// Secret goes only to the daemon. When settings change, empty means the same
	// as before; the daemon never says what it is.
	Secret       string
	Nodes        []string // "tcp://node.example.com:11010"
	Address      string   // "10.144.144.5/24"
	HostName     string
	AcceptRoutes bool
	// PublicRoutes are not shown in the app. They are kept so that saving does not
	// lose what is in the configuration file.
	PublicRoutes []string
}
