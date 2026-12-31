package cli

import (
	"fmt"
	"strings"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
)

var reasons = map[string]string{
	"syntax":        "invalid syntax",
	"unknown_field": "unknown field",
	"wrong_type":    "wrong type",
	"missing":       "a required value is missing",
	"invalid":       "invalid value",
	"duplicate":     "an earlier entry has the same value",
	"reserved_name": "a network cannot have this name, because it is a public top-level domain, like com or work, or has a special meaning, like local; choose another name",
	"has_server":    "a control server or peer has a name that ends in this network name; choose another network name",
	"kind_count":    "specify exactly one of tailscale and easytier",
	"other_kind":    "a network cannot change between tailscale and easytier; remove it and add another",
}

// problemText is p in words, safe to print: its parameters can hold text from
// other networks.
func problemText(p *pb.Problem) string {
	return printable(problemSentence(p))
}

func problemSentence(p *pb.Problem) string {
	name := p.Params["network"]
	switch p.Code {
	case "permission_denied":
		return fmt.Sprintf("User %q does not have permission to use Polynet.", p.Params["user"])
	case "network_not_found":
		return fmt.Sprintf("Network %q was not found.", name)
	case "network_exists":
		return fmt.Sprintf("Network %q already exists.", name)
	case "login_not_supported":
		return fmt.Sprintf("Network %q does not support login.", name)
	case "network_paused":
		return fmt.Sprintf("Network %q is paused. Run 'polynet resume %s' first.", name, name)
	case "network_not_connected":
		return fmt.Sprintf("Network %q is not connected, so names in it do not resolve. Run 'polynet status' to see its state.", name)
	case "login_failed":
		return fmt.Sprintf("Login to %q failed. %s", name, p.Params["detail"])
	case "login_expired":
		return fmt.Sprintf("Network %q needs a new login: the old one has expired, or an administrator has removed this device. Run 'polynet login %s'.", name, name)
	case "needs_approval":
		return fmt.Sprintf("A tailnet administrator must approve this device on %q.", name)
	case "fake_ip":
		host := p.Params["host"]
		return fmt.Sprintf("Network %q may not be able to connect. The name %s resolves to %s, an address of the kind that proxies make up. In mihomo or Clash, add %s to fake-ip-filter. In sing-box, add a DNS rule for it that does not use fakeip. The proxy may also run on your router.",
			name, host, p.Params["address"], host)
	case "cannot_connect":
		return fmt.Sprintf("Network %q has not been able to connect; Polynet keeps trying. Check its settings and that its server can be reached.", name)
	case "network_start_failed":
		return fmt.Sprintf("Network %q failed to start. %s", name, p.Params["detail"])
	case "fakeip_range_full":
		return fmt.Sprintf("%s on %q cannot be reached: an earlier network or the local network has the same addresses, and %s has no room for others; set a larger fakeipRange in the configuration file and restart the daemon.",
			p.Params["route"], name, p.Params["range"])
	case "dns_conflict":
		domain := p.Params["domain"]
		switch winner := p.Params["winner"]; {
		case winner == "":
			return fmt.Sprintf("Another program has its own DNS server for %s, so names in it do not go to %q; they do once that program removes it.", domain, name)
		// The domain is under a network's name, which may be its own.
		case domain == winner || strings.HasSuffix(domain, "."+winner):
			return fmt.Sprintf("The DNS domain %s of %q is not used: names in it are for the hosts in %q.", domain, name, winner)
		default:
			return fmt.Sprintf("The DNS domain %s of %q is not used: it belongs to %q, which comes first in the configuration.", domain, name, winner)
		}
	case "dns_server_in_domain":
		return fmt.Sprintf("The DNS domain %s of %q is not used: %q needs the server %s in it to connect.", p.Params["domain"], name, p.Params["winner"], p.Params["server"])
	case "dns_too_many_domains":
		return fmt.Sprintf("%q has %s DNS domains, and Polynet uses only %s of them, so names in the others do not resolve.", name, p.Params["count"], p.Params["limit"])
	case "dns_update_failed":
		return fmt.Sprintf("Could not set up DNS, so some names may not resolve; Polynet tries again every 30 seconds. %s", p.Params["detail"])
	case "route_conflict":
		return fmt.Sprintf("Another route already sends %s through %s, so Polynet left it alone; remove that route or quit the program that added it, and Polynet adds its own within 30 seconds.", p.Params["route"], p.Params["interface"])
	case "route_update_failed":
		return fmt.Sprintf("Could not update all routes, so some peers may be unreachable; Polynet tries again every 30 seconds. %s", p.Params["detail"])
	case "firewall_update_failed":
		return fmt.Sprintf("Could not set up the firewall for the networks that may connect to this device, so their devices may not reach it; Polynet tries again every 30 seconds. %s", p.Params["detail"])
	case "fakeip_range_in_use":
		return fmt.Sprintf("The daemon did not start because the address range %s is already in use on %s; stop what uses it, or set another fakeipRange in the configuration file.", p.Params["range"], p.Params["interface"])
	case "restart_required":
		return fmt.Sprintf("The %s setting changed, which takes effect only when the daemon starts; restart the daemon to apply it.", p.Params["field"])
	case "invalid_config":
		where := "Invalid configuration"
		if field := p.Params["field"]; field != "" {
			where += " at " + field
		}
		reason := p.Params["reason"]
		if desc, ok := reasons[reason]; ok {
			reason = desc
		}
		if detail := p.Params["detail"]; detail != "" {
			reason += ": " + detail
		}
		return where + ": " + reason
	default:
		return p.Code + attributes(p.Params)
	}
}
