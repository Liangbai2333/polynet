# Product scope

Polynet began with a practical problem. Connecting to a work tailnet shouldn't interrupt a transfer from a NAS at home. Running a second client helps only until both networks claim the same address or DNS suffix.

Polynet gives one computer a consistent view of its Tailscale, Headscale and EasyTier networks. Each network keeps its own identity, membership and access rules. Polynet coordinates what applications on this computer see.

## What a connection means

- **Names identify devices across networks.** `nas.home` and `nas.lab` remain distinct even if the devices have identical hostnames and addresses. A bare `nas` follows configuration order. Losing connectivity to one network must never silently redirect that name to another.
- **Existing LAN devices stay reachable.** A remote subnet that overlaps a local LAN must leave local addresses alone. Polynet maps the overlapping part of the remote range on this computer.
- **Networks have independent lifecycles.** Pausing one network releases its addresses without logging out. Closing the desktop app leaves the background service and active networks running.
- **The user controls inbound access.** By default, peers can reply to connections initiated here. Each network has its own switch for new inbound connections.

## Boundaries

The upstream libraries implement their respective protocols, encryption, NAT traversal and relays. Polynet runs on the client. It neither hosts a control server nor bridges one network to another.

The first release targets IPv4 access to devices and advertised subnets. Internet exit nodes, IPv6 and general-purpose proxying are outside that scope. Existing proxy software can run alongside Polynet. See [proxy setup](proxy.md) for tested configurations.

## Platforms

macOS and Windows ship together with a background service, CLI and desktop app (ADR-005). A Linux port, if developed, will be headless (ADR-006). Mobile clients depend on separate feasibility tests.

See the [roadmap](roadmap.md) for platform requirements, test coverage and release plans, or the [user guide](guide.md) for setup.
