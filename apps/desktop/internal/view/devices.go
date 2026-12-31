package view

import (
	"context"
	"reflect"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// devicesPage has the devices of all networks, or the details of one of them
// (Pages/DevicesPage.swift). What the user searched for stays while they look at
// a device that was found.
type devicesPage struct {
	*View
	typed  *ui.Signal[string]
	answer *ui.Signal[answer]
	// open are the networks whose devices that are offline are there too.
	open *ui.Set[string]
	// scroll is how far down all devices are, for when the user comes back.
	scroll *ui.ScrollState
	// last is the device that is shown, with the name by which it is found again.
	last model.ChosenDevice
	// opened is what was clicked, which becomes the page that opens. Step is where
	// a device's page comes from if another one was there: 1 from below.
	opened shared
	step   int
}

// answer is what the daemon said to a search.
type answer struct {
	search       model.Search
	known        bool
	destinations []model.Destination
	err          error
}

// devicesPlace is which page is there. It is the page of all devices if nothing
// is set.
type devicesPlace struct {
	item    state.DeviceItem
	missing bool // the device is not there at the moment
}

func (v *View) devices() {
	p := &devicesPage{
		View: v, typed: ui.NewSignal(""), answer: ui.NewSignalFunc(answer{}, nil), open: ui.NewSet[string](), scroll: ui.NewScrollState(),
	}
	p.lookUp()

	chosen := ui.NewMemo(func() model.ChosenDevice {
		item := v.Page.Get().Item
		if item.Address != "" || item == (state.DeviceItem{}) {
			return model.ChosenDevice{}
		}
		want := model.ChosenDevice{Key: item.Device}
		if p.last.Key == item.Device {
			want = p.last
		}
		c, _ := v.Listed().Chosen(want)
		if c.Name == "" {
			return model.ChosenDevice{}
		}
		return c
	})
	keep := func() {
		p.last = chosen.Get()
		// It has another ID now, or it is not known at all.
		if page := v.Page.Peek(); page.Kind == state.DevicesPage && page.Item.Address == "" && page.Item.Device != p.last.Key {
			v.Page.Set(state.Page{Kind: state.DevicesPage, Item: state.DeviceItem{Device: p.last.Key}})
		}
	}
	type showing struct {
		chosen model.ChosenDevice
		item   state.DeviceItem
	}
	ui.Watch(func() showing { return showing{chosen.Get(), v.Page.Get().Item} }, func(_, _ showing) { keep() })

	place := ui.NewMemo(func() devicesPlace {
		if key := chosen.Get().Key; key != (model.DeviceKey{}) {
			_, _, ok := v.Listed().Device(key)
			return devicesPlace{state.DeviceItem{Device: key}, !ok}
		}
		if item := v.Page.Get().Item; item.Address != "" {
			if _, ok := p.destination(item); ok {
				return devicesPlace{item: item}
			}
		}
		return devicesPlace{}
	})
	came := false // from another page of these
	ui.DynamicOn(place.Get, func(at devicesPlace) {
		flies := came && p.step == 0
		came = true
		switch {
		case at.item == (state.DeviceItem{}):
			subpage(leaves, func() { p.all(flies) })
		case at.item.Address != "":
			subpage(arrives(8), func() { p.address(at.item) })
		case at.missing:
			subpage(arrives(8), func() { p.missing(chosen.Peek().Name, at.item.Device.Network) })
		default:
			how := leaves
			if p.step != 0 {
				how = arrives(float32(p.step) * 16)
			}
			subpage(how, func() { p.device(at.item.Device, flies) })
			// The arrow keys go to the device before and after this one.
			ui.Shortcut(0, ui.KeyUp, func() { p.next(-1) })
			ui.Shortcut(0, ui.KeyDown, func() { p.next(1) })
		}
	})
}

// onChange runs f whenever the value changes, but not at first, as ui.Watch does.
func onChange[T comparable](value func() T, f func(T)) {
	first := true
	ui.Watch(value, func(v, _ T) {
		if !first {
			f(v)
		}
		first = false
	})
}

// subpage fills the page.
func subpage(how s.Attr, content func()) {
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), how).Children(content)
}

// leaves is for a page that something flies to or from: what goes makes room at
// once.
var leaves = s.Of(ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}}), s.Exit(s.Opacity(0)))

// arrives is for a page that takes the place of another, from so far below.
func arrives(from float32) s.Attr {
	a := short
	a.Delay = 80 * time.Millisecond
	return s.Of(ui.Animate(&ui.Transition{Animation: a, Opacity: true, Pose: true, ExitDuration: 80 * time.Millisecond, ExitDelay: -1}),
		s.Enter(s.Opacity(0), s.Y(from)), s.Exit(s.Opacity(0)))
}

func (p *devicesPage) show(sh shared) {
	p.opened, p.step = sh, 0
	p.Page.Set(state.Page{Kind: state.DevicesPage, Item: sh.item})
}

func (p *devicesPage) back() {
	p.step = 0
	p.Page.Set(state.Page{Kind: state.DevicesPage})
}

func (p *devicesPage) next(step int) {
	from := p.Page.Peek().Item
	item := state.Next(state.ItemsOf(p.Listed().ListDevices()), from, step)
	if item == from || item == (state.DeviceItem{}) {
		return
	}
	p.opened, p.step = shared{item: item}, step
	p.Page.Set(state.Page{Kind: state.DevicesPage, Item: item})
}

// lookUpPause is how long the user has to stop typing first.
const lookUpPause = 300 * time.Millisecond

// lookUp asks the daemon where an address or a domain name leads while the user
// is typing it (PolynetModel/AddressLookUp.swift). An earlier answer to the same
// stays until the new one is there.
func (p *devicesPage) lookUp() {
	type question struct {
		search   model.Search
		networks []string // the answer may change when networks come and go
	}
	c := ui.Current()
	asked, cancel := 0, func() {}
	ui.WatchFunc(func() question {
		q := question{search: model.NewSearch(p.typed.Get())}
		for _, n := range p.Listed().Networks {
			if n.State == model.Connected {
				q.networks = append(q.networks, n.Name)
			}
		}
		return q
	}, func(q, _ question) {
		cancel()
		asked++
		mine := asked
		if !q.search.CanBeResolved() {
			return
		}
		cancel = c.After(lookUpPause, func() {
			var destinations []model.Destination
			p.Do(func(ctx context.Context) (err error) {
				destinations, err = p.Daemon.Resolve(ctx, q.search.Text)
				return err
			}, func(err error) {
				// The answers may come in another order than the questions.
				if mine == asked {
					p.answer.Set(answer{q.search, true, destinations, err})
				}
			})
		})
	}, func(a, b question) bool { return reflect.DeepEqual(a, b) })
	ui.OnCleanup(func() { cancel() })
}

// search is what the user typed, and what the daemon said to exactly this.
func (p *devicesPage) search() (model.Search, answer) {
	search := model.NewSearch(p.typed.Get())
	if a := p.answer.Get(); a.search == search {
		return search, a
	}
	return search, answer{}
}

// destination is where an address leads, if the daemon has said so.
func (p *devicesPage) destination(item state.DeviceItem) (model.Destination, bool) {
	_, a := p.search()
	i := slices.IndexFunc(a.destinations, func(d model.Destination) bool {
		return d.Network == item.Device.Network && d.Address == item.Address
	})
	if _, ok := p.Listed().Network(item.Device.Network); i < 0 || !ok {
		return model.Destination{}, false
	}
	return a.destinations[i], true
}

// missing is in place of the details while the device is away.
func (p *devicesPage) missing(name, network string) {
	ui.Box().Style(s.Padding(4, 20, 28, 20), s.NoShrink(true)).Children(func() { backButton(text.SidebarDevices, p.back) })
	emptyState(func() string { return name + "." + network }, func() string {
		if n, ok := p.Listed().Network(network); ok && n.State == model.Connected {
			return text.DeviceGone(network)
		}
		return text.DeviceNotConnected(network)
	}, nil)
}

// shared is something that is on the page with all devices and on the page of
// one, and goes from the one place to the other.
type shared struct {
	item state.DeviceItem
	// inUse: a device can be there twice, in its network and among those in use.
	inUse bool
	part  sharedPart
}

type sharedPart int

const (
	iconPart sharedPart = iota + 1
	namePart
	cardPart
)

// as says that an element is this part of what is shared, in the place where it
// is now. It goes over everything else, because all devices are in a part of the
// page that scrolls, which would cut it off.
func (sh shared) as(part sharedPart) s.Attr {
	sh.part = part
	return ui.Animate(&ui.Transition{Animation: long, Match: sh, Fly: true, ScaleContent: part == iconPart})
}

// morphs is for the shared name, whose letters go to their new places.
var morphs = ui.ContentTransition{Morph: true, Animation: long}

// follows is for everything else on a page that something flies to: it comes once
// that is almost in its place. What is right beside it comes a bit later.
func follows(flies bool, later time.Duration) s.Attr {
	if !flies {
		return s.Attr{}
	}
	there := ui.NewAnimated(0, ui.Animation{Duration: 250 * time.Millisecond, Ease: ui.EaseInOut, Delay: 200*time.Millisecond + later})
	there.Set(1)
	return ui.LiveOpacity(there)
}

const besideShared = 120 * time.Millisecond

// iconPlate stands for a device where there is room for more than an icon
// (Pages/Devices/DeviceIcon.swift).
func iconPlate(system func() string, size float32) ui.Element {
	return ui.Box().Style(s.Size(size), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(size*.26),
		s.Background(windowColor), s.BorderWidth(1), s.BorderColor(dividerColor)).AccessHidden(true).Children(func() {
		ui.Icon(func() *ui.SVG { return deviceIcon(system()) }).Style(s.Size(size*.7, s.Px(size*.56)), s.TextColor(textColor))
	})
}

// deviceName is a device's name, and that of its network if there is one to
// show. Only the first part is shared, because a tile may not have the other. If
// there is not enough room, the network gets what the name leaves, but at least
// this share. The middle is cut out: the ends are what tells long names apart.
func deviceName(name, network func() string, share float32, look, networkLook s.Attr, sh shared) ui.Element {
	l := &nameLayout{share: share}
	row := ui.Box().Style(s.MinWidth(0), s.Shrink(1)).Placer(l).Children(func() {
		l.name = ui.Text(name).Style(look, sh.as(namePart)).TruncateMiddle().ContentTransition(morphs)
		l.network = ui.Text(func() string {
			if n := network(); n != "" {
				return "." + n
			}
			return ""
		}).Style(look, networkLook).TruncateMiddle()
	})
	ui.Effect(func() {
		_, _ = name(), network()
		row.Relayout()
	})
	return row
}

type nameLayout struct {
	name, network ui.Element
	share         float32
}

func (l *nameLayout) widths() (name, network, height float32) {
	name, height = l.name.MeasureWithin(s.Unbounded, s.Unbounded)
	network, _ = l.network.MeasureWithin(s.Unbounded, s.Unbounded)
	return name, network, height
}

func (l *nameLayout) ContentSize() (w, h float32) {
	name, network, h := l.widths()
	return name + network, h
}

func (l *nameLayout) Place(w, h float32) {
	name, network, _ := l.widths()
	if name+network > w {
		network = min(network, max(w-name, w*l.share))
		name = w - network
	}
	l.name.Place(0, 0, name, h)
	l.network.Place(name, 0, network, h)
}
