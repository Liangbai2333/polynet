# Rules for working on Polynet

For AI agents that work in this repository. "The user" below means the person who asked you to do the work.

Polynet lets one device join several Tailscale networks and EasyTier networks at the same time, and handles routing and DNS for all of them.

## Read first

- [docs/product.md](docs/product.md): what it does and what it does not do.
- [docs/architecture.md](docs/architecture.md): the architecture, the code layout, the security boundary.
- [docs/decisions.md](docs/decisions.md): the decision records. The ADRs marked "Accepted" are what holds.

## Rules you must follow

1. Do not change the network settings of the user's computer (routing table, DNS, `/etc/resolver`, TUN) and do not use sudo, unless the user explicitly agrees this one time.
2. Do not log in to a real tailnet or EasyTier network, unless the user explicitly agrees this one time.
3. Do not read or write the user's Polynet configuration and state directories (`/Library/Application Support/Polynet` and the like). Tests use temporary directories.
4. The repository will be open source. Put no personal information in it: tailnet names, device names, real IP addresses, email addresses, server names.
5. Do not print or commit keys and credentials: EasyTier network passwords, Tailscale auth keys, node keys.

## Code

- Go. Tool versions are the ones in `mise.toml`. Run `mise run check` before committing. `gofmt`, `go vet` and staticcheck must report nothing.
- The local API is what `proto/` defines. `internal/gen/` is generated code and is not edited by hand: after changing a `.proto` file, run `mise run gen`.
- Dependencies follow ADR-023: the standard library first, then the libraries that tsnet already brings in. A new direct dependency needs a written reason.
- Which directory does what is in "Code layout" of architecture.md.
- Commit messages and pull requests follow [CONTRIBUTING.md](CONTRIBUTING.md).
- `README.md`, `docs/getting-started.md`, `docs/cli.md`, `docs/guide.md` and `docs/proxy.md` each have a Chinese copy next to them (`*.zh-CN.md`). Change both together.
- Ordinary tests need no root and run on both Linux and macOS. System tests that need root carry the build tag `systest` and are only run after the user explicitly agrees.
