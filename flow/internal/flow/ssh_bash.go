// Package flow contains the smallest execution prototype for vps-sync.
//
// SSHLogin owns connection setup. BashFlow owns one streamed remote Bash run.
// The command is sent as stdin to `bash -s`, so the local controller does not
// need Bash and the script body is not reconstructed through local eval.
package flow

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// SSHLogin describes one SSH connection profile.
type SSHLogin struct {
	Host          string
	Port          string
	User          string
	KeyPath       string
	KeyPassphrase string
	Password      string
	KnownHosts    string
	Insecure      bool
	Timeout       time.Duration
}

// Connect opens an SSH connection using the system SSH agent when available,
// falling back to the configured private key or password.
func (l SSHLogin) Connect(ctx context.Context) (*ssh.Client, error) {
	if l.Host == "" || l.User == "" {
		return nil, fmt.Errorf("host and user are required")
	}
	if l.Port == "" {
		l.Port = "22"
	}
	if l.Timeout <= 0 {
		l.Timeout = 15 * time.Second
	}

	var authMethods []ssh.AuthMethod
	var agentConn net.Conn
	if l.Password != "" {
		authMethods = append(authMethods, ssh.Password(l.Password))
	} else {
		if l.KeyPassphrase == "" {
			if conn, agentErr := dialSSHAgent(ctx); agentErr == nil {
				agentConn = conn
				authMethods = append(authMethods, ssh.PublicKeysCallback(agent.NewClient(conn).Signers))
			}
		}
		if l.KeyPath != "" {
			key, err := os.ReadFile(expandHome(l.KeyPath))
			if err != nil {
				if len(authMethods) == 0 {
					return nil, fmt.Errorf("read SSH key: %w", err)
				}
			} else {
				signer, parseErr := parseSigner(key, l.KeyPassphrase)
				if parseErr == nil {
					authMethods = append(authMethods, ssh.PublicKeys(signer))
				} else if len(authMethods) == 0 {
					return nil, fmt.Errorf("parse SSH key (or load SSH agent): %w", parseErr)
				}
			}
		}
	}
	if len(authMethods) == 0 {
		return nil, fmt.Errorf("SSH agent, SSH key or password is required")
	}
	if agentConn != nil {
		defer agentConn.Close()
	}

	hostKeyCallback, err := l.hostKeyCallback()
	if err != nil {
		return nil, err
	}

	config := &ssh.ClientConfig{
		User:            l.User,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCallback,
		// The VPS host identity was explicitly verified as ED25519. Keep the
		// client on that identity so alternate server host keys cannot create
		// a false mismatch or silently become a new trust path.
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		Timeout:           l.Timeout,
	}

	dialer := net.Dialer{Timeout: l.Timeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(l.Host, l.Port))
	if err != nil {
		return nil, fmt.Errorf("dial SSH: %w", err)
	}
	cc, chans, reqs, err := ssh.NewClientConn(conn, net.JoinHostPort(l.Host, l.Port), config)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("SSH handshake: %w", err)
	}
	return ssh.NewClient(cc, chans, reqs), nil
}

func (l SSHLogin) hostKeyCallback() (ssh.HostKeyCallback, error) {
	if l.Insecure {
		return ssh.InsecureIgnoreHostKey(), nil
	}
	if l.KnownHosts == "" {
		return nil, fmt.Errorf("known-hosts file is required (or use --insecure explicitly)")
	}
	callback, err := knownhosts.New(expandHome(l.KnownHosts))
	if err != nil {
		return nil, fmt.Errorf("load known-hosts: %w", err)
	}
	return callback, nil
}

func parseSigner(key []byte, passphrase string) (ssh.Signer, error) {
	if passphrase == "" {
		return ssh.ParsePrivateKey(key)
	}
	return ssh.ParsePrivateKeyWithPassphrase(key, []byte(passphrase))
}

// BashFlow executes script bodies on a connected SSH client.
type BashFlow struct {
	Client *ssh.Client
}

// Run streams the remote command's stdout and stderr directly to the caller's
// stdout and stderr. The script body is executed by remote Bash unchanged.
func (f BashFlow) Run(ctx context.Context, script string) error {
	_, err := f.RunCapture(ctx, script)
	return err
}

// RunCapture streams output to the terminal and returns it for persistent run logs.
func (f BashFlow) RunCapture(ctx context.Context, script string) (BashResult, error) {
	var stdout, stderr bytes.Buffer
	err := f.run(ctx, script, io.MultiWriter(os.Stdout, &stdout), io.MultiWriter(os.Stderr, &stderr))
	return BashResult{Stdout: stdout.String(), Stderr: stderr.String()}, err
}

type BashResult struct {
	Stdout string
	Stderr string
}

func (f BashFlow) run(ctx context.Context, script string, stdout, stderr io.Writer) error {
	if f.Client == nil {
		return fmt.Errorf("SSH client is not connected")
	}

	session, err := f.Client.NewSession()
	if err != nil {
		return fmt.Errorf("create SSH session: %w", err)
	}
	defer session.Close()

	session.Stdout = stdout
	session.Stderr = stderr
	stdin, err := session.StdinPipe()
	if err != nil {
		return fmt.Errorf("open SSH stdin: %w", err)
	}

	if err := session.Start("bash -s"); err != nil {
		_ = stdin.Close()
		return fmt.Errorf("start remote Bash: %w", err)
	}

	done := make(chan error, 1)
	go func() {
		_, writeErr := stdin.Write([]byte(script))
		if writeErr == nil && !strings.HasSuffix(script, "\n") {
			_, writeErr = stdin.Write([]byte("\n"))
		}
		_ = stdin.Close()
		if writeErr != nil {
			done <- fmt.Errorf("write Bash script: %w", writeErr)
			return
		}
		done <- session.Wait()
	}()

	select {
	case err := <-done:
		if err == nil {
			return nil
		}
		return fmt.Errorf("remote Bash failed: %w", err)
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGKILL)
		_ = f.Client.Close()
		return ctx.Err()
	}
}

func expandHome(path string) string {
	if path == "~" {
		home, _ := os.UserHomeDir()
		return home
	}
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, path[2:])
	}
	return path
}
