# Polynet documentation

[Polynet](../README.md) · [简体中文](../README.zh-CN.md)

## Using Polynet

| Task | English | 简体中文 |
| --- | --- | --- |
| Install Polynet and connect your first network | [Getting started](getting-started.md) | [快速开始](getting-started.zh-CN.md) |
| Manage networks and services from a terminal | [CLI reference](cli.md) | [命令行](cli.zh-CN.md) |
| Configure a network or troubleshoot a connection | [User guide](guide.md) | [使用指南](guide.zh-CN.md) |
| Connect through an existing mihomo or sing-box setup | [Proxy setup](proxy.md) | [代理配置](proxy.zh-CN.md) |
| Move from another client | [Migration](getting-started.md#moving-from-another-client) | [迁移指南](getting-started.zh-CN.md#从别的客户端迁移) |
| Find a device when addresses overlap | [Address conflicts](guide.md#overlapping-addresses) | [地址冲突](guide.zh-CN.md#处理地址冲突) |

## Development

Start with [the path of an SSH connection](architecture.md#one-connection-step-by-step). It follows a single hostname through DNS, address mapping and packet forwarding.

- [Architecture](architecture.md) covers the current implementation, [code layout](architecture.md#code-layout), [configuration](architecture.md#configuration-and-state-files), [local API](architecture.md#local-api-and-command-line) and [security boundary](architecture.md#security-boundary).
- [Decision records](decisions.md#index) explain design trade-offs and track which earlier decisions have changed.
- [Validation results](validation.md) document the prototype experiments and subsequent platform tests.
- [Product scope](product.md) defines the client’s responsibilities. The [roadmap](roadmap.md) tracks release readiness and future work.

The [contributing guide](../CONTRIBUTING.md) covers the development setup, commit messages and pull requests. Repository instructions for coding agents are in [AGENTS.md](../AGENTS.md).

## Glossary

| Term | Meaning |
| --- | --- |
| Network | A Tailscale or EasyTier network configured in Polynet |
| Tailnet | A Tailscale network managed by Tailscale or a self-hosted Headscale control server |
| Control server | The service that coordinates devices in a tailnet |
| Node | An EasyTier entry point listed in `peers` |
| Peer, device | A remote device on a network. The packet forwarding code calls it a peer |
| Member | A device on an EasyTier network |
| Relay | A server that forwards traffic when two devices cannot connect directly. Tailscale calls its relays DERP servers |
| Daemon, background service | The privileged `polynet daemon` process that manages connections and forwards packets |
| App, GUI | The desktop client. Quitting it leaves the daemon running |
| Local API | The interface the desktop app and CLI use to communicate with the daemon |
| Operator | An account authorized through `operators` to manage Polynet without administrator privileges |
| Local TUN | The virtual network interface shared by all networks, utun on macOS or Wintun on Windows |
| `L` | The local TUN address, `198.19.0.1` by default |
| Mapped address (`fakeip`) | A local IP that distinguishes devices with overlapping addresses. Polynet allocates it from `198.19.0.0/18` by default |
| Proxy fake IP | A temporary address a proxy assigns to a hostname, often from `198.18.0.0/15`. Its pool can overlap Polynet’s mapped addresses |
| Inbound access | Permission for peers to initiate connections to this computer. Disabled by default and configurable per network |
| Short name | A device name without a network suffix, such as `nas` |
| ADR | Architecture decision record, identified by a stable number such as ADR-028 |
