package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hdworker/vps-sync/internal/flow"
)

func main() {
	dbPath := flag.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	serverName := flag.String("server", "", "root server name from FLOW database")
	domain := flag.String("domain", "", "public site domain")
	email := flag.String("email", "", "ACME registration email")
	webRoot := flag.String("web-root", "", "remote ACME webroot")
	upstream := flag.String("upstream", "http://127.0.0.1:3000", "HTTP upstream URL")
	insecure := flag.Bool("insecure", false, "disable SSH host-key verification (unsafe; one-time only)")
	timeout := flag.Duration("timeout", 30*time.Minute, "maximum apply duration")
	flag.Parse()
	if flag.NArg() != 1 || (flag.Arg(0) != "plan" && flag.Arg(0) != "apply") || *serverName == "" || *domain == "" || *email == "" {
		fmt.Fprintln(os.Stderr, "usage: flow-site-ssl -db flow.db -server ROOT -domain example.com -email ops@example.com [options] plan|apply")
		os.Exit(2)
	}
	config := flow.SiteSSLConfig{Domain: *domain, Email: *email, WebRoot: *webRoot, Upstream: *upstream}
	steps, err := flow.BuildSiteSSLSteps(config)
	if err != nil {
		fatal(err)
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
	configJSON, err := json.Marshal(config)
	if err != nil {
		fatal(err)
	}
	login := flow.SSHLogin{Host: server.Host, Port: server.Port, User: server.User, KeyPath: server.KeyPath, KeyPassphrase: os.Getenv("SSH_KEY_PASSPHRASE"), KnownHosts: server.KnownHosts, Insecure: *insecure, Timeout: 15 * time.Second}
	if flag.Arg(0) == "apply" && server.AuthMethod == "password" {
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
	_, err = flow.ExecuteScenario(ctx, store, server, flow.Scenario{Kind: "site.ssl", ConfigJSON: string(configJSON), Steps: steps}, login, flag.Arg(0) == "apply", os.Stdout)
	if err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
