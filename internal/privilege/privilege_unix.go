//go:build unix

package privilege

import "os"

// For messages: Rights is what one needs, and Means how to get it.
const (
	Rights = "root"
	Means  = "sudo"
)

func with(command string) string { return "'sudo " + command + "'" }

func full() bool { return os.Geteuid() == 0 }
