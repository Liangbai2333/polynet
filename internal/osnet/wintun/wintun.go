// Package wintun has the driver with which Windows makes a virtual network
// interface. The files are those of https://www.wintun.net/builds/wintun-0.14.1.zip
// (SHA-256 07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51),
// unchanged. They are not open source: LICENSE.txt allows to distribute them with
// programs that use them only as golang.zx2c4.com/wintun does.
//
// That package loads wintun.dll from the directory of the running program, so
// installing Polynet puts it there.
package wintun

// FileName is what the file has to be called, next to the program.
const FileName = "wintun.dll"
