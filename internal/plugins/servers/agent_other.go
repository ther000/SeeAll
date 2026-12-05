//go:build !windows

package servers

import (
	"errors"
	"io"
	"net"
	"os"
	"time"
)

func dialSSHAgent() (io.ReadWriteCloser, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil, errors.New("SSH_AUTH_SOCK not set")
	}
	return net.DialTimeout("unix", sock, 500*time.Millisecond)
}
