//go:build linux

package procscope

import (
	"errors"
	"net"
	"syscall"
)

// peerPID is the pid of the process on the other end of a connected unix
// socket, as the kernel recorded it when it connected (SO_PEERCRED).
func peerPID(conn *net.UnixConn) (int, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *syscall.Ucred
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		cred, sockErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil {
		return 0, err
	}
	if sockErr != nil {
		return 0, sockErr
	}
	if cred == nil || cred.Pid <= 0 {
		return 0, errors.New("procscope: no peer pid")
	}
	return int(cred.Pid), nil
}
