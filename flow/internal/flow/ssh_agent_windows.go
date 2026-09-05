//go:build windows

package flow

import (
	"context"
	"fmt"
	"net"
	"os"

	"github.com/Microsoft/go-winio"
)

const windowsSSHAgentPipe = `\\.\pipe\openssh-ssh-agent`

func dialSSHAgent(ctx context.Context) (net.Conn, error) {
	socket := os.Getenv("SSH_AUTH_SOCK")
	if socket == "" {
		socket = windowsSSHAgentPipe
	}
	conn, err := winio.DialPipeContext(ctx, socket)
	if err != nil {
		return nil, fmt.Errorf("connect to SSH agent %q: %w", socket, err)
	}
	return conn, nil
}
