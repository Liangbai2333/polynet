package release

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	getProxyConfig = windows.NewLazySystemDLL("winhttp.dll").NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	globalFree     = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalFree")
)

// systemProxy reads the settings as they are now. Without any, or if that does not
// work, it is empty.
func systemProxy() manualProxy {
	var config struct { // WINHTTP_CURRENT_USER_IE_PROXY_CONFIG
		autoDetect int32
		script     *uint16
		servers    *uint16
		except     *uint16
	}
	if ok, _, _ := getProxyConfig.Call(uintptr(unsafe.Pointer(&config))); ok == 0 {
		return manualProxy{}
	}
	// The strings are ours to free.
	take := func(s *uint16) string {
		if s == nil {
			return ""
		}
		defer globalFree.Call(uintptr(unsafe.Pointer(s)))
		return windows.UTF16PtrToString(s)
	}
	take(config.script)
	return manualProxy{servers: take(config.servers), except: take(config.except)}
}
