package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/hdworker/vps-sync/internal/flow"
	"golang.org/x/crypto/ssh"
)

func main() {
	dbPath := flag.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	serverName := flag.String("server", "", "server name from FLOW database")
	scriptPath := flag.String("script", "", "local Bash script")
	insecure := flag.Bool("insecure", false, "disable SSH host-key verification (unsafe; diagnostics only)")
	timeout := flag.Duration("timeout", 15*time.Minute, "maximum flow duration")
	var commands []string
	flag.Func("command", "Bash command; may be repeated", func(value string) error {
		commands = append(commands, value)
		return nil
	})
	flag.Parse()

	if *serverName == "" || (*scriptPath == "" && len(commands) == 0) || (*scriptPath != "" && len(commands) > 0) {
		fmt.Fprintln(os.Stderr, "usage: flow-run -db flow.db -server NAME (-script file | -command command)")
		os.Exit(2)
	}
	script := strings.Join(commands, "\n")
	if *scriptPath != "" {
		data, err := os.ReadFile(*scriptPath)
		if err != nil {
			fatal(err)
		}
		script = string(data)
	}

	store, err := flow.OpenStore(*dbPath)
	if err != nil {
		fatal(err)
	}
	defer store.Close()
	server, err := store.GetServer(*serverName)
	if err != nil {
		fatal(err)
	}

	login := flow.SSHLogin{Host: server.Host, Port: server.Port, User: server.User, KeyPath: server.KeyPath, KeyPassphrase: os.Getenv("SSH_KEY_PASSPHRASE"), KnownHosts: server.KnownHosts, Insecure: *insecure, Timeout: 15 * time.Second}
	if server.AuthMethod == "password" {
		login.Password = os.Getenv("FLOW_PASSWORD")
		if login.Password == "" {
			login.Password, err = flow.ReadConfigSecret(server.SecretRef)
			if err != nil {
				fatal(err)
			}
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	client, err := login.Connect(ctx)
	if err != nil {
		fatal(err)
	}
	defer client.Close()
	if err := (flow.BashFlow{Client: client}).Run(ctx, script); err != nil {
		var exitErr *ssh.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitStatus())
		}
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
