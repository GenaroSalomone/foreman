//go:build !windows

package proc

import (
	"io"
	"net"
	"time"
)

// DialHerdr opens herdr's unix socket.
func DialHerdr(path string, timeout time.Duration) (io.ReadWriteCloser, error) {
	return net.DialTimeout("unix", path, timeout)
}
