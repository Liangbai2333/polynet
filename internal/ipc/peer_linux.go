package ipc

import "golang.org/x/sys/unix"

var adminGroups = []string{"sudo", "wheel", "admin"}

func peerUID(fd int) (uint32, error) {
	cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return 0, err
	}
	return cred.Uid, nil
}
