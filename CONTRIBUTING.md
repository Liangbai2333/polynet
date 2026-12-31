# Contributing to Polynet

Bug reports and pull requests are welcome. For a larger change, please [open an issue](https://github.com/Liangbai2333/polynet/issues/new/choose) first, so that the approach can be discussed before you write the code. Report vulnerabilities [privately](SECURITY.md).

## Development

[mise](https://mise.jdx.dev) installs the pinned tool versions. The checks also need Python 3.

```sh
mise install
mise run check
```

`mise run check` covers the Go code and the Windows app and runs on macOS and Linux. For the Mac app, run `mise run test` in `apps/macos`, which requires Xcode.

Ordinary tests need no privileges and leave the network settings alone. Tests with the build tag `systest` change routes and DNS settings. Run them only in a disposable virtual machine.

The [architecture](docs/architecture.md) describes the code layout, and the [decision records](docs/decisions.md) explain the design.

## Commit messages

Commit messages are in English and follow [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/).

```text
fix(macos): keep the bundled licenses read-only

A text editor could change the file and break the signature of the app.
```

| Type | Use |
| --- | --- |
| `feat` | A new feature |
| `fix` | A bug fix |
| `perf` | Better performance |
| `refactor` | A code change that neither fixes a bug nor adds a feature |
| `test` | Only tests |
| `docs` | Only documentation |
| `build` | Build scripts, packaging or dependencies |
| `ci` | GitHub Actions |
| `chore` | Anything else |

- The scope is optional and names the affected part, such as `macos`, `windows`, `cli`, `daemon`, `dns`, `tailscale` or `easytier`.
- Write the subject in the imperative, in lower case and without a period. Keep the first line within 72 characters.
- Explain the reason in the body if the change does not make it obvious.
- Mark an incompatible change with `!`, as in `feat(cli)!: …`, and describe in the body what users have to do.
- Each commit makes one change, together with its tests and documentation.

## Pull requests

1. Create a branch from `main`.
2. Add tests for new behavior. For a bug fix, add a test that fails without the fix.
3. If users will notice the change, add a line under `Unreleased` in [CHANGELOG.md](CHANGELOG.md). Describe what is different for them, not how the code changed.
4. Run the checks above.
5. Open a pull request. Its title follows the same format as a commit message.

Pull requests are squashed into a single commit on `main`, with the title as the first line. `main` has to build and pass all checks at any time.

Do not include real tailnet names, device names, public IP addresses, credentials or other private data in code, tests, logs or screenshots.

By contributing, you agree that your contribution is available under the [MIT license](LICENSE).
