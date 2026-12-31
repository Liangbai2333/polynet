# Getting started

English · [简体中文](getting-started.zh-CN.md)

[Mac](#mac) · [Windows](#windows) · [CLI only](cli.md#installation) · [Update and uninstall](#update-and-uninstall)

Build from source until the first release. If you're replacing another client, read the [migration notes](#moving-from-another-client) first.

| Platform | Requirements and test coverage |
| --- | --- |
| macOS | Apple silicon. Tested on macOS 26 and 27. Earlier versions are untested and the app may fail to launch on macOS 15. |
| Windows | Windows 11 on x64 or ARM64. Tested only in a VM with test networks. |

Linux, IPv6 and exit nodes are currently unsupported. The configuration format may change before release.

## Mac

Install Xcode (tested with 27) and [mise](https://mise.jdx.dev). mise installs the project's Go toolchain.

```sh
git clone https://github.com/liangbai2333/polynet.git
cd polynet/apps/macos
mise install
mise run release
cp -R .build/xcode/Build/Products/Release/Polynet.app /Applications/
open /Applications/Polynet.app
```

## Windows

Clone the [Polynet repository](https://github.com/liangbai2333/polynet). On macOS or Linux, install [mise](https://mise.jdx.dev) and `makensis` from NSIS (`brew install makensis` on macOS). Run these commands from the repository root.

```sh
mise install
cd apps/desktop
mise run app
```

In `apps/desktop/dist/`, choose `amd64` for Intel or AMD processors and `arm64` for ARM. Transfer the installer to the Windows PC, run it and open Polynet from the Start menu.

For a standard account, an administrator must approve installation and run `polynet install --operator <username>` in **Terminal (Admin)**.

## Add your first network

Click **Join Network…** and choose a **Local name**. If you enter `home`, a device named `nas` becomes `nas.home` on this computer. Public domain suffixes such as `com` and `work` are reserved.

- **Tailscale** — Click **Continue to Login** and authorize the device in your browser. For Headscale, enter your control server URL first.
- **EasyTier** — Enter the existing network name and password, at least one node address and your computer's IP address with its prefix length.

On a Mac, the first connection prompts for an administrator password to install the background service. The Windows installer already includes the service. Once connected, open **Devices** to see the full names you can use.

For example, if Devices lists `nas.home` and that host runs SSH, try `ssh nas.home`. The service reconnects at startup. To add another network, choose a different local name.

[Names and overlapping addresses](guide.md#reach-devices-by-name) · [CLI](cli.md) · [Troubleshooting](guide.md#troubleshooting)

## Moving from another client

Sign in to each tailnet again. Polynet registers a new device with a different IP address. Its name may have a `-1` suffix if the old name is still in use. Transfer any device-specific access rules, subnets and fixed addresses in the admin console.

Stop clients that would compete for the same routes before connecting.

- **Tailscale** — Quit the official client from the menu bar and turn off **Launch at login**.
- **tailmux** — Check that the service has stopped after quitting the menu bar app. Its sample name `work` is a public suffix. Try `office-net` instead.
- **EasyTier** — Stop `easytier-core` for the same network. Reuse its nodes, network name and password, and supply the previous address with `--ipv4`.

Keep the old client installed until you've verified the new setup. You can switch back on a Mac by running `sudo polynet stop` and reopening the old client. Once you're satisfied, uninstall it and remove the old device from the tailnet admin console.

## First launch of a downloaded build

Download Polynet only from [GitHub Releases](https://github.com/Liangbai2333/polynet/releases). The prompts below were recorded with version 0.0.1 on macOS 26.5 and Windows 11 in virtual machines. They may look different on your computer.

### macOS download

1. Drag Polynet into Applications and open it.
2. Early builds lack an Apple Developer ID signature. If macOS can't verify the app, click **Done**.
3. After confirming the download source, go to **System Settings → Privacy & Security**, find Polynet and click **Open Anyway**. Confirm with **Open Anyway** again and enter an administrator password.

**Open Anyway** is available for about an hour. If it's missing, try opening Polynet again.

### Windows download

1. Choose the installer with `x64` in its name for Intel or AMD processors, or `arm64` for ARM. Double-click it.
2. The installer is unsigned, so Windows warns about it. Verify the download source before you continue.
   - If Microsoft Edge says that the file **isn't commonly downloaded**, point to it in the list of downloads and choose **… → Keep**. Then open the arrow beside **Delete** and choose **Keep anyway**.
   - If you see **Windows protected your PC**, choose **More info → Run anyway**.
3. Approve the administrator prompt, click **Install**, then open Polynet from the Start menu.

Smart App Control may block installation entirely.

## Update and uninstall

Updates preserve settings and logins. Expect a brief interruption while networks reconnect. EasyTier can take more than ten seconds. If an updated Mac service fails to start within 30 seconds, Polynet restores the previous binary and configuration.

Downloaded builds ask once whether to check GitHub for a new version every day. You can change this under **Check for Updates Automatically** or check yourself with **Check for Updates…**, in the Polynet menu on a Mac and in the menu of the taskbar icon on Windows. Builds from source don't check.

**Mac** — Click **Update** when Polynet announces a new version. The app installs it, reopens and updates the service. This requires the app to be in Applications. To update by hand, quit Polynet, replace the app and reopen it. macOS may then ask you to confirm the download again. If prompted, click **Update…** to update the service. For local builds, you can [sign service updates](cli.md#sign-your-own-mac-builds).

To uninstall, choose **Polynet → Uninstall…** before deleting the app.

> [!IMPORTANT]
> Dragging the app to the Trash leaves the service running. If you've already deleted the app, run `sudo polynet uninstall`. Adding `--purge` also deletes settings, logins and logs.

**Windows** — Click **Download…** when Polynet announces a new version, then run the new installer. Windows may repeat its signature warning for each downloaded version. To downgrade, uninstall before running an older installer.

**Uninstall** from **Settings → Apps → Installed apps**. Data stays on disk unless you select **Also delete all networks, settings and logins**.

## Security and privacy

The background service needs system privileges to create a virtual interface and configure routes and DNS. The desktop app runs as your regular user.

- Administrators and authorized accounts can manage networks. Other local users can reach connected networks but can't read the configuration or logs.
- Passwords and login state stay on this computer. Only the system and administrators can read the files. Polynet adds no encryption at rest. The data directory is `/Library/Application Support/Polynet` on macOS and `C:\ProgramData\Polynet` on Windows.
- Polynet collects no telemetry and disables Tailscale log uploads by default. Each tailnet still communicates with its control server and relays. If you allow it, the desktop app checks GitHub for a new version once a day.
