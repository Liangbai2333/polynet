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
