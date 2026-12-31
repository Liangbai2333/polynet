#!/bin/sh
# Tells the program that asks for the password which polynet is in the app, by
# its checksum, so that root runs nothing else. Xcode runs this before it compiles
# that program. "mise run app" builds polynet before that, and signs it.
set -eu

program=$SRCROOT/.build/polynet
if [ ! -x "$program" ]; then
	echo "error: there is no polynet for the app; build the app with 'mise run app'" >&2
	exit 1
fi

mkdir -p "$DERIVED_FILE_DIR"
cat >"$DERIVED_FILE_DIR/BundledProgram.swift" <<EOF
/// The polynet in the app. Made by digest-polynet.sh.
enum BundledProgram {
  /// Its SHA-256.
  static let digest = "$(shasum -a 256 "$program" | cut -d ' ' -f 1)"
}
EOF
