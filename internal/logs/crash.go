package logs

import "path/filepath"

// CrashFiles returns the files next to the log file at path that hold what
// the daemon printed when it crashed: the one for the running daemon, which
// stays empty unless it crashes, and the one for the latest crash before the
// daemon started.
func CrashFiles(path string) (current, previous string) {
	dir := filepath.Dir(path)
	return filepath.Join(dir, "crash.log"), filepath.Join(dir, "crash.previous.log")
}
