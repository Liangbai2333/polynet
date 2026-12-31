package view

import (
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// form is the fields of a form, for a new network or one whose settings change
// (Pages/Joining/NetworkFields.swift, Components/FormRows.swift).
type form struct {
	*ui.Store[model.Form]
	// networks are the names of those that are there.
	networks func() []string
	// hostName is what this computer is called in the network if the user does not
	// say.
	hostName func() string
	// focus is the field that has it.
	focus *ui.Signal[model.Field]
}

func one(k model.FieldKind) model.Field { return model.Field{Kind: k} }

// mistaken says whether something has to change before the form can be sent.
func (f *form) mistaken() bool {
	v := f.Get()
	_, ok := v.FirstMistake()
	return ok
}

// focusMistake goes to the first field that has to change, if there is one.
func (f *form) focusMistake() {
	v := f.Peek()
	if field, ok := v.FirstMistake(); ok {
		f.focus.Set(field)
	}
}

// fields are all of them. If they do not fit into the window, they scroll and
// the buttons below stay.
func (f *form) fields() {
	ui.Watch(f.focus.Get, func(_, left model.Field) {
		if left != (model.Field{}) {
			f.Update(func(v *model.Form) { v.CheckField(left, f.networks()) })
		}
	})
	isNew := func() bool { v := f.Peek(); return v.IsNew() }()
	kind := f.Select(func(v *model.Form) model.Kind { return v.Kind() })
	// What shows that a field has the focus is a little outside of it.
	ui.ScrollView().Style(s.MaxHeight(408), s.Padding(4), s.Margin(-4), s.MinHeight(0)).Children(func() {
		ui.Box().Style(s.Columns(s.Tracks(s.FitContent(), s.Fr(1))), s.GapX(12), s.GapY(10), s.NoShrink(true)).Children(func() {
			if isNew {
				f.row(text.FieldName, one(model.NameField), func() { f.input(text.FieldName, one(model.NameField)) }, func() {
					note(func() string { return text.FieldNameNote("nas." + f.exampleName()) })
				})
			}
			ui.DynamicOn(kind.Get, func(k model.Kind) {
				if k == model.Tailscale {
					f.controlServer(isNew)
				} else {
					f.easyTier(isNew)
				}
			})
			if !isNew {
				host := one(model.HostNameField)
				f.row(text.FieldHostName, host, func() { f.input(text.FieldHostName, host).Placeholder(f.hostName) }, nil)
				f.acceptRoutes()
			}
		})
	})
}

// exampleName is the name in the example below it, short enough for one line.
func (f *form) exampleName() string {
	v := f.Get()
	name := v.Network()
	switch {
	case name == "":
		return "home"
	case utf8.RuneCountInString(name) > 24:
		return string([]rune(name)[:23]) + "…"
	}
	return name
}

func (f *form) controlServer(isNew bool) {
	field := one(model.ControlURLField)
	f.row(text.FieldControlServer, field, func() {
		// An empty field means Tailscale's own, so that is what it says. It has the
		// color of a value, because it is one.
		f.input(text.FieldControlServer, field).Placeholder(text.FieldControlServerOfficial).Style(s.PlaceholderColor(textColor))
	}, func() {
		if isNew {
			note(text.FieldControlServerNote)
		} else {
			note(text.FieldControlServerChange)
		}
	})
}

func (f *form) easyTier(isNew bool) {
	name, secret, address := one(model.NetworkNameField), one(model.SecretField), one(model.AddressField)
	f.row(text.FieldNetworkName, name, func() { pasteLine(f.input(text.FieldNetworkName, name)) }, nil)
	f.row(text.FieldPassword, secret, func() {
		in := pasteLine(f.input(text.FieldPassword, secret).Password(true))
		if !isNew {
			in.Placeholder(text.FieldPasswordKeep)
		}
	}, nil)
	nodes := f.SelectFunc(func(v *model.Form) []int { return v.Nodes() }, slices.Equal)
	ui.For(nodes, func(id int) int { return id }, func(id int) { f.node(id, nodes, isNew) })
	f.row(text.FieldAddress, address, func() { f.input(text.FieldAddress, address) }, nil)
}

var removeIcon = icon("remove")

func (f *form) node(id int, nodes ui.Reader[[]int], isNew bool) {
	field := model.Field{Kind: model.NodeField, Node: id}
	isFirst := func() bool { return nodes.Get()[0] == id }
	title := func() string {
		if isFirst() {
			return text.FieldNode()
		}
		return "" // it belongs to the row above
	}
	f.row(title, field, func() {
		ui.Row().Style(row, s.Gap(6)).Children(func() {
			f.input(text.FieldNode, field).Style(s.Grow(1), s.Basis(0))
			ui.Show(func() bool { return len(nodes.Get()) > 1 }, func() {
				ui.ButtonBase().Label(text.FieldNodeRemove).Tooltip(text.FieldNodeRemove).OnClick(func() { f.Update(func(v *model.Form) { v.RemoveNode(id) }) }).
					Style(s.Size(15), s.HitSlop(4), s.Radius(8), s.NoShrink(true), s.TextColor(mutedColor), s.Pressed(s.Opacity(.6))).
					Children(func() { ui.Icon(removeIcon).Style(s.Size(15)) })
			})
		})
	}, func() {
		ui.Show(func() bool { all := nodes.Get(); return all[len(all)-1] == id }, func() {
			ui.Row().Style(row, s.Gap(8), s.MarginTop(4)).Children(func() {
				if isNew {
					ui.Show(isFirst, func() { ui.Text(text.FieldNodeNote).Style(caption, muted, s.Grow(1), s.Basis(0), s.MinWidth(0)) })
				}
				ui.ButtonBase().Label(text.FieldNodeAdd).Style(s.Radius(4), s.Pressed(s.Opacity(.6)), s.NoShrink(true)).OnClick(func() {
					var added model.Field
					f.Update(func(v *model.Form) { added = v.AddNode() })
					f.focus.Set(added)
				}).Children(func() { ui.Text(text.FieldNodeAdd).Style(caption, s.TextColor(accentColor)) })
			})
		})
	})
}

func (f *form) acceptRoutes() {
	accept := ui.NewSignal(false)
	ui.Watch(f.Select(func(v *model.Form) bool { return v.AcceptRoutes() }).Get, func(now, _ bool) { accept.Set(now) })
	ui.Box()
	ui.Checkbox(accept, "").OnChange(func() { f.Update(func(v *model.Form) { v.SetAcceptRoutes(accept.Peek()) }) }).
		Style(s.Height(16), s.Gap(5), s.JustifySelf(s.Start)).Children(func() { ui.Text(text.FieldAcceptsRoutes).Style(body) })
}

// row is a label on the left and a control on the right, and under that what is
// wrong with it or, if nothing is, what it is for. The note may be nil.
func (f *form) row(title func() string, field model.Field, control, note func()) {
	ui.Text(title).Style(body, swaps, s.FixedLineHeight(24), s.MinWidth(76), s.TextAlign(s.End), s.AlignSelf(s.Start)).AccessHidden(true)
	ui.Column().Style(swaps, s.MinWidth(0)).Children(func() {
		ui.Column().Style(s.Height(24)).Children(control)
		ui.DynamicOn(f.mistake(field), func(mistake string) {
			switch {
			case mistake != "":
				ui.Text(mistake).Style(caption, swaps, paragraph, s.TextColor(mistakeColor), s.MarginTop(4))
			case note != nil:
				ui.Column().Style(swaps).Children(note)
			}
		})
	})
}

func note(value func() string) ui.Element {
	return ui.Text(value).Style(caption, muted, s.MarginTop(4))
}

// input is the control of a field.
func (f *form) input(title func() string, field model.Field) *ui.TextInputElement {
	value := ui.NewSignal("")
	ui.Watch(f.Select(func(v *model.Form) string { return v.Value(field) }).Get, func(now, _ string) { value.Set(now) })
	mistake := f.mistake(field)
	in := ui.TextInput(value).Autocorrect(false).Capitalize(ui.CapitalizeNone).OnChange(func() {
		f.Update(func(v *model.Form) { v.Set(field, value.Peek()) })
	})
	// Also if there is a mistake in it, which the text below says.
	border := s.Dynamic(func() s.Attr {
		color := s.BorderColor(fieldColor)
		if f.focus.Get() == field {
			color = s.BorderColor(accentColor)
		}
		return s.Of(color, s.Hover(color), s.Invalid(color), s.Focused(color))
	})
	// It is drawn a little larger than the room that it takes up.
	in.Label(title).Description(mistake).Invalid(func() bool { return mistake() != "" }).FocusBind(f.focus, field).
		Style(body, s.Height(26), s.MinHeight(0), s.Padding(3, 6), s.Margin(-1), s.Radius(7), s.Background(windowColor),
			border)
	return in
}

// pasteLine pastes a text without the line breaks around it, which come from
// copying it. The field would make spaces of them, and in a password those count.
func pasteLine(in *ui.TextInputElement) *ui.TextInputElement {
	return in.OnPaste(func(pasted string) bool {
		line := strings.Trim(pasted, "\r\n")
		if line == pasted {
			return false
		}
		start, end := in.TextSelection()
		in.ReplaceText(start, end, line)
		return true
	})
}

// mistake is what to tell the user under a field (Pages/Joining/MistakeText.swift).
func (f *form) mistake(field model.Field) func() string {
	return f.Select(func(v *model.Form) string { return mistakeText(v.Mistake(field), field.Kind, v.Network()) }).Get
}

func mistakeText(m model.Mistake, field model.FieldKind, network string) string {
	switch m.Kind {
	case model.Missing:
		return text.MistakeMissing()
	case model.Malformed:
		switch field {
		case model.ControlURLField:
			return text.MistakeControlServer()
		case model.NodeField:
			return text.MistakeNode()
		case model.AddressField:
			return text.MistakeAddress()
		}
		return text.MistakeName()
	case model.Characters:
		if field == model.NameField {
			return text.MistakeNameCharacters()
		}
		return text.MistakeHostNameCharacters()
	case model.HyphenAtEnd:
		return text.MistakeHyphen()
	case model.TooLong:
		return text.MistakeTooLong(m.Limit)
	case model.Taken:
		return text.ProblemNetworkExists(network)
	case model.Reserved:
		return text.MistakeNameReserved(network)
	case model.HidesServer:
		return text.MistakeNameHidesServer(network)
	case model.InNetwork:
		return text.MistakeServerInNetwork(m.Network)
	case model.Duplicate:
		return text.MistakeNodeDuplicate()
	case model.PrefixLength:
		return text.MistakeAddressPrefix()
	case model.Unusable:
		return text.MistakeAddressUnusable()
	case model.UsedByPolynet:
		return text.MistakeAddressTaken()
	case model.UnknownMistake:
		return text.ErrorUnknown(m.Detail)
	}
	return ""
}

// failure is why the form could not be sent, if that is about none of its fields.
// It also makes the room between the fields and the buttons.
func (f *form) failure(room float32) {
	ui.DynamicOn(func() string {
		v := f.Get()
		if err := v.Failure(); err != nil {
			return errorText(err)
		}
		return ""
	}, func(failure string) {
		if failure == "" {
			ui.Box().Style(s.Height(room), s.NoShrink(true))
			return
		}
		ui.Text(failure).Style(caption, swaps, paragraph, s.TextColor(mistakeColor), s.Margin(14, 0, 18, 0), s.NoShrink(true)).Role(ui.RoleAlert)
	})
}
