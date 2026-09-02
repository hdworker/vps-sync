package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/hdworker/vps-sync/internal/flow"
)

func main() {
	dbPath := flag.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	serverName := flag.String("server", "", "server name from FLOW database")
	targetUser := flag.String("target-user", "dev", "Linux user to create and authorize")
	publicKeyPath := flag.String("public-key", "", "public SSH key (.pub)")
	withDocker := flag.Bool("with-docker", false, "install Docker CE and Compose")
	minimal := flag.Bool("minimal", false, "skip package installation")
	insecure := flag.Bool("insecure", false, "disable SSH host-key verification (unsafe; bootstrap only)")
	packages := flag.String("packages", "git,curl,wget,htop,ca-certificates,gnupg", "comma-separated Debian packages")
	timeout := flag.Duration("timeout", 30*time.Minute, "maximum apply duration")
	flag.Parse()

	if flag.NArg() != 1 || (flag.Arg(0) != "plan" && flag.Arg(0) != "apply") || *serverName == "" || *publicKeyPath == "" {
		fmt.Fprintln(os.Stderr, "usage: flow-bootstrap -db flow.db -server NAME -public-key key.pub [options] plan|apply")
		os.Exit(2)
	}
	key, err := os.ReadFile(*publicKeyPath)
	if err != nil {
		fatal(fmt.Errorf("read public key: %w", err))
	}
	config := flow.BootstrapConfig{
		TargetUser:   *targetUser,
		PublicKey:    string(key),
		Packages:     splitCSV(*packages),
		Docker:       *withDocker,
		SkipPackages: *minimal,
	}
	steps, err := flow.BuildBootstrapSteps(config)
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
	configJSON, err := json.Marshal(struct {
		TargetUser    string   `json:"target_user"`
		PublicKeyPath string   `json:"public_key_path"`
		Packages      []string `json:"packages"`
		Docker        bool     `json:"docker"`
		SkipPackages  bool     `json:"skip_packages"`
	}{config.TargetUser, *publicKeyPath, config.Packages, config.Docker, config.SkipPackages})
	if err != nil {
		fatal(err)
	}
	status := "planned"
	if flag.Arg(0) == "apply" {
		status = "running"
	}
	runID, err := store.CreateFlowRun(server.ID, "server.bootstrap", status, string(configJSON))
	if err != nil {
		fatal(err)
	}
	fmt.Printf("flow run %d: %s\n", runID, status)
	if flag.Arg(0) == "plan" {
		for position, step := range steps {
			_, err := store.CreateFlowStep(flow.FlowStep{RunID: runID, Position: position + 1, Name: step.Name, Script: step.Script, Status: "planned"})
			if err != nil {
				fatal(err)
			}
			fmt.Printf("\n[%d] %s\n%s", position+1, step.Name, step.Script)
		}
		return
	}

	login := flow.SSHLogin{Host: server.Host, Port: server.Port, User: server.User, KeyPath: server.KeyPath, KnownHosts: server.KnownHosts, Insecure: *insecure, Timeout: 15 * time.Second}
	if server.AuthMethod == "password" {
		login.Password, err = flow.ReadConfigSecret(server.SecretRef)
		if err != nil {
			_ = store.CompleteFlowRun(runID, "failed")
			fatal(err)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	client, err := login.Connect(ctx)
	if err != nil {
		_ = store.CompleteFlowRun(runID, "failed")
		fatal(err)
	}
	defer client.Close()
	runner := flow.BashFlow{Client: client}
	for position, step := range steps {
		stepID, err := store.CreateFlowStep(flow.FlowStep{RunID: runID, Position: position + 1, Name: step.Name, Script: step.Script, Status: "running"})
		if err != nil {
			_ = store.CompleteFlowRun(runID, "failed")
			fatal(err)
		}
		fmt.Printf("\n[%d/%d] %s\n", position+1, len(steps), step.Name)
		result, runErr := runner.RunCapture(ctx, step.Script)
		stepStatus := "succeeded"
		if runErr != nil {
			stepStatus = "failed"
			result.Stderr += "\n" + runErr.Error()
		}
		if err := store.CompleteFlowStep(stepID, stepStatus, result.Stdout, result.Stderr); err != nil {
			fatal(err)
		}
		if runErr != nil {
			_ = store.CompleteFlowRun(runID, "failed")
			fatal(runErr)
		}
	}
	if err := store.CompleteFlowRun(runID, "succeeded"); err != nil {
		fatal(err)
	}
	fmt.Printf("flow run %d: succeeded\n", runID)
}

func splitCSV(value string) []string {
	var result []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}
	return result
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
