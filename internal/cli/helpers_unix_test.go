//go:build unix

package cli

import "path/filepath"

// Errors of the system, and what a process says that writes and has no reader.
const (
	denied            = "permission denied"
	missing           = "no such file or directory"
	isDirectory       = "is a directory"
	readerGone        = "signal: broken pipe, "
	nextBoot          = "boot"
	notForwardingText = "Not forwarding packets: that needs macOS and a daemon running as root."
	loginItemsHint    = "If it did not start by itself after the Mac restarted, check that polynet is not turned off in System Settings > General > Login Items & Extensions.\n"
)

// sudo is how a message says to run a command as root.
func sudo(command string) string { return "'sudo " + command + "'" }

// rootWithSudo is what a message says that one needs, and how to get it.
func rootWithSudo(how string) string { return "root" + how + "sudo" }

// socketIn returns the path of the socket of a computer in the directory root.
func socketIn(root string) string { return filepath.Join(root, "api") }
