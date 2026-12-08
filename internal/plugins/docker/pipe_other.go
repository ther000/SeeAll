//go:build !windows

package docker

import (
	"context"
	"net"
)

const defaultPipePath = "/var/run/docker.sock"

func dialDockerEngine(ctx context.Context, pipePath string) (net.Conn, error) {
	if pipePath == "" {
		pipePath = defaultPipePath
	}
	var d net.Dialer
	return d.DialContext(ctx, "unix", pipePath)
}
