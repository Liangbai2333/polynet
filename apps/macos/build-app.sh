#!/bin/sh
# build-app.sh CONFIGURATION: builds Polynet.app with the polynet from
# "mise run polynet".
#
# An app for the public is updated from the releases on GitHub. It takes both of
# these; without them, the app knows nothing of updates:
#
#   POLYNET_VERSION     its version, such as 0.1.0
#   POLYNET_UPDATE_KEY  the public key that its updates are signed with (Ed25519,
#                       in Base64)
set -eu
cd "$(dirname "$0")"

fail() {
	echo "error: $1" >&2
	exit 1
}

configuration=$1
version=${POLYNET_VERSION-}
key=${POLYNET_UPDATE_KEY-}
set --
if [ -n "$version$key" ]; then
	[ -n "$version" ] || fail "POLYNET_UPDATE_KEY is set, but POLYNET_VERSION is not"
	[ -n "$key" ] || fail "POLYNET_VERSION is set, but POLYNET_UPDATE_KEY is not"
	number='(0|[1-9][0-9]{0,8})'
	case $version in *[!0-9.]*) false ;; esac && echo "$version" | grep -Eqx "$number\.$number\.$number" ||
		fail "POLYNET_VERSION is \"$version\", and not three numbers like 0.1.0"
	case $key in *[!A-Za-z0-9+/=]*) false ;; esac && [ "$(echo "$key" | base64 -d 2>/dev/null | wc -c)" -eq 32 ] ||
		fail "POLYNET_UPDATE_KEY is not a public key: that is 32 bytes in Base64"
	# As settings of the build, so that Xcode knows when they change.
	set -- MARKETING_VERSION="$version" CURRENT_PROJECT_VERSION="$version" POLYNET_UPDATE_KEY="$key"
fi

# Sparkle is public. Without the option, Xcode looks for a password for GitHub in
# the keychain, and the system then asks whether it may.
exec xcodebuild -packageAuthorizationProvider netrc -project Polynet.xcodeproj -scheme Polynet -configuration "$configuration" \
	-derivedDataPath .build/xcode "$@" build
