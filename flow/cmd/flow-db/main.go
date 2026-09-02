package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/hdworker/vps-sync/internal/flow"
)

func main() {
	path := flag.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	name := flag.String("name", "", "server name")
	host := flag.String("host", "", "server host")
	port := flag.String("port", "22", "SSH port")
	user := flag.String("user", "", "SSH user")
	authMethod := flag.String("auth-method", "key", "authentication method: key or password")
	key := flag.String("key", "", "private key path")
	knownHosts := flag.String("known-hosts", "", "known-hosts path")
	secretRef := flag.String("secret-ref", "", "local secret reference")
	flag.Parse()

	if flag.NArg() < 1 || (flag.Arg(0) != "init" && flag.Arg(0) != "server-upsert" && flag.Arg(0) != "server-list" && flag.Arg(0) != "run-list" && flag.Arg(0) != "run-show") {
		fmt.Fprintln(os.Stderr, "usage: flow-db [-db path] init|server-upsert|server-list|run-list|run-show ID")
		os.Exit(2)
	}

	dbPath, err := filepath.Abs(*path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	store, err := flow.OpenStore(dbPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()

	switch flag.Arg(0) {
	case "init":
		fmt.Println(dbPath)
	case "server-upsert":
		if err := store.UpsertServer(flow.Server{Name: *name, Host: *host, Port: *port, User: *user, AuthMethod: *authMethod, KeyPath: *key, KnownHosts: *knownHosts, SecretRef: *secretRef}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("saved server %q\n", *name)
	case "server-list":
		servers, err := store.ListServers()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, server := range servers {
			fmt.Printf("%-16s %s@%s:%s auth=%s secret=%s\n", server.Name, server.User, server.Host, server.Port, server.AuthMethod, server.SecretRef)
		}
	case "run-list":
		runs, err := store.ListFlowRuns()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, run := range runs {
			fmt.Printf("%-4d %-18s %-16s %-10s %s\n", run.ID, run.Server, run.Kind, run.Status, run.StartedAt)
		}
	case "run-show":
		if flag.NArg() != 2 {
			fmt.Fprintln(os.Stderr, "usage: flow-db [-db path] run-show ID")
			os.Exit(2)
		}
		runID, err := strconv.ParseInt(flag.Arg(1), 10, 64)
		if err != nil {
			fmt.Fprintln(os.Stderr, "run ID must be an integer")
			os.Exit(2)
		}
		steps, err := store.GetFlowSteps(runID)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, step := range steps {
			fmt.Printf("[%d] %s (%s)\n%s", step.Position, step.Name, step.Status, step.Script)
			if step.Stdout != "" {
				fmt.Printf("stdout:\n%s\n", step.Stdout)
			}
			if step.Stderr != "" {
				fmt.Printf("stderr:\n%s\n", step.Stderr)
			}
		}
	}
}
