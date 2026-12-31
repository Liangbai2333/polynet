# Polynet CLI

English · [简体中文](cli.zh-CN.md)

The desktop setup includes `polynet` when it installs the background service. For a terminal-only setup, [install the CLI and service](#installation).

```sh
polynet status            # List networks and devices
polynet resolve nas       # Check which device the short name selects
polynet pause home        # Disconnect home
polynet resume home       # Reconnect
polynet logs -f           # Follow the service log
```

## Command reference

| Task | Command |
| --- | --- |
| List networks and devices | `polynet status` |
| List networks only | `polynet net list` |
| Add or remove a network | `polynet net add …`, `polynet net remove <network>` |
| Log in to or out of a tailnet | `polynet login <network>`, `polynet logout <network>` |
| Pause or resume a network | `polynet pause <network>`, `polynet resume <network>` |
| Check or change inbound access | `polynet inbound <network> [on\|off]` |
| Look up a name or IP address | `polynet resolve nas.home` |
| Read or follow the log | `polynet logs`, `polynet logs -f` |
| Reload the configuration | `polynet reload` |
| Stop or start the service | `sudo polynet stop`, `sudo polynet start` |
| Check CLI and service versions | `polynet version` |
| Generate a shell completion script | `polynet completion <shell>` |

Use `polynet <command> --help` for the full syntax. On Windows, run commands marked `sudo` in an elevated terminal and omit `sudo`.

## Add a network from the command line

Choose a local name such as `home`. Polynet uses it as the DNS suffix for devices on this network. Use 1–63 lowercase letters, digits or hyphens, with no leading or trailing hyphen. Public suffixes such as `com`, `app` and `work` and reserved names such as `local` are unavailable.

### Tailscale and Headscale

```sh
polynet net add home --type tailscale
polynet login home
```

Authorize the device in your browser. For Headscale, append `--control-url https://hs.example.com` to the first command, substituting your control server URL.

### EasyTier

Here `lab` is the local name and `my-lab` is the name shared by all members of the EasyTier network. Substitute your network name, node address and this computer's IP address. Repeat `--peer` to specify additional nodes.

```sh
polynet net add lab --type easytier \
  --network-name my-lab --secret-stdin \
  --peer tcp://node.example.com:11010 --ipv4 10.144.144.5/24
```

Enter the password at the prompt. It stays out of the terminal display and shell history. Scripts can supply it on standard input.

Run `polynet status`. Look for `CONNECTED` and the device names listed under the network.

### Network options

| Option | Purpose |
| --- | --- |
| `--hostname` | Set this computer's name on the network |
| `--accept-routes=false` | Ignore advertised subnets |
| `--public-route` | Allow an additional EasyTier address range. Repeat for multiple ranges |
| `polynet login home --no-browser` | Print the authorization URL without opening a browser |
| `polynet login home --auth-key-stdin` | Read a Tailscale auth key from standard input |

`pause` preserves settings and credentials, `logout` signs out of a tailnet and `net remove` deletes the network configuration. Resume a paused tailnet before removing it to avoid leaving a device entry in the admin console.

## Logs and scripts

`polynet logs` shows the last 200 entries by default. Use `-n` or `--lines` for up to 10,000 entries and `-f` or `--follow` to stream new ones. When the service is unavailable, reading the log file directly requires elevated privileges.

```sh
polynet status --json
polynet resolve nas.home --json
polynet logs -n 50 -f
```

`--json` uses protobuf JSON. The `install`, `uninstall`, `start` and `stop` commands emit one `ServiceResult` line on completion. See the [local API](architecture.md#local-api-and-command-line) for field definitions.

## Installation

### macOS

The CLI build requires [mise](https://mise.jdx.dev) and no Xcode. Run these commands from the repository root.

```sh
mise install
mise run build
sudo ./bin/polynet install
```

Administrators can run everyday commands without `sudo`. Installing, uninstalling, stopping and starting the service require elevation. To grant a standard account access, an administrator can run `sudo polynet install --operator <username>` even on an existing installation. Alternatively, add the username to `operators` in the configuration and run `polynet reload`.

To upgrade, run `sudo ./bin/polynet install` again with the new binary. You can omit `sudo` for upgrades with a trusted update signature. Downgrades require administrator privileges and `--allow-older`.

`sudo polynet uninstall` preserves settings, logins and logs. Add `--purge` only to delete those as well.

### Windows

PowerShell uses a backtick (`` ` ``) for line continuation. You can also enter each command on one line. To open an elevated shell, right-click Start and choose **Terminal (Admin)**.

For a CLI-only build, run `GOOS=windows GOARCH=amd64 scripts/build.sh polynet.exe` on macOS or Linux (use `arm64` for ARM). On Windows with Go and Git installed, run `go build -o polynet.exe ./cmd/polynet`. Run `.\polynet.exe install` in an elevated terminal to install or upgrade. Use `polynet uninstall` to remove the service. Adding `--purge` also deletes settings, logins and logs.

## Updates and rollback

### Sign your own Mac builds

The service verifies updates independently of the signatures macOS uses to identify app developers. You can skip signing and authenticate with an administrator password for each upgrade.

> [!WARNING]
> Any program with access to your private signing key can sign code that runs as root. Restrict access to the key file and never share or commit it.

Generate a key once from the repository root. Set `POLYNET_SIGNING_KEY` for each build. Signed builds require a clean working tree.

```sh
go run ./internal/update/sign new ~/.config/polynet/signing-key.pem
export POLYNET_SIGNING_KEY=~/.config/polynet/signing-key.pem
mise run build
```

For the desktop app, replace the last step with `mise run release` in `apps/macos`. The first install with a new key still requires an administrator password. If you lose the key, generate a replacement and authorize it at the next upgrade.

### Downgrade on macOS

Run `sudo <path-to-older-binary> install --allow-older`. The app bundles the binary at `Polynet.app/Contents/Helpers/polynet`. After a downgrade the app skips the version you rolled back from. You can still install it manually from the lower left of the window.

## Development mode

`polynet daemon` runs in the foreground. Use `--debug` for verbose logging. `--dev` selects separate development paths and an endpoint. An unprivileged development daemon can join networks and report status without forwarding packets. Client commands accept `--socket` to override the endpoint. Installed service commands reject `--dev` and `--socket`.

[Getting started](getting-started.md) · [Configuration](guide.md#configuration-file) · [Troubleshooting](guide.md#troubleshooting)
