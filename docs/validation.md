# Validation results

Two prototype experiments established that Polynet could forward IP packets directly between a local TUN and both network backends. tsnet accepted a custom in-memory TUN, and easytier-go exposed raw packet I/O. The experiments also showed where Polynet needed to rewrite addresses and how to distribute work across senders.

[Prototype setup](#prototype-setup) · [tsnet](#tsnet-with-an-in-memory-tun) · [easytier-go](#packets-through-easytier-go) · [Design implications](#design-implications) · [Platform tests](#platform-and-integration-tests)

## Prototype setup

The prototype ran on 2026-12-20 on an Apple M5 Pro running macOS, with Go 1.27.4, tailscale.com v1.106.7 and easytier-go at `2253f91`. The temporary test program has since been removed. Throughput figures below describe the individual backends under these conditions. They exclude the full path through utun and Polynet's address rewriter.

In the [address model](architecture.md#address-rewriting), `S_n` denotes this computer's address on network n and `L` its local TUN address.

| Experiment | Setup |
| --- | --- |
| Local tsnet | In-process test control server (`tstest/integration/testcontrol`), DERP and STUN. One regular tsnet peer and one node with an in-memory TUN. |
| Local easytier-go | Two instances in one wazero runtime on the same host, connected over loopback with public STUN disabled. |
| Live tailnet | An ephemeral node on a tailnet managed by Tailscale, with a Linux peer. |
| Live EasyTier | A Mac running easytier-go and a Linux server running upstream easytier-core v2.7.1. |

The two local setups ran offline without accounts.

## tsnet with an in-memory TUN

| Check | Observation |
| --- | --- |
| Ping from the TUN | Reply in about 1 ms |
| Source address set to `L` (`198.19.0.1`) instead of `S_n` | Packet dropped. The sender must rewrite the source address to `S_n` |
| Peer-initiated TCP connection | SYN reached the TUN unchanged |
| `QueryDNS` for a peer name | Returned the expected address |
| `QueryDNS` with a split DNS upstream reachable only through the tailnet | Returned the expected answer. The embedded resolver used source port 52547 in gVisor's ephemeral range, the exception described in [ADR-015](decisions.md#adr-015-layer-3-forwarding-and-stateless-translation) |
| peerapi port | Port 1 with the in-memory TUN and a random port on the regular node |
| Shields up, new inbound TCP or unsolicited UDP | Dropped |
| Shields up, replies to outbound UDP or ping | Received |
| UDP throughput between two in-memory TUNs, 1,228-byte packets | 1.0–1.5 Gbit/s, about 100,000–150,000 packets/s, loss below 1% |

Both endpoints encrypted and decrypted packets in the same process on one machine. The in-memory TUN processed one packet at a time (`BatchSize` of 1). These conditions limit how far the throughput result can be generalized.

## Packets through easytier-go

| Check | Observation |
| --- | --- |
| Two instances on one host | Startup took about 1.6 seconds, including WebAssembly compilation |
| `ListRoute` | Returned the peer's hostname and address |
| `platform.Services.Sockets` | Outgoing connections, UDP binds and listeners all used the supplied socket implementation |
| Bidirectional UDP | Packets arrived in both directions |
| Source address different from the sender's EasyTier address | The peer accepted the packet |
| `SendPacket` with one goroutine | About 510 Mbit/s, 52,000 packets/s, 19 µs per call, no observed loss |
| Four concurrent senders | About 1.2 Gbit/s |
| Eight concurrent senders | About 1.6 Gbit/s, 1.5% loss at the receiver |

## A real tailnet

The test joined a live tailnet as an ephemeral node with an in-memory TUN. The Mac also ran tailmux in TUN mode. `TS_NO_LOGS_NO_SUPPORT=true` disabled log uploads.

| Check | Observation |
| --- | --- |
| Interactive login | The device list arrived |
| Connection path | Hole punching established a direct connection to the Linux peer's public address |
| Ping from the TUN using the assigned tailnet address | 5/5 replies in 187–443 ms, with the first reply slowest. Tailscale disco ping measured 185–241 ms |
| `QueryDNS` for the peer's MagicDNS name | Returned the correct address |
| Logging disabled | This tailnet accepted the node |
| Coexistence with tailmux | No interference observed |
| Logout | Removed the ephemeral node |

## A real EasyTier network

The Mac bound outgoing sockets to the physical interface ([ADR-017](decisions.md#adr-017-coexistence-with-tun-proxies)). The remote Linux host had a public address and a firewall that dropped unsolicited inbound connections. The experiment used ICMP echo requests to measure latency and loss.

### Relay and direct connection

At the time of the test, both Cloudflare and Google returned NXDOMAIN for `public.easytier.cn`. The alias `public.easytier.top` also failed. A router running in fake IP mode returned a synthetic `198.18.x.x` address anyway. The proxy accepted and immediately closed the TCP connection, which surfaced as an EasyTier handshake failure.

The replacement setup used a private relay R listening on the Linux host's loopback interface. The Mac reached R over SSH port forwarding. A second node B on the Linux host also connected to R. The peers started on the relay and attempted UDP hole punching without any firewall changes.

| Check | Observation |
| --- | --- |
| Interoperability with easytier-core v2.7.1 | Verified over loopback and on the live network |
| Relayed ping | About 200 ms |
| UDP hole punching | After about 9 seconds the route switched from R (cost 2) to a direct path (cost 1). Two UDP connections reached the server's public address through the home router and server firewall |
| Direct ping | 74/75 replies at one per second. At one every 20 ms, 200/200 replies with median 188 ms and p95 201 ms. Relayed p95 was 286 ms |
| Hole-punching socket | The supplied implementation handled 11 UDP binds on the physical interface |

### Test topology

The commands below use `N` and `S` as placeholders for the network name and password. `server.example.com` represents the Linux host.

```sh
# The relay node R listens only on the loopback address; B connects to R
easytier-core --no-tun --hostname polynet-relay --network-name N --network-secret S -l tcp://127.0.0.1:11010
easytier-core --no-tun --bind-device false --hostname polynet-srv --ipv4 10.144.144.2/24 \
  --network-name N --network-secret S -p tcp://127.0.0.1:11010 -l udp://0.0.0.0:11011
# Mac: SSH port forwarding to R
ssh -N -L 127.0.0.1:11010:127.0.0.1:11010 server.example.com
```

The Mac prototype connected to `tcp://127.0.0.1:11010` and pinged `10.144.144.2`.

- Upstream easytier-core binds outgoing connections to the physical interface by default (`--bind-device`). This caused timeouts for loopback and VPN destinations. Node B needed that option disabled to reach R on the same host.
- With `--no-tun`, EasyTier itself answered pings.
- On macOS, binding `0.0.0.0` also opened an IPv6 listener on `[::]`. An occupied port triggered retries every 100 ms and repeated log entries. Polynet disables these listeners by default.
- The test used Cloudflare and Google STUN servers. It did not exercise EasyTier's default STUN list behind a fake IP router.

## Design implications

**Source addresses.** The tsnet experiment established that outbound packets need the network's own source address. EasyTier accepted a packet with a different source address. Polynet therefore validates inbound sources against each network's peers and advertised subnets before translation ([ADR-018](decisions.md#adr-018-inbound-source-validation)).

**Send concurrency.** A single easytier-go sender reached about 0.5 Gbit/s. Polynet uses multiple senders per network and assigns flows by five-tuple to preserve packet order. See [packet paths](architecture.md#how-packets-travel-inside-each-network) for the current implementation.

The prototype left long runs, sleep, network changes, Headscale, relay-only operation, TUN proxies and the complete utun path for integration testing.

## Platform and integration tests

These results cover the application built after the prototype. They distinguish physical hardware, virtual machines and automated checks.

| Area | Evidence and limits |
| --- | --- |
| Service, CLI and API | After Tailscale login and EasyTier setup, `polynet status` listed both sets of peers. `mise run check` passed. Linux checks ran locally in Docker while GitHub Actions was inactive. |
| Single tailnet | SSH and ping by IP worked through utun on a physical Mac and a live tailnet without a proxy. Immediate refusal on a closed port was checked only in a VM. |
| Multiple tailnets | A physical Mac reached overlapping tailnets by name using a live tailnet and a local Headscale instance simultaneously. |
| Mixed networks | A physical Mac ran one live tailnet, Headscale and four EasyTier networks concurrently. VM-only cases covered a mapped subnet overlapping the LAN and a member advertising a subnet containing its own direct address. |
| Inbound access | A physical Mac with a live tailnet, Headscale and two EasyTier networks accepted SSH with inbound enabled. Isolation between networks was covered by automated tests only. |
| Recovery and proxies | VM tests exercised route and DNS changes, fixed tailnet UDP ports, sleep and recovery, and [mihomo and sing-box in fake IP mode](proxy.md#test-coverage). Overnight sleep, Wi-Fi and hotspot changes still need physical tests. |
| Mac installation | Install, upgrade and removal through launchd passed in a VM. One Mac has run the service daily since 2026-12-26. Reboot remains unverified on physical hardware. |
| Mac app | Installation, adding networks, status and settings worked on a physical Mac. Download, first launch, installation, [app update](decisions.md#adr-047-app-updates) and removal of a release build passed in a macOS 26.5.2 VM on 2026-12-31. The app has yet to run on macOS 15. |
| Mac service updates | VM tests covered updates and rollback. On 2026-12-29 a physical Mac required a password for the first signed update and installed the second automatically. |
| Windows service and CLI | Windows 11 VM with test networks, 2026-12-29. Covered Wintun, NRPT, named pipes, service installation, firewall integration and simultaneous networks. |
| Windows app and installer | Windows 11 VM with test networks, 2026-12-29. Covered installation and the same desktop workflows as on Mac. Over 18 hours with the window open and two test networks connected, the app stayed at 64–66 MB of memory and the service at 129–133 MB (227 samples, one run). Installation, the license file and removal without deleting data were repeated with a release build on 2026-12-31. Physical x64 hardware, live networks and an independent permissions review remain outstanding. |

See [remaining validation gaps](architecture.md#not-yet-verified) and the [release checklist](roadmap.md#before-the-public-release).
