# Polynet user guide

English · [简体中文](guide.zh-CN.md)

[Getting started](getting-started.md) · [CLI](cli.md) · [Address conflicts](#overlapping-addresses) · [Configuration](#configuration-file) · [Troubleshooting](#troubleshooting)

## Reach devices by name

If `home` and `lab` each have a device called `nas`, use a full name to select one explicitly.

```sh
ssh nas.home
ssh nas.lab
polynet resolve nas
```

The last command shows which device `nas` selects. The first network in configuration order with a matching device wins. If that network is `home` and it loses connectivity, `ssh nas` won't silently switch to `nas.lab`.

- Tailnets retain full MagicDNS names such as `nas.tail1234.ts.net` and internal domains configured through split DNS.
- EasyTier names come from member hostnames. If several members share a hostname, check `polynet status` for their assigned names.
- Use full names such as `nas.home` on untrusted Wi-Fi. When you open `http://nas`, a browser may also ask the local network to resolve the short name.

### Pause and resume

Run `polynet pause home` to disconnect and `polynet resume home` to reconnect. Polynet keeps your login and settings. A pause survives a restart.

**Pausing releases short names, addresses and subnets.** In the example above, `nas` may now resolve to `nas.lab`. The full name `nas.home` stays reserved and remains unreachable until you resume `home`. Resume a paused tailnet before logging out.

## Overlapping addresses

Suppose two networks each have a device at `10.0.0.5`. To see both destinations, run this command.

```sh
polynet resolve 10.0.0.5
```

`ADDRESS` is the device's original IP. `LOCAL ADDRESS` is the IP to use on this computer. The first configured network keeps the original address. The other device typically gets a local address beginning with `198.19`. Full names such as `nas.home` resolve to the appropriate local address automatically.

Your local LAN always takes priority. If a remote device shares your printer's address, the IP still reaches the printer. Among remote networks, configuration order determines priority, so put the networks you trust first.

## Allow inbound connections

By default, remote devices can reply to your connections. To let them initiate connections, enable inbound access on their network. For example, to SSH into this computer from a phone on `home`, run the following command.

```sh
polynet inbound home on
```

The setting applies to the entire network. You can't select individual devices or ports. Tailscale still enforces tailnet access rules. **Polynet has no per-member access controls for EasyTier. Enabling inbound access lets every member attempt to connect to services listening on this computer's network interfaces.**

Run `polynet inbound home off` to block new connections. Existing connections can continue. If a connection fails with inbound access enabled, check the firewall and the service's listening address. A service bound only to `127.0.0.1` is reachable only from this computer.

## Remote subnets

Polynet accepts subnet routes advertised by Tailscale subnet routers and EasyTier members by default. For access to individual devices only, pass `--accept-routes=false` when adding the network or set `acceptRoutes` to `false` in its backend configuration.

Any EasyTier member can advertise subnets without approval. By default Polynet accepts ranges within the network's own prefix and the private ranges `10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`. Other ranges appear in `polynet status` but remain inactive. To allow a specific prefix, add it to `publicRoutes`.

## Configuration file

On macOS, open `/Library/Application Support/Polynet/config.json` with administrator privileges. Both the app and CLI update this file, which supports comments. In this example, `home` allows inbound access and `lab` uses the default.

```jsonc
{
  "networks": [
    {
      "name": "home",
      "inbound": true,
      "paused": false,
      "tailscale": {
        "hostname": "my-mac",
        "controlUrl": ""
      }
    },
    {
      "name": "lab",
      "easytier": {
        "networkName": "my-lab",
        "networkSecret": "…",
        "peers": ["tcp://node.example.com:11010"],
        "ipv4": "10.144.144.5/24"
      }
    }
  ]
}
```

After a manual edit, run `polynet reload`. If validation fails, the command identifies the affected field and the service keeps the previous configuration. See the [configuration reference](architecture.md#configuration-and-state-files) for every field, default and validation rule.

### File locations

| Item | macOS | Windows |
| --- | --- | --- |
| Elevated access | `sudo` | Run the terminal or editor as administrator |
| Configuration | `/Library/Application Support/Polynet/config.json` | `C:\ProgramData\Polynet\config.json` |
| Logs | `/Library/Logs/Polynet` | `C:\ProgramData\Polynet\logs` |
| App crash reports | Crash Reports in Console | `%AppData%\Polynet\logs\crash.log` |
| Service | `/Library/PrivilegedHelperTools/polynet` | `C:\Program Files\Polynet` |

## Troubleshooting

### Why didn't the service start?

Follow the installation or startup command in the CLI error. If the configuration is invalid, correct the reported field. Polynet continues by itself within a few seconds. On a Mac, also check that polynet is enabled in **System Settings → General → Login Items & Extensions**. Turning it off there stops the service immediately and keeps it from starting after a reboot.

### Why does the IP work but the name fail?

Check the mapping with `polynet resolve nas.home`, then test system resolution with `ping nas.home`. On a Mac, `host`, `nslookup` and `dig` bypass the system's split DNS routing. If the browser uses a custom Secure DNS provider, try the system resolver. For proxy-specific settings, see [proxy setup](proxy.md).

### What if both the name and the IP fail?

Run `polynet status` and find the network and device.

| Symptom | Next step |
| --- | --- |
| `NEEDS_LOGIN` | Run `polynet login <network>`. |
| Any other state besides `CONNECTED` | Read the diagnostic under the network. |
| Connected network, offline device | Check that the remote device is awake and connected to the network. |
| Network flow logs required | The tailnet's logging policy conflicts with Polynet's current defaults. |
| Device online but unreachable | Check the service's listening address, the firewall and tailnet access rules for the new device. |

### Windows troubleshooting

- If inbound access is enabled but an app remains unreachable, check **Windows Security → Firewall & network protection → Allow an app through firewall**.
- If another program has exclusive use of port 53, `polynet status` identifies it. You can still connect by IP.
- To stop Polynet temporarily, run `polynet stop` in an elevated terminal. The service re-enables its virtual adapter if you disable it manually.

### Can I use a VPN at the same time?

On macOS, encrypted Tailscale and EasyTier traffic normally leaves through the physical interface, bypassing a full-tunnel VPN. On Windows, EasyTier does the same while Tailscale follows the VPN route. A VPN kill switch that blocks traffic outside the tunnel may prevent connections. This case remains untested.

### Do I need to reconnect after changing Wi-Fi or waking the computer?

The service reconnects automatically. Recovery in VM tests typically took a few seconds to twenty seconds. Overnight sleep and Wi-Fi changes on physical hardware remain on the [roadmap](roadmap.md).

### What data does Polynet send?

Polynet collects no telemetry and disables Tailscale log uploads by default. Each tailnet still communicates with its control server and relays. If you allow it, the desktop app downloads a small file from GitHub once a day to see whether there is a new version. The request contains no information about you or your networks.

### How do I report a problem?

[Open an issue](https://github.com/Liangbai2333/polynet/issues/new/choose). Report security vulnerabilities [privately](../SECURITY.md).

Include the output of `polynet version`, `polynet status` and `sudo polynet logs -n 500`. Redact device and network names, addresses and other private details first. After a service crash, the log includes the path to the crash report.

See the [glossary](README.md#glossary) for networking and configuration terms.
