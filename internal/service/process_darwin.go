package service

import (
	"encoding/binary"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// daemons returns the processes of user uid that parent started as `program
// daemon`. For the service, that is root and launchd, process 1. This asks the
// kernel because launchctl forgets a service as soon as it is told to stop it,
// while its process may take another 20 seconds.
//
// Other users cannot add a process here: they cannot start a program as root,
// and cannot have their own file at program's path.
func daemons(program string, parent int, uid uint32) ([]int, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	name := filepath.Base(program)
	name = name[:min(len(name), 16)] // MAXCOMLEN
	var pids []int
	for i := range procs {
		p := &procs[i]
		if int(p.Eproc.Ppid) != parent || p.Eproc.Ucred.Uid != uid ||
			unix.ByteSliceToString(p.Proc.P_comm[:]) != name {
			continue
		}
		pid := int(p.Proc.P_pid)
		// The arguments are gone while a process exits. It counts until it is
		// gone too.
		if args, err := unix.SysctlRaw("kern.procargs2", pid); err != nil || runsDaemon(args, program) {
			pids = append(pids, pid)
		}
	}
	return pids, nil
}

// runsDaemon reports whether args, from kern.procargs2, are those of `program
// daemon`: the number of arguments, the path of the program, and then the
// arguments, with NULs in between.
func runsDaemon(args []byte, program string) bool {
	if len(args) < 4 {
		return false
	}
	count := binary.NativeEndian.Uint32(args)
	path, rest, _ := strings.Cut(string(args[4:]), "\x00")
	argv := strings.Split(strings.TrimLeft(rest, "\x00"), "\x00")
	return path == program && count >= 2 && len(argv) >= 2 && argv[1] == "daemon"
}
