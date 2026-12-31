#!/bin/sh
# Checks the app that "mise run release" has built.
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root/apps/macos/.build/xcode/Build/Products/Release/Polynet.app"

fail() {
	echo "error: $1" >&2
	exit 1
}

entitlements() { codesign -d --entitlements - --xml "$1" 2>/dev/null; }

codesign --verify --deep --strict .
cmp "$root/licenses/mac.txt" Contents/Resources/Licenses.txt

# Without it, other programs of the user could load their code into these, and
# nobody is asked for a password.
for code in . Contents/Helpers/Polynet.app; do
	codesign -dv "$code" 2>&1 | grep -q 'flags=.*runtime' || fail "$code has no hardened runtime"
done

# EasyTier makes machine code while it runs, which the hardened runtime prevents.
! codesign -dv Contents/Helpers/polynet 2>&1 | grep -q 'flags=.*runtime' || fail "polynet has the hardened runtime"

# Without a certificate from Apple, the app could not load Sparkle if it did not
# have this one. Any other would take away more of the hardened runtime.
found=$(entitlements . | plutil -convert json -o - -)
[ "$found" = '{"com.apple.security.cs.disable-library-validation":true}' ] ||
	fail "the app has other entitlements: $found"

# The program that asks for the password has none, and loads nothing but what
# belongs to the system. The app itself does not ask.
administrator=Contents/Helpers/Polynet.app/Contents/MacOS/Polynet
[ -z "$(entitlements Contents/Helpers/Polynet.app)" ] || fail "the program that asks for the password has entitlements"
others=$(otool -L "$administrator" | tail -n +2 | grep -Ev '^[[:space:]]+(/usr/lib|/System/Library)/' || true)
[ -z "$others" ] || fail "the program that asks for the password loads $others"
# Packages are compiled in, where otool does not show them.
[ "$(stat -f %z "$administrator")" -lt 400000 ] || fail "the program that asks for the password has more in it than it needs"
[ ! -e Contents/Helpers/Polynet.app/Contents/Frameworks ] || fail "there are libraries beside the program that asks for the password"
script='with administrator privileges'
grep -q "$script" "$administrator" || fail "the program that asks for the password does not"
! grep -q 'a debug build does not' "$administrator" || fail "the program that asks for the password is a debug build"
! grep -q "$script" Contents/MacOS/Polynet || fail "the app itself can ask for the password"

# The system's dialog shows its name and its icon. In the background, it is not in
# the Dock, and the dialog gets the keyboard.
value() { plutil -extract "$1" raw Contents/Helpers/Polynet.app/Contents/Info.plist; }
[ "$(value CFBundleName) $(value CFBundleIconFile) $(value LSBackgroundOnly)" = "Polynet AppIcon true" ] ||
	fail "the program that asks for the password has another name or icon, or is not in the background"
[ -s Contents/Helpers/Polynet.app/Contents/Resources/AppIcon.icns ] || fail "the program that asks for the password has no icon"

# Or else it would refuse polynet, and so would the service.
digest=$(shasum -a 256 Contents/Helpers/polynet | cut -d ' ' -f 1)
grep -q "$digest" "$administrator" || fail "the program that asks for the password knows another polynet"
if [ -n "${POLYNET_SIGNING_KEY-}" ] || [ -e Contents/Resources/polynet.sig ]; then
	grep -qx "sha256 $digest" Contents/Resources/polynet.sig ||
		fail "polynet.sig is not the signature of the polynet in the app"
fi
