//go:build !windows

package flow

import (
	"context"
	"fmt"
	"net"
	"os"
)

func dialSSHAgent(ctx context.Context) (net.Conn, error) {
	socket := os.Getenv("SSH_AUTH_SOCK")
	if socket == "" {
		return nil, fmt.Errorf("SSH_AUTH_SOCK is not set")
	}
	return (&net.Dialer{}).DialContext(ctx, "unix", socket)
}
