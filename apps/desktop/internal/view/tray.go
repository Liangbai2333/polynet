package view

import (
	"bytes"
	"image/color"
	"image/png"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/assets/icon/menubar"
)

// TrayIcon is which icon is next to the clock (Panel/MenuBarIcon.swift).
type TrayIcon struct {
	// Dots is one for each connected network, up to five. Without any the icon is
	// gray.
	Dots int
	// Badge says that a network needs the user.
	Badge bool
	// Text says the same.
	Text string
}

func (v *View) TrayIcon() TrayIcon {
	shown := v.Shown.Get()
	switch shown.Kind {
	case model.ShowWelcome:
		return TrayIcon{Text: text.WelcomeTitle()}
	case model.ShowService:
		return TrayIcon{Text: serviceTitle(shown.Service)}
	case model.ShowNetworks:
		h := shown.Status.Headline()
		icon := TrayIcon{Dots: min(h.Connected, mostDots), Badge: h.Troubles > 0}
		switch {
		case icon.Badge:
			icon.Text = text.MenuBarConnectedAttention{Count: h.Connected, Attention: h.Troubles}.String()
		case h.Connected > 0:
			icon.Text = text.MenuBarConnected(h.Connected)
		default:
			icon.Text = titleText(h)
		}
		return icon
	}
	return TrayIcon{Text: text.AppName()}
}

// file is the name in assets/icon/menubar.
func (i TrayIcon) file() string {
	name := strconv.Itoa(i.Dots)
	if i.Badge {
		name += "-error"
	}
	return name + ".svg"
}

// PNG is the picture for a screen with twice the pixels, black on nothing.
func (i TrayIcon) PNG() ([]byte, error) {
	const pixels = 32
	data, err := menubar.Files.ReadFile(i.file())
	if err != nil {
		return nil, err
	}
	// The menu bar of a Mac wants room around an icon. The taskbar has its own.
	svg, err := ui.ParseSVG(bytes.Replace(data, []byte(`viewBox="0 0 18 18"`), []byte(`viewBox="1.2 1 16.6 16.6"`), 1))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = png.Encode(&out, svg.Image(pixels, pixels, color.Black))
	return out.Bytes(), err
}
