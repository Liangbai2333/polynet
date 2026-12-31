package service

import "os"

// IsService reports whether this process is the daemon of the installed
// service: started by the system, as root, from the place where Install puts
// the program. Only that daemon can be replaced by Install, which goes by the
// same processes. Ask when the daemon starts: later, a process whose parent is
// gone looks as if the system had started it.
func IsService() bool {
	m, err := newManager(Options{})
	return err == nil && m.runs(os.Getpid())
}

// CleanUp removes the version that an interrupted installation kept to go back
// to. The daemon of the installed service calls it when it has run for a while, so
// that nobody needs that version any more. If it stayed, a later installation that
// fails could go back to it instead of to this daemon. While another command
// changes the service, CleanUp does nothing and returns ErrBusy.
func CleanUp() error {
	m, err := newManager(Options{})
	if err != nil {
		return err
	}
	return m.cleanUp()
}
