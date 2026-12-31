//go:build !windows

package release

func systemProxy() manualProxy { return manualProxy{} }
