package cli

import (
	"strings"

	"golang.org/x/sys/windows"
)

func openInBrowser(url string) error {
	// The URL comes from a server, and Windows puts it into a command line between
	// quotes.
	name, err := windows.UTF16PtrFromString(strings.ReplaceAll(url, `"`, "%22"))
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, name, nil, nil, windows.SW_SHOWNORMAL)
}
