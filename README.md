<div align="center">

<img src="assets/icon/app.svg" width="96" alt="">

# Polynet

**Connect to multiple Tailscale and EasyTier networks at once**

English · [简体中文](README.zh-CN.md)

[Getting started](docs/getting-started.md) · [User guide](docs/guide.md) · [CLI](docs/cli.md) · [Proxy setup](docs/proxy.md)

</div>

Polynet is an open-source network client for macOS and Windows. It manages routes and DNS locally, so you can reach devices across networks even when hostnames or IP ranges overlap. No changes are needed on the remote networks.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/readme/overview-dark.png">
  <img src="assets/readme/overview-light.png" alt="Polynet on macOS connected to two Tailscale networks, home and corp, and one EasyTier network, lab">
</picture>

In the screenshot, `home` and `corp` are separate tailnets and `lab` runs EasyTier. Each network name doubles as a local DNS suffix.

```sh
ssh nas.home              # Home NAS
open http://gitlab.corp   # Company GitLab
ssh nas.lab               # Lab NAS
```

## Features

- **Multiple networks** — Connect to Tailscale, self-hosted Headscale and EasyTier networks, each with its own pause and resume controls. Polynet reconnects when you switch Wi-Fi networks or wake your computer.
- **Split DNS** — Reach devices by `device.network` or use a short name when it's unique. Existing MagicDNS names and internal domains still work.
- **Subnet routing** — Polynet accepts approved Tailscale subnet routes and private EasyTier subnets by default. The local LAN takes priority, and Polynet remaps only the [overlapping addresses](docs/guide.md#overlapping-addresses).
- **Access control** — By default, only this computer can initiate connections. You can allow [inbound connections](docs/guide.md#allow-inbound-connections) on individual networks. Polynet keeps the networks isolated from one another.
- **Proxy compatibility** — On macOS, Polynet can run alongside [mihomo or sing-box](docs/proxy.md) in TUN mode. Proxy compatibility on Windows is untested.

Polynet currently supports IPv4 devices and subnets. IPv6 and exit nodes are unsupported.

## Installation

Until the first release, build Polynet from source. The desktop app includes the background service and CLI. You can also [install just the CLI and service](docs/cli.md#installation).

| Platform | Requirements | Build from source |
| --- | --- | --- |
| macOS | macOS 26 or later, Apple silicon | [Build with Xcode on a Mac](docs/getting-started.md#mac) |
| Windows | Windows 11, x64 or ARM64 | [Build the installer on macOS or Linux](docs/getting-started.md#windows) |

Testing covers macOS 26 and 27. Windows testing has been limited to a VM with test networks. There is no Linux client yet.

If you're switching from the official Tailscale client or tailmux, Polynet registers as a new device on each tailnet. See the [migration guide](docs/getting-started.md#moving-from-another-client) for IP addresses and access rules.

## How it works

All networks share one virtual interface. The background service runs a separate instance of `tsnet` (Tailscale) or `easytier-go` (EasyTier) for each network. These libraries handle encryption, NAT traversal and relays.

DNS and routing share an address map. Even if `nas.home` and `nas.lab` have the same IP on their respective networks, they resolve to different addresses on your computer. Polynet uses the destination address to select the network, then restores the original IP before forwarding the packet.

[Architecture](docs/architecture.md) · [Design decisions](docs/decisions.md) · [Validation results](docs/validation.md) · [Roadmap](docs/roadmap.md) · [All documentation](docs/README.md)

## Security and privacy

- The background service needs system privileges to create the virtual interface and configure routes and split DNS. The desktop app runs as a regular user.
- Only administrators and authorized users can manage networks. **Other accounts on the same computer can also access connected networks.**
- Polynet stores network passwords and login state locally. Only the system and administrators can read the files. Polynet adds no further encryption.
- Polynet collects no telemetry and disables Tailscale log uploads by default. If you allow it, the desktop app checks GitHub for a new version once a day.

Report vulnerabilities [privately](SECURITY.md).

## Contributing

See the [contributing guide](CONTRIBUTING.md) for the development setup, commit messages and pull requests.

## License

Polynet is available under the [MIT license](LICENSE). [Third-party dependencies](docs/architecture.md#technology-stack) retain their own licenses. The prebuilt Windows driver `wintun.dll` has [separate distribution terms](internal/osnet/wintun/LICENSE.txt).

<sub>Polynet is an independent project unaffiliated with Tailscale or EasyTier.</sub>
