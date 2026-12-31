package view

import (
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// What pages say about a device (Pages/Devices/DeviceTexts.swift).

var (
	laptopIcon  = icon("laptop")
	phoneIcon   = icon("phone")
	tvIcon      = icon("tv")
	pcIcon      = icon("pc")
	serverIcon  = icon("server")
	globeIcon   = icon("globe")
	directIcon  = icon("direct")
	relayedIcon = icon("relayed")
)

// systemName is the operating system as its maker writes it. One that is not
// known here is shown as the device reports it.
func systemName(system string) string {
	switch system {
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	case "android":
		return "Android"
	case "freebsd":
		return "FreeBSD"
	case "openbsd":
		return "OpenBSD"
	}
	return system
}

// deviceIcon stands for a device. Nobody says which kind of device it is, only
// the system, and that not in EasyTier networks.
func deviceIcon(system string) *ui.SVG {
	switch system {
	case "macOS":
		return laptopIcon
	case "iOS", "android":
		return phoneIcon
	case "tvOS":
		return tvIcon
	case "windows":
		return pcIcon
	case "linux", "freebsd", "openbsd":
		return serverIcon
	}
	return displayIcon
}

// shortNameText says where the device's name leads without its network's. The
// owner is the full name of the device that has it instead, if one does.
func shortNameText(d model.Device, owner string) string {
	switch {
	case d.ShortName:
		return text.DeviceShortNameHere(d.Name)
	case owner != "":
		return text.DeviceShortNameElsewhere{Name: d.Name, Device: owner}.String()
	}
	// Even then something may have it, like a network that is not connected.
	return text.DeviceShortNameNowhere(d.Name)
}

// pathText is how the device is reached.
func pathText(d model.Device) string {
	switch d.Path {
	case model.Direct:
		return text.DeviceDirect()
	case model.Relayed:
		if name := relayName(d.Relay); name != "" {
			return text.DeviceRelayedVia(name)
		}
		return text.DeviceRelayed()
	}
	return text.ConditionConnecting()
}

// pathDescription is the same in one sentence.
func pathDescription(d model.Device) string {
	switch d.Path {
	case model.Direct:
		return text.DevicePathDirect(d.Name)
	case model.Relayed:
		if name := relayName(d.Relay); name != "" {
			return text.DevicePathRelayedVia{Device: d.Name, Relay: name}.String()
		}
		return text.DevicePathRelayed(d.Name)
	}
	return text.DevicePathConnecting(d.Name)
}

// relayNote is what to say about the relay between this computer and the device.
func relayNote(d model.Device, k model.Kind) string {
	// Tailnets encrypt from device to device. What a relaying device in an EasyTier
	// network can see is not known, so nothing is promised.
	encrypted := k == model.Tailscale
	switch {
	case d.Relay.Kind == model.RelayServer && encrypted:
		return text.RelayNoteServer()
	case d.Relay.Kind == model.RelayDevice && d.Relay.Name != "" && encrypted:
		return text.RelayNoteDeviceEncrypted(d.Relay.Name)
	case d.Relay.Kind == model.RelayDevice && d.Relay.Name != "":
		return text.RelayNoteDevice(d.Relay.Name)
	case d.Relay.Kind == model.RelayDevice && encrypted:
		return text.RelayNoteAnotherEncrypted()
	case d.Relay.Kind == model.RelayDevice:
		return text.RelayNoteAnother()
	case encrypted:
		return text.RelayNoteUnknownEncrypted()
	}
	return text.RelayNoteUnknown()
}

// relayName is where the relay is, or which device it is. Empty if it is not
// known.
func relayName(r model.Relay) string {
	if r.Kind != model.RelayServer {
		return r.Name
	}
	if region, ok := regions[r.Name]; ok {
		return region()
	}
	if r.Name == "" {
		return r.Code
	}
	return r.Name
}

// regions are those of Tailscale's own servers by their names in
// https://login.tailscale.com/derpmap/default, as of December 2026. Other
// servers are shown with the names that they have.
var regions = map[string]func() string{
	"Amsterdam":     text.RegionAmsterdam,
	"Ashburn":       text.RegionAshburn,
	"Chicago":       text.RegionChicago,
	"Dallas":        text.RegionDallas,
	"Denver":        text.RegionDenver,
	"Dubai":         text.RegionDubai,
	"Frankfurt":     text.RegionFrankfurt,
	"Helsinki":      text.RegionHelsinki,
	"Hong Kong":     text.RegionHongKong,
	"Johannesburg":  text.RegionJohannesburg,
	"London":        text.RegionLondon,
	"Los Angeles":   text.RegionLosAngeles,
	"Madrid":        text.RegionMadrid,
	"Miami":         text.RegionMiami,
	"Mumbai":        text.RegionMumbai,
	"Nairobi":       text.RegionNairobi,
	"New York City": text.RegionNewYorkCity,
	"Nuremberg":     text.RegionNuremberg,
	"Paris":         text.RegionParis,
	"San Francisco": text.RegionSanFrancisco,
	"São Paulo":     text.RegionSaoPaulo,
	"Seattle":       text.RegionSeattle,
	"Singapore":     text.RegionSingapore,
	"Sydney":        text.RegionSydney,
	"Tokyo":         text.RegionTokyo,
	"Toronto":       text.RegionToronto,
	"Warsaw":        text.RegionWarsaw,
}
