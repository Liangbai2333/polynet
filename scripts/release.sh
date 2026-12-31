#!/bin/bash
# Builds the files of a release into dist/, from the commit with its tag, on a Mac:
#
#   Polynet-0.1.0.dmg                       the Mac app
#   Polynet-0.1.0-windows-{x64,arm64}.exe   the installers for Windows
#   polynet-0.1.0-macos-arm64.tar.gz        only the command line program
#   appcast.xml                             the newest version, for the apps
#   SHA256SUMS
#
# and polynet.rb, the formula for Homebrew, which is not a part of the release. With
# --draft, it also makes a draft of the release on GitHub, for which the tag has to
# be there. A person publishes the draft. Versions 0.0.x are prereleases there, which
# the apps do not offer as updates (docs/decisions.md ADR-048).
#
# The keys are in the keychain of whoever makes the releases, and macOS asks for its
# password twice: for the signature of the service (docs/decisions.md ADR-041) and
# for that of the app. Choose "Allow", not "Always Allow". The public parts are in
# scripts/release-keys. A key is made with
#
#   go run ./internal/update/sign new keychain:polynet-service   (or polynet-app)
#
# For a trial with other keys, set POLYNET_SERVICE_KEY and POLYNET_APP_KEY.
set -euo pipefail
cd "$(dirname "$0")/.."

fail() {
	echo "release: $1" >&2
	exit 1
}
step() { printf '\n== %s\n' "$1"; }

draft=
case ${1-} in
"") ;;
--draft) draft=yes ;;
*) fail "usage: scripts/release.sh [--draft]" ;;
esac

# What is missing should be known before anything is built.
[ "$(uname -sm)" = "Darwin arm64" ] || fail "this needs a Mac with Apple silicon"
for tool in xcodebuild makensis hdiutil mise; do
	command -v "$tool" >/dev/null || fail "$tool is not installed"
done
tag=$(git describe --tags --exact-match --match 'v*' 2>/dev/null) || fail "the current commit has no version tag, like v0.1.0"
version=${tag#v}
[[ $version =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || fail "$tag is not a version like v0.1.0"
[ -z "$(git status --porcelain)" ] || fail "there are changes or files that are not committed"
repository=Liangbai2333/polynet
if [ -n "$draft" ]; then
	notes=$(awk -v version="$version" '/^## / { found = $2 == version; next } found' CHANGELOG.md)
	[ -n "${notes//[[:space:]]/}" ] || fail "CHANGELOG.md says nothing about $version"
	command -v gh >/dev/null || fail "gh is not installed"
	remote=$(gh api "repos/$repository/commits/$tag" --jq .sha) || fail "$tag is not on GitHub"
	[ "$remote" = "$(git rev-parse HEAD)" ] || fail "$tag on GitHub is another commit"
fi

sign() { go run ./internal/update/sign "$@"; }
service_key=${POLYNET_SERVICE_KEY-keychain:polynet-service}
app_key=${POLYNET_APP_KEY-keychain:polynet-app}
app_public=$(sign public "$app_key")
if [ -z "${POLYNET_SERVICE_KEY-}${POLYNET_APP_KEY-}" ]; then
	# With other keys, nobody who has Polynet could update it.
	diff <(echo "service $(sign public "$service_key")"; echo "app $app_public") scripts/release-keys ||
		fail "the keys in the keychain are not those in scripts/release-keys"
fi

rm -rf dist
mkdir dist
out=$PWD/dist
# In a clone, so that nothing of earlier builds gets into it.
work=$(mktemp -d /tmp/polynet-release.XXXXXX) # libraries put this path into the app
trap 'rm -rf "$work"' EXIT
git clone -q --no-hardlinks . "$work/polynet"
export MISE_TRUSTED_CONFIG_PATHS=$work/polynet
unset POLYNET_SIGNING_KEY POLYNET_VERSION POLYNET_UPDATE_KEY
cd "$work/polynet"

step "The Mac app"
(cd apps/macos && POLYNET_SIGNING_KEY=$service_key POLYNET_VERSION=$version POLYNET_UPDATE_KEY=$app_public mise run release)
app=apps/macos/.build/xcode/Build/Products/Release/Polynet.app
polynet=apps/macos/.build/polynet
built=$(go version -m "$polynet" | awk '$1 == "mod" { print $3 }')
[ "$built" = "$tag" ] || fail "the program says that it is $built"
[ "$(plutil -extract CFBundleShortVersionString raw "$app/Contents/Info.plist")" = "$version" ] || fail "the app has another version"

image=$work/image
mkdir "$image"
ditto "$app" "$image/Polynet.app"
ln -s /Applications "$image/Applications"
cp apps/macos/dmg/DS_Store "$image/.DS_Store"
hdiutil create -quiet -volname Polynet -srcfolder "$image" -fs APFS -format ULFO "$out/Polynet-$version.dmg"

step "The command line program"
name=polynet-$version-macos-arm64
mkdir "$work/$name"
cp "$polynet" "$polynet.sig" LICENSE "$work/$name/"
cp licenses/polynet.txt "$work/$name/Licenses.txt"
tar --uid 0 --gid 0 --uname root --gname wheel -C "$work" -czf "$out/$name.tar.gz" "$name"

step "The installers for Windows"
(cd apps/desktop && mise run app)
cp "apps/desktop/dist/polynet-setup-$tag-amd64.exe" "$out/Polynet-$version-windows-x64.exe"
cp "apps/desktop/dist/polynet-setup-$tag-arm64.exe" "$out/Polynet-$version-windows-arm64.exe"

# Only now is the source of all of it here.
step "The licenses"
python3 -B scripts/licenses.py --check

step "The feed"
sign feed "$app_key" apps/macos/.build/xcode/SourcePackages/artifacts/sparkle/Sparkle/bin/sign_update \
	"$version" "$out/Polynet-$version.dmg" "$out/appcast.xml"

cd "$out"
shasum -a 256 -- *.dmg *.exe *.tar.gz appcast.xml >SHA256SUMS
sum=$(awk -v name="$name.tar.gz" '$2 == name { print $1 }' SHA256SUMS)
cat >polynet.rb <<EOF
class Polynet < Formula
  desc "Join several Tailscale and EasyTier networks at the same time"
  homepage "https://github.com/$repository"
  url "https://github.com/$repository/releases/download/$tag/$name.tar.gz"
  sha256 "$sum"
  license "MIT"

  depends_on arch: :arm64
  depends_on :macos

  def install
    bin.install "polynet"
    prefix.install "Licenses.txt"
    generate_completions_from_executable(bin/"polynet", "completion")
  end

  def caveats
    <<~EOS
      To start the daemon, now and at every boot, and also after each upgrade:
        sudo polynet install
      Before you uninstall this formula:
        sudo polynet uninstall
    EOS
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/polynet version")
  end
end
EOF
ls -l

if [ -n "$draft" ]; then
	step "The draft on GitHub"
	prerelease=false
	case $version in 0.0.*) prerelease=true ;; esac
	gh release create "$tag" --repo "$repository" --draft --prerelease=$prerelease --verify-tag \
		--title "Polynet $version" --notes "$notes"
	# One at a time, because GitHub gives up on slow uploads.
	for file in *.dmg *.exe *.tar.gz appcast.xml SHA256SUMS; do
		for attempt in 1 2 3; do
			gh release upload "$tag" "$file" --repo "$repository" --clobber && continue 2
		done
		fail "$file is not in the draft; upload it from dist/ with: gh release upload $tag $file --clobber"
	done
fi
