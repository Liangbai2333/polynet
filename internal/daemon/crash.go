package daemon

import (
	"log/slog"
	"os"
	"runtime/debug"

	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/logs"
)

// recordCrashes makes what the runtime prints when this process crashes also
// go to a file next to the log file at path. It first puts aside what an
// earlier daemon wrote there when it crashed, replacing what was put aside
// before. The caller must hold the single-instance lock, so that no running
// daemon is writing to these files. Failing only means that a crash is not
// recorded, so it is logged and otherwise ignored.
func recordCrashes(path string, logger *slog.Logger) {
	current, previous := logs.CrashFiles(path)
	if info, err := os.Lstat(current); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		if err := files.Rename(current, previous); err != nil {
			logger.Warn("the daemon crashed before, and its crash output cannot be renamed", "file", current, "err", err)
		} else {
			logger.Warn("the daemon crashed before", "crashOutput", previous)
		}
	}
	// Appending keeps the content if renaming it failed.
	f, err := files.OpenAppend(current)
	if err == nil {
		// The runtime keeps its own copy of the descriptor.
		defer f.Close()
		if err = f.Chmod(0o600); err == nil {
			err = debug.SetCrashOutput(f, debug.CrashOptions{})
		}
	}
	if err != nil {
		logger.Warn("cannot record crashes", "err", err)
	}
}
