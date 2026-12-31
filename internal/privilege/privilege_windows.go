package privilege

import "golang.org/x/sys/windows"

// For messages: Rights is what one needs, and Means how to get it. Windows has no
// command for it.
const (
	Rights = "a terminal opened as administrator"
	Means  = Rights
)

func with(command string) string { return "'" + command + "' in " + Rights }

func full() bool {
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	// False for a group that is in the token only to deny access.
	member, err := windows.Token(0).IsMember(admins)
	return err == nil && member
}
