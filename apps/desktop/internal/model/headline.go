package model

// Title is what the overview and the panel say at the top about all networks
// together.
type Title int

const (
	TitleConnected Title = iota
	TitleConnecting
	// TitleNoneConnected: no network is connected, and none will be without the
	// user.
	TitleNoneConnected
	TitleAllPaused
	TitleOffline
)

// Detail is more about the title, in the line below it.
type Detail int

const (
	DetailDevices       Detail = iota // Online and OfflineDevices
	DetailPaused                      // Network, and the devices Online in the others
	DetailSeveralPaused               // Count of them, and the devices Online in the others
	// DetailTrouble: Network needs the user, or something else is wrong with it:
	// Trouble.
	DetailTrouble
	DetailSeveralTroubles // Count of them
	DetailOfTitle
)

// Headline is what the overview, the panel and the tray icon say about all
// networks together.
type Headline struct {
	Title     Title
	Connected int // networks

	Detail                 Detail
	Network                string
	Trouble                Condition
	LoginExpired           bool // if the trouble is that it needs a login
	Count                  int
	Online, OfflineDevices int

	// Dots are whether each network is connected, for the icon.
	Dots []bool
	// Troubles is how many networks need the user.
	Troubles int
}

func (s Status) Headline() Headline {
	var h Headline
	var connecting bool
	var paused, troubles []Network
	for _, n := range s.Networks {
		c := n.Condition()
		h.Dots = append(h.Dots, c == IsConnected)
		switch c {
		case IsConnected:
			h.Connected++
			h.Online += n.Online()
			h.OfflineDevices += n.Offline()
		case IsConnecting:
			connecting = true
		case IsPaused:
			paused = append(paused, n)
		default:
			troubles = append(troubles, n)
		}
	}
	if len(paused) == len(s.Networks) {
		return Headline{Title: TitleAllPaused, Detail: DetailOfTitle, Dots: h.Dots}
	}
	if s.Offline {
		return Headline{Title: TitleOffline, Detail: DetailOfTitle, Dots: h.Dots}
	}
	switch {
	case h.Connected > 0:
		h.Title = TitleConnected
	case connecting:
		h.Title = TitleConnecting
	default:
		h.Title = TitleNoneConnected
	}
	// What the user has to do something about comes first. The cards say the rest.
	h.Troubles = len(troubles)
	switch {
	case len(troubles) == 1:
		h.Detail, h.Network, h.Trouble = DetailTrouble, troubles[0].Name, troubles[0].Condition()
		h.LoginExpired = troubles[0].LoginExpired()
	case len(troubles) > 1:
		h.Detail, h.Count = DetailSeveralTroubles, len(troubles)
	case h.Connected == 0:
		h.Detail = DetailOfTitle
	case len(paused) == 1:
		h.Detail, h.Network = DetailPaused, paused[0].Name
	case len(paused) > 1:
		h.Detail, h.Count = DetailSeveralPaused, len(paused)
	default:
		h.Detail = DetailDevices
	}
	return h
}
