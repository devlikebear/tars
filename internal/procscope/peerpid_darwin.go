//go:build darwin

package procscope

import (
	"errors"
	"net"
	"syscall"
)

// SOL_LOCAL and LOCAL_PEERPID from <sys/un.h>: the pid of the process on the
// other end of a connected unix socket, as the kernel recorded it when it
// connected.
const (
	solLocal     = 0
	localPeerPID = 0x002
)

func peerPID(conn *net.UnixConn) (int, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	pid, sockErr := 0, error(nil)
	if err := raw.Control(func(fd uintptr) {
		pid, sockErr = syscall.GetsockoptInt(int(fd), solLocal, localPeerPID)
	}); err != nil {
		return 0, err
	}
	if sockErr != nil {
		return 0, sockErr
	}
	if pid <= 0 {
		return 0, errors.New("procscope: no peer pid")
	}
	return pid, nil
}
