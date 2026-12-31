package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// headline is what the overview and the panel say at the top.
func (v *View) headline() *ui.Memo[model.Headline] {
	return deepMemo(func() model.Headline { return v.Status().Headline() })
}

// overview is all networks together (Pages/OverviewPage.swift).
func (v *View) overview() {
	page(func() {
		h := v.headline()
		pageHeader(func() { liveIcon(func() []bool { return h.Get().Dots }, 52) },
			func() string { return titleText(h.Get()) },
			func() string {
				detail := detailText(h.Get())
				if m := v.Traffic.Get(); h.Get().Title == model.TitleConnected && m.Latest != nil {
					return detail + " · " + speedText(m.TotalSpeed())
				}
				return detail
			}, nil)

		// Rows without gaps as long as there are few networks.
		columns := func() s.TrackList {
			switch n := len(v.networks()); {
			case n <= 3:
				return s.Repeat(max(n, 1), s.Fr(1))
			case n == 4:
				return s.Repeat(2, s.Fr(1))
			}
			return s.Repeat(3, s.Fr(1))
		}
		ui.Box().Style(s.Columns(columns), s.Gap(10), s.MarginTop(16), s.NoShrink(true)).Children(func() {
			ui.ForStore(v.networks, networkName, v.networkCard)
		})

		v.trafficSection(func() (names []string) {
			for _, n := range v.networks() {
				names = append(names, n.Name)
			}
			return names
		}, 14, 120)

		attention := deepMemo(func() []model.Attention {
			if s := v.Status(); !s.Offline {
				return s.Attention()
			}
			return nil
		})
		ui.Show(func() bool { return len(attention.Get()) > 0 }, func() {
			ui.Column().Style(appears, s.NoShrink(true)).Children(func() {
				sectionHeader(text.AttentionTitle, 14, nil)
				cardOf(func() {
					ui.For(attention, func(a model.Attention) model.Attention { return a }, v.attentionRow)
				})
			})
		})
	})
}

func (v *View) networkCard(n *ui.Store[model.Network]) {
	name := n.Peek().Name
	condition := n.Select(func(n *model.Network) model.Condition { return n.Condition() })
	stateText := func() string {
		switch n := n.Get(); {
		case n.Condition() == model.IsConnected && n.Offline() == 0:
			return text.DevicesOnline(n.Online())
		case n.Condition() == model.IsConnected:
			return text.DevicesOnlineOffline{Online: n.Online(), Offline: n.Offline()}.String()
		case n.Condition() == model.CannotConnect:
			return text.CardCannotConnect()
		case n.LoginExpired():
			return text.LoginExpired()
		default:
			return conditionText(n.Condition())
		}
	}
	// This computer's address is only of use in a network that is connected, or
	// will be in a moment. Its line keeps its place, so that all cards are equally
	// high.
	address := func() string {
		n := n.Get()
		c := n.Condition()
		// It has only lost its servers if it was connected.
		if len(n.Addresses) == 0 || c != model.IsConnected && c != model.IsConnecting && (c != model.CannotConnect || n.State != model.Connected) {
			return ""
		}
		return text.NetworkThisMac(n.Addresses[0])
	}
	ui.ButtonBase().Label(name).Description(stateText).OnClick(func() { v.Page.Set(state.Page{Kind: state.NetworkPage, Network: name}) }).
		Style(cardLook, appears, s.Direction(s.Vertical), s.Align(s.Stretch), s.MinWidth(0), s.Padding(12, 14)).Children(func() {
		ui.Row().Style(row, s.Gap(3), s.MarginBottom(3)).Children(func() {
			ui.Box().Style(s.MarginLeft(-4)).Children(func() { statusDot(condition.Get) })
			ui.Text(name).Style(headline, s.Grow(1), s.Basis(0), s.MinWidth(0))
			ui.Text(n.Peek().Kind.Name()).Style(caption, muted, s.NoShrink(true))
		})
		ui.Text(stateText).Style(body).ContentTransition(rolling)
		ui.Text(address).Style(caption, muted, s.Height(15))
	})
}

// attentionRow takes several lines if the names are long: without its end a
// sentence says nothing.
func (v *View) attentionRow(a model.Attention) {
	title := func() string { t, _ := attentionText(a); return t }
	detail := func() string { _, d := attentionText(a); return d }
	linkRow(func() {
		ui.ButtonBase().Label(title).Description(detail).OnClick(func() { v.Page.Set(v.pageFor(a)) }).
			Style(rowLook, s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Center), s.PaddingY(4), s.MinHeight(30)).Children(func() {
			ui.Row().Style(s.Align(s.Start), s.Gap(12)).Children(func() {
				ui.Text(title).Style(body, paragraph, s.Grow(1), s.Shrink(1))
				ui.Text(detail).Style(body, muted, paragraph, s.TextAlign(s.End), s.Shrink(1), s.MaxWidth(s.Percent(50)))
			})
		})
	})
}

// pageFor is where to read more about it.
func (v *View) pageFor(a model.Attention) state.Page {
	n, _ := v.Status().Network(a.Network)
	for _, d := range n.Devices {
		// Of two with the same name, it is the one that the name alone does not lead
		// to.
		if a.Kind == model.RelayedDevice && d.Name+"."+n.Name == a.Name || a.Kind == model.SameName && d.Name == a.Name {
			return state.Page{Kind: state.DevicesPage, Item: state.DeviceItem{Device: model.DeviceKey{Network: n.Name, Device: d.ID}}}
		}
	}
	return state.Page{Kind: state.NetworkPage, Network: a.Network}
}
