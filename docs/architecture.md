# Architecture

Polynet exposes one virtual interface to the operating system. Behind it, a single daemon maintains a separate Tailscale or EasyTier instance for each configured network. The desktop app and the CLI are clients of that daemon.

DNS and packet forwarding share an address map. For every local address the map identifies a network and a destination within it. This lets two devices share a hostname and even an IPv4 address while remaining distinct to local applications.

[Packet paths](#one-connection-step-by-step) · [DNS](#dns) · [System integration](#changes-to-the-system) · [Code layout](#code-layout) · [Configuration](#configuration-and-state-files) · [API](#local-api-and-command-line) · [Security](#security-boundary) · [Limits](#known-limits)

See the [glossary](README.md#glossary) for terminology and the [decision records](decisions.md#index) for design alternatives.

## Structure

```mermaid
flowchart TB
  app["Applications (ssh, browser, ping)"]
  app -->|Name lookup| res["System resolver"]
  app -->|IP packets| rt["System routing table"]
  res -->|Network domains| dns["Polynet DNS"]
  rt -->|Network addresses| tun["Local TUN (utun or Wintun)"]
  dns --> router["Router snapshot: local address ↔ network + peer address"]
  tun <--> nat["Source checks, inbound filtering and address rewriting"]
  nat --> router
  dns -.->|Tailnet DNS| ts
  nat <--> ts["In-memory TUN per tailnet (tsnet)"]
  nat <--> et["Packet I/O per EasyTier network (easytier-go)"]

```

## One connection, step by step

Suppose `home` and `lab` each have a device called `nas` at `10.0.0.5`. The LAN has no claim on that address and `home` comes first in the configuration. An application runs `ssh nas.lab`.

1. **Resolve the name.** The system resolver sends the `lab` query to Polynet. By default the listener is `127.0.0.1:15353` on macOS and `127.53.0.1:53` on Windows.
2. **Select the local address.** The router snapshot identifies `lab` and `10.0.0.5`. Since `home` keeps that IP, DNS returns a mapped address for `nas.lab`, say `198.19.1.0`. Polynet calls this a `fakeip`.
3. **Route the packet.** The operating system sends SSH packets for the mapped address into the local TUN.
4. **Translate and forward.** The `nat` package looks up the destination in the same map. It rewrites the source to this computer's address on `lab`, restores the destination to `10.0.0.5` and passes the packet to the `lab` backend.
5. **Deliver the reply.** On the way back, `nat` checks the packet, reverses the translation and writes the packet to the TUN. The system TCP stack delivers it to SSH.

Using an IP address skips the first two steps. In this example `ssh 10.0.0.5` reaches `nas.home`. Run `polynet resolve 10.0.0.5` to see the local address for each destination. A matching address on the directly connected LAN would take precedence over both networks.

For a peer-initiated connection, the incoming network identifies the source. With [inbound access](#inbound-filtering) enabled, the destination becomes the local TUN address. Local services see each peer's distinct local address.

The [address model](#address-rewriting) follows [ADR-015](decisions.md#adr-015-layer-3-forwarding-and-stateless-translation), [ADR-016](decisions.md#adr-016-one-local-address-per-network-and-peer-address) and [ADR-028](decisions.md#adr-028-address-ownership-and-persistence).

## Address rewriting

Most devices keep their original address. When ranges overlap, the router assigns a distinct local address to each destination. For a given snapshot this is a one-to-one mapping, independent of transport connections.

- `L` is the local TUN address.
- `S_n` is this computer's address on network n.
- `X` is a peer's original address.
- `local(n, X)` is the address applications use to reach `X` on network n. It can be the original IP or a mapped `fakeip` (ADR-028). Mapped subnets retain their size and host bits.

| Direction | Source | Destination |
| --- | --- | --- |
| Egress to network n | `L` → `S_n` | `local(n, X)` → `X` |
| Ingress from network n | `X` → `local(n, X)` | `S_n` → `L` |

- On egress, the destination address identifies network n through the mapping table or IP rules. On ingress, the receiving backend identifies n.
- `nat` updates the IPv4 header checksum and TCP/UDP pseudo-header checksums incrementally (RFC 1624). A zero UDP checksum stays zero.
- ICMP errors embed the original IP header. Rewriting it in the opposite direction preserves traceroute and path MTU discovery.
- Only the first fragment carries the transport header. Since incremental checksum updates depend only on address changes, Polynet can process each fragment without reassembly.
- The smallest network MTU sets the local TUN MTU (1280 for Tailscale).
- Peer lists determine the mapping independently of open connections. The rewriter needs no connection tracking.
- Before translation, `nat` checks inbound source addresses against the receiving network's peers and accepted subnets (ADR-018).
- On macOS, measurements showed that traffic from `L` to itself enters utun even with a different point-to-point destination. Like the official client, `nat` writes these packets back to utun unchanged.

## How packets travel inside each network

### Tailscale

Outbound packets travel from the in-memory TUN through Tailscale's TUN wrapper (filtering and UDP flow tracking), wireguard-go (encryption) and magicsock (direct connections or DERP relays) to the physical interface. Inbound packets follow the reverse path. Tailscale applies the tailnet ACLs before writing to the in-memory TUN.

The embedded gVisor stack handles MagicDNS, peerapi and tsnet's own connections. Ordinary forwarded traffic incurs one hash lookup per inbound packet to check for these connections (ADR-015).

#### Internal services and interface visibility

- On macOS, tsnet first tries to bind peerapi to `S_n` through the host kernel. Only the embedded stack owns that address, so peerapi falls back to port 1 inside tsnet. This avoids the Mac's source ports. Both the v1.106.7 source (`ipn/ipnlocal/peerapi.go`) and the [prototype](validation.md#tsnet-with-an-in-memory-tun) confirmed this behavior.
- Even with inbound disabled, tsnet admits peerapi traffic internally (`net/tstun/wrap.go`). It never reaches host services. In a simulated tailnet, a peer belonging to another user could see only a greeting. File transfers, sharing, debug information and DNS queries were refused. In a live tailnet, same-user peers could query DNS, including public domains. Source inspection suggests that connections from advertised subnets close immediately when peerapi cannot identify the caller. The official client's shields-up setting has the same scope.
- The in-memory TUN's `Name()` must differ from every real interface name. tsnet uses the name to locate a system interface for its peerapi listener.
- `netmon.RegisterInterfaceGetter` hides the local TUN from tsnet. Otherwise it could advertise `L` to the control server and peers as a direct endpoint.
- The macOS CLI defaults `RouteAll` to off. Polynet enables it after startup and again after `Login` resets preferences. Setting `acceptRoutes` to `false` leaves it off and removes advertised subnets from status.

### EasyTier

`SendPacket` and `ReceivePacket` use easytier-core's TUN channel and its native encryption and routing. The smoltcp stack for `Dial` and `Listen` is outside this path.

Each EasyTier network uses four sending goroutines. A five-tuple hash assigns each connection to one sender, preserving packet order. Later UDP fragments lack ports, so fragments use an address-only hash. A flow mixing fragmented and unfragmented datagrams can therefore see reordering.

#### Measurements and limits

- The [prototype](validation.md#packets-through-easytier-go) measured about 19 µs per `SendPacket` call, roughly 0.5 Gbit/s with one goroutine and 1.2 Gbit/s with four.
- A later run on an Apple M5 Pro used 1280-byte packets over local TCP with both endpoints in one process. One connection reached about 0.9 Gbit/s and four reached 1.9 Gbit/s. This path excluded utun and the physical network.
- In tests, receiving a packet of 1957 bytes or more over TCP closed the EasyTier connection. Polynet sends at most 1280 bytes. EasyTier's default interface MTU is below 1400.
- `footprint` measurements with 0, 1, 2, 4 and 8 networks showed about 70 MB for the first instance and 1–2 MB for each additional instance. None had connected to a node. Connected memory use remains unmeasured.

#### Backend integration

`ListRoute` omits the `/32` suffix for single-address routes. The [validation results](validation.md#design-implications) also explain why `nat` checks inbound source addresses (ADR-018).

Upstream EasyTier offers an inbound ACL chain since 2.4.0 and Magic DNS (`--accept-dns`, default domain `et.net`). The easytier-go configuration interface exposes neither. Polynet filters inbound traffic in `nat` and resolves peer names from `ListRoute`.

Polynet generates TOML for three options unavailable through the easytier-go configuration interface. The integration tests used upstream easytier-core 2.6.4.

- `disable_kcp_input` and `disable_quic_input` stop easytier-go from advertising unsupported acceleration modes. Otherwise a peer using acceleration can stall while connecting. With these options, the peer sends regular TCP traffic through the filter.
- `socket_mark` identifies the requesting network when the shared `Host` calls the socket provider. Polynet uses the value for dispatch only and never applies it to the socket.

## DNS

`internal/dns` serves both UDP and TCP on a loopback address. The operating system directs queries for registered network domains to this listener.

| System | Default listener | If unavailable |
| --- | --- | --- |
| macOS | `127.0.0.1:15353` (ADR-033) | Select a free port and report it in `polynet status` |
| Windows | `127.53.0.1:53` (ADR-042) | Remove stale domain rules and report an error. NRPT accepts an address only, so there is no alternate port |

### Query routing

| Name | Resolution |
| --- | --- |
| `<host>.<network>` | Polynet resolves the name from the peer list. The host's own name resolves to `L` |
| A short name such as `nas` | The system appends `polynet.internal`. Polynet selects the first matching network in configuration order (ADR-036) |
| MagicDNS suffix | The tailnet's tsnet resolver answers through `QueryDNS` |
| Split DNS domain | tsnet forwards queries to the servers configured by the tailnet administrator |
| Custom record such as a Headscale `extra_records` entry | The tailnet resolver. Names outside existing DNS zones receive individual registrations |

Polynet derives EasyTier device names from the peer list (ADR-030). Only local processes can reach the DNS listener. Packets from peers can target only `L`.

### Domain ownership

Network names take priority over split DNS, even before a network can forward traffic. For other domains the configuration order applies (ADR-028).

- If an earlier network owns the same domain or a parent domain, a later claim fails with `dns_conflict`. If the earlier network owns a child of a later zone, both remain active and the longest suffix wins.
- `config.ReservedDomain` excludes public suffixes such as `com` and `ts.net`, reserved names such as `local` and reverse zones under `in-addr.arpa`.
- A domain containing another network's configured control server or EasyTier node fails with `dns_server_in_domain`.
- Each network can register up to 100 domains in addition to its own name (ADR-029). For tailnets, MagicDNS comes first, then split DNS zones, then custom records. Excess domains trigger `dns_too_many_domains`.

tsnet can reach split DNS servers on the LAN or the internet using system routes. If the route would enter another Polynet network, the query fails temporarily to avoid exposing internal names or trusting an unrelated resolver.

### Answer filtering

`Snapshot.Answer` rewrites A records owned by the answering network to their local addresses. It removes addresses belonging to another Polynet network or the mapping pool and preserves unrelated addresses, including public IPs.

Only records reachable from the query name through CNAMEs survive. An alias into another network's domain terminates the chain before that alias. AAAA, HTTPS and SVCB queries normally receive empty answers, preventing embedded addresses from bypassing translation. For short names, an AAAA query receives the IPv4-mapped IPv6 form of the same address (ADR-036).

The TTL is capped at five seconds. A cached address may identify a different peer after a mapping change, so Polynet also flushes the system cache when necessary (ADR-029).

### Disconnections

Polynet withdraws MagicDNS and split DNS registrations on disconnect, allowing a control server inside a split DNS zone to resolve during reconnection. The network retains ownership of the withdrawn domains.

For 30 seconds Polynet can still answer `<host>.<network>` from the last peer list. After that it returns temporary failure immediately (ADR-032). For a known short name it returns a reserved, unreachable address to prevent fallback to a different device. [Pausing a network](decisions.md#adr-037-network-pause-and-resume) explicitly releases its short names.

### System hooks

The platform adapter implements these `core.TUN` methods. Tests use an in-memory implementation.

| Method | Behavior |
| --- | --- |
| `ListenDNS() (net.PacketConn, net.Listener, error)` | Listen for UDP and TCP on one port at a loopback address, `127.0.0.1` on macOS and `127.53.0.1:53` on Windows (ADR-042) |
| `SyncDNS(domains []string) (taken []string, err error)` | Register exactly the validated suffixes, report those already claimed by other software and add the short-name search suffix when at least one domain remains (ADR-036). Invalid names never reach system settings |
| `FlushDNS() error` | Flush the system resolver cache |

Two additional `core.TUN` hooks manage Windows firewall policy (ADR-042). Both are no-ops on macOS.

- `SetInbound(open bool) error` updates the firewall rule when any network accepts inbound connections.
- `PermitOwn(tcp, udp []netip.AddrPort) error` permits configured private EasyTier endpoints as exceptions to the daemon's restriction on using its own adapter.

## Network changes

A network event triggers the same reconciliation that runs every 30 seconds (ADR-032).

1. `osnet` watches routing messages and `scutil` notifications on macOS, and network and DNS notifications on Windows. Both platforms compare two clocks to detect sleep. Events coalesce into at most one signal per second.
2. `core` reads the directly attached LANs, recomputes the mapping table and synchronizes routes and system DNS immediately.
3. `core` calls `SystemChanged(slept)` on each backend. The Tailscale backend notifies tsnet after sleep and checks any proxied control connection (ADR-034). EasyTier closes unusable sockets and reconnects.

The platform-specific methods on `core.TUN` are listed below.

| Method | Behavior |
| --- | --- |
| `LAN() ([]netip.Prefix, error)` | Return the IPv4 ranges directly attached to the host's other interfaces, plus a /32 for each DNS server the LAN assigned |
| `Changed() <-chan struct{}` | Signal a wake from sleep or a change to system interfaces, addresses, routes or DNS that Polynet did not make |
| `Slept() bool` | Report whether the host has slept since the previous call |

## Inbound filtering

Each network has its own inbound filter. Both backends use the same policy, applied after source and destination validation and before translation ([ADR-031](decisions.md#adr-031-inbound-filtering-and-easytier-route-policy)).

### Inbound disabled (default)

- The filter allows replies to outbound traffic. Tailscale's `wgengine/filter` in shields-up mode drops TCP SYN packets without ACK and tracks 512 UDP flows. It records UDP flows even with inbound enabled to preserve replies across a setting change. Address translation remains stateless.
- A macOS 26.5.2 VM test exercised the filter against the real kernel. It sent all 256 TCP flag combinations, overlapping and out-of-order fragments, and a range of IP protocols and ICMP types. No admitted packet opened a new connection, reached a UDP port without prior outbound traffic or elicited a ping reply.
- The filter blocks connections, not probing. A peer sending crafted TCP packets may still infer open ports from the presence of a response.
- EasyTier provides a weaker guarantee than a tailnet. WireGuard authenticates the source on a tailnet, and EasyTier has no equivalent. After the host sends UDP to member B, member A on the same network can spoof B and reach that local port until 512 newer flows evict the entry.
- The filter refuses ICMP parameter problem errors (type 12). Tailscale 1.106.7 defines the type number as 18 (0x12) and fails to recognize the message. Polynet adds no workaround because the message is rarely useful.

### Inbound enabled

- The filter passes TCP, UDP, ping and ICMP errors. tsnet applies tailnet ACLs first, so disallowed packets never reach it. Tailscale also admits ping from any device with at least one permitted port.
- Peers can reach only services listening on all addresses or on `L`. A service bound only to `127.0.0.1` stays unreachable.
- Services see the peer's local address as the source. That is the original address without an overlap and a mapped address otherwise.
- An EasyTier member can spoof the address of another member of the same network. Services must not identify peers by source address alone.
- The system firewall still applies. On macOS, an unsigned program needs user approval in a dialog. Until then a peer can connect but receives no data. Windows blocks incoming connections by default. Polynet adds a rule allowing traffic to `L` while any network has inbound access enabled and removes it once none does. A program the user denied in the Windows prompt remains unreachable to peers (ADR-042).

The EasyTier core cannot connect to local services on a peer's behalf, even with inbound access enabled. Every socket it opens goes through Polynet, which refuses any socket not used for reaching nodes, hole punching or public address discovery (ADR-030).

## Runtime structure

### Data plane

Each packet uses the router's immutable snapshot without locking (ADR-020). On ingress, the filter takes one read lock per batch. Only a policy change or network shutdown contends for that lock (ADR-031).

- **Local TUN reader.** One goroutine reads each packet and looks up the destination in the snapshot to find network n and the original address. It rewrites the addresses and enqueues the packet on that network's send queue. Packets without a match are dropped and counted.
- **Tailnet sender.** The send queue is the in-memory TUN channel that tsnet reads, so no additional goroutine is needed.
- **EasyTier senders.** Each network runs several sending goroutines, four by default. All packets of one connection use the same goroutine.
- **Receivers.** For a tailnet, tsnet's write to the in-memory TUN checks the source address, rewrites the packet and writes it to the local TUN within the same call. For EasyTier, one goroutine per network loops on `ReceivePacket` and processes packets the same way.
- **Buffers.** Packet buffers come from a pool. `nat` rewrites them in place without additional allocation.

### Control plane

Network events and periodic checks drive reconciliation.

- A single router goroutine batches network and interface changes for 100 ms, computes a new snapshot and publishes it.
- `osnet` applies route and DNS differences and rechecks the LAN on system events and every 30 seconds.
- Updates go live in order. First `nat` swaps its table, then the system routes change, then DNS starts using the new map and updates domain registrations. Shutdown reverses this order.
- `osnet` reports [network changes](#network-changes) to `core`, which reconciles system state and notifies each backend.
- The loopback DNS server handles each query in a separate goroutine.
- The local API is a connect-go service on a standard library HTTP server. It listens on the Unix socket, or on a named pipe on Windows (ADR-024, ADR-042).

## Starting and stopping

### Startup

Windows reserves the DNS socket immediately, before creating the adapter or connecting networks. Queries wait during startup. If binding fails, the daemon removes stale DNS rules immediately (ADR-042).

1. Read and validate the configuration, including the network name restrictions (ADR-011). If it is invalid, answer every local API call with the problems and wait until the file is valid (ADR-046).
2. Check whether the mapping pool is already in use (ADR-016, ADR-017).
3. Create utun on macOS or Wintun on Windows and set `L` and the MTU.
4. Select the physical interface.
5. Load `mapping.json` and start networks in configuration order. `Start` returns before the network connects.
6. Start the router, DNS server and local API. `osnet` applies each new snapshot to the system.

### Shutdown

On SIGTERM from launchd or a Windows service stop, the daemon closes the API and waits for incoming update transfers to clean up. An installation already in progress continues independently. The daemon withdraws system DNS entries, closes the virtual interface, closes networks in parallel and releases the EasyTier `Host`. It closes logs and removes the socket last.

The daemon writes `mapping.json` on every change. Shutdown requires a final write only if logout or removal left pending records to clear.

Shutdown has a 15-second deadline. On timeout the daemon logs an error, removes the socket and exits with a nonzero status. The launchd plist allows 20 seconds after SIGTERM, overriding the default five seconds (ADR-035).

### Crash or forced termination

| System | Routes | DNS |
| --- | --- | --- |
| macOS | Every route is attached to utun. The system destroys utun and its routes when the process exits | The temporary entries disappear with the `scutil` child process (ADR-029). No cleanup is needed |
| Windows | The adapter and its routes disappear with the process | The rules persist until the restarted service clears them, 0.1–0.2 seconds in a VM. Until then, lookups of Polynet names fail and other names are unaffected (ADR-042) |

The macOS cleanup paths were tested in a macOS 26.5 VM.

### Process and storage requirements

- `internal/daemon` requires root or an elevated Windows administrator unless `--dev` is set. An unprivileged development daemon can join networks and report status, with forwarding disabled. A root-owned `--dev` daemon can forward and limits API access to root.
- Before starting tsnet, the daemon removes [credential variables](#credentials-and-logs) from its environment and logs only their names.
- Configuration and state directories use mode 0700 on macOS and Linux. Windows uses restricted ACLs (ADR-042).
- An exclusive lock on `state/.lock` enforces a single instance. The kernel releases it on exit. The file persists and cannot conflict with a network directory because names cannot start with a dot.
- Invalid configuration is logged with one `field: reason[: detail]` per line, and the daemon waits for a valid file (ADR-046). It never starts with a partial configuration.

## Changes to the system

Polynet configures a single virtual interface, routes to that interface and DNS rules for the networks' domains. Windows also requires firewall rules.

### Route selection

- The local TUN receives /32 routes for peers that retain their original IP, advertised subnet routes, each EasyTier network prefix and the entire mapping pool. Local LAN ranges stay with the LAN. Packets to unassigned mapped addresses are dropped and counted.
- Polynet avoids claiming the full `100.64.0.0/10` range for three reasons.
  - The official Tailscale client routes the whole range, which would conflict when both run together.
  - Some carriers and hotspots assign this range to the local network.
  - Addresses outside every configured network have no reason to enter the TUN.
- An existing route to the same destination takes precedence and triggers `route_conflict`. More specific competing routes also generate a diagnostic. Route events and the 30-second check restore missing routes once the conflict clears.
- Polynet skips a peer address that matches one of the host's own interface addresses and reports no conflict. This occurs when the official client runs on the same machine.
- Polynet adds new routes before removing old ones. In the reverse order, merging several /32 routes into a prefix leaves a brief gap without a route. On macOS, packets for peers were observed leaving through the default route to the internet during that gap.
- Before installing routes, Polynet merges adjacent /32 routes into the fewest prefixes that cover them exactly, using `Prefixes()` of `netipx.IPSet`. Headscale assigns addresses sequentially, so merging is effective. Tailscale assigns them randomly, so almost nothing merges and the route count approximates the device count.
- The system routing table uses longest-prefix matching over a tree, so a few thousand routes have little effect on lookup speed. Routes change only when a device joins or leaves a network. A device going online or offline leaves them unchanged.
- A possible future `routeWholeCGNAT` option would only suit hosts without competing clients or local use of `100.64.0.0/10`.
- After wake or a network change, Polynet reselects the physical interface, checks for new LAN overlaps and reapplies routes and DNS.

### macOS routing and DNS

- One address can carry both a host route (`RTF_HOST`) and a /32 route with the mask 255.255.255.255. In tests, lookup preferred the host route. Polynet adds host routes. The system adds a /32 route for the LAN gateway, as does `route add -inet X/32`. Polynet therefore treats a /32 route added later by another party as a conflict and withdraws its own. Otherwise a peer address equal to the gateway address would cut the host off from its network.
- Interface-scoped routes (`RTF_IFSCOPE`) carry no ordinary traffic. Conflict detection ignores them.
- Before removing a route, Polynet confirms in the routing table that it points to the local TUN. Tests showed that macOS removes routes by destination regardless of interface, which would delete another party's route to the same destination.
- Underlay sockets use `IP_BOUND_IF` to bind encrypted traffic, control connections and DERP to the physical interface (ADR-017). This keeps packets from reentering utun or another TUN proxy. tsnet selects the interface from the route table, with a Polynet fallback (ADR-034). Polynet delays selection while installing routes (ADR-032).
- easytier-go uses Polynet's socket implementation and the same fallback interface. Configured EasyTier nodes with private addresses and control servers resolving to proxy fake IPs are exceptions (ADR-030, ADR-034).
- Peers can advertise LAN endpoints that fall within a remote subnet, and app connectors may advertise public prefixes. In a test, a packet bound to en0 bypassed utun even with a matching route into utun. Recheck this assumption before adding exit nodes or a default route.
- Each registered domain gets one temporary system DNS entry (ADR-029).
- Routes and DNS entries disappear when the process ends, regardless of how it exits.

### Windows routing, DNS and firewall (ADR-042)

- **Adapter.** Wintun uses `L/32` and the name `Polynet`, or `Polynet 2` if the name is taken. Disabling the adapter causes the daemon to exit and the service manager to restart it. Stop the service to keep it disabled.
- **Routes.** Prefix routes use the address after `L` as the next hop so Windows can reach the last address of each range without treating it as a broadcast. A metric of 9000 favors other routes of equal prefix length and keeps LAN discovery off the adapter.
- **Underlay.** EasyTier binds to the physical interface with `IP_UNICAST_IF`. tsnet selects its own interface and follows the VPN when it owns the default route. Process-scoped Windows Filtering Platform (WFP) rules prevent `polynet.exe` from routing through its own adapter, except to private EasyTier nodes listed in the configuration.
- **DNS.** The Name Resolution Policy Table (NRPT) directs network domains to `127.53.0.1`. Its volatile registry key survives a daemon crash but disappears on reboot. Startup clears stale rules.
- **Short names.** The system search list starts with Polynet's suffix and survives reboot or power loss. Startup and uninstall clean up the entry. An existing group policy search list takes precedence, so short names may be unavailable.
- **Firewall.** Installation adds a rule for `polynet.exe` to establish direct connections. Uninstallation removes it. A second rule permits traffic to `L` only while at least one network allows inbound connections.

## Code layout

The daemon and CLI share the Go module `github.com/liangbai2333/polynet`. The two desktop clients build separately. The root `mise run check` includes the Windows module. The [Mac app](#mac-app) has its own Xcode checks.

```
polynet/
├── AGENTS.md, CLAUDE.md, .gitignore
├── CONTRIBUTING.md            Development setup, commit messages and pull requests
├── LICENSE                    MIT license for Polynet's own code (ADR-045)
├── mise.toml                  Tool versions and the build, test, check and gen tasks (ADR-026)
├── buf.yaml, buf.gen.yaml     Protobuf lint and code generation settings
├── go.mod, go.sum
├── .github/workflows/ci.yml   Checks on macOS, Linux and Windows, and a build of the Mac app
├── proto/polynet/v1/          Local API definition (ADR-024)
├── cmd/polynet/               Program entry point
├── internal/…                 See the table below
├── scripts/                   Build and signing (build.sh), release packaging (release.sh), license lists (licenses.py)
├── licenses/                  Licenses of third-party software, by artifact. Generated
├── apps/locales/              GUI strings, one JSON file per language. generate.py produces each platform's files
├── apps/macos/                Mac app (ADR-039, ADR-040)
├── apps/desktop/              Windows app and installer (ADR-043, ADR-044)
├── assets/icon/               App and menu bar icons with their generator script
├── assets/readme/             README screenshots composed from Snapshots output. The header of generate.swift explains how to regenerate them
└── docs/
```

| Package | Responsibility |
| --- | --- |
| `cmd/polynet` | Thin entry point that calls `internal/cli`. `polynet daemon` runs the daemon. The other subcommands form the CLI client (ADR-019) |
| `internal/cli` | CLI subcommands, built with cobra |
| `internal/ipc` | Local API transport over the Unix socket, or a named pipe on Windows (ADR-042). Includes the listener, caller authorization (ADR-025), dispatch to the daemon and the client (ADR-024) |
| `internal/gen/polynet/v1` | Go code generated from the `.proto` files. Checked in and never edited by hand |
| `internal/daemon` | Assembles the daemon, enforces a single instance and shuts down in order |
| `internal/core` | Starts and stops networks according to the configuration, forwards packets between the networks and the local TUN, answers DNS queries for network domains and aggregates status (ADR-013) |
| `internal/config` | Reads and writes the configuration file (ADR-021) and defines every file path |
| `internal/logs` | Writes the log file, rotates it by size and buffers recent entries in memory for `polynet logs`. Without a running daemon, the CLI reads the file |
| `internal/problem` | Error type with a code and parameters, shared by all packages. `ipc` passes it to the client unchanged |
| `internal/network` | `Network` interface and status types (ADR-009) |
| `internal/network/networktest` | Fake `Network` with test-controlled status |
| `internal/network/tailscale` | Joins a tailnet through tsnet and exchanges packets over an in-memory TUN |
| `internal/network/tailscale/tailscaletest` | Control server and DERP relay for tests |
| `internal/network/easytier` | Joins an EasyTier network through easytier-go and exchanges packets with `SendPacket` and `ReceivePacket`. All EasyTier networks in the process share one `Host` |
| `internal/network/easytier/easytiertest` | Local EasyTier instances for tests |
| `internal/router` | Computes the snapshot and the new record from the LAN ranges, each network's status and the previous record (ADR-016, ADR-020, ADR-028) |
| `internal/nat` | Rewrites addresses and checksums per packet, validates inbound source addresses and implements the inbound filter and switch |
| `internal/dns` | Receives queries for network domains, routes each to the owning network and rewrites answer addresses to local addresses |
| `internal/osnet` | Platform-specific system access: the virtual interface address, routing table, split DNS configuration, directly attached ranges and hostname. `osnet/wintun` is the Windows interface driver (ADR-042) |
| `internal/winfirewall` | Adds and removes the Windows firewall rules that allow connections (ADR-042). Empty on other systems |
| `internal/service` | Registers the daemon with the system: install, upgrade, uninstall and state queries. Uses launchd on macOS (ADR-035) and a system service on Windows (ADR-042) |
| `internal/update` | Daemon updates: the signature file format and its verification, receiving the new binary and starting its installation (ADR-041). `sign` is a small build-time signing tool and is not part of the program |
| `internal/files` | Platform-specific handling of owner-only directories and of replacing or renaming files that another process has open (ADR-042) |
| `internal/filelock` | Cross-process file locks |
| `internal/privilege` | Reports whether the process may modify the system: root, or an elevated administrator on Windows |

### Mac app

`apps/macos/` contains a Swift package and a small Xcode project. The app uses the local API exclusively, with no direct dependency on Go code.

| Directory | Responsibility |
| --- | --- |
| `App` | The app target: the window, the menu bar icon and the connection to Sparkle (ADR-047). No other target uses Sparkle |
| `Administrator` | The program that shows the administrator authorization dialog, bundled as `Contents/Helpers/Polynet.app` (ADR-040, ADR-047). It links only system libraries |
| `Sources/PolynetModel` | Data and rules, independent of protobuf, SwiftUI and Sparkle |
| `Sources/PolynetAPI` | Daemon client, starting `Administrator` and checking whether the app can be replaced. `Generated/` is generated from the `.proto` files |
| `Sources/PolynetAdministrator` | Used only by `Administrator`: signature verification, the script that runs `polynet` as root and the text of the dialog |
| `Sources/PolynetCommands`, `Sources/PolynetProcess` | Shared by the app and `Administrator`: the service commands and the identity of the running process |
| `Sources/PolynetUI` | Screens and components. Strings in `Generated/` and `Resources/` are generated from `apps/locales/` |
| `Sources/PolynetFixtures` | Fixture data for previews, snapshots and tests |
| `Sources/Snapshots` | Renders every screen to an image offscreen |

Run these tasks in `apps/macos/` with Xcode installed.

| Task | Result |
| --- | --- |
| `mise run test` | Run the Swift tests |
| `mise run gen` | Regenerate checked-in clients and strings after changes to protobuf or the shared locale files |
| `mise run app` | Build a development app without installation or daemon management privileges |
| `mise run release` | Bundle `polynet`, enable service installation and check the signatures, entitlements and libraries of the result |

With `POLYNET_SIGNING_KEY` set, the release task also bundles `polynet.sig` for [authenticated daemon updates](decisions.md#adr-041-signed-daemon-updates-and-rollback). With `POLYNET_VERSION` and `POLYNET_UPDATE_KEY` set, the app has that version and [updates itself](decisions.md#adr-047-app-updates). The mise tasks produce the signatures. Xcode copies the results into the bundle.

### Windows app

`apps/desktop/` is a separate Go module using MyGo. It reuses the repository's IPC client, problem codes and version comparison logic. File headers identify the corresponding Mac implementation.

| Directory | Responsibility |
| --- | --- |
| `.` | Entry point: the main window, the taskbar icon and its panel, single-instance enforcement and browser launch |
| `internal/model` | Data and rules, independent of MyGo and protobuf |
| `internal/daemon` | Daemon client that converts responses into `model` types |
| `internal/state` | Application state held in MyGo signals and the user's preferences. Only the main thread reads and writes the state. `App.Do` moves slow work to another goroutine |
| `internal/release` | Looks for a new version on GitHub, through the system proxy if there is one (ADR-047) |
| `internal/view` | Screens and components |
| `internal/text` | Strings generated from `apps/locales/` |
| `internal/fixtures` | Fixture data and a fake daemon, with the same names and values as the Mac fixtures |
| `installer` | Installer sources: the NSIS script, the build script and the image on the left of the wizard |

Run the following tasks in `apps/desktop/` on macOS or Linux. The locale checks require Python 3.

| Task | Result |
| --- | --- |
| `mise run sample` | Preview the UI locally with fixture data |
| `mise run snapshots` | Render all screens offscreen |
| `mise run check` | Run the module's checks |
| `mise run app` | Build x64 and ARM64 installers with the daemon bundled. Requires `makensis` |

### Package boundaries

- Create directories as code needs them. Shared test helpers live in `xxxtest` packages, following the convention of Go's `httptest`.
- `ipc` defines the daemon interface it consumes. `core` implements that interface, so tests can exercise `ipc` independently.
- Local build products in `bin/` stay out of version control. `polynet version` reads Go's embedded version and commit metadata.

Dependency graph ([ADR-027](decisions.md#adr-027-configuration-schema-and-runtime-options))

```
daemon ──→ core ──→ tailscale, easytier ──→ network, problem
  │          ├──→ nat, dns ──→ router ──→ network, problem (dns also uses config to check whether a domain can be claimed)
  │          └──→ config ──→ problem
  ├──→ osnet ──→ problem
  ├──→ tailscale (only to hide the local TUN)
  ├──→ update ──→ gen, problem
  ├──→ service (only to check whether it is the installed service)
  └──→ ipc ──→ gen, network, config, problem
service ──→ update (version comparison only), config (configuration backup), problem
cli ──→ daemon, service, update (version comparison and signature reading), ipc (client), config (paths and configuration validation only)
```

`daemon` and `core` assemble the implementation packages. Those packages depend on shared types in `config`, `network` and `problem`. They avoid importing sibling implementations. The embeddable Go core remains an internal API for clients in this repository (ADR-013).

The host supplies `core.TUN` for packet I/O (`tun.Device`), interface identity, routing, [DNS](#dns) and [network changes](#network-changes). On desktop systems `osnet` provides utun or Wintun. Tests supply an in-memory TUN and a simulated routing table. A mobile host could supply a system-provided TUN.

`cli.Main` injects the interface opener into the daemon. Without it the daemon cannot forward packets, so ordinary tests leave system networking untouched even when run as root.

### The `Network` interface

Both backends implement [`network.Network`](../internal/network/network.go) (ADR-009). Add methods only when a caller needs them.

| Method | Behavior |
| --- | --- |
| `Name` | Returns the configured network name |
| `Start` | Begins joining and returns before the network connects |
| `Close` | Leaves the network and releases all resources. Safe to call twice |
| `Status` | Returns a status snapshot without blocking on the network |
| `Changed` | Signals that the status may have changed |
| `Send` | Sends one outbound IPv4 packet |
| `SystemChanged(slept)` | Notifies the network that host interfaces, addresses or routes may have changed, or that the host woke from sleep (ADR-032) |
| `Ping` | Measures latency to a peer (ADR-038) |

Two optional interfaces and a receive callback complete the contract.

| Name | Purpose | Provided by |
| --- | --- | --- |
| `Authenticator` (`Login`, `Logout`) | Logs in and out | The Tailscale backend only |
| `Receiver` | Handles each received packet | The caller supplies this callback when constructing the network |
| `Resolver` (`QueryDNS`) | Exchanges complete DNS messages | The Tailscale backend only |

#### Packet ownership

`Send(pkt) bool` copies the packet into a bounded queue without blocking. A full queue returns `false` and `nat` counts the drop. Other networks can continue forwarding.

Inbound packets arrive through concurrent `Receiver` callbacks. Within each call, `nat` checks and rewrites the packet in place and writes it directly to the local TUN. The receiver must not retain the buffer after returning.

#### State and notifications

`Start` reports only immediate failures, such as an inaccessible state directory. `Status` returns a snapshot. `Changed` signals that a more recent snapshot may be available. Multiple changes can coalesce into one notification without blocking the backend (ADR-020).

- **Connection** — Not started, starting, needs login, connecting, connected or failed. The snapshot includes a pending login URL and current problems. Failed networks report at least one problem.
- **Local identity and DNS** — Hostname, address, EasyTier `Prefix` and `DNSDomains`, including a tailnet's MagicDNS suffix, split DNS and custom records.
- **Peers** — ID, name, address, OS, advertised subnets, `RefusedRoutes`, online status, direct endpoint or relay, and MagicDNS details (ADR-038).

Each backend owns its runtime `Config` and `Options` and accepts a `*slog.Logger` without importing the file-format package (ADR-027). The inbound switch lives on `router.Port` and the `nat` filter (ADR-031).

#### Backend differences

| Property | Tailscale | EasyTier |
| --- | --- | --- |
| Login | Implements `Authenticator` | Returns `login_not_supported` |
| Names | First label of the unique MagicDNS name | Polynet normalizes and disambiguates hostnames, including spaces and non-ASCII text (ADR-030) |
| Address ownership | Individual peer addresses plus approved subnets | The entire `Status.Prefix`, including unused addresses |
| Connected | tsnet reports `Running` | The instance is running and a connected, configured node appears in the route table. Without configured nodes, a running instance suffices |
| Offline peers | Remain in the peer list, marked offline | A missing peer stays visible as offline for 10 seconds. During a local disconnection Polynet retains the whole list |

EasyTier's `ListRoute` supplies `Ipv4Addr`, `Hostname` and `ProxyCidrs`. A wrong password can produce a short-lived connection without a route, hence the route check. The 10-second display window is independent of the [seven-day address reservation](decisions.md#adr-028-address-ownership-and-persistence).

#### Tailnet state mapping

| tsnet state | Polynet state |
| --- | --- |
| NoState | Starting, or connecting if a node key already exists |
| NeedsLogin | Needs login |
| NeedsMachineAuth | Connecting, with a `needs_approval` problem |
| Starting | Connecting |
| Running | Connected |
| Stopped | Needs login. Polynet stops the node only on logout |

- A tailnet fails in only two cases. Either tsnet cannot start, such as with a damaged state directory, or the backend stops on its own after login, such as when the tailnet requires log uploads and Polynet has disabled them. An unreachable control server is not a failure. tsnet keeps retrying and the state remains needs login or connecting.
- A peer's advertised subnets come from `PrimaryRoutes`, the subnets the control server has approved and routes to that peer.
- A peer's path is direct when it has a direct endpoint and relayed when traffic passes through DERP or another node. The path is unknown while the peer is idle and none has been selected.
- The status includes the login URL only after a `Login` call. It omits the URL for the login tsnet initiates at startup.

## Configuration and state files

### macOS paths

| Path | Contents | Permissions |
| --- | --- | --- |
| `/Library/Application Support/Polynet/config.json` | Configuration file (ADR-021) | root, 0600 |
| `/Library/Application Support/Polynet/.config.json.old` | Copy of the configuration made during an update, used for rollback (ADR-041). Removed when the update ends. If the configuration cannot be restored, the copy stays and the error reports it | root, 0600 |
| `/Library/Application Support/Polynet/state/<network>/` | tsnet state, such as the node key | root, 0700 |
| `/Library/Application Support/Polynet/state/mapping.json` | Each network's most recent addresses, subnets, domains and device names, plus the assigned mapped addresses (ADR-028, ADR-036). Domains and device names are limited to 1,000 each per network. Writes go to a temporary file followed by a rename. If the file is damaged, Polynet logs a warning and starts with empty records | root, 0600 |
| `/Library/Application Support/Polynet/state/.update/` | The binary received during an update and the installation result (ADR-041). Removed after success. After a failure, the version and result remain until a version at least as new is installed. Old and new versions both read the directory, so its file names and format must not change | root, 0700 |
| `/Library/Logs/Polynet/polynet.log` | Log file. Rotates at 10 MiB and keeps three older files, with `.1` the newest. The daemon holds the most recent 1,000 entries in memory. The log contains addresses and hostnames. Administrators and operators read it with `polynet logs` | root, 0600 |
| `/Library/Logs/Polynet/crash.log`, `crash.previous.log` | Go runtime output from a daemon crash (ADR-035). At startup, a non-empty `crash.log` is renamed to `crash.previous.log`, replacing the earlier file, so at most two exist | root, 0600 |
| `/Library/PrivilegedHelperTools/polynet` | The daemon executable (ADR-035). Installation creates a few temporary files beside it with names starting in `.polynet`. The daemon deletes an old version left by an interrupted installation after running for one minute | root, 0755 |
| `/Library/LaunchDaemons/io.github.liangbai2333.polynet.plist` | launchd job definition | root, 0644 |
| `/usr/local/bin/polynet` | Symlink to the executable above. Absent in Homebrew installations | root |
| `/var/run/polynet.sock` | Local API socket (ADR-024) | Restricted to root, administrators and operators (ADR-025) |

### Windows paths

Windows supplies the `ProgramData` location through a system API. Only SYSTEM and administrators may enter its `Polynet` directory (ADR-042, ADR-044).

| Path | Contents |
| --- | --- |
| `C:\ProgramData\Polynet\config.json` | Configuration file |
| `C:\ProgramData\Polynet\state\` | Same contents as `state/` on macOS: per-network state, `mapping.json` and `.update\` |
| `C:\ProgramData\Polynet\logs\polynet.log` | Log file |
| `C:\Program Files\Polynet\` | `polynet.exe`, the daemon executable, with `wintun.dll` beside it |
| `C:\Program Files\Polynet App\` | The desktop app, `PolynetApp.exe` |
| `%AppData%\Polynet\preferences.json` | Each user's preferences for the app: whether to check for updates and the result of the last check |
| `%AppData%\Polynet\logs\crash.log` | Crash reports of the app |
| `\\.\pipe\ProtectedPrefix\Administrators\Polynet\polynet` | Named pipe for the local API. Restricted to SYSTEM, administrators and operators |

Linux uses `/etc/polynet/config.json` for configuration, `/var/lib/polynet/state/` for state, `/var/log/polynet/polynet.log` for the log and `/run/polynet.sock` for the socket. The daemon runs on Linux but cannot yet be installed as a system service.

### Development paths

`config.DefaultPaths` keeps `--dev` data under `Polynet-dev/` in the user's configuration directory (`~/Library/Application Support/Polynet-dev/` on macOS). A long `HOME` can exceed the Unix socket path limit of 103 bytes on macOS or 107 bytes on Linux. Windows uses a separate pipe restricted to the account that started the daemon.

### Configuration example

```jsonc
{
  "operators": ["alice"],           // Standard accounts allowed to manage Polynet (ADR-025)
  "fakeipRange": "198.19.0.0/18",   // Optional. This is the default. A change requires a daemon restart
  "networks": [
    {
      "name": "home",               // DNS suffix, as in <host>.home
      "inbound": true,              // Allow peers on this network to connect to the host. Optional, defaults to false
      "tailscale": {
        "controlUrl": "",           // Empty for Tailscale. For Headscale, the server URL
        "hostname": "",             // Empty to use the computer's hostname
        "acceptRoutes": true        // Accept subnets advertised by peers. Optional, defaults to true
      }
    },
    {
      "name": "lab",
      "easytier": {
        "networkName": "lab",
        "networkSecret": "…",
        "peers": ["tcp://node.example.com:11010"],
        "ipv4": "10.144.144.5/24",  // The host's address and prefix length on this network
        "hostname": "",             // Empty to use the computer's hostname
        "acceptRoutes": true,       // Accept subnets advertised by members. Optional, defaults to true
        "publicRoutes": ["203.0.113.0/24"]    // Additional prefixes members may use. Usually omitted (ADR-031)
      }
    }
  ]
}
```

Unknown fields and fields from the wrong backend fail validation. Each entry in the ordered `networks` array has exactly one backend key, `tailscale` or `easytier`. Order determines address and domain priority (ADR-028). `polynet pause` persists `"paused": true` (ADR-037).

The file stores explicit values. `core` supplies defaults at startup. Field names match the JSON API, including `controlUrl`. The pre-release format has no schema version or automatic migrations.

EasyTier currently requires `ipv4`. With `dhcp = true` in `CreateInstanceTOML`, an address becomes available through `ShowNodeInfo` a second or two after connecting, without an event to signal it. Polynet requires an explicit address until it can account for that delay.

### Validation rules

| Field | Rule |
| --- | --- |
| `name` | 1–63 lowercase letters, digits or hyphens, with no leading or trailing hyphen. Names must be unique |
| `name` | Exclude public top-level domains, `local` (reserved for mDNS), `localhost`, `invalid` and `onion`. A suffix that includes a configured server or node would shadow it. For example, a network named `home` cannot coexist with a control server at `hs.home` |
| Backend | Exactly one of `tailscale` or `easytier` |
| `controlUrl` | Empty or a complete URL starting with `https://` or `http://`. The `http` scheme supports testing against a local Headscale |
| `hostname` | A single DNS label, up to 32 characters for EasyTier or 63 for a tailnet. If empty, derive it at each startup from macOS `LocalHostName` (stable across DHCP changes) or `os.Hostname` elsewhere. Keep the first label, collapse runs of characters outside letters, digits and hyphens to a hyphen, trim hyphens at both ends, truncate to the limit and fall back to `polynet` if empty |
| `inbound`, `paused` | `true` or `false`. Defaults to `false` |
| `acceptRoutes` | `true` or `false`. Defaults to `true` |
| `publicRoutes` | Unique IPv4 prefixes of length /8 through /32 with zero host bits. They must avoid `fakeipRange`, `0.0.0.0/8`, `127.0.0.0/8`, `169.254.0.0/16` and `224.0.0.0/3`. A prefix the default policy already allows is accepted and has no effect |
| `networkName`, `networkSecret` | Non-empty and free of U+007F (DEL). The EasyTier core cannot parse that character, and its error message would quote the offending line. An empty password would create an open network |
| `peers` | One or more unique `tcp://` or `udp://` endpoints with a host and port. Schemes are case-insensitive for duplicate detection. No user info, path (even `/`), query, fragment or scoped IPv6 address such as `[fe80::1%25en0]` |
| `ipv4` | A host address with prefix length /8 through /31, e.g. `10.144.144.5/24`. Host bits may all be zero (valid on /31). easytier-go excludes /32. The entire prefix is routed (ADR-030) and must avoid `fakeipRange`, `0.0.0.0/8`, `127.0.0.0/8`, `169.254.0.0/16` and `224.0.0.0/3` |
| `fakeipRange` | Empty or a single IPv4 prefix of length /8 through /24 with zero host bits. It must avoid `0.0.0.0/8`, `100.64.0.0/10`, `127.0.0.0/8`, `169.254.0.0/16` and `224.0.0.0/3`. `L` is the first usable address in the range |
| `operators` | Syntactically valid usernames. The daemon checks at runtime whether each user exists and logs a warning if not |
| Any object | Unknown fields are errors |

### Parsing and defaults

- A `null` value is equivalent to omitting the field.
- A duplicate key within one object is a syntax error. Patching and parsing would otherwise select different occurrences and produce inconsistent results.
- A missing, empty or comment-only file is equivalent to an empty configuration.
- Many common words are public top-level domains and unavailable as network names, such as `work`, `app`, `dev`, `office` and `studio`.
- The public suffix list bundled with `golang.org/x/net` identifies public top-level domains. Polynet rejects a new top-level domain only after an x/net upgrade.

`networkSecret` appears only in the configuration file. API responses, status, logs and CLI output never include it. The CLI reads it from standard input with `--secret-stdin` and never accepts it as a command argument.

## Local API and command line

### RPCs and clients

The [protobuf service](../proto/polynet/v1/polynet.proto) defines the local API (ADR-024). Both desktop clients and the CLI use it. Client commands expose protobuf JSON through `--json`. Installation and service control also use `ServiceResult` for local operations that must work when the daemon is unavailable (ADR-035, ADR-042).

See the [CLI reference](cli.md) for syntax, permissions and examples.

| RPC | Behavior | Clients |
| --- | --- | --- |
| `GetStatus` | Returns the complete status once | `status`, `net list`, `version` |
| `WatchStatus` | Streams a complete status immediately and again after every change until the client disconnects | `login`, desktop apps |
| `WatchTraffic` | Streams complete traffic data every second: total bytes per network and per device, plus the last 60 minutes for each network (ADR-038) | Desktop apps |
| `PingPeer` | Measures latency to a peer once, waiting up to three seconds. A missing reply is not an error | Desktop apps |
| `AddNetwork`, `RemoveNetwork` | Adds or removes a network | `net add`, `net remove` |
| `GetNetworkConfig` | Returns a network's settings from the configuration file, excluding the password | Desktop apps |
| `UpdateNetwork` | Replaces a network's settings and restarts only that network. Leaves `inbound` and `paused` unchanged | Desktop apps |
| `Login`, `Logout` | Logs in to or out of a tailnet | `login`, `logout` |
| `SetInbound` | Enables or disables inbound access for a network. Writes the configuration first, then switches the filter. The change is in effect when the call returns | `inbound` |
| `SetPaused` | Pauses or resumes a network. Writes the configuration first, then disconnects or connects. A resume returns before the network connects | `pause`, `resume` |
| `Reload` | Rereads the configuration file | `reload` |
| `Resolve` | Returns the network that owns a name or address and the local address that reaches it. No match yields an empty list, not an error | `resolve` |
| `ReadLogs` | Returns recent log entries. With `follow`, continues streaming new entries | `logs`, `logs -f` |
| `UpdateDaemon` | The client sends the signature, then the new binary. After verification, the daemon replaces itself with the new version (ADR-041) | `install` without `sudo`, the Mac app |

### Status and configuration changes

- `GetStatus` returns a complete `Status`. `WatchStatus` streams the same snapshot format, starting with the current state on every connection. Clients replace their entire view on receipt.
- Each watcher has a single pending snapshot slot. Slow clients skip intermediate updates without delaying the daemon or other clients.
- `polynet login` subscribes before calling `Login`. It opens the browser when `login_url` appears and exits on success or failure. An open desktop app can observe the same login through the status stream.
- EasyTier passwords and Tailscale auth keys appear only in requests. `GetNetworkConfig` leaves the password empty. `ipc` omits request bodies from logs and records only the error category for failures involving a password.
- IP addresses and prefixes use strings such as `"100.64.0.5"` and `"10.0.0.0/24"`.
- `AddNetwork`, `RemoveNetwork`, `UpdateNetwork`, `SetInbound` and `SetPaused` write the configuration first. `Reload` reads it from disk. All reconcile the full configuration against running networks, even if the client disconnects.

| Change | Runtime effect |
| --- | --- |
| Network order or `operators` only | No network restart. Address assignments can change with network order |
| `inbound` only | Switch the filter in place |
| Other backend settings | Close and reopen the affected network |
| Removed or paused network | Close its connection |
| New or resumed network | Start in configuration order |

### Persistence and identity

- `AddNetwork` succeeds once the configuration is saved. A later startup failure appears in status as `network_start_failed`.
- `RemoveNetwork` allows up to five seconds for tailnet logout, logs a warning on failure and deletes the network's state directory. Re-adding the network requires a new login. If logout failed, the control server can retain the node key and offline device until expiry or administrative removal.
- `UpdateNetwork` patches only changed values and preserves comments, including comments attached to removed fields. Omitting a field is equivalent to specifying its default. A semantic no-op skips both writing and restarting.
- A control server change through the API or `reload` replaces the tailnet identity. Polynet attempts logout for up to five seconds, warns on failure, deletes old state and clears addresses, domains and traffic. The new network requires login. If state deletion fails, the network remains failed until the next configuration change triggers a retry.
- The association between credentials and control server exists only in memory. Changing `controlUrl` with the daemon stopped, or interrupting a change during the roughly five-second transition, can cause an old login to be used with the new server.
- Removing a network manually and reloading closes the network but retains its state directory for reuse. If it is missing from disk and still running before reload, `RemoveNetwork` returns `network_not_found`.
- Paused networks report `paused: true` and `NETWORK_STATE_STOPPED`. The CLI displays `PAUSED`. `Login`, `Logout` and `Resolve` return `network_paused`.
- `Reload` rejects invalid files with `invalid_config` and preserves the running configuration.

### API errors and compatibility

`PolynetService` is the sole service. Errors use a Connect status such as `NotFound`, `InvalidArgument` or `PermissionDenied` and one or more structured `Problem` values. Each contains a string code from `internal/problem` and parameters. Invalid configuration includes the affected `field`. Unauthorized clients receive `PermissionDenied` with `permission_denied`. While the daemon waits for a valid configuration file, every call returns `FailedPrecondition` with `invalid_config` (ADR-046).

`Status.forwarding` reports the enabled flag, interface, `L`, registered domains, unmatched drop count and diagnostics. `NetworkStatus.packets` holds traffic and drop counters. `NetworkStatus.mappings` describes remapped ranges and reasons. `Peer.local_addrs` lists the addresses applications can use. Counter changes alone never trigger a status update.

Protobuf field numbers remain reserved after use. `mise run breaking` compares the schema with the latest release tag and runs as part of `mise run check`.

#### Problem codes

| Code | Parameters | Condition |
| --- | --- | --- |
| `permission_denied` | `user` | The caller is neither an administrator nor an operator |
| `network_not_found` | `network` | No network has this name |
| `network_exists` | `network` | The name of a network being added is already in use |
| `login_not_supported` | `network` | `Login` was called on an EasyTier network |
| `invalid_config` | `field`, `reason`, plus `detail` for syntax errors | The configuration failed validation. `reason` is a more specific code defined in `internal/problem` |
| `network_start_failed` | `network`, `detail` | The network failed to start. Reported in the network's status problems. `detail` carries the library's English message for troubleshooting only |
| `needs_approval` | `network` | Login succeeded, but a tailnet administrator must approve the device first. Reported in the network's status problems |
| `login_failed` | `network`, `detail` | The control server rejected the login, such as for an invalid or expired auth key. Reported in the network's status problems until the next login. The network state remains needs login |
| `login_expired` | `network` | The device was logged in and the user did not log out, but the tailnet no longer accepts the login. Either it expired or an administrator deleted the device. The network state is needs login. Cleared after the next login |
| `fake_ip` | `network`, `host`, `address` | `network` has failed to connect for 20 consecutive seconds, and local DNS resolves its required server `host` to the proxy fake IP `address`. Rechecked every 30 seconds afterward. Cleared once the network connects or the name resolves to a real address. Reported in the network's status problems |
| `cannot_connect` | `network` | `network` has failed to connect for 30 consecutive seconds without a known cause, or a tailnet has lost its control server and all relays (ADR-038). Suppressed while the host is offline, and the timer restarts when connectivity returns. Cleared once the network connects. Reported in the network's status problems |
| `fakeip_range_full` | `network`, `route`, `range` | This address range of `network` overlaps an earlier network or the LAN, and the mapping pool has no room for it. The range is unreachable. Reported in the forwarding status |
| `dns_conflict` | `domain`, `network`, `winner` | `network` did not receive this domain. It belongs to the earlier network `winner` or lies inside one of its domains. Without a `winner`, another program has already set a DNS server for the domain. Reported in the forwarding status |
| `dns_server_in_domain` | `domain`, `network`, `winner`, `server` | `network` did not receive this domain because another network, `winner`, needs the server `server` inside it to connect. Reordering the configuration has no effect. Reported in the forwarding status |
| `dns_too_many_domains` | `network`, `count`, `limit` | `network` has `count` domains, exceeding the per-network limit of `limit`. Polynet leaves the excess domains to the system resolver. An excess domain inside a larger domain of a later network receives a temporary failure. Reported in the forwarding status |
| `dns_update_failed` | `detail` | Registering the domains with the system failed. Retried every 30 seconds. Reported in the forwarding status |
| `route_conflict` | `route`, `interface` | Another program already owns this route, and Polynet left it in place. Reported in the forwarding status |
| `route_update_failed` | `detail` | Adding or removing a route failed. Retried every 30 seconds. Reported in the forwarding status |
| `firewall_update_failed` | `detail` | Adding or removing a Windows firewall rule failed. A network has inbound access enabled, but peers may still be unable to connect. Retried after a few seconds and then every 30 seconds. Reported in the forwarding status |
| `fakeip_range_in_use` | `range`, `interface` | The mapping pool is already in use, and the daemon fails to start |
| `restart_required` | `field` | The changed setting takes effect only after a daemon restart. Reported in the forwarding status |
| `network_paused` | `network` | The network is paused, so login, logout and name lookups are unavailable |
| `network_not_connected` | `network` | `Resolve` was called for a name in a network that is not connected. The network's status shows the reason |
| `update_untrusted` | `detail` | The update binary has no signature from a key the daemon trusts, differs from the signed binary or targets a different platform. An administrator can still install it (ADR-041) |
| `update_not_newer` | `version` (the daemon's current version) | The update binary is not newer than the running daemon |

The service commands `install`, `uninstall`, `start` and `stop` use a separate set of codes, reported in the `ServiceResult` printed with `--json`. In the API, the last failed update (`failed_update`) carries the same codes. `UpdateDaemon` can return two of them, `service_busy` and `other_daemon`.

| Code | Parameters | Condition |
| --- | --- | --- |
| `needs_root` | | The command ran without root, or without administrator privileges on Windows |
| `user_not_found` | `user` | No such account exists on the host. Nothing was changed |
| `service_busy` | | Another command is changing the service. Nothing was changed |
| `older_version` | `version` (the installed version) | The installed version is newer than the one being installed, and `--allow-older` was not set. Nothing was changed |
| `service_not_installed` | | There is no service to start or stop |
| `other_daemon` | | A daemon the system did not start is running, so the service cannot start or its files cannot be deleted |
| `service_refused` | `detail` | The system rejected the service. The most common cause is that the user disabled Polynet under **Login Items & Extensions** in System Settings |
| `service_start_failed` | `detail`, plus `version` when the failure concerns the version being installed | The system started the daemon, but it did not respond in time or stopped responding after a short period. If its configuration is invalid, `invalid_config` problems are reported instead |
| `service_failed` | `detail` | Any other failure |
| `operator_not_added` | `user`, `detail` | The service is installed and running, but the account could not be authorized. Reinstalling retries the step |
| `data_not_deleted` | `path`, `detail` | The service was removed, but this directory, which holds the configuration, logins or logs, remains |
| `device_not_removed` | `network`, absent when the configured tailnets are unknown | Warning. Logout failed, so the device remains in the tailnet's device list and the user must remove it in the admin console |
| `command_not_created` | `detail` | Warning. The `polynet` command is unavailable in the terminal |

## The GUI

Both desktop apps run with ordinary user privileges and communicate through the local API (ADR-022). The daemon owns network lifecycles independently of either app.

| Platform | UI toolkit | Service installation |
| --- | --- | --- |
| macOS | SwiftUI, with AppKit hosting the menu bar icon and its panel (ADR-039) | The app requests the administrator password and runs its bundled `polynet install` (ADR-040) |
| Windows | MyGo (ADR-043) | The installer manages both the app and the daemon. The app does not install, start or update the daemon (ADR-044) |

### The Mac app and the daemon

The app bundle contains the GUI, `polynet` and a small program that shows the administrator authorization dialog. `polynet` serves as both the daemon and the CLI.

- If the daemon is not installed when the user joins the first network, the app installs and starts it. It requests the administrator password and runs the bundled `polynet`, equivalent to `sudo polynet install`. For a standard account, it also adds the current user to `operators`.
- The button that starts the daemon bypasses the local API because the service is not running. The app requests the administrator password and has launchd start the service.
- The app and the CLI connect to the same daemon and can run concurrently. If `sudo polynet install` already installed the daemon, the app connects without reinstalling.
- A newer app can upgrade the daemon automatically if the existing daemon trusts the bundled update signature (ADR-041). Otherwise the user authorizes the update. This also happens after the app has updated itself (ADR-047). The app never automatically downgrades a newer daemon. If versions are incompatible, the user must update the app.
- If the user has turned polynet off in System Settings, the app says so and opens **Login Items & Extensions** (ADR-035).
- A standard account without access sees the `polynet install --operator` command for an administrator to run. The Windows app shows the same command.
- Installation also creates `/usr/local/bin/polynet` (ADR-035).
- **Polynet → Uninstall…** runs the equivalent of `polynet uninstall`. Selecting the data deletion option adds `--purge`. Dragging the app to the Trash alone leaves the service running. See [planned cleanup](roadmap.md#not-done-yet).

### Text in the GUI

The Mac and Windows clients ship in English and Simplified Chinese.

- All platforms share one string table in `apps/locales/`, with one JSON file per language (`zh-Hans.json`, `en.json`). The files use the ARB format with ICU MessageFormat messages. This table is the only hand-edited source.
- `apps/locales/generate.py` generates each platform's files from the table. It produces `.xcstrings` and Swift code for Apple platforms and Go code for Windows (ADR-043). Generated files are never edited by hand. The script also detects untranslated messages and misspelled placeholder names.
- The table targets the Mac. The Windows output replaces "Mac" with "PC" automatically. Where the whole sentence differs, such as the Mac menu bar versus the Windows taskbar, the table adds a separate `<key>Windows` entry.
- Android `strings.xml` output does not exist yet, and the conversion remains untested.

#### Localization conventions

- Each message has a stable key such as `networkPausedTitle`. The message text never serves as the key. Keys contain only letters, digits and `_`.
- Placeholders are named, as in `{network} Is Paused`. Translations cover complete sentences. Code never assembles them, because word order differs between languages.
- Messages with a count always use the plural syntax, as in `{count, plural, one {# device online} other {# devices online}}`. Code never chooses between singular and plural.
- Network names, device names, domains and commands stay untranslated. The CLI and the logs remain in English.
- The daemon sends only codes and parameters (ADR-022), and the app translates them. The `detail` parameter carries the underlying library's English message, which cannot be translated. The app first describes the problem in the user's language and shows the original text under **Details**.
- English text is usually longer than Chinese. Check both languages when changing a screen.

### Icons

The icon is a letter P. Dots in its round opening represent networks. The assets and the script that generates them are in [assets/icon/](../assets/icon/). `generate.py` defines every shape and color and produces all other files.

The menu bar icon, or the taskbar icon on Windows, is a monochrome template image.

- The dots show the number of currently connected networks, up to five. The panel that opens on a click shows the exact count.
- With no network connected, the icon turns gray and the opening is empty.
- When a network needs attention, an exclamation mark badge appears at the lower right. The dots still show the connected count.
- The icon carries a screen reader description such as "2 networks connected, 1 needs attention".

## Tests

| Layer | Scope | Environment |
| --- | --- | --- |
| Unit and fuzz tests | Table-driven snapshot conflicts, incremental checksums compared with full recomputation, DNS answer rewriting | Ordinary Go tests |
| Integration | Concurrent networks, overlapping addresses, split DNS, inbound policy and source checks. In-memory TUN, simulated OS adapters, local Tailscale control and DERP servers, two local EasyTier instances | Unprivileged Linux and macOS |
| macOS system tests | utun, routes, system DNS, inbound filtering, installation, uninstallation and crash cleanup | Root in a test environment, normally a VM. Requires the `systest` build tag |
| Windows system tests | Wintun, routes, NRPT, firewall, pipe and filesystem permissions, service installation | Elevated administrator in a disposable VM with `systest` |
| Live networks | Manual [interoperability tests](validation.md#a-real-tailnet) | Outside CI |

`mise run check` covers formatting, module hygiene, vet on the host and Windows x64/ARM64, staticcheck, protobuf lint, formatting and regeneration checks, Go tests with the race detector and the Windows app checks. Privileged system tests run separately.

GitHub Actions runs these checks on macOS and Linux for every pull request. It also runs the Go tests and the Windows system tests on x64 and ARM64, and the tests, a release build and the license check of the Mac app.

## Technology stack

[ADR-023](decisions.md#adr-023-dependency-selection) sets the selection criteria.

| Area | Choice | License |
| --- | --- | --- |
| Language | Go. The version tracks the tailscale.com requirement, currently 1.27 | |
| Tailscale backend | `tailscale.com/tsnet` in custom TUN mode, pinned to v1.106.x | BSD-3 |
| EasyTier backend | `github.com/easytier/easytier/easytier-go`, pinned to a specific commit | LGPL-3.0 |
| TUN | `github.com/tailscale/wireguard-go/tun` creates utun and Wintun. The in-memory TUN implements the same `tun.Device` interface | MIT |
| Packet parsing and rewriting | Polynet's own `internal/nat` | |
| Address types and sets | `net/netip`, `go4.org/netipx` | BSD-3 |
| Longest-prefix lookup | `github.com/gaissmai/bart`, already used by tsnet | MIT |
| DNS messages | `golang.org/x/net/dns/dnsmessage` with a Polynet DNS server | BSD-3 |
| Routing table | `golang.org/x/net/route` (routing socket) | BSD-3 |
| Interface binding and caller identity | `golang.org/x/sys/unix` (`IP_BOUND_IF`, `LOCAL_PEERCRED`) | BSD-3 |
| Network changes | `tailscale.com/net/netmon` | BSD-3 |
| Configuration file | `github.com/tailscale/hujson` | BSD-3 |
| Local API | Defined in `.proto` with `google.golang.org/protobuf`. Served by `connectrpc.com/connect` on a standard library HTTP server over the Unix socket (ADR-024) | BSD-3, Apache-2.0 |
| CLI | `github.com/spf13/cobra` | Apache-2.0 |
| Logs | Standard library `log/slog` with size-based rotation in Polynet | |
| Update signatures and version comparison | Standard library `crypto/ed25519` and `golang.org/x/mod/semver` (ADR-041) | BSD-3 |
| Tests | Standard library `testing` with fuzzing, plus tsnet's `testcontrol` and DERP | |
| Static checks | `gofmt`, `go vet`, staticcheck | |
| Tool versions and tasks | mise (ADR-026) | |
| Protobuf checks and code generation | buf, protoc-gen-go, protoc-gen-connect-go, with versions pinned by mise | |

Apart from cobra and connect-go, every library in the table that the program uses is already a dependency of tsnet or easytier-go. Polynet does not use `miekg/dns` for DNS messages. tsnet returns raw messages that Polynet only parses and rewrites, and `dnsmessage` covers that.

Windows embeds `wintun.dll` and places the driver beside the executable at installation (ADR-042). Two dependencies already used by tsnet provide platform integration. `winipcfg` from `golang.zx2c4.com/wireguard/windows` handles routes and addresses, and `github.com/tailscale/go-winio` handles named pipes. Both use MIT licenses. WFP policy requires a newer `github.com/tailscale/wf` than tsnet pins, as documented in ADR-042. gVisor remains an indirect dependency through tsnet.

For desktop dependencies, see ADR-039 and ADR-047 (macOS) and ADR-043 (Windows).

### Release artifacts

At the repository root, `mise run release` builds all files of a release in `dist/`. It requires an Apple silicon Mac with Xcode and `makensis`, a clean working tree and a commit tagged `vX.Y.Z`. All programs embed the version from the tag.

| File | Contents |
| --- | --- |
| `Polynet-X.Y.Z.dmg` | The Mac app |
| `Polynet-X.Y.Z-windows-x64.exe`, `Polynet-X.Y.Z-windows-arm64.exe` | The Windows installers |
| `polynet-X.Y.Z-macos-arm64.tar.gz` | The daemon and CLI for Apple silicon |
| `appcast.xml` | The signed description of the newest version that both apps read (ADR-047) |
| `SHA256SUMS` | Checksums of the files above |

The task also writes a Homebrew formula, `polynet.rb`. With `scripts/release.sh --draft` it creates a draft on GitHub with the matching section of `CHANGELOG.md` as release notes. Versions 0.0.x become prereleases (ADR-048). A person publishes the draft. The release keys are described in ADR-047.

`licenses/` lists the third-party software in the CLI archive, the Windows installers and the Mac app with the license texts. Each artifact contains its list, and the apps open it from **About**. The files are generated.

- `scripts/licenses.py` covers the Go and Swift dependencies that are compiled in. `mise run check` fails if a list is out of date or a dependency has a license that the script does not allow.
- `scripts/easytier_licenses.py` covers the Rust libraries in the EasyTier core. Run it after updating easytier-go. It downloads the source of these libraries, about 250 MB, and does not run any of it.

`scripts/build.sh` sets the build tags `ts_omit_webclient` and `ts_omit_debugeventbus`. They leave out Tailscale's web interface and its font and JavaScript libraries, which Polynet does not serve.

Both `mise run build` and `mise run release` disable cgo. The relevant cgo-only tsnet feature is request signing with a system certificate for managed devices.

## Relation to tailmux

tailmux connects Tailscale networks at layer 4 using gVisor and a new tsnet connection per flow. Polynet adopts its routing conventions, `<host>.<network>` names and conflict mapping, while forwarding layer 3 packets directly between the host and either backend.

## Security boundary

The daemon enforces separate rules for local accounts, authorized operators and remote peers. The guarantees below define the scope for independent review.

### Guarantees

- **Local users who are neither administrators nor operators**
  - They cannot connect to the local API or read the configuration and logs (ADR-021, ADR-025).
  - They cannot use installation, upgrades, uninstallation or the log directory to make root execute, overwrite or delete a file of their choice, and they cannot replace the daemon with another program (ADR-035). This relies on the macOS default that only root can write to `/Library`, several system directories inside it and `/var/run`. Installation rechecks the directories that hold the executable and the settings.
  - On Windows the same guarantees hold with SYSTEM in place of root (ADR-042, ADR-044).
    - They cannot use installation, updates, uninstallation, the service configuration, `PATH` or the library load order to make SYSTEM or an administrator execute, overwrite or delete a file of their choice. This relies on only administrators having write access to `C:\Program Files`. Standard users can write to `C:\ProgramData`, so Polynet must never treat a `Polynet` directory they created first, or links inside it, as its own.
    - They cannot create a pipe with the same name to impersonate the daemon and intercept other users' connections.
    - They cannot answer DNS in the daemon's place while it is running. The very short gap between an unexpected daemon exit and its restart is an accepted exception (ADR-042).
- **Other programs of the same user on a Mac** — They cannot make root execute a different program while the user enters the password for Polynet (ADR-040). Updates of the app never run as root (ADR-047).
- **Clients authorized to use the local API, including operators with standard accounts**
  - They cannot use an update to make root execute an unsigned program or to roll back to an older version (ADR-041).
- **Peers on other networks**
  - They cannot spoof a source address to impersonate a device on another network (ADR-018).
  - With inbound access disabled for their network, they cannot initiate connections to the host. With it enabled, they can reach only the host's own services (ADR-031).
  - As EasyTier members, they cannot attract the host's traffic by advertising public addresses (ADR-031).
  - They cannot reach another network through Polynet. Polynet rewrites only packets the host itself sends (ADR-016) and never forwards between networks.
- **DNS** — Answers from one network cannot affect the names and addresses of another (ADR-011).
- **Crashes** — A crash or forced termination must leave no misdirected route or DNS configuration in the system.

### Trust assumptions and exclusions

- Root and local administrators, who already control the entire system.
- A malicious program running under the developer's account on the Mac that builds Polynet. It can use the private development key (ADR-041). Release builds do not trust that key, and macOS asks for a password before each use of a release key (ADR-047).
- Compromised tsnet or easytier-go libraries, or a malicious control server. A network's administrator already controls that network.
- Concurrent software that deliberately competes for routes. Polynet only detects the conflict and reports it to the user (ADR-017).
- Denial of service by a peer flooding packets. A full send queue drops packets by design (ADR-020).

### Tailscale logging

Tailscale log uploads are disabled by default. `logtail.Disable` and `envknob.SetNoLogsNoSupport` apply irreversibly to the entire process. Disabling logs for one tailnet disables them for all. A tailnet requiring network flow logs can then stop its node. Polynet reports a failed state and the reason. The [release default](roadmap.md#whether-to-upload-tailscale-logs) is still open.

### Credentials and logs

As of tailscale.com v1.106.7, tsnet reads credentials from the environment variables `TS_AUTHKEY`, `TS_AUTH_KEY`, `TS_CLIENT_SECRET`, `TS_CLIENT_ID`, `TS_ID_TOKEN` and `TS_AUDIENCE`. Polynet logs in only through the API, and the daemon removes these variables from its environment at startup. Recheck the list whenever tailscale.com is upgraded. Polynet sets the control server URL explicitly, so `TS_CONTROL_URL` has no effect.

EasyTier's debug logs may include the network password. Its info logs may include a digest used in handshake authentication, which requires the same protection. `internal/network/easytier` substitutes `<redacted>` before forwarding logs, events and errors. Recheck these text patterns whenever easytier-go changes its output format.

Polynet maps EasyTier INFO to debug and DEBUG to trace, preserving WARN and ERROR. Hole-punching attempts, STUN lookups, peer messages and public addresses generated about 7 MB per network per day during acceptance testing. INFO messages from the core require `--debug`.

A stalled connection produced 180,000 lines in two seconds because the core logged a warning for every dropped packet. Polynet limits each category to 20 entries per minute, removes addresses from drop messages and records them at debug level.

## Known limits

### Address stability and routing

- A single network can retain the original IP. Peers with overlapping addresses in other networks require a mapped address or a name. Exhausting the pool makes the remaining conflicts unreachable.
- The kernel sees only `L` on the local TUN. `ifconfig` and `ipconfig` omit each network's `S_n`, so applications cannot bind directly to an individual tailnet address.
- Translation covers traffic originating on this host. Forwarding for VMs, containers and other LAN devices would require port translation and connection tracking.
- Moving a peer to a mapped address breaks its established connections.
- Reordering or removing networks, or switching backends, can reassign a real IP to another peer. A stale cache or a lookup within roughly 0.1 seconds of the change can direct a connection to that peer. Resolve the name again to refresh the mapping.
- During startup, packets addressed directly to a peer's real IP may follow the default route before the network connects. Name lookups initially return temporary failure.
- Some conflicts take a route reconciliation cycle, typically one to two seconds. Examples include a new LAN gateway sharing a peer's IP, a remote subnet inside a newly rejoined LAN and a competing client releasing a route.
- An overlapping range of /18 or larger can consume the default pool. If a prefix cannot fit, its nested prefixes in the same network are also unreachable. Increase `fakeipRange` when status reports `fakeip_range_full`.
- Route inspection and modification are separate macOS operations. During the few milliseconds between them, a conflicting route added by another program could be overwritten or removed.

### DNS and name resolution

- tsnet treats every name under its MagicDNS suffix as local. It cannot forward a nested split DNS zone such as `apps.tail1234.ts.net`. The official client uses the same resolver.
- A tailnet administrator can claim specific public or LAN domains such as `fritz.box` through split DNS. Other networks' domains, public suffixes and reserved names remain protected.
- If `hs.example.com` and `et.example.com` serve different networks, a claim on `example.com` fails with `dns_server_in_domain`. Use a narrower zone or configure the EasyTier node by IP.
- Dynamically supplied servers, including self-hosted Headscale DERP relays, may fall inside another network's split DNS domain. Their names are absent from the static configuration. Tailscale's hosted servers use the protected `tailscale.com` domain.
- A public DNS lookup following an alias can return any IP, including an address in another network. That external answer lies outside Polynet's filters. Polynet passes TXT, SOA and unknown record types through without inspecting their contents.
- For URL-based split DNS, `https://` works with tsnet's built-in public services (Google, Cloudflare, Quad9, NextDNS, Control D and others). `http://` is limited to devices on the same tailnet. Other endpoints, including self-hosted DoH, return temporary failure. These restrictions prevent an administrator from targeting HTTP services on the host or LAN.
- Network short names take precedence over LAN names. If a remote device claims `git`, use the full intranet name for the local server. On untrusted LANs a browser may still query the LAN for `http://nas`. Prefer the full network name (ADR-036).
- Applications that bypass system DNS, including custom DoH clients, `host` and `nslookup`, need separate [DNS forwarding](proxy.md#forwarding-dns-queries) to obtain mapped addresses. Hard-coded IPs skip resolution entirely.
- A manually configured system DNS server within an advertised subnet follows that subnet's route. DHCP-provided resolvers stay on the LAN (ADR-032).

### Connectivity and proxy interactions

- Tailnets require a default route even when the control server and peers share a LAN (ADR-034). A LAN gateway suffices without internet access.
- On macOS, encrypted packets normally use the physical interface. A VPN kill switch may block them (ADR-034, untested). On Windows, Tailscale traffic follows the VPN default route (ADR-042).
- Proxy fake IP pools can overlap Polynet's [mapping pool](proxy.md#traffic-paths-and-address-pools).
- A self-hosted DERP relay listed only by hostname can lose both relay and STUN connectivity if a proxy returns a fake IP. Peers behind NAT may become unreachable while status still says Connected. Set `ipv4` in the DERP entry or add a proxy `fake-ip-filter` exception. Tailscale's hosted relays include IPs. On macOS, tsnet binds DERP connections to the physical interface internally (ADR-034).
- EasyTier peers can take more than 10 seconds to abandon the previous path after a network change. In a VM, recovery after a longer outage took under one second (ADR-032).
- Long outages break existing TCP connections. In tests with 2 ms peer latency, macOS stopped retrying after 12 retransmissions, about 18 seconds. Higher latency extends the interval. The official client showed the same behavior.

### EasyTier subnets and performance

- Any member can advertise subnets within the network's own prefix and the default private ranges `10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`. Accepted routes direct traffic to that member. With inbound enabled, those prefixes also become valid sources. Overlapping peers on lower-priority networks receive mapped addresses. The LAN and earlier networks retain priority. Put trusted networks first and consider `acceptRoutes: false` (ADR-031).
- Any holder of the network password can join. With inbound enabled, all members can reach services listening on all interfaces, including file sharing, subject to the host firewall.
- To reach an EasyTier node through another network, put the transport network first. Otherwise a route advertised by an EasyTier member may capture the node itself and prevent reconnection until withdrawal.
- A remote EasyTier peer running in no-tun mode has a 16 KB buffer per connection. At 200 ms round-trip time, a single connection measured about 75 KB/s. Parallel connections increased aggregate throughput. Whether a remote TUN removes this limit remains untested.

## Not yet verified

- **Tailscale.** Custom TUN support arrived in January 2026. Long-running stability and relay-only connectivity still need testing. Login, direct connections, ping, DNS and Headscale have been exercised.
- **Proxies and VPNs.** The mihomo and sing-box tests used a VM. Full-tunnel tests simulated VPN routes. Surge and other Network Extension clients remain untested.
- **Hardware.** Windows coverage is limited to a Windows 11 VM and test networks. Remaining Mac and Windows checks are on the [roadmap](roadmap.md#next).

[Validation results](validation.md) include the source-address checks, split DNS forwarding, peerapi ports, inbound filtering, direct connectivity and EasyTier performance measurements.
