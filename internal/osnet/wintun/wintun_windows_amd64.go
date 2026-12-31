package wintun

import _ "embed"

// DLL is the content of the file.
//
//go:embed wintun_amd64.dll
var DLL []byte
