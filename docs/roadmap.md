# Roadmap

The macOS and Windows apps, command-line tools and background services are implemented. The first public release will ship both platforms together (ADR-005). Windows still needs testing on physical hardware and an independent review of its permissions.

| Platform | Current coverage | Open questions |
| --- | --- | --- |
| macOS on Apple silicon | Tested on macOS 26 and 27. Daily use on one Mac since 2026-12-26 | First launch on a different Mac, Wi-Fi and hotspot changes, overnight sleep and reboot |
| Windows 11 | App, installer, service and CLI tested in a VM with test networks | Physical x64 hardware, live networks and Windows download warnings |

[Validation results](validation.md#platform-and-integration-tests) detail the environments and remaining gaps. The [first release](product.md) covers IPv4 devices and subnets. Exit nodes and IPv6 are outside its scope.

## Next

The priority is to verify the complete Windows experience on an x64 PC with a live tailnet and EasyTier network. That includes setup, simultaneous connections, switching Wi-Fi, sleep and recovery.

The project plans to distribute early builds without Apple Developer ID or Windows code-signing certificates. The decision of 2026-12-29 defers buying certificates until at least 1.0. The Mac app's ad hoc signature and the daemon's own update signature serve separate purposes.

## Before the public release

- Run the GitHub Actions workflow, which covers macOS, Linux and Windows on x64 and ARM64, for the first time, and create the Homebrew tap repository.
- Verify the [first-launch instructions](getting-started.md#first-launch-of-a-downloaded-build) with downloads on other machines. The documented prompts still need end-to-end testing.

### Before the Mac app is released

- Download the app in a browser on a Mac other than the build machine. Verify the Gatekeeper prompt and the **Open Anyway** workflow.
- Update an installed release to the next version from GitHub, on that same Mac (ADR-047).

### Before the Windows version is released

- Complete the [hardware tests](#next).
- Arrange an independent review of daemon access, filesystem permissions, installation and updates. This review is still outstanding.
- Verify SmartScreen and the **Unknown publisher** elevation prompt. Smart App Control may block the unsigned installer entirely.

## Whether to upload Tailscale logs

Polynet currently sets `tailscale.Options.UploadLogs` to `false`. Upstream tsnet normally sends diagnostic logs to `log.tailscale.com`. The release default remains open.

This choice affects every tailnet in the process. A Headscale control server can also disable logging at runtime. A company tailnet that requires network flow logs may then refuse to connect, even if a different network triggered the change. See the [logging policy](architecture.md#tailscale-logging).

## Not done yet

### Desktop apps

- **Mac uninstall.** Dragging the app to the Trash leaves the service running. Automatic cleanup would need to distinguish a deletion from a rename, a move or an update. Only an app-installed service should remove itself, preserving networks and logins.
- **Additional Mac accounts.** A new standard account sees the command that an administrator has to run in Terminal. A proposed **Enter Administrator Password…** action would grant access directly from the app through a narrowly scoped privileged command.
- **macOS 15.** The app has yet to run on it. An earlier reproduction failed to load a bundled Swift library because of library validation, which the app now disables (ADR-047).
- **Mac appearance.** Remaining work includes a blinking menu bar indicator while connecting and dark and tinted app icon variants in Icon Composer.

### Apple signing and notarization

These changes depend on obtaining a Developer ID certificate.

- Enable the hardened runtime for the bundled `polynet` executable. EasyTier generates machine code at runtime, so the build needs an appropriate entitlement and another compatibility test before notarization.
- Remove the entitlement that disables library validation (ADR-047). With a Developer ID signature, the app and Sparkle share a team identifier.
- Check the signer as well as the SHA-256 digest during installation. An older executable can still have a valid signature. In `apps/macos/mise.toml`, sign the executable first, compute its digest, then produce the Polynet update signature (ADR-041).

## Later platforms

Work on the following platforms has yet to begin.

| Platform | Direction | First question to resolve |
| --- | --- | --- |
| Android | Embed the Go core in a Jetpack Compose app using `VpnService`. Android allows one active VPN. | Can EasyTier sustain acceptable throughput and stay connected in the background on a physical device? |
| iOS | Run the core inside a Network Extension and share SwiftUI components with macOS. Each platform keeps its own layouts and IPC transport. | Can the core fit the extension's memory budget and run EasyTier fast enough without runtime code generation? |
| Linux | A headless client if the project proceeds (ADR-006). A GUI would require revisiting that decision. | Whether to develop the port and when to start remain open. |

Android is a candidate for the first mobile feasibility study. On iOS, wazero may have to interpret EasyTier's WebAssembly. The app would communicate through the Network Extension message channel in place of the Mac's Unix socket. Both mobile platforms need their own permission and installation flows.
