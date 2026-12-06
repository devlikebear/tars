//go:build !windows && !darwin && !linux

package procscope

import (
	"errors"
	"net"
)

// peerPID is not implemented here: every join is refused, and the tree is
// the whole scope.
func peerPID(*net.UnixConn) (int, error) {
	return 0, errors.New("procscope: peer pid not supported on this system")
}
