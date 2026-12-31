# Architecture decision records

Each record captures a design choice at a point in time. [Architecture](architecture.md) describes the current implementation. The index links to the original reasoning and identifies later changes.

**Accepted** decisions govern the current design. A later decision may replace only part of an accepted record. In that case, the affected passage points to its replacement. **Superseded** records remain for historical context. **Proposed** and **Rejected** decisions have no effect on the implementation.

## Maintaining the records

Preserve each number and its history. Code comments and other documents reference these IDs. To revise a decision, add a new record and link it from the original. Mark the original as superseded only if the new record replaces it in full.

Use the status and date directly below the title. Lead with the decision, then explain the constraints, trade-offs and alternatives. For measurements, include the setup, method and any untested cases.

## Index

| Record | Decision | Status | Related changes |
| --- | --- | --- | --- |
| [ADR-001](#adr-001-multi-network-client) | Multi-network client | Accepted |  |
| [ADR-002](#adr-002-go-and-the-upstream-libraries) | Go and the upstream libraries | Accepted |  |
| [ADR-003](#adr-003-independent-implementation) | Independent implementation | Accepted |  |
| [ADR-004](#adr-004-open-source-distribution) | Open source distribution | Accepted | [ADR-045](#adr-045-mit-license) |
| [ADR-005](#adr-005-joint-macos-and-windows-release) | Joint macOS and Windows release | Accepted |  |
| [ADR-006](#adr-006-headless-linux-scope) | Headless Linux scope | Accepted |  |
| [ADR-007](#adr-007-polynet-project-name) | Polynet project name | Accepted |  |
| [ADR-008](#adr-008-userspace-tcp-and-udp-forwarding) | Userspace TCP and UDP forwarding | Superseded | [ADR-015](#adr-015-layer-3-forwarding-and-stateless-translation) |
| [ADR-009](#adr-009-shared-network-interface) | Shared network interface | Accepted |  |
| [ADR-010](#adr-010-name-based-address-mapping) | Name-based address mapping | Superseded | [ADR-016](#adr-016-one-local-address-per-network-and-peer-address) |
| [ADR-011](#adr-011-split-dns-by-domain) | Split DNS by domain | Accepted | [ADR-029](#adr-029-temporary-dns-entries-on-macos), [ADR-033](#adr-033-loopback-dns-listener-on-macos), [ADR-036](#adr-036-short-names-and-fallback-prevention), [ADR-042](#adr-042-windows-networking-and-system-service) |
| [ADR-012](#adr-012-privileged-daemon-and-local-clients) | Privileged daemon and local clients | Accepted |  |
| [ADR-013](#adr-013-embeddable-networking-core) | Embeddable networking core | Accepted |  |
| [ADR-014](#adr-014-per-network-inbound-access) | Per-network inbound access | Accepted | [ADR-031](#adr-031-inbound-filtering-and-easytier-route-policy) |
| [ADR-015](#adr-015-layer-3-forwarding-and-stateless-translation) | Layer 3 forwarding and stateless translation | Accepted |  |
| [ADR-016](#adr-016-one-local-address-per-network-and-peer-address) | One local address per network and peer address | Accepted | [ADR-028](#adr-028-address-ownership-and-persistence) |
| [ADR-017](#adr-017-coexistence-with-tun-proxies) | Coexistence with TUN proxies | Accepted | [ADR-030](#adr-030-easytier-integration), [ADR-033](#adr-033-loopback-dns-listener-on-macos) and [ADR-034](#adr-034-physical-interface-selection-and-proxy-exceptions) |
| [ADR-018](#adr-018-inbound-source-validation) | Inbound source validation | Accepted |  |
| [ADR-019](#adr-019-one-daemon-for-all-networks) | One daemon for all networks | Accepted |  |
| [ADR-020](#adr-020-immutable-routing-snapshots-and-bounded-queues) | Immutable routing snapshots and bounded queues | Accepted |  |
| [ADR-021](#adr-021-hujson-configuration-and-write-ownership) | HuJSON configuration and write ownership | Accepted |  |
| [ADR-022](#adr-022-local-api-and-cli) | Local API and CLI | Accepted | [ADR-024](#adr-024-protobuf-and-connect) and [ADR-025](#adr-025-local-api-authorization) |
| [ADR-023](#adr-023-dependency-selection) | Dependency selection | Accepted |  |
| [ADR-024](#adr-024-protobuf-and-connect) | Protobuf and Connect | Accepted |  |
| [ADR-025](#adr-025-local-api-authorization) | Local API authorization | Accepted | [ADR-046](#adr-046-invalid-configuration-at-startup) |
| [ADR-026](#adr-026-toolchains-and-tasks-with-mise) | Toolchains and tasks with mise | Accepted |  |
| [ADR-027](#adr-027-configuration-schema-and-runtime-options) | Configuration schema and runtime options | Accepted |  |
| [ADR-028](#adr-028-address-ownership-and-persistence) | Address ownership and persistence | Accepted |  |
| [ADR-029](#adr-029-temporary-dns-entries-on-macos) | Temporary DNS entries on macOS | Accepted | [ADR-033](#adr-033-loopback-dns-listener-on-macos) |
| [ADR-030](#adr-030-easytier-integration) | EasyTier integration | Accepted |  |
| [ADR-031](#adr-031-inbound-filtering-and-easytier-route-policy) | Inbound filtering and EasyTier route policy | Accepted |  |
| [ADR-032](#adr-032-recovery-after-network-changes) | Recovery after network changes | Accepted |  |
| [ADR-033](#adr-033-loopback-dns-listener-on-macos) | Loopback DNS listener on macOS | Accepted |  |
| [ADR-034](#adr-034-physical-interface-selection-and-proxy-exceptions) | Physical interface selection and proxy exceptions | Accepted |  |
| [ADR-035](#adr-035-service-installation-with-launchd) | Service installation with launchd | Accepted | [ADR-046](#adr-046-invalid-configuration-at-startup) |
| [ADR-036](#adr-036-short-names-and-fallback-prevention) | Short names and fallback prevention | Accepted |  |
| [ADR-037](#adr-037-network-pause-and-resume) | Network pause and resume | Accepted |  |
| [ADR-038](#adr-038-desktop-api-and-diagnostics) | Desktop API and diagnostics | Accepted |  |
| [ADR-039](#adr-039-mac-app-architecture) | Mac app architecture | Accepted | [ADR-047](#adr-047-app-updates) |
| [ADR-040](#adr-040-privileged-commands-in-the-mac-app) | Privileged commands in the Mac app | Accepted | [ADR-047](#adr-047-app-updates) |
| [ADR-041](#adr-041-signed-daemon-updates-and-rollback) | Signed daemon updates and rollback | Accepted | [ADR-046](#adr-046-invalid-configuration-at-startup) and [ADR-047](#adr-047-app-updates) |
| [ADR-042](#adr-042-windows-networking-and-system-service) | Windows networking and system service | Accepted |  |
| [ADR-043](#adr-043-mygo-for-the-windows-app) | MyGo for the Windows app | Accepted |  |
| [ADR-044](#adr-044-machine-wide-windows-installer) | Machine-wide Windows installer | Accepted | [ADR-047](#adr-047-app-updates) |
| [ADR-045](#adr-045-mit-license) | MIT license | Accepted |  |
| [ADR-046](#adr-046-invalid-configuration-at-startup) | Invalid configuration at startup | Accepted |  |
| [ADR-047](#adr-047-app-updates) | App updates | Accepted | [ADR-048](#adr-048-version-numbers) |
| [ADR-048](#adr-048-version-numbers) | Version numbers | Accepted |  |

## ADR-001 Multi-network client

Accepted · 2026-12-13

Polynet connects one device to multiple Tailscale and EasyTier networks. It coordinates local routes and DNS while each backend implements its existing overlay protocol.

## ADR-002 Go and the upstream libraries

Accepted · 2026-12-10

Go gives the client access to both upstream implementations. Tailscale exposes tsnet for embedding. The official EasyTier repository includes easytier-go under `easytier-go/`. It runs easytier-core compiled for wasm32-wasip1 in wazero and carries the LGPL-3.0 license.

Both libraries work without cgo, allowing a single statically linked executable.

## ADR-003 Independent implementation

Accepted · 2026-12-10

Polynet has an independent implementation. The BSD-3-licensed tailmux project is a design reference. Any adapted code retains its copyright notice.

## ADR-004 Open source distribution

Accepted · 2026-12-10

- Extended by ADR-045 (license).

Polynet began as a tool for the maintainer's own use, with the source available for others to study and adapt.

## ADR-005 Joint macOS and Windows release

Accepted · 2026-12-10

Develop the macOS client first, then Windows. On 2026-12-29 the project chose a joint public release. See [release readiness](roadmap.md#next).

## ADR-006 Headless Linux scope

Accepted · 2026-12-13

A Linux port, if developed, will be headless. Its schedule remains open.

## ADR-007 Polynet project name

Accepted · 2026-12-13

The name also appears on PyPI, in the PolyNet neural network literature and in several GitHub repositories. No trademark search was performed.

## ADR-008 Userspace TCP and UDP forwarding

Superseded · 2026-12-20

- Superseded by: ADR-015.

The original design assumed that tsnet exposed only `Dial` and `Listen`. In January 2026 tsnet added support for a custom `tun.Device`, making direct IP forwarding possible. [ADR-015](#adr-015-layer-3-forwarding-and-stateless-translation) supersedes this design.

The proposed data path used a single TUN backed by gVisor. A userspace TCP/IP stack accepted each TCP or UDP flow, the router selected a network, and that network's `Dial` opened the remote connection. Polynet then copied data between the two endpoints.

A shared path would centralize conflict resolution for both network types. tailmux already used this approach on macOS, Windows and Linux. The cost was protocol coverage limited to TCP, UDP and ping, plus the throughput overhead of two TCP stacks per connection.

Two alternatives were considered at the time.

- With one TUN per network, the OS routing table could not distinguish identical destinations.
- Layer 3 NAT appeared unavailable on the Tailscale side. EasyTier already exposed `SendPacket` and `ReceivePacket`, making a separate layer 3 backend possible if more protocols were needed.

## ADR-009 Shared network interface

Accepted · 2026-12-20

The tsnet and easytier-go backends implement the same `Network` interface. The router, DNS server and packet rewriter share one set of policies across both backends. Headscale uses the Tailscale backend with a different control server URL.

The original contract covered lifecycle, IP packet I/O (ADR-015), the host's network address, snapshots of peers, online state, subnet routes and DNS settings, change notifications and per-network DNS queries (ADR-011).

**Changed by ADR-031.** The original inbound switch (ADR-014) moved to `nat`. The [current interface](architecture.md#the-network-interface) separates optional authentication and DNS capabilities from the common contract.

## ADR-010 Name-based address mapping

Superseded · 2026-12-20

- Superseded by: ADR-016.

This historical design assigned synthetic addresses to **names**. [ADR-016](#adr-016-one-local-address-per-network-and-peer-address) moved the mapping to network and address pairs.

- Prefer qualified names such as `db.home` and `db.tail1234.ts.net`. Return the real address with a 10-second TTL when a single network owns it and the route already enters the TUN. Otherwise allocate a `fakeip` with a 60-second TTL. Resolve that address back to the name when a connection arrives.
- For direct IP access, use longest-prefix match, then online router status, then configuration order. An explicit pin for an address or range overrides these rules. Exclude ranges overlapping the local LAN by default.
- Persist name-to-address assignments across restarts to preserve cached DNS answers. Reserve a configurable `198.19.0.0/16` pool and fail startup on a conflicting system route.

The design followed tailmux but narrowed its `198.18.0.0/15` pool to avoid the `198.18.0.0/16` defaults in Clash and mihomo. A proxy using the full /15, such as the sing-box and Surge configurations considered here, would still require changing one of the pools.

## ADR-011 Split DNS by domain

Accepted · 2026-12-20

- Changed later by ADR-029 (macOS integration and resolver API), ADR-033 (listener), ADR-036 (short names) and ADR-042 (Windows).

Polynet registers network-specific suffixes with the operating system. All unrelated queries continue to use the system resolver. A global DNS override from one tailnet would conflict with the others, so Polynet ignores global nameservers and the shared `ts.net` catch-all.

| Namespace | Resolution |
| --- | --- |
| `<host>.<network>` | Polynet looks up the peer and returns its local address |
| Tailnet MagicDNS, split DNS and custom records | The corresponding tsnet instance resolves the name or forwards it to the configured server |
| EasyTier hostnames | Polynet derives names from `ListRoute` (ADR-030) |

A network name cannot be a public top-level domain such as `work` or `app`. Registering one would intercept public sites under that suffix. The IPv4 client returns empty AAAA answers, with an exception for short names (ADR-036).

tsnet manages DNS within a single tailnet. Polynet registers suffixes, selects the right resolver and translates conflicting addresses in replies (ADR-016).

**Superseded by ADR-029.** The original macOS design used `/etc/resolver/<domain>` and `LocalClient.QueryDNS`. The replacement uses temporary system entries and passes complete messages directly to tsnet's DNS manager. Windows uses NRPT (ADR-042). The proposed Linux integration uses systemd-resolved routing domains.

## ADR-012 Privileged daemon and local clients

Accepted · 2026-12-20

The daemon runs as root or SYSTEM. It is a launchd LaunchDaemon on macOS and a system service on Windows. Creating the TUN and changing the routing table and DNS configuration require this privilege.

The CLI and the desktop app are unprivileged clients. They control the daemon through the local API, which uses a Unix socket on macOS and Linux and a named pipe on Windows.

- The macOS daemon avoids a Network Extension, which requires an Apple developer account and a signed system extension. That overhead was not justified for a tool that began for the maintainer's own use. The open source tailscaled makes the same choice.
- The TUN device comes from the tun package of Tailscale's wireguard-go fork, which provides utun on macOS and Wintun on Windows. tsnet's custom TUN mode requires the same fork's `tun.Device` interface, so both sides share one package.

## ADR-013 Embeddable networking core

Accepted · 2026-12-20

`core` coordinates routing, DNS, address translation and the network backends independently of the process model and UI. The daemon handles configuration, system integration and the local API.

A future mobile host could supply its own TUN file descriptor through an iOS Network Extension or Android `VpnService`. Platform-specific constraints still need [feasibility testing](roadmap.md#later-platforms).

## ADR-014 Per-network inbound access

Accepted · 2026-12-20

- Implementation superseded by ADR-031.

Polynet blocks new inbound connections by default. Users can enable access per network at runtime. With access enabled, connections reach services listening on this computer.

Joining several networks increases the number of devices that can reach local services. Work and customer networks often require only outbound access, which led to a more restrictive default than the official Tailscale client.

## ADR-015 Layer 3 forwarding and stateless translation

Accepted · 2026-12-20

- Supersedes: ADR-008.

One system TUN (utun on macOS) uses an address `L` from the mapping pool, for example `198.19.0.1`. Each network attaches through its own in-memory packet interface. Tailscale uses a custom `tun.Device` via `tsnet.Server.Tun`. EasyTier exposes `SendPacket` and `ReceivePacket` through easytier-go.

Polynet rewrites only addresses and checksums. The operating system owns the transport connections. Translation needs no connection tracking ([ADR-016](#adr-016-one-local-address-per-network-and-peer-address)).

### Rationale

- Forwarding at the IP layer preserves protocols, including end-to-end ICMP echo requests, subject to filtering.
- Removing a second TCP stack avoids its processing overhead. Encryption and memory copies still affect throughput.
- Local services see distinct peer addresses on inbound connections.
- Overlapping subnets remain reachable by their mapped addresses.

### Trade-offs

- Polynet implements packet rewriting itself, including incremental checksum updates, the embedded header of ICMP errors and fragments.
- tsnet's custom TUN mode dates from 2026-01 and has few users.

### Port ownership

In custom TUN mode, tsnet's gVisor stack still handles MagicDNS (`100.100.100.100`), internal services such as peerapi and its own `Dial` and `Listen` calls.

Polynet leaves application connections to the host OS. Calling tsnet's `Dial` could pick a source port in 16000–65535, overlapping the macOS ephemeral range of 49152–65535. For an identical four-tuple, gVisor would intercept replies intended for the host application.

The embedded split DNS forwarder is an accepted exception. A collision requires a simultaneous direct query from the same source port to the same DNS server, and DNS retries can recover. Tailscale SSH and the web client remain disabled to leave their inbound ports available to local applications.

## ADR-016 One local address per network and peer address

Accepted · 2026-12-20

- Supersedes: ADR-010.
- Changed later by ADR-028 (IP rules and mapped address retention).

Stateless translation requires a one-to-one mapping between local addresses and (network, original address) pairs. Outbound traffic uses the local destination to select a network and peer. Replies use the pair to recover the same local address.

- If only one network claims a peer's address, the local address is the original address.
- If several networks claim it, the network selected by the IP rules keeps the original address. Each of the others gets a mapped address.
- **Superseded by ADR-028.** The original retention rule kept the mapped address of a (network, address) pair until the peer left the network. Otherwise the same peer could alternate between its original address and a mapped address, and replies would not match.
- Subnets map as ranges. If two networks advertise `10.0.0.0/24`, the selected network keeps the original range. The other receives a range of the same size in the mapping pool with the host bits unchanged. Polynet also rewrites addresses in split DNS answers that fall inside a mapped range.
- **Superseded by ADR-028.** The original IP rules chose the longest prefix, then the network whose router was online, then configuration order. Rules pinned by the user overrode all three. Ranges overlapping the local LAN were excluded by default.
- Names such as `db.home` and `db.tail1234.ts.net` are unique across networks. DNS answers always return the local address.
- Polynet translates only locally originated traffic, which has the source address `L`. Traffic from VMs, containers and LAN devices that route through the host would make several sources share one address inside a network. That requires port translation and connection tracking, which the first version does not support.
- The mapping pool defaults to `198.19.0.0/18` and is configurable. Startup checks the system routing table. If the range is already in use, Polynet exits with an error instead of claiming it. ADR-017 describes the checks.
- Polynet persists the mapping table, so assignments survive a restart.

### Address pool selection

- Only conflicting hosts need a mapped address, a few hundred at most. Each conflicting subnet needs a block of its own size, usually a /24. A /18 holds 16,384 addresses, enough for both. A larger conflicting range such as a /16 does not fit and requires configuring a larger pool.
- The pool avoids the defaults of common software. Clash and mihomo assign fake IPs from `198.18.0.0/16`. OrbStack places its Linux machines in `198.19.249.0/24`, and its documentation uses `198.19.192.0/19` and `198.19.224.0/20` as example Docker address pools.
- The example configuration in the sing-box documentation, `198.18.0.0/15`, covers all of `198.19`. Such tools usually allocate addresses sequentially from the start of the range. They would have to assign more than sixty thousand addresses before reaching `198.19.0.0/18`, so a collision is unlikely in practice.

## ADR-017 Coexistence with TUN proxies

Accepted · 2026-12-20

- Changed later by ADR-030 (binding policy), ADR-033 (DNS listener) and ADR-034 (interface selection and fake IP handling).

The target is coexistence with TUN proxies such as mihomo, sing-box and Surge. The [proxy guide](proxy.md) covers tested combinations and the exceptions that need manual configuration.

### Routing

Polynet's host routes, remote subnets and mapping pool are more specific than a proxy's catch-all routes. Longest-prefix matching directs these destinations to Polynet while other traffic continues through the proxy.

The underlay carries encrypted packets, control traffic and DERP connections. Binding it to the physical interface keeps the real egress address available for hole punching. A proxy may force relaying or lack UDP support. ADR-034 describes an exception for control servers.

- **Next two items superseded by ADR-034.** tsnet now selects the interface through `netmon.DefaultRoute`.
- Polynet chose the physical interface itself and excluded every kind of utun tunnel. Prototype trials determined the selection method.
- Polynet passed the interface to tsnet through `netmon.UpdateLastKnownDefaultRouteInterface`, the entry point the official macOS client also uses. Without that call, tsnet binds to the interface of the default route (`0.0.0.0/0`). If that interface is a Network Extension tunnel, tsnet uses the physical interface underneath it (`net/netmon`, `net/netns`). If a proxy has replaced the default route with an ordinary TUN of its own, tsnet binds to the wrong interface.
- easytier-go uses ordinary Go sockets without interface binding by default. Encrypted packets would enter the proxy, and Polynet's own routes could send them back into utun. easytier-go lets the host supply the socket implementation (`platform.Services.Sockets`). Polynet supplies one that binds to the physical interface. ADR-030 defines the rules.
- Polynet selects the interface again after a network change.
- Sockets to loopback destinations are not bound. Sockets to an EasyTier node reachable only through another VPN, such as a node configured by its tailnet address, are not bound either. Polynet decides by address and offers no switch (ADR-030). The prototype showed that upstream easytier-core also binds to the physical interface by default (`--bind-device`) for the same reason. Its connections to a node on a loopback address or on another VPN's address time out.

### DNS and proxy fake IPs

**Superseded by ADR-033.** The original split DNS listener used `L`. System queries entered utun and `nat` returned them to the host, outside the proxy's TUN. On macOS, queries now use `127.0.0.1:15353` by default. Programs that bypass the system resolver may still need [explicit forwarding](proxy.md#forwarding-dns-queries).

**Superseded by ADR-034.** The original policy only diagnosed fake IPs. A control connection to a proxy-assigned address now follows system routes. Diagnostics remain available if connection attempts fail.

- **Cause.** The proxy's DNS resolves the control server's domain to a fake IP such as `198.18.x.x`. tsnet is bound to the physical interface and cannot reach that address.
- **No recovery in tsnet.** Its fallback resolution starts only when a lookup fails or returns nothing, and it covers only Tailscale's own domains (`net/dnscache`, `net/dnsfallback`). EasyTier nodes configured by domain name are affected in the same way.
- **Diagnosis.** When a network cannot connect, Polynet checks what these domains resolve to. If the result falls in the common fake IP range (`198.18.0.0/15`) or on an address routed to another TUN, the status reports the cause and provides a configuration snippet that adds the domains to the proxy's `fake-ip-filter`.
- **Router proxies and expired domains.** A transparent proxy on the router can also return fake IPs. The local routing table does not show it, and binding to the physical interface does not avoid it. A fake IP also masks a domain that does not exist. The proxy returns a fake IP regardless and closes the connection once it is established. The [prototype](validation.md#relay-and-direct-connection) encountered this with EasyTier's public node, whose domain had expired. The hint therefore mentions both possibilities.
- **No DNS bypass.** Polynet does not resolve these names outside the user's DNS configuration. Proxy users usually choose their resolver deliberately, such as to counter DNS poisoning, and silently bypassing it could cause other problems.

### Startup checks for the mapping pool

Startup fails if a route lies inside the pool or an interface has an address within it. A broader route covering the pool is allowed (ADR-016).

- For prefix lengths of at least 8, such as `198.18.0.0/15`, log a warning that Polynet will shadow part of the covering route.
- Ignore shorter prefixes such as `0.0.0.0/1` used for catch-all proxy routing.

## ADR-018 Inbound source validation

Accepted · 2026-12-20

Before translating an inbound packet, `nat` checks that its source belongs to a peer or accepted subnet of the receiving network. It drops packets that fail the check. Accepted packets follow ADR-016.

### Rationale

- The [prototype](validation.md#packets-through-easytier-go) showed that EasyTier does not validate source addresses. A peer can send packets with any source, and the receiver accepts them.
- Without the check, an EasyTier member could forge the address of a NAS on the home tailnet. When that address has no conflict, the local address is the original address, so local applications would attribute the packet to the NAS. Forged replies could also enter connections the host has open.
- On Tailscale, WireGuard already accepts only a peer's assigned addresses and the subnets it advertises. `nat` applies the same check to every network without relying on each backend's implementation.

The check uses the router's mapping table and adds no state.

## ADR-019 One daemon for all networks

Accepted · 2026-12-21

Each tailnet has a dedicated `tsnet.Server`. All EasyTier networks share one easytier-go `Host` with one instance per network. The installed binary serves as both daemon and CLI. The service manager runs `polynet daemon`, while other subcommands act as clients.

### Rationale

- Packets move between the local TUN and the networks in memory without crossing a process boundary.
- The first compilation of the EasyTier core embedded in easytier-go takes a few seconds of CPU time and temporarily uses about 100 MB of memory. Instances in one process share the compiled module, so a second EasyTier network starts without recompiling.
- The router needs the state of every network at once to assign addresses. A single process is the simplest place to gather it.

### Trade-offs

- A crash in one library, such as a Go panic, terminates the whole process. launchd restarts the daemon, and startup removes the system changes left by the previous run.
- The Tailscale log upload setting applies to the whole process. See [whether to upload Tailscale logs](roadmap.md#whether-to-upload-tailscale-logs).

Alternative considered — one process per network. Crashes would stay isolated and each network could have its own log upload setting. Packets and state would have to cross process boundaries, which adds considerable complexity. A library that proves unstable can still move to its own process later.

## ADR-020 Immutable routing snapshots and bounded queues

Accepted · 2026-12-21

The router publishes an immutable snapshot through an atomic pointer. It contains the mapping table, IP rules and address claims. The forwarding path loads it once per packet, and DNS once per query, without locking.

Snapshot computation is a pure function of the previous snapshot, current network states, configuration and LAN ranges. Including the previous snapshot preserves stable mapped addresses (ADR-016) and allows tests without live networks.

The router batches events over 100 ms. After publication, `osnet` applies the route and split DNS differences and Polynet persists the updated mappings.

Every network has a bounded send queue. A stalled network drops and counts excess packets without blocking reads from the shared TUN. Other networks continue forwarding, and TCP handles retransmission. `polynet status` reports sent and received packets and counts drops by reason, including missing routes, queue saturation, source validation (ADR-018) and inbound policy (ADR-014).

## ADR-021 HuJSON configuration and write ownership

Accepted · 2026-12-21

Polynet uses HuJSON, the JSON dialect with comments and trailing commas used by Tailscale access policies.

- Only the daemon rewrites the file. When the CLI changes a setting, such as adding a network or toggling inbound access, it sends the change to the daemon through the local API. The only exception is `polynet install --operator` (ADR-035). The rewrite edits the HuJSON syntax tree, preserving the user's comments and field order. The daemon writes a temporary file and renames it, so the configuration is never left partially written.
- Manual edits require elevated access and an explicit `polynet reload`. This avoids reloading a partially saved file.
- The file has mode 0600, readable and writable only by root, because it contains the EasyTier network passwords. tsnet stores Tailscale login credentials in each network's own state directory, outside the configuration file. An auth key is used once at login and never saved.

### Alternatives considered

- TOML and YAML lack a mature Go library that preserves comments when rewriting a file. YAML indentation is also error-prone.
- Managing every setting through the CLI without a configuration file, as Tailscale does, would be less convenient with many networks. A file can be reviewed at a glance and backed up.

## ADR-022 Local API and CLI

Accepted · 2026-12-21

- Refines: ADR-012.
- Changed later by ADR-024 (wire format) and ADR-025 (authorization).

- **Superseded by ADR-024.** The original local API used HTTP over a Unix socket (`/var/run/polynet.sock`) with JSON requests and responses and versioned paths (`/v1/...`). State changes, login URLs and other events streamed from one long-lived endpoint as one JSON value per line. The design needed only the standard library and supported debugging with `curl --unix-socket`. Tailscale's local API has the same form.
- **Superseded by ADR-025.** The original design let every user connect to the socket. The daemon identified the caller with `LOCAL_PEERCRED`. Root and members of the `admin` group could change settings. Other users had read-only access.
- The daemon returns a login URL to the CLI. The CLI runs `open` in the user's graphical session, which the privileged daemon cannot access directly.
- Cobra supplies subcommands, help and completion. The daemon provides network names and hostnames. The CLI defaults to tables and offers `--json` for scripts.
- Desktop clients can use different languages and UI frameworks, so the API separates data from presentation.
  - States, errors and hints carry stable codes and parameters, such as `dns_conflict` and the affected domain. Clients supply localized text.
  - **Superseded by ADR-024.** The original design kept the API data types in one package, `internal/api`, and avoided Go-specific representations. Work on the first non-Go client would generate an OpenAPI description from these types, then client code from that description.

## ADR-023 Dependency selection

Accepted · 2026-12-21

Prefer the Go standard library, then packages already in use through tsnet. New direct dependencies require a written explanation of why existing packages are insufficient.

- Pin tailscale.com to stable releases and easytier-go to a commit until it publishes versioned releases. Run integration tests before upgrading. The Go version follows tailscale.com's requirement, currently 1.27.
- Parse and rewrite IPv4 packets in place without allocating. Existing packet libraries lacked support for rewriting the embedded header of ICMP errors. Incremental updates follow `tailscale.com/net/packet/checksum` (BSD-3).
- On macOS, use a routing socket for bulk route changes. Spawning `route` once per destination would be expensive for hundreds or thousands of routes. Run `ifconfig` once at startup to set the utun address and MTU.

See the [technology stack](architecture.md#technology-stack) for the selected libraries.

## ADR-024 Protobuf and Connect

Accepted · 2026-12-21

- Supersedes: the wire format in ADR-022.

The `.proto` files in `proto/polynet/v1/` define the interface and are its single source of truth. Go and Swift each generate their code from them. The generated Go code in `internal/gen/` is checked in and never edited by hand.

The daemon serves the API with connect-go. The service still runs inside a standard library HTTP server on the Unix socket (`/var/run/polynet.sock`). connect-go supports the Connect, gRPC and gRPC-Web protocols at the same time, and each client chooses one.

| Client | Library | Protocol |
| --- | --- | --- |
| CLI (Go) | connect-go | Connect with binary protobuf |
| Mac app (Swift) | grpc-swift 2 | gRPC over the Unix socket |
| iOS app and its Network Extension | SwiftProtobuf, with gomobile on the Go side | The protobuf message format only, over the system's message channel |
| Windows app (Go, ADR-043) | connect-go | Connect over the named pipe |
| Debugging | curl | Connect's JSON encoding |

- State changes, login URLs and other events use server streaming calls.
- Errors use Connect error codes with an attached `Problem` message, which is an error code with parameters. This satisfies the ADR-022 requirement to return codes instead of text.
- The CLI's `--json` output encodes the protobuf messages directly as JSON, in the same format as the API.
- The Go package for the local API is `internal/ipc`. It contains the Unix socket listener and dialer, caller authorization (ADR-025), dispatch of every call to the backend and the client. It also contains the Windows named pipe (ADR-042).

### Rationale

- Clients use more than one language. The Mac app uses Swift, and the iOS app must exchange messages with its Network Extension. Defining the `.proto` files first and generating code for every language is more reliable than deriving an interface description from Go code.
- Protobuf fields are numbered, so an older client keeps working when a newer daemon adds fields.
- The protobuf library is already a dependency through tsnet or easytier-go. connect-go is small and runs on the standard library's HTTP server, so checks such as caller authorization fit at that layer.
- The Swift client uses grpc-swift because connect-swift builds on URLSession and cannot connect to a Unix socket. The grpc-swift 2 transport supports Unix sockets (`NameResolver+UDS.swift` in the `grpc-swift-nio-transport` source).

### Alternatives considered

- Hand-written JSON with OpenAPI, the original ADR-022 approach, would let the Go types and the derived description drift apart. A Swift client was already certain.
- grpc-go alone would add a large dependency with its own HTTP/2 server and no JSON debugging.

### Measurements

- gRPC requires HTTP/2. The Go standard library has supported unencrypted HTTP/2 on a Unix socket since 1.24. The `ipc` tests make calls over both the gRPC and Connect protocols.
- The Swift client connected successfully on 2026-12-27. Unary calls, state streams, the `Problem` attached to errors and reconnection after a daemon restart all worked. The library's automatic reconnection waits progressively longer, so the client must set an upper limit itself.

## ADR-025 Local API authorization

Accepted · 2026-12-21

- Supersedes: the authorization rules in ADR-022.
- Extended by ADR-042 (caller identification on Windows) and ADR-046 (access while the configuration is invalid).

The daemon obtains peer credentials from the kernel on each new connection (`LOCAL_PEERCRED` on macOS and `SO_PEERCRED` on Linux). Authorization applies to the account and all processes running under it.

- Root, administrators and configured `operators` have full local API access. The administrative groups are `admin` on macOS and `sudo`, `wheel` or `admin` on Linux.
- Other accounts cannot connect, even to read status.
- Development mode (`--dev`) restricts access to the account that launched the daemon.

### Rationale

- Status contains device names and addresses and is as sensitive as the logs. Previously only administrators could read the logs while any user could read status, which was inconsistent.
- On company-issued Macs, the everyday account is often a standard user. The operator list lets an administrator authorize such accounts. Tailscale on Linux has a similar operator setting.
- A connection is either allowed or refused. A read-only tier would require a second set of checks and add another place for mistakes.

## ADR-026 Toolchains and tasks with mise

Accepted · 2026-12-21

The root `mise.toml` pins Go, staticcheck, buf, protoc-gen-go and protoc-gen-connect-go. It defines the `build`, `test`, `check` and `gen` tasks. Run `mise run gen` after editing protobuf definitions.

CI uses the official mise action to install the same tools and verify generated files. Keeping these tasks together avoids a separate Makefile and a Go `tool` dependency for staticcheck. Contributors need mise for the project tasks, though `go build` and `go test` also work independently.

## ADR-027 Configuration schema and runtime options

Accepted · 2026-12-21

- `config` owns the on-disk schema, validation and field-specific errors. Its only internal dependency is `problem`.
- Each backend defines its runtime `Config` and `Options` without JSON tags or a dependency on `config`. Its `New` constructor validates only runtime requirements.
- `core` translates each backend's settings, supplies defaults and injects runtime values such as the state directory, logger and local hostname.
- Dependencies flow from `daemon` and `core` toward shared packages (`config`, `network` and `problem`). Shared packages cannot import implementations. Backends remain independent of one another.
- A `core` test requires each backend's `New` to accept translated options for configurations accepted by `config`.

### Rationale

- `config` is a low-level package. Importing the network implementations would pull in tsnet and easytier-go and could later create import cycles.
- The file format and the runtime options serve different purposes. The file holds the values the user wrote, where an empty value means the default. The runtime needs resolved values. The step between them is inherently a translation.
- Renaming a field in the file leaves the tsnet integration code unchanged.

Alternative considered — each backend defines a `Config` with JSON field names and `config` imports it directly. Every setting would be declared only once, but the dependency would point in the wrong direction.

Adding a backend requires a network implementation, a configuration variant, a protobuf variant and a translator in `core`. The router, packet rewriter and DNS server remain unchanged (ADR-009).

## ADR-028 Address ownership and persistence

Accepted · 2026-12-21

- Supersedes: the IP rules and the mapped address retention rule in ADR-016.

Directly connected LANs have priority, excluding Polynet's own adapter. Among overlapping networks, the first in configuration order keeps the original address regardless of prefix length or connection state.

To give a network priority, move it earlier in the configuration and run `polynet reload`. There is no separate `pins` setting.

### Rationale

- An IP address always reaches the same network. It does not move to another device while one is temporarily offline.
- A later network cannot take addresses from an earlier one by advertising a more specific range.

**Only the overlapping part changes.** Suppose `corp` advertises `10.0.0.0/16` and `home`, which comes first, advertises `10.0.5.0/24`. Polynet maps only `10.0.5.0/24` of `corp` to a range of the same size in the mapping pool and leaves the rest unchanged. A single device gets one mapped address. A range gets a range of the same size with the host bits unchanged. If the pool has no room, that part is unreachable and the status reports `fakeip_range_full`.

**Input validation.** Ignore prefixes shorter than /8, ranges that overlap the mapping pool and unusable peer addresses such as loopback and multicast.

### Stable assignments across restarts

Networks connect asynchronously. If connection order determined ownership, the first network online could lose its addresses seconds later, breaking open connections.

- `mapping.json` stores the last addresses, subnets and assigned mappings for each network. Startup computes overlaps before any backend connects.
- Missing addresses remain reserved for seven days. The timer starts only while connected, survives restarts and outages, and resets if the address returns. Expiry also requires a connected network.
- Removal, logout or a change of backend under the same name clears the network's records immediately. A backend change while the daemon is stopped can go undetected, leaving old reservations for up to seven days.
- Reservations affect conflict detection only. A withdrawn subnet immediately loses its active route. An explicit [pause](#adr-037-network-pause-and-resume) releases the network's claims.
- LAN conflicts reflect the current LAN. Polynet retains previous mappings for reuse. If a LAN covers part of the mapping pool, those addresses become temporarily unreachable but remain reserved until the host leaves that LAN.
- Point-to-point interfaces such as another VPN's utun count as LAN only for ranges present in the routing table. On macOS the netmask alone can imply routes that do not exist.

**Trade-off.** When an overlap first appears, the devices of the later network switch from their original addresses to mapped addresses, and existing connections break once.

**Advertised subnets are accepted by default.** This matches the GUI of the official macOS client. Every tailnet has an `acceptRoutes` setting. Setting it to `false` limits access to the devices themselves.

**Domains follow the same order.** A domain that a later network requests belongs to an earlier network if it falls inside one of that network's domains. If `home` owns `example.com`, the later network `corp` does not get `corp.example.com`. Moving `corp` to the front makes both effective. Without this rule, a later network could configure `db.<MagicDNS suffix of the earlier network>` as split DNS and take that name from the earlier network.

Domain ownership is also independent of connection state. This rule was added on 2026-12-22. It previously applied only to addresses.

- `mapping.json` also records the domains a network had when it was last connected. While the network is disconnected, Polynet does not register these domains with the system. Later networks still cannot claim them and report `dns_conflict` as usual. If such a domain falls inside a broader domain of a later network, Polynet answers it with a temporary failure.
- While a network is connected, its current list is authoritative. A removed domain is released immediately, without the 7-day reservation. Administrators change domains deliberately, whereas peer addresses come and go. Logout or removal from the configuration clears the domains together with the addresses.
- Domains beyond the limit of 100 per network are treated the same way. Polynet does not register them with the system, and later networks cannot claim them.
- Every network name in the configuration stays reserved for its network, including EasyTier networks that cannot forward yet.
- Polynet takes the hostnames of the servers a network needs to connect, such as its control server and EasyTier nodes, from the configuration. Another network cannot claim a domain that contains one of them, regardless of order and connection state. Otherwise that network could prevent this one from ever connecting again. No network can claim `tailscale.com` or the names under it.

Alternative considered — longest-prefix match, the original rule of ADR-016. A member of one network could advertise a /32 and divert traffic intended for another network.

## ADR-029 Temporary DNS entries on macOS

Accepted · 2026-12-21

- Supersedes: the macOS integration and the use of `LocalClient.QueryDNS` in ADR-011.
- Changed later by ADR-033 (listener address `127.0.0.1`).

The original `/etc/resolver/<domain>` files (ADR-011) survived a forced exit, leaving stale DNS routes. Polynet registers temporary entries in the macOS SystemConfiguration dynamic store through a `scutil` child process.

The daemon writes entries to the child's standard input. A forced exit closes the pipe. When the child exits, its session and temporary entries expire.

Each domain gets a separate entry because `scutil` truncates input lines longer than about 2048 bytes. In a macOS 26.5.2 VM, only 78 of 150 domains took effect in one entry. With individual entries, all 200 worked.

### macOS 26.5.2 VM results

| Test | Result |
| --- | --- |
| Single-label domain (`home`) | Works. The system matches the longest suffix, and other domains use the system's DNS as usual |
| `kill -9` and SIGTERM | Entries disappear within 0.2 seconds, including entries that were changed or removed and added again |
| DHCP renewal, disabling and re-enabling the interface, restarting the resolver cache | All entries persist. Names resolve even while the interface is disabled |
| An `/etc/resolver` file covers the same domain or a more specific suffix | The file takes precedence. Removing it immediately restores Polynet's resolver |

macOS 27, sleep and wake, and a simultaneous VPN that claims all domains remain untested.

**At most 100 domains per network.** Each network's administrator decides its domains, and too many entries slow down `configd`, which also manages networking for the whole system. The same VM produced the following timings.

| Total domains | Write all | Remove one | Remove all |
| --- | --- | --- | --- |
| 100 | 0.08 seconds | 0.05 seconds | 0.06 seconds |
| 500 | 0.3 seconds | 0.1 seconds | 0.4 seconds |
| 1,000 | 0.9 seconds | 0.2 seconds | 1.8 seconds |
| 5,000 | Timed out in every attempt | Not tested | Timed out. About 2,400 entries remained after exit |

After 5,000 entries were written, `configd` used a full CPU for about half a minute. Toggling the network service during that time left the system offline for 10–20 seconds, compared with less than 3 seconds normally. In another run it had not recovered after 45 seconds. Polynet therefore does not register domains beyond the limit and reports them in the status. With five networks at the limit, 500 entries in total, the system recovers in 3.5 seconds after the network service is toggled, and no entries remain after exit.

**Resolver cache.** The macOS resolver cache does not strictly honor TTLs. In measurements, an answer with a TTL of 5 seconds stayed cached for 15 seconds. "No such name" and temporary failure answers stayed for 25 seconds or more. When a name's address has changed or a previously missing name has appeared, and the system has just queried that name, Polynet sends `mDNSResponder` a single HUP to flush the cache. Registering a new entry also flushes the cache.

**Alias resolution.** When an answer contains only a CNAME without the target's address, macOS resolves the target name itself. The VM test confirmed this behavior, so Polynet does not resolve the target on the system's behalf.

**Propagation delay.** The system resolver can still use the old configuration after `scutil --dns` shows the new entry. Across 100 registrations in the VM, the name resolved after 44 milliseconds at most, and a "no such name" answer received during the gap was not cached. Polynet therefore does not wait. A query immediately after registration can fail.

**Entry removal depends on utun.** When the whole daemon exits, utun and the entries disappear together and the system replaces the old configuration immediately. If only the `scutil` child exits while utun remains, the system can keep using the old configuration and must be told to refresh. On every check, `osnet` inspects the configuration the system actually uses and restarts the child if it has exited.

**Existing `/etc/resolver` files.** Polynet does not modify files that others created. If such a file already claims the same domain, the status reports `dns_conflict`. Once the file is deleted, the system sends queries to Polynet immediately.

**Queries use complete DNS messages.** `LocalClient.QueryDNS` accepts only a name and a type and supports only about a dozen types. Polynet calls tsnet's DNS manager directly through `Sys().DNSManager`. Inspection of the v1.106.7 source confirmed this entry point.

**Limitation.** Tools that read `/etc/resolv.conf` directly, such as `host` and `nslookup`, cannot resolve these domains. The `/etc/resolver` approach has the same limitation.

## ADR-030 EasyTier integration

Accepted · 2026-12-22

- Supersedes: the per-network binding switch in ADR-017. The switch is removed.

EasyTier shares the same packet rewriter, address map and DNS service as Tailscale. Its peer list, addressing and socket API require different policies at the network boundary.

### Prefix ownership and per-device mapping

An offline EasyTier member disappears from the route list. Using that list alone would send packets for missing members down the default route and make overlapping address assignments depend on which devices happened to be online.

- Route the full `ipv4` prefix into the local TUN, even when disconnected. Count and drop packets to unused addresses.
- Reserve the entire prefix for conflict detection. A later network needs a mapping for any device inside it.
- Allocate mapped addresses per device. Mapping two complete /16 networks would exhaust the pool.
- Validate inbound sources against current peers and advertised subnets (ADR-018).
- If this computer loses connectivity, keep the previous peer and subnet list marked offline until the network reconnects. This prevents subnet traffic from escaping through the default route.
- Keep a member that disappears from the list for 10 more seconds, marked offline, then remove it together with the subnets it advertises. When a node restarts quickly, the host stays connected throughout, but the other members reappear only after about a second. Without the 10-second window, the subnet routes would briefly disappear.

### DNS names for EasyTier peers

EasyTier permits duplicate hostnames, spaces and non-ASCII characters. Polynet derives DNS labels from the names it receives.

- Take the part of the hostname before the first `.` and convert it to lowercase. Keep letters, digits and `-`, replace every run of other characters with a single `-` and trim `-` from both ends. `My NAS` becomes `my-nas`.
- If several devices with different addresses produce the same name, append each device's address, as in `ubuntu-10-144-144-7`. No device gets the name without an address, because the user could not tell which device it reaches.
- If nothing remains, use the address as the name, as in `10-144-144-7`.
- If a converted hostname already ends with another address of this network, such as the `.9` device calling itself `ubuntu-10-144-144-7`, append its own address as well. A name with an address therefore always identifies that address, regardless of which devices are online.
- If a device has the same name as the host, the host keeps the name and the other device gets its address appended.
- Exclude nodes without an address, which only relay. Their hostnames appear only in the status.

### Limitations

- EasyTier members choose their own names. While a device is offline, another member can claim its name. A tailnet's control server assigns names centrally.
- Polynet detects duplicates only among the devices currently in the list. If one of two devices named `ubuntu` goes offline, the other reverts to `ubuntu`, so that name can identify different devices over time. Names with an address do not change. Remembering earlier duplicates was rejected. When a device returns with a new address, its old record lingers for a while, so the device would duplicate its own name and keep the long form from then on.

### Inbound traffic

Polynet enforces the inbound policy on both packet paths.

- **Received packets.** Packets on the regular receive path pass through Tailscale's packet filter in `nat` (`wgengine/filter` in shields-up mode), with one instance per network. This filter has already been verified against the macOS kernel.
- **Sockets opened by EasyTier.** Subnet proxying and KCP or QUIC acceleration in upstream EasyTier can open sockets on behalf of peers outside the packet path. In a trial with easytier-core 2.6.4 and both acceleration modes enabled, easytier-go made no connections to host services. Polynet's socket provider permits only node and peer connections, hole punching and public-address discovery. It rejects and logs other purposes, including unknown ones introduced by future versions.

### Socket binding

The physical interface comes from `netmon.DefaultRoute`. Without binding, a member advertising `192.168.1.0/24` with a direct endpoint at `192.168.1.10` could cause encrypted packets to loop back into the TUN. The destination determines which sockets need binding.

| Destination address | Handling |
| --- | --- |
| Loopback address of a configured node | Not bound |
| Loopback address reported by a peer | Refused. A peer could otherwise make the host connect to its own services |
| Configured node with a private address | Follows the system routes. A private address is unreachable over the public internet, so configuring one requests this path |
| The same, but Polynet's mapping table assigns the address to this network itself | Bound to prevent a loop |
| Non-unicast address or one of the host's own addresses, reported by a peer | Refused for the same reason as loopback addresses |
| Any other address | Bound |

- Private addresses are `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`, `198.18.0.0/15` and `fc00::/7`. For a node configured by domain name, the resolved address decides. `198.18.0.0/15` contains the mapping pool. If a node is a device in another network and its address overlaps a third network, the configuration must give the node's local address, which is a mapped address. This range was added on 2026-12-22.
- Ownership follows Polynet's current mapping table, not only membership in one of the network's subnets. If a tailnet and an EasyTier network both advertise the home LAN and the tailnet comes first, the address belongs to the tailnet and the encrypted packets travel through the tailnet.
- If no physical interface is found, the connection fails and is retried later. It never falls back to an ordinary socket.
- The STUN servers for public-address discovery come from the DNS records of `easytier.cn`, and whoever answers that query determines their addresses and ports. A TCP STUN probe therefore never connects to a private address, so the records cannot be used to reach LAN services. A server on a private network could not report the public address in any case.
- **Limitation.** Polynet cannot connect to a node that has a public address but is reachable only through a VPN. A peer can report any domain name as its address and make the host resolve it once, including names in other networks. The result is not returned to the peer, and the resulting connection leaves only through the physical interface.

Alternative considered — a per-network `bindUnderlay` switch. Users could rarely know when to disable it, and disabling it would reintroduce loops.

## ADR-031 Inbound filtering and EasyTier route policy

Accepted · 2026-12-22

- Supersedes: the implementation of ADR-014.
- Extended by ADR-042 (Windows firewall rules when inbound access is enabled).

Each network has a separate inbound filter in `nat`. With inbound disabled, the filter uses `wgengine/filter` in shields-up mode. ADR-030 introduced this policy for EasyTier. Applying it to Tailscale as well lets tsnet enforce the tailnet's own ACLs without also toggling its internal shields-up setting.

| Network | Inbound disabled | Inbound enabled |
| --- | --- | --- |
| Tailnet | Tailnet ACLs, then the `nat` filter | Tailnet ACLs only |
| EasyTier | The `nat` filter | Unfiltered. Every member of the network can connect |

Tailnets previously relied on tsnet's shields-up setting. That suffices when inbound access is permanently disabled but complicates switching it at runtime.

- Shields up resets to off every time tsnet starts and after a logout. It can be enabled only after tsnet has finished starting.
- When updated network information arrives, tsnet can rebuild the filter from stale settings. The setting then reads as enabled while the filter passes packets.
- A switch therefore had to stop all inbound packets, change the setting, confirm that the filter had actually changed and then release the packets. If the change failed, the packets stayed blocked and Polynet reported a problem.

In `nat` the policy is a single flag. The flag is off from the moment the network is created and cannot fail. Switching it does not affect locally initiated connections. The old mechanism is removed together with `inbound_block_failed`.

### Trade-offs

- With inbound access disabled, the peer's Tailscale client no longer receives the notice that this device has shields up enabled. The connection times out instead. The device information reported to the tailnet no longer indicates shields up either.
- tsnet's own shields-up layer no longer applies. The previous design also had to check the filter once more before releasing each packet, so the amount of checking is unchanged.

### Policy changes

`SetInbound(false)` waits for the current batch of packets to finish. A read lock per batch allows the filter to guarantee that no new connection passes once the call returns.

Enabling inbound permits TCP, UDP, ICMP echo and ICMP errors. Other protocols are dropped. Both modes validate the source against peers or approved subnets (ADR-018), require the destination to be this computer's address in that network and reject ICMP redirects.

Disabling inbound blocks new connections while established connections continue. UDP endpoints that received a reply from this computer remain eligible until 512 newer flows evict them or the daemon restarts.

The switch applies to an entire network. It offers no per-port or per-device exceptions. Tailnet ACLs remain active. The CLI warns that enabling EasyTier inbound access allows connections from all members.

### EasyTier address policy

Tailnet subnets require administrator approval. Any EasyTier member can advertise a route, including a public prefix. To avoid redirecting unrelated traffic, Polynet restricts the accepted ranges.

- Polynet accepts `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` and the network's own range as advertised.
- Polynet refuses every other range and lists it in the status. A range only partly inside the accepted ones is refused as well. Adding a range to the network's `publicRoutes` accepts it, including the smaller ranges inside it.
- The accepted set omits two ranges from the private addresses of ADR-030. Both were removed on 2026-12-22.
  - Proxies and routers use `198.18.0.0/15` to assign fake IPs to websites. Traffic sent there is in fact bound for the public internet, and DNS servers often sit in the range too. Letting a member claim it would amount to letting the member claim the public internet.
  - Tailnet devices use `100.64.0.0/10`. If an EasyTier network precedes a tailnet and has inbound access enabled, a member that claims the NAS's tailnet address can connect from that address, and local applications would take it for the NAS. Some carriers also place DNS servers in this range.
- With `acceptRoutes: false`, Polynet uses none of the subnets that members advertise, matching the tailnet setting of the same name.
- A member also reports its own virtual IP and could report `1.1.1.1`. A virtual IP outside the network's own range is therefore subject to the same rules. It does not count as a subnet and remains usable with `acceptRoutes: false`.
- Refused addresses do not belong to the network. Polynet adds no route for them and does not accept packets from them.

**Limitation.** A member can still advertise private ranges, such as another office's `10.0.0.0/8`, and attract the traffic the host sends there. With inbound access enabled, it can also connect from those addresses. Devices with the same addresses in later networks get mapped addresses. The LAN and earlier networks are unaffected. Place trusted networks first and set `acceptRoutes: false` when in doubt. That setting does not prevent a forged virtual IP, but one member can claim only one address and would have to pose as several members to claim several.

**Minimum offset for later fragments.** With inbound access enabled, the filter checks ICMP content only in the first fragment. It drops every later fragment with an offset below 80 bytes so that the fragment cannot overwrite the checked part. With inbound access disabled, Tailscale's parser enforces the same lower limit. Genuine fragments start far beyond this offset.

### Measurements

A test on 2026-12-22 in a macOS 26.5.2 VM used code modified for the experiment. A device on a simulated tailnet connected to the built-in macOS `sshd` while inbound access was switched back and forth 3 times. With access enabled, a response arrived within 6–17 milliseconds. With access disabled, the connection timed out after 3 seconds. A connection established before access was disabled continued to send and receive.

With the macOS firewall enabled, `sshd` remained reachable. For an unsigned program, TCP connected but no data followed until the user allowed it in the system dialog. With **Block all incoming connections** selected, the firewall cut the connection immediately.

## ADR-032 Recovery after network changes

Accepted · 2026-12-22

Polynet checks routes, LAN prefixes and system DNS as soon as the network changes and closes stale EasyTier connections without waiting for a timeout. The original design relied on a check every 30 seconds and on EasyTier's connection timeout, which left users waiting after a Wi-Fi change or wake from sleep.

### Detecting changes

`osnet` combines three event sources into one notification for `core`.

| Source | Detects |
| --- | --- |
| Routing messages on an `AF_ROUTE` socket | Interface state changes, address changes and routes added or removed by other programs |
| `scutil` with `n.watch` | Changes to system DNS or the primary interface. A DNS-only change produces no routing message |
| Difference between two clocks | Sleep. One process clock stops during sleep and the other keeps running. A difference of at least 30 seconds counts as sleep |

- `osnet` waits 0.2 seconds after an event and coalesces the events that arrive together. It emits at most one signal per second and ignores events caused by Polynet's own route and DNS changes.
- `scutil` requires no cgo and writes its output immediately, even to a pipe. In a VM test, the notification arrived within 40 ms of a DNS change.
- Polynet's own domain changes also trigger `Global/DNS` and `Global/IPv4` notifications. For these two keys, `osnet` removes Polynet's own entries, compares the rest with the previous content and ignores the event if nothing else changed.
- A sleep shorter than 30 seconds does not count. The remote side has most likely kept its connections, so the existing ones remain usable. If Wi-Fi drops and reconnects during that time, routing messages still trigger a check.
- The periodic check every 30 seconds remains as a fallback.
- If reading the LAN, updating routes, updating system DNS or opening the DNS listener fails, Polynet retries after 2 seconds, then after a further 4 seconds and a further 8 seconds. Only if the third retry also fails does it wait for the periodic check. The system can be busy right after wake, and a single failure should not interrupt connectivity for 30 seconds.
- Polynet does not rely on tsnet's network monitor for detection. That monitor ignores utun interfaces and does not report route-only changes, which are precisely the changes proxies make.

### Handling a change

`core` immediately checks routes, LAN prefixes and system DNS. Each backend receives `SystemChanged(slept)` and decides which connections need replacing.

- **Tailscale.** tsnet handles interface and address changes on its own. After wake it can take up to 15 seconds to notice, so Polynet notifies its monitor through `InjectEvent` after sleep.
- **EasyTier.** Polynet owns the sockets, so it can close stale ones and let EasyTier reconnect. After wake, it closes them all. During a brief loss of physical connectivity it waits for the interface to return, preserving usable connections.
  - For bound TCP sockets, verify that the local address still exists and the bound interface is still current.
  - For bound UDP sockets, compare the physical interface and IPv4 address. With IPv6 alone, compare prefixes because temporary addresses rotate.
  - For unbound sockets, compare the local address selected by the OS.

### EasyTier peer timeout

A remote peer waits for five consecutive two-second ping timeouts before discarding its old connection (`peer_conn_ping.rs`). Until then it may keep sending on that path. Closing stale connections locally saves time on the sending side. The official client follows the same timeout.

The VM measurements below used 2 ms peer latency. Timing started when the address changed.

| Recovery time after the address change | Original behavior | With stale connections closed |
| --- | --- | --- |
| Tailnet, continuous traffic | 2.6–5.0 seconds | Unchanged |
| Tailnet, address changed after 50 seconds idle | Already working at first use, 3 seconds after the change | Unchanged |
| EasyTier, continuous traffic | 11.4–16.4 seconds | 10.8–14.4 seconds |
| EasyTier, address changed after 50 seconds idle | 20.0–24.8 seconds | 12.7–16.4 seconds |

Each idle case was measured once, with 4 peers. Network changes usually occur while connections are idle, where closing stale connections saves about 8 seconds.

Restarting the instance would not be faster. The restarted instance gets a new ID, and the remote side assigns the address to the new ID only after the old one expires, which takes the same time.

### Connected node with no routes

Every 60 seconds, EasyTier removes unreachable peers (`clear_expired_peer` in `peer_ospf_route.rs`). If that sweep coincides with a brief outage, one side can discard a node while the other still assumes its route information is current. The connection then stays open without any routes. One test remained stuck after 200 seconds. Upstream code as of 2026-12-22 exhibited the same behavior.

Polynet restarts a previously connected instance if a node connects but has no routes after eight seconds. Restarts are at least one minute apart. Initial failures such as a wrong password, rejection or an unreachable node do not trigger this recovery. All 14 reproductions recovered automatically. In the six timed trials, packets resumed 8.3–19.4 seconds after connection closure.

The node may retain the old instance for about 10 seconds. For 30 seconds after startup, Polynet hides entries matching both the local hostname and address. An address match alone, or a match persisting beyond 30 seconds, remains visible as a potential duplicate.

### Extended outages

EasyTier's `RetryBackoff` in `connectivity/manual/mod.rs` doubles the retry delay from 1 to 60 seconds. easytier-go cannot request an immediate retry. On recovery, network change or wake, Polynet restarts the instance if it has had no open connections for at least 10 seconds. A surviving direct peer prevents the restart.

After a three-minute VM outage, recovery measured from interface reconnection fell from 21.6 seconds to 0.7 seconds.

### DNS during reconnection

For 30 seconds after a transition from connected to connecting, Polynet answers `<host>.<network>` from the last peer list. It then returns temporary failure. MagicDNS suffixes and split DNS zones are withdrawn immediately.

Previously, macOS cached an immediate failure for several seconds, sometimes longer than the outage. Cache flushing is limited to once every five seconds. For short names and intentional pauses, see [ADR-036](#adr-036-short-names-and-fallback-prevention) and [ADR-037](#adr-037-network-pause-and-resume).

**LAN-assigned DNS servers.** Polynet treats the DNS server addresses assigned by DHCP as part of the LAN ([ADR-028](#adr-028-address-ownership-and-persistence)). They stay on the physical interface, and a peer with the same address gets a mapped address. On some networks the DNS server lies outside the host's own range, such as a host at `10.1.5.20` with a DNS server at `10.0.0.53`. If a network advertised `10.0.0.0/8`, every query for public names would otherwise enter that network.

- Manually configured servers are excluded. A user may well have entered a DNS server that sits inside a tailnet.
- A malicious Wi-Fi network can use this rule to attract packets for a chosen address. The effect equals assigning that range to the LAN directly, a risk ADR-028 already accepts. Polynet takes at most 3 servers and excludes non-unicast addresses, loopback addresses and addresses in the mapping pool.

### Persistent UDP ports

Reconnection initially took 4–9 seconds after a daemon restart. To avoid repeated port discovery, each tailnet chooses a port in 20000–49151 on first startup and saves it in the network's state directory. This range avoids macOS ephemeral ports. Sharing the official client's 41641 would conflict with other tailnets or the official client.

If the saved port is busy, tsnet uses an ephemeral port for this run and retries the saved port on the next startup. The tailnet's `randomizeClientPort` policy overrides this preference.

In three trials per configuration on a physical Mac on 2026-12-22, reusing the port did not measurably improve restart time. Recovery took 6.6–9.6 seconds with a fixed port and 6.9–9.8 seconds with a new one. Control server responses and handshakes dominated the delay.

### Route updates and tsnet monitoring

Polynet delays tsnet's routing table read until the route batch finishes. Reading the table requires a size query followed by a separate read, which can fail if the table grows in between. The first route in a batch wakes the monitor just as subsequent routes are being added.

After three failed reads, tsnet assumes there is no default interface and waits one second before retrying. New connections can follow system routes during that interval. On recovery the apparent interface change causes fresh control and relay connections. Every tailnet has its own monitor, so adding routes for one network can interrupt all of them.

- Before reading the routing table, the monitor always calls the interface-listing function that Polynet registered (`SetTUN`). Polynet holds that call until the route batch completes. After the call returns, Polynet allows a further 20 ms for the read before starting the next batch.
- EasyTier sockets select the interface themselves. If the read fails, they retry after 5 ms, up to 10 times.
- In a VM test that added 100 routes per batch with two monitors, the monitors misjudged the default interface in 33 of 120 rounds before the change and in 0 after (`TestSystemDefaultRouteStays`). Rerun the test after each tailscale.com upgrade. The fix depends on the monitor listing interfaces before it reads the routing table.
- The protection covers only the routes that Polynet adds. A misjudgment remains possible when another program adds many routes at the same moment.

### Limitations

macOS abandons a TCP connection that stays interrupted for too long. It gives up after 12 retransmissions, at intervals that depend on latency. That takes about 18 seconds at a peer latency of 2 ms and longer at higher latency. Polynet cannot change this behavior, and the official client is subject to the same limit.

## ADR-033 Loopback DNS listener on macOS

Accepted · 2026-12-22

- Supersedes: the listener address in ADR-029.
- Extended by ADR-042 (Windows listener on `127.53.0.1`, port 53).

The macOS DNS server listens on `127.0.0.1`, port 15353 by default. The system DNS entries carry the port in `ServerPort`.

The original listener used port 53 on `L`. `L` is the address of a real interface, so the macOS firewall applied to it, and name resolution failed when the firewall blocked all incoming connections. Packets from peers could also reach that address, which required a separate source check.

- Only local processes can reach the listener, so Polynet no longer checks the source.
- Other local users cannot take the port while Polynet listens. In a VM test, the kernel refused another user's bind to the same port on `127.0.0.1`, `0.0.0.0` and `[::]`. On exit, Polynet withdraws its domains from the system first and closes the listener 0.2 seconds later. If the process is killed, the port becomes free immediately while the system entries remain for up to 0.2 seconds. A program of another user that binds the port in that interval can answer the queries sent during it.
- Port 53 is avoided. A user's own DNS software usually occupies port 53 on `127.0.0.1`, and system DNS may point to it as well.
- If port 15353 is busy, Polynet selects a free port and uses it for both UDP and TCP. `polynet status` reports the port in use.

In a macOS 26.5.2 VM test on 2026-12-22, both Polynet names and other domains resolved in each of the following cases.

- System DNS pointed to `127.0.0.1`, where another DNS program held port 53. That program never received a query for a Polynet name.
- Another DNS program listened on port 53 on all addresses.
- The firewall was enabled, then set to **Block all incoming connections**.

## ADR-034 Physical interface selection and proxy exceptions

Accepted · 2026-12-22

- Supersedes: interface selection and fake IP handling in ADR-017.
- Extended by ADR-042 (two differences on Windows).

### Interface selection

Keep tsnet's `netmon.DefaultRoute`. In a VM, mihomo 1.19.35 and sing-box 1.14.10 installed broad prefixes such as `1.0.0.0/8`, `2.0.0.0/7` and `128.0.0.0/1` while leaving the default route intact. tsnet still selected the physical interface. Toggling the proxies preserved direct peer connections with interruptions of at most 0.1 seconds. A separate `internal/underlay` implementation would duplicate that logic.

### Control servers behind fake IP proxies

When the proxy returns a fake IP for the control server, Polynet lets the control connection follow system routes. This replaces ADR-017's diagnostic-only policy.

- A connection bound to the physical interface can never reach a control server whose domain resolves to a fake IP. An unbound connection goes through the proxy and succeeds. This follows the answer of the user's DNS exactly and does not bypass it.
- The exception applies only to the control server. The DNS servers named in the tailnet admin console use the same tsnet entry point (`Server.SystemDial`) and stay bound to the physical interface. Otherwise the administrator of one network could make the host connect into another network. Encrypted packets between peers do not pass through this entry point.
- EasyTier nodes already behave this way (ADR-030). A configured node that resolves to an address in `198.18.0.0/15` follows system routes.
- In a VM test with a patched build, a tailnet that previously could not log in connected within half a second under the fake IP mode of both proxies.

- **Recognizing the control server.** When the destination is a fake IP, Polynet resolves the control server's domain again at that moment. The connection follows system routes only if three conditions hold. The address matches, the domain has no real IPv4 address, and the port is one the control server would use (the port in `controlUrl`, 443 or 80). Otherwise the dial fails immediately and no connection is made. Polynet's own mapped addresses and addresses that lead into other networks do not count as fake IPs. Connections to them stay bound to the physical interface and therefore fail.
- **Residual risk.** Whoever controls the resolution of the control server's domain can let the host connect first, then point the domain at some fake IP and have tsnet send requests to these few ports on that address. A control server can already make tsnet send `HEAD` requests. Such requests cannot reach another Polynet network. They can reach only an address that the proxy assigned to another name. This risk is accepted.
- **After the proxy is disabled.** tsnet caches the resolved address for 10 minutes and resolves again only when a dial fails. Waiting until a timeout does not count as a failure. A stale fake IP therefore has to fail immediately. An ordinary address that does not connect within 5 seconds also counts as a failure, which leaves time for a new lookup. Starting Polynet before the proxy then switches over quickly as well. On a system change, Polynet rechecks the control connection that goes through the proxy and closes it if the domain no longer resolves to that address.

### Process-wide interface binding

Two upstream debug settings, `debug-disable-bind-conn-to-interface` and `bind-to-interface-by-route`, can change socket binding for the whole process. Unbound connections could enter the local TUN and reach a different network. Polynet clears those settings when tsnet enables them and logs a warning. `TestKeepBound` covers this behavior during tailscale.com upgrades.

**No default interface (2026-12-25).** tsnet must not follow system routes when it finds no default interface. Without a known interface, tsnet leaves its sockets unbound, and their traffic can enter Polynet's TUN. Relay addresses come from the control server, so a control server could use this gap to make the host connect to devices in another network. A VM test that deleted the default route confirmed that tsnet's packets entered Polynet's TUN. `TestSystemNoDefaultRoute` covers the two cases below.

- **A full-tunnel VPN owns the default route.** The physical interface remains usable, but its default route is marked as available only to connections bound to that interface, a marking tsnet does not recognize. Polynet finds the route in the routing table itself. tsnet's connections stay bound to the physical interface and bypass the VPN.
- **No default route exists.** This happens for a second or two after a Wi-Fi change, or while the network is down. The connection is bound to `lo0`, has no path out, and the system rejects it immediately.

### Effect on tsnet connections

- tsnet opens connections in many places, including relays, probes and encrypted packets. Most bypass `Server.SystemDial`, but all of them look up the default interface by name. That name is empty when no default interface is found. Polynet therefore adds an entry with an empty name to the interface list it gives tsnet. The entry points to the interface selected above, has no address and serves no other purpose.
- When the default route returns, tsnet reopens all its connections as usual.
- Connections bound to `lo0` can still reach the Mac's own addresses.
- **Trade-off.** A tailnet whose control server and peers all sit on a LAN without a default gateway cannot connect. EasyTier already had this limit, except for configured nodes with a private address.

**EasyTier fallback.** EasyTier connections are bound to the interface of the default route and are not opened when none is found, so they cannot enter the wrong network. While a VPN owned the default route, however, no new connection could be opened even though the physical interface remained usable. Since 2026-12-25, Polynet looks for the physical interface in the same way (`PhysicalInterface` on `core.TUN`) and refuses to open a connection only when none exists. `TestSystemEasyTierVPN` covers this case.

### Full-tunnel VPNs

On macOS, encrypted traffic normally uses the physical interface even with a VPN active. A VPN kill switch may prevent connections. This case remains untested and was deferred on 2026-12-25. Windows handles tailnets differently (ADR-042).

A possible future fallback would compare connectivity through the physical and VPN interfaces after persistent failures with a VPN default route. The VPN path would apply only if it alone succeeded. A VPN that also blocks traffic into Polynet's TUN would still require an explicit policy change by the user.

### Connection diagnostics

After 20 consecutive seconds without a connection, Polynet checks the server name through system DNS. A fake IP triggers a status message identifying the hostname to add to `fake-ip-filter` and the possibility of a proxy on the router (ADR-017).

Surge, and proxies and VPNs built on the system's Network Extension framework, remain untested. The VM simulated a VPN that owns the default route by replicating the routes such VPNs install.

## ADR-035 Service installation with launchd

Accepted · 2026-12-25

- Extended by ADR-040 (running the command from the Mac app), ADR-041 (updates without a password) and ADR-042 (installation on Windows).

`sudo polynet install` registers the daemon with launchd for startup at boot and recovery after exit. Running the same command with a newer binary upgrades the service. The implementation lives in `internal/service`. The measurements in this record used a macOS 26.5.2 VM.

**Root-owned executable.** The daemon runs from `/Library/PrivilegedHelperTools/polynet`, which only root can modify. If the directory is missing, the install command creates it, owned by root and not writable by others. The service never runs the user's own copy. Homebrew's directory belongs to a standard user, and any software running as that user could replace the executable there, which amounts to gaining root. On Intel Macs `/usr/local/bin` belongs to the same user, which rules out that location as well.

**CLI symlink.** `/usr/local/bin/polynet` points to the executable above, so the CLI and the daemon always have the same version. An unrelated `polynet` already at that path is left alone. A Homebrew installation does not create the link and removes it if present. Homebrew provides its own command, and if the link took precedence over it, `sudo polynet install` after `brew upgrade` would still run the old version.

### Service configuration

| Setting | Value | Reason |
| --- | --- | --- |
| `Label` | `io.github.liangbai2333.polynet` | Derived from the repository address to avoid a collision with other software |
| `KeepAlive` | Enabled | Restarts the daemon after a crash, a kill or a failed start. launchd leaves at least 10 seconds between two starts. In tests the daemon was back after 7–10 seconds |
| `ExitTimeOut` | 20 seconds | By default launchd kills the process after only 5 seconds. Polynet's own shutdown limit is 15 seconds, and shutdown normally takes 0.3–2.1 seconds |
| `ProcessType` | `Interactive` | According to Apple's documentation, CPU and disk throughput are throttled without it. VM measurements showed no difference, at 15–58 MB/s with every setting and a variation larger than any difference. A VM cannot distinguish performance cores from efficiency cores, so this needs another measurement on a physical Mac |

### Replacement and rollback

1. Validate the configuration. Abort before changing any files if validation fails.
2. Stage the new executable beside the old one and test it once.
3. Stop the service and wait for both the process and the launchd registration to disappear.
4. Preserve the old executable with a hard link, atomically rename the new one into place and restart the service.
5. Wait for the local API to report the new version and remain responsive for several seconds. If verification fails within the 30-second window, restore the previous executable and configuration and restart the old version. Delete the backup only after success.

`launchctl bootout` returns before shutdown completes. Restarting immediately produced either error 5 or a service that vanished when the old process exited. `launchctl print` confirmed removal about 0.1 seconds after the process disappeared from the kernel's process table.

The rename leaves a bootable version at the installed path throughout replacement. After a power failure, rerun `install` to finish.

### Installation constraints

- `install` verifies that only root can write to the directories of the executable and the configuration, and refuses otherwise. `uninstall` skips this check. Refusing to uninstall would leave an executable that root runs in a location others can write to.
- If `/usr/local` belongs to another user, `install` neither creates nor deletes `/usr/local/bin/polynet`. That user could otherwise replace the directory with a link and make root change files elsewhere. A different owner of `/usr/local/bin` alone is safe, which is the Homebrew layout on Intel Macs.
- A lock file ensures that only one command changes the service at a time. An installation continues after its terminal disconnects, and the user may run the command again right after reconnecting.
- Never write directly into the executable in use. In tests, such a write left the running process unaffected, but the system killed the next process started from the file immediately because its signature no longer matched. Replacing the file by rename avoids this.
- Ignore Ctrl-C and terminal disconnects during replacement. An SSH session using Polynet can disappear as soon as the old daemon stops.

**Stopping the service.** `sudo polynet stop` unloads the launchd job and leaves its plist in place. The daemon starts at the next boot unless the user disables the background item in System Settings.

**Disabled background item.** Turning polynet off under **Login Items & Extensions** stops the running daemon at once and keeps it from starting at boot. `sudo polynet start` still starts it until the next restart. Turning it on again starts the daemon within seconds. `SMAppService.statusForLegacyPlist(at:)` reports the disabled item as `requiresApproval`, also to standard accounts, while `launchctl print-disabled` keeps listing it as enabled. The Mac app reads this status and points to System Settings. These results come from a macOS 26.5.2 VM on 2026-12-30.

**Removing the service.** Uninstall removes the service, executable and command symlink. Configuration and logins stay on disk by default. With `--purge`, the client first attempts to log out of every tailnet through the local API, then deletes configuration, state and logs. If the daemon is unavailable, the command directs the user to remove the device in the tailnet admin console.

**Service status.** Polynet reads the service state from `launchctl print`, which standard users can run as well. Apple states that the output format may change, so unrecognized output counts as an unknown state. Hints rely on this state, and `start` also uses it to detect a service that is stopping. `install` does not rely on it to determine success.

**Crash output.** The daemon writes crash output to the log directory itself through Go's `debug.SetCrashOutput`. It does not use launchd's `StandardErrorPath`. That file grows without limit and is readable by everyone.

**Installation from the app.** The app runs its bundled `polynet install --operator username --json` as root through the system administrator authorization dialog. The steps are the same as a manual installation in a terminal. Updates, removal and startup work the same way.

- `--operator` grants the named account access after installation by adding it to `operators` in the configuration (ADR-025). Nothing is written for an account that is already an administrator. If the account does not exist, the command refuses and changes nothing. A standard account gains no other permission.
- Install and confirm that the service runs, then write `operators`, then have the daemon reload the configuration. In the reverse order, a failed first installation would leave a grant behind that nobody remembers. A failed write counts as a failure, although the service keeps running. Installing again retries the write.
- Store the canonical account name resolved from the UID, matching the name used during connection checks. macOS also looks up accounts by full name. Reject a mismatch beyond letter case to avoid authorizing the wrong user.
- The daemon is no longer the only writer of the configuration file. Every rewrite locks the configuration directory first, which prevents simultaneous changes and keeps a later write from discarding an earlier one.
- With `--json`, the command ends by printing one `ServiceResult` line (defined in the `.proto` file) on standard output and nothing on standard error, on success and on failure alike. The app cannot follow the progress. AppleScript hands over the output only after the command ends and discards standard output when the exit code is not 0.
- The current service state in `ServiceResult` comes from a fresh check after the command finishes, not from inferring how far the command got. The app relies on it to state what remains after a failure, either nothing installed or the previous version running.
- A command started from the administrator authorization dialog has root as both its real and its effective user and has no terminal. It still carries the environment variables of the user who started it. A macOS 26.5.2 VM test confirmed this.

### Alternatives considered

- Writing only the plist and running the Homebrew executable directly, as `brew services` does, would expose the root escalation described above.
- A `.pkg` installer would need signing and notarization to avoid being blocked, and upgrade and rollback logic would still have to be written. The Mac app later did not adopt it either (ADR-040).

## ADR-036 Short names and fallback prevention

Accepted · 2026-12-25

- Extended by ADR-042 (search suffix registration on Windows).

With `home` before `lab`, `ssh nas` selects `nas.home` if both networks have a `nas`. The order follows the configuration, as in tailmux. A temporary outage must never silently redirect the same command to `nas.lab`.

### One search suffix

Polynet registers `polynet.internal`. When macOS expands `nas` to `nas.polynet.internal`, Polynet selects the first matching network and returns its local address.

- Network names cannot contain a dot, so no network can use this name. `.internal` is already reserved for private use and will not become a public top-level domain. No network can claim `polynet.internal` or the names beneath it. Polynet also removes aliases that point to it from a network's answers, since they could otherwise lead into another network.
- Polynet registers and withdraws the suffix together with the network domains, using the mechanism from ADR-029. Without any network, the suffix is not registered.
- Registering each network as a separate search domain would leave precedence to the OS. In both trials macOS selected `lab` before `home` regardless of registration order.

### Preventing fallback

When a reply contains no address, macOS tries the next search domain, often a LAN suffix supplied by DHCP. An empty answer, a temporary failure or an alias alone could therefore send `ssh nas` to an unrelated LAN device.

- **AAAA queries.** Polynet answers with the IPv4-mapped IPv6 form of the same address, such as `::ffff:100.64.0.1`. The system queries IPv4 and IPv6 separately and ranks IPv6 first. When AAAA queries returned no record, `nas` reached the LAN device even while the network was connected and healthy. The system removes the duplicate address in this form, so programs receive only the IPv4 address.
- **Disconnected network.** After the [reconnection grace period](#adr-032-recovery-after-network-changes), Polynet returns the unused address immediately after `L` (`198.19.0.2` by default) and drops packets sent to it. As a result, `ssh nas` times out without connecting to a same-named device on the LAN or another network.
- **No alias in the answer.** Earlier answers stated that `nas` is an alias of `nas.home`, and `ping nas` showed the selected network. The system then resolved `nas.home` in a separate query, which added another chance for the lookup to miss. `polynet resolve nas` shows the selected network instead.

### Cached names

`mapping.json` stores up to 1,000 names per network from the last connected snapshot, including across daemon restarts. Logout, explicit pause and removal clear that network's names.

**Reserved short names.** Polynet never answers `localhost`. It also excludes `wpad`, which some programs look up on their own and then use as a proxy, and `munki`, `puppet` and `salt`, which tools that install software as root look for by default. Servers that a network itself has to reach are excluded as well, such as `headscale` when the configuration contains `http://headscale:8080`. The full name `wpad.home` still resolves.

### Limitations

- **Browsers on an untrusted LAN.** A browser that opens `http://nas` can still be redirected. Programs such as Safari also send an HTTPS record query for the bare name `nas`. That query goes directly to the LAN's DNS server and bypasses Polynet. Tests showed that the LAN can use it to make the program connect to a different address. By the same reasoning the official client has this problem when it does not handle all DNS, although that case was not tested. `https://` URLs verify the certificate, and tests showed that the full name in `http://nas.home` is not sent to the LAN. Both forms are safe.
- The LAN answers as before while a name belongs to no network. This applies when Polynet is not running, when a network has never connected, and when an EasyTier device has left the peer list after shutting down. In the last case a same-named device in a later network may take the name.
- If the LAN or a company network also has a host named `git`, the name `git` resolves to the device on the Polynet network. The official Tailscale client also puts its own search domain first.
- A device on any network can claim an unused name such as `redis`. EasyTier members choose their own device names.
- `dig`, `nslookup` and programs that read `/etc/resolv.conf` directly cannot resolve short names. The same limit applies to `nas.home`.

Rejecting all ambiguous short names would make a working name stop resolving as soon as another network introduced a duplicate.

### Measurements

In a macOS 26.5.2 VM test, every name on the LAN had both an IPv4 and an IPv6 address. `curl`, `ssh`, `ping`, `nc`, Python and URLSession (the API Safari uses) all connected to the Polynet device. The answer changed to `198.19.0.2` 30 seconds after a disconnection and reverted automatically after recovery. The results were the same with mihomo or sing-box running in TUN mode and handling system DNS.

## ADR-037 Network pause and resume

Accepted · 2026-12-25

`polynet pause home` disconnects a network and persists `"paused": true`. `polynet resume home` reconnects it without a fresh login. A pause survives reboot.

A pause intentionally releases addresses, subnets, short names and domain claims, clearing the records from ADR-028. Other networks can claim them immediately. This matches the address and domain behavior of `tailscale down`. An accidental disconnection [retains short-name ownership](#adr-036-short-names-and-fallback-prevention).

Three pieces of state survive a pause.

- Configuration and credentials remain available.
- The network's own suffix stays reserved. A query for `nas.home` returns temporary failure.
- Domains containing the network's configured servers remain protected so that it can reconnect.

Resuming restores priority according to configuration order. A device that temporarily held the address may need a mapped address again. Polynet leaves the other network running during that change.

Login and logout require an active network. Removing a paused tailnet with `net remove` or `uninstall --purge` cannot log it out. The command warns that the device may need removal in the admin console.

Keeping all reservations during a pause would defeat a common reason to pause a network, namely to free addresses for another network or the LAN.

## ADR-038 Desktop API and diagnostics

Accepted · 2026-12-27

Both desktop clients use the same local API as the CLI (ADR-024). The [protobuf contract](../proto/polynet/v1/polynet.proto) adds traffic, latency, settings and diagnostic support over the existing connection.

### Traffic counters and sampling

`WatchTraffic` streams a complete snapshot once per second. The app replaces its current view on each update. Keeping traffic separate avoids sending the full network status on every tick. Without subscribers, the daemon retains only its one-minute timer.

- Count the bytes in IP packets forwarded by Polynet. Upstream counters measure different quantities. tsnet counts encrypted bytes, while easytier-go only reports direct peers.
- Keep totals in memory from daemon startup. Pause, reconnect and settings changes preserve them. Logout, a change of control server or network removal resets them.
- Attribute traffic to the device with the exact address, then to the most specific advertised subnet, breaking ties by order. `polynet resolve` uses the same rule. Per-device address tables keep the forwarding path to a single lookup. Each network remembers up to 1,000 departed IDs.
- A restarted EasyTier member may briefly have two IDs. If the new ID reuses the old address, only the new ID receives the accumulated total. A client's first sample for an ID establishes a baseline. Assuming a zero baseline would produce a spurious spike.
- Calculate rates from consecutive samples using daemon uptime excluding sleep. This avoids jumps when the wall clock changes or the system wakes.
- Rename the old packet counters in `Status` from `traffic` to `packets` to distinguish them from byte counts.

### Settings

`UpdateNetwork` replaces the network's settings. An empty password preserves the existing one, so the app never needs to read the stored secret. EasyTier disallows empty passwords, making this convention unambiguous.

- `inbound` and `paused` have dedicated calls, and `UpdateNetwork` rejects them. A stale value left unsaved in a window therefore cannot overwrite a switch that was just changed elsewhere.
- Changing the control server is equivalent to switching to another tailnet. Polynet logs out of the old tailnet and deletes its login first, and the new one requires a fresh login. Otherwise the node key would be carried to a different control server.
- The network name and the backend type are fixed. Changing either requires removing the network and adding it again.

### On-demand latency

The app requests a measurement when needed. Sending probes continuously would generate traffic even when nobody was viewing a device.

- Tailnets use disco ping. The remote node answers it directly, regardless of firewalls and access rules. Over a relay, Polynet measures twice and keeps the second result, because the first can include the time needed to connect to that relay.
- Polynet reads the status again right after a measurement. Measuring latency prompts tsnet to look for a direct connection, so the path may have changed. Reading immediately avoids waiting for the poll every 5 seconds.
- EasyTier offers no on-demand measurement, so Polynet reads the value EasyTier measures continuously. For a peer relayed through another device, EasyTier needs from over ten seconds to a minute to learn the latency. It counts an unknown part of the path as 500 ms, so Polynet treats any value of 500 ms or more as no answer.

**Peer endpoints in status.** The status includes the public address of each peer. Only root, administrators and operators can connect to the local API (ADR-025), and they can already read the logs and change nodes. Polynet does not write the address to the ordinary logs. With `--debug`, the two libraries log it themselves, which is needed to investigate direct connections.

### Connection diagnostics

After 30 seconds without a connection, the daemon adds `cannot_connect` unless a more specific problem such as pending approval or a fake IP already explains the delay. The network can keep retrying in the same state. A host-wide outage appears once as `offline`.

- **Tailnet state after an outage.** A tailnet still shows “Connected” after the network goes down, because tsnet keeps its state. In a VM test on 2026-12-27, the state did not change with the interface disabled for 60 seconds, or with the interface up but nothing reachable for 170 seconds. EasyTier changed to “Connecting” after 12–18 seconds. For a tailnet, Polynet therefore checks two further conditions, a broken long-lived connection to the control server and no reachable relay. The tailnet counts as disconnected only after both have held for 5 consecutive seconds, which avoids flicker on a network change or right after wake.
  - Relay reachability comes from tsnet's network check. Only a check completed after the control connection dropped counts, because tsnet stops checking without traffic and its last result can be very old. If the result is too old, Polynet asks tsnet to check again, at most once every 30 seconds. tsnet skips the check when no interface has an address, which counts as unreachable.
  - **Relay liveness (2026-12-28).** With UDP unavailable, tsnet probes the relay over HTTPS and pings its host. A successful host ping alone could keep a stopped relay marked connected indefinitely. Polynet therefore requires actual relay traffic within the last 75 seconds. Active relays send data at least every 60–65 seconds. The built-in tsnet warning timer resets repeatedly while control connectivity is down.
- **`offline`.** Polynet reports this problem when no physical interface has a default route through a router and no network is working. The second condition covers a Mac whose only link is a cable to a NAS. It has no default route, yet the network works. A default route on a VM bridge has no router and does not count. A Mac that connects through PPPoE is reported incorrectly, but only while no network is connected.
- A VM test on 2026-12-27 with one tailnet and two EasyTier networks produced the following results.

  | Case | Result |
  | --- | --- |
  | Interface disabled | `offline` after about 12 seconds. The same with another virtual interface that has an address |
  | Interface enabled again | `offline` cleared within 1 second. EasyTier recovered within 1 second and the tailnet within 3 seconds |
  | Interface disabled for only 3 seconds | No indication |
  | Interface up but nothing reachable | `cannot_connect` after about 44 seconds for EasyTier and about 92 seconds for the tailnet, including the 30-second wait |
- Polynet does not change the tailnet state to “Connecting” in this case. That state would make DNS and short names answer as for a disconnected network 30 seconds after the outage (ADR-032, ADR-036), while directly connected peers may still work at that time.

A retained node key in the “Login needed” state indicates expired credentials or administrative device removal. Explicit logout deletes the key. This distinction survives restart and drives `login_expired`. Expiry was verified against the in-process test control server. The device-removal case was inferred from tsnet's source.

### Alternatives considered

- Computing rates in the daemon would impose one smoothing policy. Each client wants a different amount of smoothing, and all of them can work from cumulative totals.
- Sending only the differences from the previous snapshot would save less than 2 KB per second and leave clients to reassemble the state.
- Sending only the changed fields in a settings update would require distinguishing an omitted field from a cleared one, which is error-prone in proto3.

## ADR-039 Mac app architecture

Accepted · 2026-12-27

grpc-swift 2 sets the minimum deployment target at macOS 15 (ADR-024). Supporting earlier systems would require replacing that dependency. The app has yet to run on [macOS 15](roadmap.md#desktop-apps).

- Keep the model independent of protobuf and SwiftUI. This isolates transport changes, permits a shared iOS model and supports previews without a daemon.
- Limit third-party dependencies to `grpc-swift-2`, `grpc-swift-nio-transport`, `grpc-swift-protobuf` and `swift-protobuf`. The UI uses native components. ADR-047 adds Sparkle for updates of the app.
- Render screens offscreen for comparisons in English and Chinese, in light and dark appearances.
- Build and test the Swift package from the command line. The Xcode project packages the app.

## ADR-040 Privileged commands in the Mac app

Accepted · 2026-12-27

The Mac app uses the system administrator authorization dialog to run its bundled `polynet` CLI for privileged installation, updates, startup and removal (ADR-035). The app itself runs as the current user. First installation performs the equivalent of `sudo polynet install`.

The critical constraint is executable identity. Another process running as the user must not be able to substitute a different executable while the administrator authenticates. The alternatives below cover SMAppService.

- **Root never runs the file inside the app.** Programs running as the user can modify the files inside the app, even while the authorization dialog is open. Root therefore copies the file into a temporary directory that only root can enter, verifies the SHA-256 of the copy and runs the copy. The expected SHA-256 is embedded in the app at build time.
- **A separate app process shows the authorization dialog.** It uses AppleScript's `do shell script … with administrator privileges`, which blocks the main thread. In a separate process the app stays responsive and can withdraw the request. The dialog still shows Polynet's name and icon. ADR-047 moves this process into a program of its own inside the app.
- **That process does not trust its caller.** Any program running as the user can start it. It accepts only an action and an ID and determines everything else itself. It asks the kernel for its own location and avoids `Bundle.main`, which environment variables can alter. It looks up the account by UID and verifies the signature of the whole app first. Before running the command as root, it clears the environment variables and changes the working directory.
- **Only installation grants the current account access.** An update does not pass `--operator`, because the authorization dialog shown for an update does not mention that grant.
- **The hardened runtime is required.** Without it, other programs can inject code into the app. If the app finds that its own signature lacks this flag, it does not show the authorization dialog. `mise run release` checks the flag as well. Development builds never show the dialog.
- The bundled `polynet` executable does not use the hardened runtime, because the EasyTier core generates machine code at run time.

These measures assume that macOS System Integrity Protection is enabled. It can be disabled only in recovery mode, and a system with it disabled is out of scope.

One independent review found no way to replace the executable or to gain root. Its three recommendations were adopted. An update does not pass `--operator`, the process asks the kernel for its location, and the whole environment is cleared.

### Rationale

The app keeps `polynet install` and runs it after administrator authorization for the following reasons.

- The CLI needs these steps in any case, and they have been verified in a VM and on a physical Mac. Only one implementation has to be maintained.
- The app and the CLI install the same service in the same location, which rules out two copies.
- The daemon executable sits in a directory that only root can modify. Its integrity does not depend on the system preventing other programs from replacing it.
- A single authorization can also add a standard account to `operators`, which SMAppService does not handle.

### Trade-offs

- Every daemon update requires the administrator password again, except for signed versions (ADR-041).
- Dragging the app to the Trash leaves the daemon installed and running.

### Alternatives considered

- Apple's SMAppService would not simplify the first installation. In a macOS 26.5.2 VM test, the user still had to enable a switch in System Settings, and an administrator still had to enter a password. Updates, moving the app and whether other programs can replace the daemon executable were not tested.
- Running the executable after checking only that its signature is valid would also accept an old `polynet`, whose signature is equally valid, and allow a downgrade to a vulnerable version.
- Duplicating installation logic inside the app would make it harder to keep CLI and desktop behavior consistent.

## ADR-041 Signed daemon updates and rollback

Accepted · 2026-12-28

Opening a newer Mac app can update the daemon without a password prompt. The running daemon authenticates the bundled executable using a detached Ed25519 signature. Signing development builds can run unattended.

### Signature format

`polynet.sig` contains four signed text fields on separate lines (purpose, version, platform and SHA-256 of the executable), followed by the signature. Verification uses Go's standard library.

- The signed version number prevents an old version from passing as a new one. The purpose on the first line makes a signature created for another use unusable here.
- Verification comes first. Until the signature passes, the daemon interprets nothing else in the file. Exactly one encoding of the format is accepted, and even a single extra blank line is rejected.
- A standalone executable keeps its signature beside it, with `.sig` appended to the file name. The app stores it at `Contents/Resources/polynet.sig`. `Contents/Helpers/` may hold only executables, and any other file there prevents signing the whole app.
- Apple's signing tools modify the executable, so the Polynet signature has to be created afterwards.

**Signing key.** `scripts/build.sh` locates the private key through the `POLYNET_SIGNING_KEY` environment variable, compiles the public key into the executable and then signs the executable. Without the variable, the build has no signature and, running as a daemon, accepts no updates. Updating then requires the password.

- The key has no default location. Other builds run on the same machine, and their output must not be signed unnoticed.
- A build with uncommitted changes is not signed, because its version number does not identify its content.
- A lost private key is replaced by a new one, and the next update requires the password once.
- Signing requires no human confirmation. A malicious program running under the developer's account can therefore sign with the key and have root run its code without a password. Only the Mac that builds Polynet is exposed. **Release builds must use a different key, and each signature made with it must be confirmed by a person.** ADR-047 describes the release keys.

### Update protocol

The client sends the signature first and streams the executable through `UpdateDaemon` on the local API.

1. The daemon verifies the signature, checks the platform and confirms that the version is newer than its own. If any check fails, it reads no byte of the executable's content.
2. It stores the executable in `state/.update/`, a directory that only root can enter, and verifies the SHA-256.
   - The file is named `polynet.part` during transfer and renamed to `polynet` only after verification. The install command reads itself again under that name, so a file with that name must be signed at all times.
   - If the daemon cannot determine whether the previous installation is still running, it assumes that it is. A client with API access can open enough connections to keep the daemon from opening files. Treating that state as finished would let the next executable overwrite the one in use.
3. It runs the new executable with `install --json`, which performs the same steps as a manual installation in a terminal (ADR-035). The command needs a session of its own (`setsid`), because launchd stops every process in the service's process group together with the service. In a VM test without the separate session, the service was gone after the stop.
4. `install` writes its result to a file, which the next daemon to start reads. A failure appears in the status as `failed_update` and persists across restarts. A client that sees a failure for the same version does not retry automatically, because every attempt interrupts the networks for a while.

- The client sends the content, not a path. Root never has to open a file named by the user, and macOS prevents background programs from reading folders such as Downloads and Desktop.
- Anyone who can connect to the local API can start an update (ADR-025). The only possible outcome is a switch to a signed, newer version.
- For an installation started by the daemon, the client chooses the moment, and any local account can keep connecting so that the install command cannot reach the daemon. An unresponsive daemon therefore cannot be taken as proof that the current version is broken.
  - The installation refuses to proceed if the service no longer exists or the installed executable cannot report its version.
  - If the new version fails to start, only the current version is restored. An even earlier version left by an interrupted installation is deleted before the replacement, since the daemon was evidently working when it accepted the new version.
  - After running for 1 full minute, the daemon also deletes any old version left behind, so that a manual installation cannot roll back to that earlier one either.
- `install --json` and `ServiceResult` now form a contract between old and new versions. An old daemon starts the new executable this way, so neither can change.
- A daemon not started by launchd accepts no updates.
- The app decides whether to update, and the daemon only receives. After the user deliberately returns to an older version, the app must not update again immediately. It records in its own preferences that its bundled version has already run. If the daemon is later older again, the app only shows **Update…** and waits for the user. Automatic updates resume only with a newer app.

**Downgrade protection.** After acquiring the service lock, `install` compares the candidate with the installed version. A known downgrade requires `--allow-older`. An inconclusive comparison alone does not block an administrator installation. Holding the lock prevents a competing installer from changing the version during the check.

**Unprivileged upgrades.** Without `sudo`, `polynet install` sends its own executable through the update API. First installation, a stopped daemon, an unsigned executable or a downgrade still require elevation. Daemon-initiated updates leave `/usr/local/bin/polynet` untouched because the daemon cannot infer whether the executable came from Homebrew (ADR-035).

### Configuration rollback

Before stopping the old version, `install` backs up the configuration. On rollback it restores that copy alongside the executable, since older versions may reject newer fields. Startup alone never rewrites the configuration.

- `install` takes one copy before stopping the old version and another after it stops, because the user can still change settings until then. A rollback restores the configuration first and then the executable. If the configuration changed in between, the error states that the change was undone.
- Every installation makes a fresh copy and ignores one left by an earlier interrupted installation. The executable installed last time may be broken, but the current configuration always reflects what the user last wanted, and overwriting it with the old copy would silently discard later changes. The cost is one rare sequence. Power fails midway through an update, the new version then saves settings that the old version does not know, and another update fails. The old version that is restored cannot read the configuration, which then has to be fixed by hand.

Rollback does not restore tsnet state. The node key may already have changed, and restoring the old one would lose the login.

**Version comparison.** Polynet compares versions with `golang.org/x/mod/semver`, which was already an indirect dependency. For unreleased builds, the version number that Go generates contains the commit time, so those builds can be compared as well. The app applies the same rules.

### Alternatives considered

- Verifying Apple's signature would require a developer account. The signatures of old versions remain valid, so versions would still have to be managed separately.
- Direct downloads by the daemon would add a privileged network client and could interrupt connections without a visible update prompt.
- Keeping the private key in the Secure Enclave would prevent copying it, which helps only in combination with a fingerprint confirmation. Without that confirmation, a malicious program can use the key without copying it.
- In-process replacement would leave no independent process to verify startup and roll back a failed upgrade.

## ADR-042 Windows networking and system service

Accepted · 2026-12-29

The Windows port shares the network core, data model and API with macOS. OS-specific implementations stay in their existing packages using `_windows`, `_darwin` or `unix` build constraints. The prototype measurements below come from a Windows 11 VM.

Three small packages encapsulate shared platform operations. `internal/files` manages private directories and replacement of open files, `internal/filelock` handles interprocess locks, and `internal/privilege` checks for root or an elevated administrator token.

### Wintun and routes

`polynet.exe` embeds `wintun.dll` and extracts it beside the installed executable. The update signature therefore covers the driver as part of the binary. The repository keeps the original driver, provenance and checksum together with its [license](../internal/osnet/wintun/LICENSE.txt).

- The adapter address is `L/32`. Routes follow the macOS design, with only the routes that the networks use (ADR-015, ADR-016). A route for a range uses `L`+1 as its next hop. Without it, Windows treats the last address of the range as the broadcast address, and a device using that address cannot be reached.
- The metric is set very high (9000). A route for the same range from another source wins, and the multicast and broadcast traffic that discovers LAN devices stays off the Polynet adapter.
- The adapter is named `Polynet`, or `Polynet 2` if that name is already taken.
- If the user disables the adapter in system settings, the daemon exits, Windows restarts it and the adapter is enabled again automatically. The adapter cannot be reopened in the same process. The Wintun driver has already closed Polynet's handle, and closing it again would close an unrelated handle and crash the whole process. To stop using Polynet, stop the service.
- Physical interface selection (ADR-034) prefers an adapter marked as hardware, then a virtual adapter that presents as Ethernet, then dial-up. A Hyper-V host has its own address on such a virtual adapter. Wintun adapters and tunnels do not qualify.
- The adapter and its routes disappear as soon as the process ends, however it ends.

### DNS and short names

The Name Resolution Policy Table (NRPT) routes network domains to `127.53.0.1:53` (ADR-011).

- An NRPT rule holds an address without a port, so the listener has to use port 53. `127.53.0.1` is reachable only from the host and is not subject to the firewall. A user's own DNS software usually occupies `127.0.0.1`.
- The listener binds exclusively, so other local users cannot bind the same address. Polynet writes the rules only after the bind succeeds. If another program took the port first, it receives no queries.
- The daemon binds this address as soon as it starts, before it creates the adapter and connects the networks. Queries that arrive in the meantime wait. If the bind fails, the daemon immediately removes any rules left behind.
- The rules live in volatile registry keys that disappear at reboot. They survive a killed process and are cleared when the service starts again. Until then, lookups of Polynet names fail while other names are unaffected.
  - A VM test confirmed that another local account could bind the listener during the restart interval. After an unexpected exit, the service reclaims the address as early as possible (0.1–0.2 seconds in the VM). If the bind fails, the service removes the affected rules and reports the conflict. Removal took about 0.1–0.3 seconds. Repeated failures less than 60 seconds apart can extend the interval by several seconds due to service restart delays. The comparable macOS interval was 0.2 seconds (ADR-033).
- After changing the rules, Polynet must notify the system by sending `Dnscache` a parameter-change control. Otherwise Windows sometimes keeps using the old rules. The group policy notification is occasionally lost, so Polynet sends it twice.
- The short-name suffix (ADR-036) goes first in the machine-wide search list, followed by the suffixes the system would otherwise use. Polynet recomputes the list when the network changes. The list is written to the group policy location (`SearchList` in `SOFTWARE\Policies\Microsoft\Windows NT\DNSClient`). It overrides the user's own list without modifying it, and deleting it restores the previous behavior. A list already placed there by another source is left alone, in which case short names are not guaranteed to work.
  - Setting the suffix only on the Polynet adapter does not work. In a VM test, every short name waited about 2.7 seconds, and a same-named device on the LAN always won.
  - The entry survives a reboot and a power cut and is cleared at startup and at uninstall. While a stale entry remains, short names still resolve, with one additional DNS query each.
- Windows queries `wpad.<suffix>` on its own to discover proxy settings. ADR-036 already excludes the short name `wpad` from answers.
- When group policy contains NRPT rules from another source, Windows ignores the local rules. Polynet therefore writes its rules to the group policy location as well.
- Alternative considered — using an address inside the virtual adapter as the DNS server and answering the packets as they arrive. A trial showed that this works and is immune to port conflicts, but queries over TCP would need separate handling.

### Named pipe

The local API uses the same protocol over a Windows named pipe.

- The pipe name starts with `\\.\pipe\ProtectedPrefix\Administrators\`, a prefix under which only administrators and the system can create pipes. With an unprotected name, another user could create the pipe first and impersonate the daemon.
- A standard account receives only the rights to read, to write and to read the pipe's owner. `GENERIC_WRITE` must not be granted, because it includes the right to create another instance. A VM test confirmed that a standard account holding that right can create a pipe of the same name while the daemon runs and intercept other clients' connections.
- After connecting, the client first checks the pipe's owner and accepts only SYSTEM, administrators and its own account.
- Remote computers cannot connect, and this includes remote administrators. A user logged in over SSH counts as local and is evaluated by account.
- The daemon checks the account (SID) behind every connection, as in ADR-025. It admits SYSTEM, administrators and the accounts in `operators`. Administrators include non-elevated programs, whose identity carries the Administrators group as deny-only. For `operators`, Polynet resolves each name to a SID and compares. A name can be written as `alice`, `COMPUTER\alice` or `DOMAIN\alice`.
- `--dev` mode uses a different pipe name and admits only the account that started the daemon.

### Service lifecycle

The Windows service runs as SYSTEM, starts at boot and restarts after unexpected termination.

- The executable lives in `C:\Program Files\Polynet`. Configuration, logins and logs live in `C:\ProgramData\Polynet`. Polynet obtains this location from the system and ignores environment variables.
- Standard users can also create directories in `C:\ProgramData`, so another user may have created `Polynet` there first or placed files in it. `files.PrivateDir` checks the directory at installation and at every start.
  - If the directory is missing, Polynet creates it and sets its permissions in the same step. Only SYSTEM and administrators can enter, and nothing is inherited from the parent.
  - If the directory exists with a different owner or is a link, Polynet refuses, changes nothing and leaves its removal to the user.
  - If an administrator owns the directory but others can write to it, Polynet first tightens the permissions and then inspects every item inside. It refuses if it finds a file owned by someone else, a junction or a hard link, and names the item.
  - On Windows, restricting a directory does not restrict the files inside it. Polynet therefore resets the permissions of every item at each start.
- Installation, update, rollback and removal share their sequence of steps with macOS (ADR-035, ADR-041). Each platform implements only the individual steps.
- Windows cannot delete a running executable. Once the file has another hard link, however, a new file can take over the original name, as a VM test confirmed. Replacement therefore works as on macOS, and a startable version exists at every step if power fails. Files that cannot be deleted are first renamed to `.polynet.unused-*` and deleted later.
- Stopping the service places a volatile `Stopped` value under its registry key, which disappears at reboot. A restart after failure that Windows has already scheduled cannot be cancelled. A daemon started by such a restart sees the value and exits immediately.
- Windows terminates every program in a terminal 5 seconds after the terminal closes, and this cannot be prevented. While it changes the service, the install command therefore detaches from the terminal and reattaches when done. The messages produced in the meantime are printed together at the end.
- A standard account can only query the service state. It cannot start, stop or reconfigure the service.
- Every installation checks the directory of the executable. Its owner, its permissions and every file in it must rule out changes by a standard account, and neither the directory nor any file in it may be a link. Windows searches the executable's directory first when loading libraries, so a single foreign file beside the executable is unacceptable as well.
- Installation requires administrator privileges. Without them, `polynet install` reports that an elevated terminal is needed. ADR-044 describes how the app elevates.

### Firewall

Windows blocks incoming connections by default. Automatically generated block rules for unfamiliar programs take precedence over allow rules.

- Installation adds an allow rule for `polynet.exe` so that it can connect directly with peers. Uninstallation removes the rule.
- While any network has inbound access enabled, Polynet adds a rule that allows traffic sent to `L`. It removes the rule when inbound access is disabled on all networks and clears leftover rules at startup. `nat` still decides which connections are admitted (ADR-031). If the rule cannot be added, the status reports `firewall_update_failed`. A program that the user blocked in the Windows firewall prompt stays unreachable for peers even with inbound access enabled.

### Underlay routing

EasyTier binds its sockets to the physical adapter using `IP_UNICAST_IF`. On Windows, tsnet selects its own interface internally. This changes two aspects of ADR-034.

- If a VPN owns the default route, encrypted tailnet packets follow the VPN, matching the official client.
- Without a default route, tsnet can leave sockets unbound. Process-scoped Windows Filtering Platform (WFP) rules prevent `polynet.exe` from using its own adapter. Exceptions are limited to the configured protocol, port and private address of an EasyTier node. The rules expire with the process. The service therefore depends on the Base Filtering Engine (`BFE`).
  - `github.com/tailscale/wf` must be a version from after 2026-12-08, newer than the one tailscale.com itself uses. The older version does not align memory, and adding a rule while Go collects garbage terminates the whole process. A tailscale.com upgrade must not revert this version. `TestSystemOwnRulesDuringGC` checks this.

### Windows VM results

The prototype ran on 2026-12-29 in a Windows 11 Pro VM (ARM, 10.0.26300) with UAC enabled. Each check ran once or twice.

- Wintun created the adapter and added the address and routes. The first run took 1.4 seconds because the driver had to be installed, and later runs took 0.2–0.5 seconds.
- A single TCP connection from the VM to itself through the virtual adapter reached 3.4–3.9 Gbit/s.
- PowerShell, .NET programs, `ping` and Edge all resolved Polynet names, and other websites worked as usual.
- Ordinary use of port 53 by other programs and enabling network sharing did not affect the listener. When another program held the port exclusively, the listener could not use it.
- With a socket bound to the physical adapter, none of 5 packets entered the virtual adapter. Without binding, all 5 did.
- On the named pipe, the daemon could distinguish an elevated administrator, a non-elevated administrator and a standard account. A standard account could create a pipe with an unprotected name first, but not one with the protected prefix.
- Killing the process removed the adapter and the routes immediately and left the DNS rules in place. None of the three remained after a reboot or after a power cut.
- Polynet and the official Tailscale 1.106.6 client, connected to a local test control server, ran side by side without affecting each other. When both claimed the same domain, the official client received it.

Physical x64 hardware and live networks remain untested.

## ADR-043 MyGo for the Windows app

Accepted · 2026-12-29

The Windows app uses [MyGo](https://github.com/egoist/mygo) (MIT), pinned to v1.0.0-beta.18.

- Using Go allows the app to reuse the daemon's API client, problem codes and version comparison code directly.
- Offscreen rendering lets developers compare Mac and Windows screens on one Mac (ADR-039).
- MyGo is still in beta and one author accounts for about 70% of commits. The following constraints limit the cost of a toolkit change.

  - Upgrade only when necessary and compare regenerated snapshots after each upgrade.
  - Keep data and rules in a toolkit-independent `model`. Replacing MyGo would affect `state`, `view` and the entry point.
- `apps/desktop/` has its own Go module to isolate MyGo dependencies. Its import path still permits reuse of the repository's `internal/` packages.
- Windows retains the Mac layouts with native fonts, window controls and taskbar conventions. An extra 20 units of height accommodate the top-right controls. Smaller screens use a constrained, scrollable window.
- `apps/locales/generate.py` generates Go functions from the shared text table. The MyGo generator ordered arguments by their position in the English text. Two same-typed values were accidentally swapped in the sample. Named struct fields now prevent that ambiguity.
- The generator adapts “Mac” to “PC” (电脑 in Chinese). A `<key>Windows` override handles whole-sentence differences. Static analysis flags remaining Mac-specific terms such as Finder and Trash.

### Alternatives considered

- Wails with a web UI is more mature but would add another language, and its pages would need tests of their own. It remains the fallback.
- WinUI 3 comes closest to the apps that ship with Windows but requires C# and can be developed only on Windows.

### Windows UI measurements

On 2026-12-29 a sample application built with v1.0.0-beta.18 ran in a Windows 11 Pro VM (ARM, 4 cores, 6 GB). Tests used fixture data with one or two trials per item.

- The overview, taskbar panel and network setup window matched their Mac counterparts, including animated counters, status dots and charts.
- Microsoft Pinyin displayed composition text and candidates in the expected positions. Clicking inside the field mid-composition could preserve the raw pinyin alongside the selected characters. The team accepted that limitation for an interface with little Chinese text entry.
- Rendering was sharp at 100%, 125%, 150% and 200% scaling. Switching between 100% and 125% at run time redrew the window immediately. At 200%, only the main window was inspected.
- Language and light or dark appearance changes took effect immediately, without reopening the app.
- Clicking the taskbar icon opened the panel directly above it, and clicking elsewhere closed it.
- With the window open and numbers changing every second, the app used 65 MB of memory and about 5% of one core. With the window closed, it used 60 MB and no CPU time over 12 seconds.
- Accessibility APIs exposed the controls, labels and text. Narrator speech output remains untested.
- Building and packaging the x64 and ARM installers together on a Mac took 14 seconds. Each was 3–4 MB for the sample, which did not yet include `polynet.exe`.
- The x64 build ran under the system's translation layer. Its window appeared after 1.2 seconds, and it used 73 MB of memory.

The VM lacked a GPU, so corner rendering, shadows, animation smoothness and video memory use remain unverified. Memory rose from 74 MB to 77 MB over the 30-minute sample run. The finished app later ran for 18 hours without growing, see the [validation results](validation.md#platform-and-integration-tests).

## ADR-044 Machine-wide Windows installer

Accepted · 2026-12-29

A single elevated installer deploys the app and service for all users. The desktop app runs without elevation and delegates service installation, startup and upgrades to the installer and service manager.

### Installation and updates

- The app lives in `C:\Program Files\Polynet App` and the daemon in `C:\Program Files\Polynet` (ADR-042). Both locations restrict writes to administrators.
- The installer runs `polynet install` first. If startup fails, the previous service and configuration are restored (ADR-035, ADR-041). Only a successful service installation triggers replacement of the app.
- Each upgrade closes the app, requests administrator approval and reopens the app with ordinary privileges after installation. The CLI can also update the same service with a trusted signature (ADR-041). The app announces new versions and opens the download page (ADR-047).
- The installer rejects downgrades. To install an earlier version, uninstall first. Settings are retained by default.

### Uninstallation

Removing Polynet from **Installed apps** runs `polynet uninstall` and then deletes the app. A temporary copy of `polynet.exe` performs the operation because Windows cannot delete a running executable. Networks, settings and credentials survive unless the user selects the deletion option.

### Implementation and trade-offs

- The executable name `PolynetApp.exe` distinguishes the app from `polynet.exe` on case-insensitive Windows systems. Closing the app must leave the service running.
- The NSIS scripts in `apps/desktop/installer` support machine-wide installation. MyGo's bundled scripts supported only per-user installation.
- A standard account requires an administrator to approve installation and grant access through `operators`. The app explains this step. Service recovery relies on Windows Service Control Manager.
- A per-user installation with a separate privileged helper could simplify upgrades. The partial implementation was abandoned because it would duplicate the protections required for privileged operations on macOS (ADR-040).

## ADR-045 MIT license

Accepted · 2026-12-30

- Refines: ADR-004.

Polynet's original code uses the [MIT license](../LICENSE). Its short, familiar terms permit redistribution, including in closed-source products, with the required copyright and license notices.

Third-party components retain their own terms.

- The prebuilt `wintun.dll` ships unchanged under its [distribution license](../internal/osnet/wintun/LICENSE.txt) (ADR-042).
- The in-memory TUN and test control server retain the BSD-3 notices from the Tailscale code they adapt.
- The [dependency table](architecture.md#technology-stack) lists library licenses. The distribution plan for statically linked LGPL-3.0 easytier-go includes publishing Polynet's full source to support relinking.

BSD and Apache-2.0 were also considered. The project chose a permissive license to allow closed-source derivatives, ruling out GPL-3.0 for Polynet's own code.

## ADR-046 Invalid configuration at startup

Accepted · 2026-12-30

- Extends: ADR-025, ADR-035 and ADR-041.

A daemon whose configuration file fails validation at startup keeps running and waits for a valid file. It opens the local API and answers every call with the validation problems. It creates no network interface, changes no routes or DNS settings, starts no networks and accepts no updates.

Previously the daemon exited, and the service manager restarted it every few seconds. Clients saw only a daemon that did not respond and could not tell the user which setting was wrong.

### Waiting and recovery

- The daemon checks the file's identity, size and modification time every two seconds. After a change, it rereads the file once two consecutive checks agree, because an editor may be partway through writing. An empty or missing file is a valid configuration without networks.
- Once the file is valid, the same process closes the temporary API and starts normally. The instance lock stays held throughout.
- Any other startup error, such as an unreadable file, still ends the process, and the service manager restarts it.
- On Windows, the service reports that it is running. It also removes DNS rules left by a daemon that was killed (ADR-042). Without this step, another local account could answer queries for Polynet's domains for as long as the daemon waits.

### Access

The daemon checks the caller as usual. The operator list is part of the unreadable configuration, so only administrators receive the problems. Operators receive `permission_denied` until the file is valid. Problems name the setting and the reason, never a value from the file.

Every call fails with the Connect status `FailedPrecondition` and `invalid_config` problems. A request that contains invalid settings, or a `Reload` that finds an invalid file, returns `InvalidArgument` instead, because the daemon continues with its previous configuration.

### Installation and rollback

A waiting daemon counts as not started. If a new version rejects the configuration, `install` restores the previous version immediately and reports the problems (ADR-041). Only a response from the newly started process shortens the 30-second wait.

### Verification

On 2026-12-30 in a Windows 11 ARM VM, the daemon was killed after its configuration had been made invalid. The restarted service reported the setting, and no DNS rule was left. After the file was fixed, the network and its DNS rule were back in 4.5 seconds without a restart of the process.

## ADR-047 App updates

Accepted · 2026-12-30

- Extends: ADR-039, ADR-040, ADR-041 and ADR-044.

If the user agrees, release builds of both apps look for a new version on GitHub once a day. The Mac app downloads and installs it with [Sparkle](https://sparkle-project.org). The Windows app opens the download page. The daemon never downloads anything.

### Checking for a new version

- Both apps read one file, `appcast.xml`, from the latest GitHub release. It describes a single version and links to its files. Prereleases are not offered.
- The app asks after the first network has been added, and remembers the answer. Before that, or after a refusal, it contacts GitHub only when the user chooses **Check for Updates…**.
- A check happens at most once in 24 hours. A manual check counts. A failed automatic check stays silent and is not repeated until the next day.
- The request contains nothing about the user or the networks. The `User-Agent` is `Polynet`, on Windows with the version.
- Only release builds have this feature, meaning a commit tagged `vX.Y.Z` and, on the Mac, a public key for updates. Other builds never offer to replace themselves.
- The Windows app uses `HTTPS_PROXY` or the manual proxy in Windows settings. It does not support proxy auto-configuration scripts.

### Installation on the Mac

- The feed and the disk image are signed with Ed25519. Sparkle verifies both before it opens the image, and never falls back to an unsigned feed. The feed also names the bundle identifier, so a feed signed with the same key for another app is rejected.
- **Updates never run as root.** Sparkle before 2.11.2 allowed local privilege escalation in apps without a Developer ID signature if the updater ran as root ([GHSA-x8vx-9cjg-vr2f](https://github.com/sparkle-project/Sparkle/security/advisories/GHSA-x8vx-9cjg-vr2f)). The app updates itself only if the current user owns it and can write to its folder. Otherwise it offers the download page. The app also prevents Sparkle from requesting administrator authorization. This relies on a private method, so Sparkle is pinned to an exact version, and an upgrade requires the test to be repeated.
- An app that runs from a disk image or from the read-only location that macOS uses for some downloads cannot be replaced. It asks to be moved to Applications.
- The restart waits until open forms are closed and the app has finished adding a network or updating the daemon. The new app then updates the daemon as before (ADR-041).
- The app shows its own notices in place of Sparkle's windows, and Sparkle's XPC services are removed from the bundle because only sandboxed apps need them.

### Library validation and the password program

An app without a Developer ID signature has no team identifier. With the hardened runtime, macOS then refuses to load an embedded framework such as Sparkle. The app therefore carries the entitlement `com.apple.security.cs.disable-library-validation`. In tests, macOS still ignored `DYLD_INSERT_LIBRARIES` with this entitlement.

The program that shows the administrator authorization dialog (ADR-040) does not need any third-party code and should not be able to load it. It is now a separate program inside the app, with the hardened runtime, without entitlements and linked only against system libraries. The main program starts it and waits for the result. The SHA-256 of `polynet` is embedded in this program.

### Release keys

Release builds trust two keys, one for daemon updates (ADR-041) and one for the app. `scripts/release-keys` contains the public parts. The private parts are in the login keychain of the person who makes the release. No program is trusted to read them, so macOS asks for the password each time. The development key is unrelated, and release builds do not trust it.

Losing the key for daemon updates costs one administrator password per computer. After losing the key for the app, users have to download the next version themselves, because Sparkle can only replace a key with the help of a Developer ID signature.

### Alternatives considered

- Checking without asking would contact a third party on behalf of people who chose Polynet for private networks.
- A downloader in the Windows app would still have to start the installer and its administrator prompt (ADR-044). It would add code that handles unsigned executables and save one click.
- Downloads by the daemon were rejected in ADR-041.

### Verification

On 2026-12-30, a small test app with the same signature and entitlement rejected an image with one changed bit and a feed without a signature.

On 2026-12-31, Polynet itself was tested in a macOS 26.5.2 VM. Versions 0.1.0 and 0.2.0 were built from the same source with keys made for the test and a feed on the VM's loopback address.

- Safari downloaded 0.1.0, and the app was approved once in System Settings. macOS did not block the authorization dialog, which showed Polynet's name and icon, or the updated app.
- The first request for the feed followed the answer to the question. The update waited for an open form, then replaced and reopened the app. The daemon was at 0.2.0 a few seconds later without a password.
- Quitting the app closed the authorization dialog. After one byte had been added to the bundled `polynet`, the app refused to run it and did not ask for a password.
- Opened from the disk image, the app ran from a read-only location and asked to be moved to Applications.

The VM has a weaker system configuration than an ordinary Mac. On the same day, the update also worked on a physical Mac with macOS 27.0.1, for an app in Applications that had not been downloaded with a browser. The app was replaced two seconds after the download, the daemon was updated two seconds later without a password, and the tailnet was connected again after another six seconds.

Later that day, 0.0.1 was published as a prerelease and downloaded from GitHub with Safari and Microsoft Edge in new VMs. Both installations worked. The Mac app contacted `github.com` and offered no update, because `releases/latest` skips prereleases. An update from GitHub and a browser download on a physical Mac are still untested.

In a Windows 11 ARM VM, an installer built from a tagged commit asked about updates only after a network had been added, kept the answer after a restart and made one connection to `github.com` through the system proxy during a manual check.

## ADR-048 Version numbers

Accepted · 2026-12-31

- Extends: ADR-041 and ADR-047.

A release has a version of three numbers and is built from a commit with the tag `vX.Y.Z`. Both apps, the daemon and the CLI have the same version and are released together. The first public release is 0.1.0.

| Change | Next version after 0.1.0 |
| --- | --- |
| Only fixes | 0.1.1 |
| New features, or changes to the configuration format, the commands or anything else that users have to act on | 0.2.0 |
| The configuration format and the commands are stable, and the Windows permissions have been reviewed independently | 1.0.0 |

- **No alpha or beta versions.** Versions below 1.0 already announce changes, and the project has too few users for a second channel. The release script and the apps accept only three numbers.
- **0.0.x is for the trial before 0.1.0.** These builds are prereleases on GitHub. The apps do not offer them as updates, because `releases/latest` skips prereleases. They are signed with the release keys, so 0.1.0 reaches the testers as an ordinary update. A trial build with the number 0.1.0 would hide the release from them.
- **Other builds get their version from Go**, such as `v0.0.0-20261231100550-05b18bea6977`, with the time of the commit. After a release, Go counts from its tag, as in `v0.1.1-0.…`. These builds do not look for updates of the app (ADR-047).
- **Versions only go up.** A downgrade of the daemon requires `--allow-older` (ADR-041), and the Windows installer rejects it (ADR-044).
