# Changelog

This file lists the changes that users of Polynet notice. Entries for the next version go into a section named `Unreleased` at the top. A release renames that section to its version, and the section becomes the release notes on GitHub.

## 0.1.0

The first release. Polynet joins several Tailscale and EasyTier networks at the same time and handles routing and DNS for all of them.

- Desktop apps for macOS 26 or later on Apple silicon and for Windows 11 on x64 and ARM64, in English and Simplified Chinese
- The `polynet` command line program, included with both apps
- Every device gets a name such as `nas.home`, even if two networks use the same addresses
- Access to LANs behind devices, inbound access per network, and pausing single networks
- The apps can look for new versions once a day if you allow it

This is an early version. The builds are not signed with certificates from Apple or Microsoft, so both systems warn before the first launch. See [the first launch of a downloaded build](https://github.com/Liangbai2333/polynet/blob/main/docs/getting-started.md#first-launch-of-a-downloaded-build).

IPv6 inside the networks and exit nodes are not supported yet.

## 0.0.1

A trial build for testers, before the first release.

> [!WARNING]
> Polynet runs a background service with system privileges and changes the routes and DNS settings of the computer. The Windows version has not been tested on a physical x64 PC, and its permissions have not been reviewed independently. Do not install this build on a computer that you depend on.

| Computer | File |
| --- | --- |
| Mac with Apple silicon, macOS 26 or later | `Polynet-0.0.1.dmg` |
| Windows 11 on Intel or AMD | `Polynet-0.0.1-windows-x64.exe` |
| Windows 11 on ARM | `Polynet-0.0.1-windows-arm64.exe` |

- Quit Tailscale, tailmux or EasyTier before you connect.
- Both systems warn before the first launch, because the builds have no certificates from Apple or Microsoft. See [the first launch of a downloaded build](https://github.com/Liangbai2333/polynet/blob/main/docs/getting-started.md#first-launch-of-a-downloaded-build) ([简体中文](https://github.com/Liangbai2333/polynet/blob/main/docs/getting-started.zh-CN.md#下载版的首次启动)).
- **Check for Updates…** reports an error until 0.1.0 is released. If you allow the automatic check, the app offers 0.1.0 once it is available.

Reports about installation, about reaching devices by name, and about recovery after a change of Wi-Fi, sleep or a restart help the most. Please [open an issue](https://github.com/Liangbai2333/polynet/issues/new/choose), and remove device names and addresses first.
