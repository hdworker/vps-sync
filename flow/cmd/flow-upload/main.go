package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/hdworker/vps-sync/internal/flow"
	"github.com/pkg/sftp"
)

func main() {
	dbPath := flag.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	serverName := flag.String("server", "", "server name from FLOW database")
	localPath := flag.String("local", "", "local file")
	remotePath := flag.String("remote", "", "remote file")
	flag.Parse()
	if *serverName == "" || *localPath == "" || *remotePath == "" {
		fatal(fmt.Errorf("usage: flow-upload -db flow.db -server NAME -local FILE -remote FILE"))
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

	login := flow.SSHLogin{
		Host:          server.Host,
		Port:          server.Port,
		User:          server.User,
		KeyPath:       server.KeyPath,
		KeyPassphrase: os.Getenv("SSH_KEY_PASSPHRASE"),
		KnownHosts:    server.KnownHosts,
		Timeout:       30 * time.Second,
	}
	if server.AuthMethod == "password" {
		login.Password = os.Getenv("FLOW_PASSWORD")
		if login.Password == "" {
			login.Password, err = flow.ReadConfigSecret(server.SecretRef)
			if err != nil {
				fatal(err)
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	sshClient, err := login.Connect(ctx)
	if err != nil {
		fatal(err)
	}
	defer sshClient.Close()
	sftpClient, err := sftp.NewClient(sshClient)
	if err != nil {
		fatal(fmt.Errorf("open SFTP: %w", err))
	}
	defer sftpClient.Close()

	input, err := os.Open(filepath.Clean(*localPath))
	if err != nil {
		fatal(fmt.Errorf("open local file: %w", err))
	}
	defer input.Close()
	if err := sftpClient.MkdirAll(filepath.ToSlash(filepath.Dir(*remotePath))); err != nil {
		fatal(fmt.Errorf("create remote directory: %w", err))
	}
	output, err := sftpClient.Create(*remotePath)
	if err != nil {
		fatal(fmt.Errorf("create remote file: %w", err))
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		fatal(fmt.Errorf("upload file: %w", err))
	}
	if err := output.Close(); err != nil {
		fatal(fmt.Errorf("close remote file: %w", err))
	}
	fmt.Printf("uploaded %s to %s@%s:%s\n", *localPath, server.User, server.Host, *remotePath)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
