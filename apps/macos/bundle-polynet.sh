#!/bin/sh
# Puts into the app what is in Contents/Helpers and the third-party licenses, and
# tells the app which version polynet is. Xcode runs this before it compiles the
# app, and after it has built the program that asks for the password
# (digest-polynet.sh).
set -eu

program=$SRCROOT/.build/polynet
helpers=$TARGET_BUILD_DIR/$CONTENTS_FOLDER_PATH/Helpers
mkdir -p "$helpers"

# Not in MacOS/, where the app's own program has the same name to the file
# system.
bundled=$helpers/polynet
cp -f "$program" "$bundled"

# The system's dialog shows the name and the icon of the app that asks for the
# password, so this one is called like the app. Two products of the same name
# cannot be built side by side.
rm -rf "$helpers/Polynet.app"
ditto "$BUILT_PRODUCTS_DIR/Administrator.app" "$helpers/Polynet.app"

resources=$TARGET_BUILD_DIR/$UNLOCALIZED_RESOURCES_FOLDER_PATH
mkdir -p "$resources"
# The About window opens it in a text editor, which must not change it: that would
# break the signature of the app.
install -m 444 "$SRCROOT/../../licenses/mac.txt" "$resources/Licenses.txt"

# With this, an installed service takes polynet without a password. An app that
# is built without a key has none, nor one from the last time. It cannot be
# beside polynet: Helpers/ may only have programs in it.
rm -f "$resources/polynet.sig"
if [ -f "$program.sig" ]; then cp "$program.sig" "$resources/polynet.sig"; fi

# It says that itself. Without a socket it asks no daemon.
version=$("$bundled" version --socket /nonexistent/polynet.sock | sed -n 's/^Client: //p')
if [ -z "$version" ]; then
	echo "error: $bundled does not say which version it is" >&2
	exit 1
fi

mkdir -p "$DERIVED_FILE_DIR"
cat >"$DERIVED_FILE_DIR/BundledProgram.swift" <<EOF
/// The polynet in the app. Made by bundle-polynet.sh.
enum BundledProgram {
  static let version = "$version"
}
EOF
