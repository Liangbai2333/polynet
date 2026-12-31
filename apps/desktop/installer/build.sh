#!/bin/sh
# Builds the installer of Polynet for Windows: installer/build.sh amd64|arm64. The
# result is dist/polynet-setup-<version>-<arch>.exe. It runs on a Mac or on Linux
# and needs makensis (brew install makensis).
set -eu
arch=$1
cd "$(dirname "$0")/.."
dist=$PWD/dist
work=$dist/$arch
mkdir -p "$work"

GOOS=windows GOARCH=$arch ../../scripts/build.sh "$work/polynet.exe"
version=$(go version -m "$work/polynet.exe" | awk '$1 == "mod" { print $3 }')
numbers=$(echo "$version" | sed -E 's/^v([0-9]+\.[0-9]+\.[0-9]+).*/\1.0/')

# If it is that of a release, like v0.2.0, the app looks for newer ones.
go tool mygo build -platform "windows/$arch" -skip-installer -version "$version"
mv "$dist/windows-$arch/PolynetApp.exe" "$work/PolynetApp.exe"
rm -r "$dist/windows-$arch"
go run ./installer/pictures "$work/side.bmp"

output=$dist/polynet-setup-$(echo "$version" | tr + _)-$arch.exe
makensis -V2 -WX "-DVERSION=$version" "-DNUMBERS=$numbers" "-DARCH=$arch" "-DAPP=$work/PolynetApp.exe" \
	"-DSERVICE=$work/polynet.exe" "-DPICTURE=$work/side.bmp" "-DOUTPUT=$output" installer/polynet.nsi
rm -r "$work"
echo "$output"
