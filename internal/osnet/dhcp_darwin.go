package osnet

import "context"

// dhcpServers returns the primary service, and its DNS servers if they came
// from DHCP.
func dhcpServers() (service string, servers []string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), scutilTimeout)
	defer cancel()
	out, err := scutilShow(ctx, "show "+globalIPv4+"\n")
	if err != nil {
		return "", nil, err
	}
	service, err = parsePrimary(out)
	if err != nil || service == "" {
		return "", nil, err
	}
	out, err = scutilShow(ctx, showServers(service))
	if err != nil {
		return service, nil, err
	}
	servers, err = parseServers(out)
	return service, servers, err
}
