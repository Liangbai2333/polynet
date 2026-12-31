package fixtures

import (
	"fmt"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

// Networks for the page of one (Fixtures+Network.swift).

func LoginFailed(n model.Network) model.Network {
	n = NeedsLogin(n)
	n.Problems = problems(n.Name, problem.LoginFailed, problem.ParamDetail, "register request: http 401: invalid key: unable to validate API key")
	return n
}

// FakeIP cannot connect because of a proxy.
func FakeIP(n model.Network) model.Network {
	n = Connecting(n)
	n.Problems = problems(n.Name, problem.FakeIP, problem.ParamHost, "node.example.com", problem.ParamAddress, "198.18.0.5")
	return n
}

// ServersFakeIP was connected, and lost its servers because of a proxy.
func ServersFakeIP(n model.Network) model.Network {
	n.Problems = problems(n.Name, problem.FakeIP, problem.ParamHost, "controlplane.example.com", problem.ParamAddress, "198.18.0.7")
	return n
}

// Servers is the only network of someone with some computers and many servers,
// half of them offline.
func Servers() model.Network {
	n := model.Network{
		Name: "home", Kind: model.Tailscale, State: model.Connected, HostName: "macbook-air", Addresses: []string{"100.64.0.5"},
		MagicDNS: magicDNS("tail1234.ts.net"),
	}
	for i, name := range []string{
		"macbook-pro-studio", "de-testing", "us-office", "us-west-control", "us-west-landing", "us-west-testing",
		"us-provider-landing-01", "us-build-m", "us-build-s", "us-storage", "us-proxy-three", "us-zone",
		"iphone-17", "macbook-pro", "windows-desktop", "de-landing", "de-control", "jp-testing", "jp-landing-02",
		"sg-testing", "sg-storage", "us-east-control", "us-east-landing", "us-east-testing-03",
	} {
		d := device(name, fmt.Sprintf("100.%d.%d.%d", 70+i*2, 146+i, 100+i), system("linux"), endpoint(fmt.Sprintf("192.168.1.%d:53018", 100+i)))
		if i == 0 {
			d.System = "macOS"
		}
		if i >= 12 {
			offline(&d)
			d.Endpoint = ""
		}
		n.Devices = append(n.Devices, d)
	}
	return n
}

// Large is a network with many devices, some of them offline.
func Large(count int) model.Network {
	n := model.Network{
		Name: "campus", Kind: model.Tailscale, State: model.Connected, HostName: "my-pc", Addresses: []string{"100.64.0.200"},
		MagicDNS: magicDNS("tail3456.ts.net"),
	}
	for i := range count {
		d := device(fmt.Sprintf("device-%03d", i), fmt.Sprintf("100.64.%d.%d", 1+i/250, 1+i%250), system("linux"))
		if i%3 == 0 {
			idle(&d)
		}
		d.Online = i%5 != 0
		n.Devices = append(n.Devices, d)
	}
	return n
}
