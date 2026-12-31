# Using Polynet with mihomo or sing-box

English · [简体中文](proxy.zh-CN.md)

**TUN mode alone usually needs no changes.** Polynet installs more specific routes for remote devices and subnets. Other traffic continues to follow your proxy rules.

| Symptom | Action |
| --- | --- |
| A browser or terminal returns a 502 or times out with the system proxy or `http_proxy` enabled | [Bypass the proxy port](#system-and-terminal-proxies) |
| `ping db.home` works but `dig` or another program can't resolve the same name | [Forward queries for your network domains](#forwarding-dns-queries) |
| `polynet status` reports a fake IP for a control server or node | [Exclude the server hostname](#server-hostnames-with-fake-ips) |

The examples use a tailnet named `home` and an EasyTier network named `lab` (`10.144.144.0/24`). Substitute your own names and address ranges.

> [!NOTE]
> These settings have been tested on macOS only. Windows proxy compatibility is unverified. The Windows DNS listener uses `127.53.0.1:53`. The macOS default is `127.0.0.1:15353`.

## System and terminal proxies

With the system proxy enabled, a browser hands its request to a local port such as `127.0.0.1:7890`. The proxy then opens the connection to `db.home`. In TUN mode, the proxy typically binds to the physical interface, so even a `DIRECT` rule can send that connection over Wi-Fi or Ethernet, bypassing Polynet.

### System proxy

Add these entries to the proxy client's bypass list. Some clients call it **Ignored hosts**.

```text
*.home, *.lab, 100.64.0.0/10, 10.144.144.0/24
```

You can also edit **System Settings → Network → Active connection → Details → Proxies → Bypass proxy settings for these hosts & domains**. If the list resets whenever you enable the system proxy, configure it in the proxy client instead.

### Terminal

If you set `http_proxy` or `https_proxy`, set `no_proxy` as well. Keep any existing entries. Domain suffixes here begin with a dot.

```sh
export no_proxy=.home,.lab,100.64.0.0/10,10.144.144.0/24
```

This works with `curl`. Use hostnames with programs that don't support CIDR ranges in `no_proxy`.

`100.64.0.0/10` covers Tailscale device addresses. If you connect directly to remote subnets or Polynet's mapped `198.19` addresses, add those ranges to the bypass list too.

## Forwarding DNS queries

Polynet registers DNS suffixes such as `home` and `lab` with the system resolver. Applications that use it already know where to send those queries.

Programs such as `dig` and `nslookup` contact DNS servers directly. A proxy in TUN mode can intercept these queries and return a fake IP or a “no such name” error. Forward queries for your network domains to Polynet's DNS server.

Check the `DNS server` line in `polynet status` first. If port 15353 was busy, substitute the actual port in the examples below.

### mihomo

Merge these entries into your existing `dns` settings, keeping any rules you already have.

```yaml
dns:
  fake-ip-filter:
    - "+.home"
    - "+.lab"
  nameserver-policy:
    "+.home,+.lab": "127.0.0.1:15353"
```

### sing-box

For sing-box 1.12 and later, add a DNS server and place the domain rule **before** the rule that assigns fake IPs.

```json
{
  "dns": {
    "servers": [
      { "type": "udp", "tag": "polynet", "server": "127.0.0.1", "server_port": 15353 }
    ],
    "rules": [
      { "domain_suffix": ["home", "lab"], "server": "polynet" }
    ]
  }
}
```

For full MagicDNS names such as `db.tail1234.ts.net`, include your own suffix `tail1234.ts.net`. Forwarding all of `ts.net` would capture queries for unrelated tailnets.

These domains now depend on Polynet's DNS service. The proxy can't resolve them while the service is stopped.

## Server hostnames with fake IPs

A proxy in fake IP mode assigns temporary addresses to hostnames, often from `198.18.0.0/16`. When a tailnet control server or EasyTier node gets one, Polynet can usually reach it through the proxy.

If the connection fails, find the affected hostname in `polynet status`.

- **mihomo** — Add the hostname to `dns.fake-ip-filter`.
- **sing-box** — Add a rule that sends the hostname to a regular DNS server before the fake IP rule.

If there's no proxy on your computer, check whether the router uses fake IPs. Add the exception there if it does.

### A self-hosted DERP relay fails even though the network is connected

When a DERP entry specifies only a hostname, a fake IP can prevent relaying without producing a warning in the network status. Exclude the relay hostname or set `ipv4` in its DERP entry.

## Traffic paths and address pools

On macOS, Polynet normally sends encrypted traffic over the physical interface to establish direct connections. Server connections through the proxy are the exception described above. Toggling the proxy leaves Polynet networks connected.

Polynet's default pool for mapped addresses is `198.19.0.0/18`. The mihomo default, `198.18.0.0/16`, leaves it clear. Some sing-box examples specify `198.18.0.0/15`, which includes the Polynet pool and triggers a warning in the log. Collisions are uncommon because sing-box starts at the beginning of the range. Set its pool to `198.18.0.0/16` to avoid the overlap entirely.

## Test coverage

The examples were tested in December 2026 in a macOS 26 VM with mihomo 1.19.36 and sing-box 1.14.11, both in TUN mode with fake IPs enabled. Surge, graphical clients such as Clash Verge, other proxies and enterprise VPN clients remain untested.
