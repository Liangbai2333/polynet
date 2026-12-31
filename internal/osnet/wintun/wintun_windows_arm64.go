package wintun

import _ "embed"

// DLL is the content of the file.
//
//go:embed wintun_arm64.dll
var DLL []byte
