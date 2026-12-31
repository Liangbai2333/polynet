# Security policy

## Reporting a vulnerability

Please don't open a public issue. Use [private vulnerability reporting](https://github.com/Liangbai2333/polynet/security/advisories/new) instead. Only the maintainers can see the report.

Include:

- The Polynet version (`polynet version`) and the operating system
- What an attacker can do, and what access they need to start with
- Steps to reproduce the problem

Remove network passwords, auth keys and login data from logs and configuration files before you attach them.

Polynet is a small project, so response times vary. Fixes ship as a new release, and the advisory is published afterwards with credit to the reporter unless they prefer otherwise.

## Supported versions

Only the latest release receives security fixes.

## Scope

[Security boundary](docs/architecture.md#security-boundary) lists what Polynet protects against and what it excludes. Reports about the following are especially useful:

- A local account without permission gaining administrator, root or SYSTEM rights through the background service, the installer or an update
- Such an account reading the configuration, the log or saved logins
- A peer on one network reaching another network or impersonating a device on it
- An update that Polynet accepts although it doesn't come from this project

Problems in Tailscale, EasyTier or Wintun themselves should go to those projects.
