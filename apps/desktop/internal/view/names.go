package view

import (
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// conditionText is a few words for a line under a network's name.
func conditionText(c model.Condition) string {
	switch c {
	case model.IsConnected:
		return text.ConditionConnected()
	case model.IsConnecting:
		return text.ConditionConnecting()
	case model.IsPaused:
		return text.ConditionPaused()
	case model.NeedsUserLogin:
		return text.ConditionNeedsLogin()
	case model.NeedsApproval:
		return text.ConditionNeedsApproval()
	case model.CannotConnect:
		return text.ConditionCannotConnect()
	}
	return text.ConditionFailed()
}

func speedText(v model.Speed) string {
	return text.Speeds{Download: model.FormatSpeed(v.Received), Upload: model.FormatSpeed(v.Sent)}.String()
}

func titleText(h model.Headline) string {
	switch h.Title {
	case model.TitleConnected:
		return text.OverviewConnected(h.Connected)
	case model.TitleConnecting:
		return text.OverviewConnecting()
	case model.TitleNoneConnected:
		return text.OverviewNoneConnected()
	case model.TitleAllPaused:
		return text.OverviewAllPaused()
	}
	return text.OfflineTitle()
}

func detailText(h model.Headline) string {
	switch h.Detail {
	case model.DetailDevices:
		if h.OfflineDevices == 0 {
			return text.OverviewDevices(h.Online)
		}
		return text.OverviewDevicesOffline{Online: h.Online, Offline: h.OfflineDevices}.String()
	case model.DetailPaused:
		return text.OverviewDevicesPaused(h.Online, h.Network)
	case model.DetailSeveralPaused:
		return text.OverviewDevicesSeveralPaused{Online: h.Online, Count: h.Count}.String()
	case model.DetailSeveralTroubles:
		return text.OverviewSeveralTroubles(h.Count)
	case model.DetailTrouble:
		switch h.Trouble {
		case model.NeedsUserLogin:
			if h.LoginExpired {
				return text.OverviewLoginExpired(h.Network)
			}
			return text.OverviewNeedsLogin(h.Network)
		case model.NeedsApproval:
			return text.OverviewNeedsApproval(h.Network)
		case model.CannotConnect:
			return text.OverviewCannotConnect(h.Network)
		}
		return text.OverviewFailed(h.Network)
	}
	switch h.Title {
	case model.TitleAllPaused:
		return text.OverviewAllPausedMessage()
	case model.TitleOffline:
		return text.OfflineMessage()
	}
	return text.NetworkConnectingMessage()
}

func attentionText(a model.Attention) (title, detail string) {
	switch a.Kind {
	case model.RelayedDevice:
		return text.AttentionRelayed(a.Name), text.AttentionRelayedDetail()
	case model.SameName:
		return text.AttentionSameName{First: a.First, Second: a.Network, Name: a.Name}.String(),
			text.AttentionSameNameDetail{Name: a.Name, Device: a.Name + "." + a.First}.String()
	case model.SameAddresses:
		title = text.AttentionAddressesInThisLAN(a.Count, a.Network)
		if a.First != "" {
			title = text.AttentionDuplicateAddresses{First: a.First, Second: a.Network, Count: a.Count}.String()
		}
		if a.Unreachable == 0 {
			return title, text.AttentionAddressesMapped()
		}
		return title, text.AttentionAddressesUnreachable(a.Unreachable)
	}
	title = text.AttentionRangeOfThisLAN{Network: a.Network, Range: a.Range}.String()
	if a.First != "" {
		title = text.AttentionDuplicateRange{First: a.First, Second: a.Network, Range: a.Range}.String()
	}
	if a.Local == "" {
		return title, text.AttentionRangeUnreachable(a.Network)
	}
	return title, text.AttentionDuplicateRangeMapped{Range: a.Local, Network: a.Network}.String()
}
