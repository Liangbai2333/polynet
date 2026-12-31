#!/bin/sh
# Builds polynet like a release: scripts/build.sh OUTPUT [unsigned]. It is for this computer,
# or for the one in GOOS and GOARCH. For Windows, OUTPUT has to end in .exe.
#
# With POLYNET_SIGNING_KEY, the path of a key from "go run ./internal/update/sign
# new", an installed service that was built with the same key takes this version
# without a password (docs/decisions.md ADR-041). The signature is OUTPUT.sig.
# That needs everything to be committed. With "unsigned", the program knows the key,
# but the caller signs it, after a last change to the file.
set -eu
output=$1
root=$(cd "$(dirname "$0")/.." && pwd)
case $output in /*) ;; *) output=$PWD/$output ;; esac
cd "$root"

# The signing tool runs on this computer, whichever one the program is for.
sign() { env -u GOOS -u GOARCH go run ./internal/update/sign "$@"; }

flags="-s -w"
if [ -n "${POLYNET_SIGNING_KEY-}" ]; then
	public=$(sign public "$POLYNET_SIGNING_KEY")
	flags="$flags -X github.com/liangbai2333/polynet/internal/update.publicKey=$public"
fi
rm -f "$output.sig"
# Without Tailscale's web interface and event bus page, which tsnet would compile
# in with a font and JavaScript libraries, although Polynet serves neither.
# scripts/licenses.py reads this line.
tags=ts_omit_webclient,ts_omit_debugeventbus
CGO_ENABLED=0 go build -trimpath -tags="$tags" -ldflags="$flags" -o "$output" ./cmd/polynet
if [ -n "${POLYNET_SIGNING_KEY-}" ] && [ "${2-}" != unsigned ]; then
	sign program "$POLYNET_SIGNING_KEY" "$output" "$output.sig"
fi
