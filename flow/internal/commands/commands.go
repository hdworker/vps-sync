package commands

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hdworker/vps-sync/internal/flow"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type exitCodeError struct{ code int }

func (e exitCodeError) Error() string { return "remote command failed" }

// Run dispatches the unified flow CLI. The first argument is the command:
// db, project, target, run, bootstrap, site ssl, or upload.
func Run(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		printUsage(errOut)
		return 2
	}
	command := args[0]
	args = args[1:]
	if command == "site" {
		if len(args) == 0 || args[0] != "ssl" {
			fmt.Fprintln(errOut, "usage: flow site ssl [options] plan|apply")
			return 2
		}
		args = args[1:]
		return execute("site ssl", runSiteSSL, args, out, errOut)
	}
	if command == "project" {
		return execute("project", runProject, args, out, errOut)
	}
	if command == "target" {
		return execute("target", runTarget, args, out, errOut)
	}
	if command == "template" {
		return execute("template", runTemplate, args, out, errOut)
	}
	if command == "deploy" {
		return execute("deploy", runDeploy, args, out, errOut)
	}
	if command == "runtime" {
		if len(args) == 0 || args[0] != "prepare" {
			fmt.Fprintln(errOut, "usage: flow runtime prepare [options] plan|apply")
			return 2
		}
		return execute("runtime prepare", runRuntimePrepare, args[1:], out, errOut)
	}
	var handler func([]string, io.Writer, io.Writer) error
	switch command {
	case "db":
		handler = runDB
	case "run":
		handler = runCommand
	case "bootstrap":
		handler = runBootstrap
	case "upload":
		handler = runUpload
	default:
		fmt.Fprintf(errOut, "unknown flow command %q\n", command)
		printUsage(errOut)
		return 2
	}
	return execute(command, handler, args, out, errOut)
}

// RunLegacy preserves the old one-binary-per-action entry points while they
// migrate to the unified CLI implementation.
func RunLegacy(command string, args []string, out, errOut io.Writer) int {
	var handler func([]string, io.Writer, io.Writer) error
	switch command {
	case "db":
		handler = runDB
	case "run":
		handler = runCommand
	case "bootstrap":
		handler = runBootstrap
	case "site ssl":
		handler = runSiteSSL
	case "upload":
		handler = runUpload
	default:
		fmt.Fprintf(errOut, "unknown legacy command %q\n", command)
		return 2
	}
	return execute(command, handler, args, out, errOut)
}

func execute(command string, handler func([]string, io.Writer, io.Writer) error, args []string, out, errOut io.Writer) int {
	if err := handler(args, out, errOut); err != nil {
		var code exitCodeError
		if errors.As(err, &code) {
			return code.code
		}
		fmt.Fprintf(errOut, "%s: %v\n", command, err)
		return 1
	}
	return 0
}

func printUsage(out io.Writer) {
	fmt.Fprintln(out, "usage: flow db|project|target|template|deploy|runtime prepare|run|bootstrap|site ssl|upload [options]")
}

func newFlagSet(name string, errOut io.Writer) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(errOut)
	return f
}

func runProject(args []string, out, errOut io.Writer) error {
	f := newFlagSet("flow project", errOut)
	dbPath := f.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	name := f.String("name", "", "project name")
	repository := f.String("repository", "", "Git repository URL or local identity")
	remotePath := f.String("remote-path", "", "default remote project path")
	template := f.String("template", "", "deployment template name")
	variables := f.String("variables", "{}", "non-secret JSON variables")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 || !oneOf(f.Arg(0), "add", "list", "show") {
		return fmt.Errorf("usage: flow project -db flow.db [options] add|list|show")
	}
	store, err := flow.OpenStore(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	switch f.Arg(0) {
	case "add":
		if *name == "" {
			return fmt.Errorf("project name is required for add")
		}
		if !json.Valid([]byte(*variables)) {
			return fmt.Errorf("variables must be valid JSON")
		}
		if *repository == "" {
			*repository, err = currentGitRepository()
			if err != nil {
				return fmt.Errorf("repository is required when current directory is not a Git checkout: %w", err)
			}
		}
		if err := store.UpsertProject(flow.Project{Name: *name, Repository: *repository,
			RemotePath: *remotePath, DeployTemplate: *template, VariablesJSON: *variables}); err != nil {
			return err
		}
		fmt.Fprintf(out, "saved project %q\n", *name)
	case "list":
		projects, err := store.ListProjects()
		if err != nil {
			return err
		}
		for _, project := range projects {
			fmt.Fprintf(out, "%-20s repo=%s remote=%s template=%s\n", project.Name,
				project.Repository, project.RemotePath, project.DeployTemplate)
		}
	case "show":
		if *name == "" {
			*repository, err = currentGitRepository()
			if err != nil {
				return err
			}
			project, findErr := store.FindProjectByRepository(*repository)
			if findErr != nil {
				return findErr
			}
			*name = project.Name
		}
		project, err := store.GetProject(*name)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "project %s\nrepository %s\nremote %s\ntemplate %s\n", project.Name,
			project.Repository, project.RemotePath, project.DeployTemplate)
	}
	return nil
}

func runTarget(args []string, out, errOut io.Writer) error {
	f := newFlagSet("flow target", errOut)
	dbPath := f.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	projectName := f.String("project", "", "project name")
	serverName := f.String("server", "", "server name")
	environment := f.String("environment", "production", "deployment environment")
	remotePath := f.String("remote-path", "", "target-specific remote project path")
	variables := f.String("variables", "{}", "non-secret JSON variables")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 || !oneOf(f.Arg(0), "set", "list") {
		return fmt.Errorf("usage: flow target -db flow.db [options] set|list")
	}
	store, err := flow.OpenStore(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	switch f.Arg(0) {
	case "set":
		if *projectName == "" || *serverName == "" {
			return fmt.Errorf("project and server are required for set")
		}
		if !json.Valid([]byte(*variables)) {
			return fmt.Errorf("variables must be valid JSON")
		}
		project, err := store.GetProject(*projectName)
		if err != nil {
			return err
		}
		server, err := store.GetServer(*serverName)
		if err != nil {
			return err
		}
		if err := store.UpsertProjectTarget(flow.ProjectTarget{ProjectID: project.ID,
			ServerID: server.ID, Environment: *environment, RemotePath: *remotePath,
			VariablesJSON: *variables}); err != nil {
			return err
		}
		fmt.Fprintf(out, "saved target %s/%s -> %s\n", project.Name, *environment, server.Name)
	case "list":
		targets, err := store.ListProjectTargets(*projectName, *environment)
		if err != nil {
			return err
		}
		for _, target := range targets {
			fmt.Fprintf(out, "%-20s %-12s server=%s remote=%s\n", target.Project,
				target.Environment, target.Server, target.RemotePath)
		}
	}
	return nil
}

func currentGitRepository() (string, error) {
	command := exec.Command("git", "config", "--get", "remote.origin.url")
	value, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("read Git origin: %w", err)
	}
	repository := strings.TrimSpace(string(value))
	if repository == "" {
		return "", fmt.Errorf("Git origin is empty")
	}
	return repository, nil
}

func runTemplate(args []string, out, errOut io.Writer) error {
	f := newFlagSet("flow template", errOut)
	dbPath := f.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	name := f.String("name", "", "template name")
	body := f.String("body", "", "literal Bash template body")
	bodyPath := f.String("file", "", "file containing literal Bash template body")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 || !oneOf(f.Arg(0), "add", "list", "install") {
		return fmt.Errorf("usage: flow template -db flow.db [options] add|list|install")
	}
	store, err := flow.OpenStore(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	switch f.Arg(0) {
	case "add":
		if *name == "" || (*body == "" && *bodyPath == "") || (*body != "" && *bodyPath != "") {
			return fmt.Errorf("name and exactly one of -body or -file are required")
		}
		if *bodyPath != "" {
			data, readErr := os.ReadFile(*bodyPath)
			if readErr != nil {
				return fmt.Errorf("read template: %w", readErr)
			}
			*body = string(data)
		}
		if err := store.UpsertTemplate(flow.Template{Name: *name, Body: *body}); err != nil {
			return err
		}
		fmt.Fprintf(out, "saved template %q\n", *name)
	case "list":
		templates, err := store.ListTemplates()
		if err != nil {
			return err
		}
		for _, template := range templates {
			fmt.Fprintf(out, "%-24s body-bytes=%d\n", template.Name, len(template.Body))
		}
	case "install":
		if *name == "" {
			return fmt.Errorf("template name is required for install")
		}
		presets := map[string]string{
			"compose": "docker compose up -d --build --remove-orphans",
		}
		presetBody, ok := presets[*name]
		if !ok {
			return fmt.Errorf("unknown built-in template %q", *name)
		}
		if err := store.UpsertTemplate(flow.Template{Name: *name, Body: presetBody}); err != nil {
			return err
		}
		fmt.Fprintf(out, "installed template %q\n", *name)
	}
	return nil
}

func runDeploy(args []string, out, errOut io.Writer) error {
	f := newFlagSet("flow deploy", errOut)
	dbPath := f.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	projectName := f.String("project", "", "project name; defaults to current Git origin")
	serverName := f.String("server", "", "server name; defaults to the unique project target")
	environment := f.String("environment", "production", "deployment environment")
	timeout := f.Duration("timeout", 30*time.Minute, "maximum apply duration")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 || !oneOf(f.Arg(0), "plan", "apply") {
		return fmt.Errorf("usage: flow deploy -db flow.db [-project NAME] [-server NAME] plan|apply")
	}
	store, err := flow.OpenStore(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	project, err := resolveProject(store, *projectName)
	if err != nil {
		return err
	}
	target, err := resolveTarget(store, project, *serverName, *environment)
	if err != nil {
		return err
	}
	server, err := store.GetServer(target.Server)
	if err != nil {
		return err
	}
	remotePath := target.RemotePath
	if remotePath == "" {
		remotePath = project.RemotePath
	}
	templateName := project.DeployTemplate
	if templateName == "" {
		return fmt.Errorf("project %q has no deployment template", project.Name)
	}
	template, err := store.GetTemplate(templateName)
	if err != nil {
		return err
	}
	config := flow.ProjectDeployConfig{
		Project: project.Name, Repository: project.Repository,
		Environment: target.Environment, RemotePath: remotePath,
		Template:      template.Name,
		ReleaseID:     "flow-" + strconv.FormatInt(time.Now().UTC().UnixNano(), 36),
		HealthCommand: "containers=$(docker compose ps --status running --quiet)\ntest -n \"$containers\"",
	}
	steps, err := flow.BuildProjectDeploySteps(config, template.Body)
	if err != nil {
		return err
	}
	configJSON, err := json.Marshal(config)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "resolved project=%s server=%s environment=%s template=%s\n",
		project.Name, server.Name, target.Environment, template.Name)
	login := flow.SSHLogin{Host: server.Host, Port: server.Port, User: server.User,
		KeyPath: server.KeyPath, Insecure: false, Timeout: 15 * time.Second}
	if f.Arg(0) == "apply" {
		login, err = loginForServer(server, false, 15*time.Second)
		if err != nil {
			return err
		}
	}
	ctx, cancel := commandContext(*timeout)
	defer cancel()
	_, err = flow.ExecuteScenario(ctx, store, server, flow.Scenario{
		Kind: "project.deploy", ConfigJSON: string(configJSON), Steps: steps,
	}, login, f.Arg(0) == "apply", out)
	return err
}

func resolveProject(store *flow.Store, name string) (flow.Project, error) {
	if name != "" {
		return store.GetProject(name)
	}
	repository, err := currentGitRepository()
	if err != nil {
		return flow.Project{}, fmt.Errorf("project is not specified and current Git origin is unavailable: %w", err)
	}
	return store.FindProjectByRepository(repository)
}

func resolveTarget(store *flow.Store, project flow.Project, serverName, environment string) (flow.ProjectTarget, error) {
	targets, err := store.ListProjectTargets(project.Name, environment)
	if err != nil {
		return flow.ProjectTarget{}, err
	}
	if serverName != "" {
		for _, target := range targets {
			if target.Server == serverName {
				return target, nil
			}
		}
		return flow.ProjectTarget{}, fmt.Errorf("target for project %q, environment %q and server %q not found", project.Name, environment, serverName)
	}
	if len(targets) == 0 {
		return flow.ProjectTarget{}, fmt.Errorf("no target for project %q and environment %q", project.Name, environment)
	}
	if len(targets) > 1 {
		var servers []string
		for _, target := range targets {
			servers = append(servers, target.Server)
		}
		return flow.ProjectTarget{}, fmt.Errorf("multiple targets for project %q and environment %q: %s; specify -server", project.Name, environment, strings.Join(servers, ", "))
	}
	return targets[0], nil
}

func runRuntimePrepare(args []string, out, errOut io.Writer) error {
	f := newFlagSet("flow runtime prepare", errOut)
	dbPath := f.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	serverName := f.String("server", "", "root server name from FLOW database")
	targetUser := f.String("target-user", "dev", "Linux deployment user")
	remotePath := f.String("remote-path", "", "user-owned remote project directory")
	insecure := f.Bool("insecure", false, "disable SSH host-key verification (unsafe; diagnostics only)")
	timeout := f.Duration("timeout", 30*time.Minute, "maximum apply duration")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 || !oneOf(f.Arg(0), "plan", "apply") || *serverName == "" || *remotePath == "" {
		return fmt.Errorf("usage: flow runtime prepare -db flow.db -server ROOT -remote-path /home/dev/projects/app [options] plan|apply")
	}
	steps, err := flow.BuildRuntimePrepareSteps(flow.RuntimePrepareConfig{TargetUser: *targetUser, RemotePath: *remotePath})
	if err != nil {
		return err
	}
	store, err := flow.OpenStore(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	server, err := store.GetServer(*serverName)
	if err != nil {
		return err
	}
	configJSON, err := json.Marshal(flow.RuntimePrepareConfig{TargetUser: *targetUser, RemotePath: *remotePath})
	if err != nil {
		return err
	}
	login := flow.SSHLogin{Host: server.Host, Port: server.Port, User: server.User,
		KeyPath: server.KeyPath, KnownHosts: server.KnownHosts, Insecure: *insecure,
		Timeout: 15 * time.Second}
	if f.Arg(0) == "apply" {
		login, err = loginForServer(server, *insecure, 15*time.Second)
		if err != nil {
			return err
		}
	}
	ctx, cancel := commandContext(*timeout)
	defer cancel()
	_, err = flow.ExecuteScenario(ctx, store, server, flow.Scenario{
		Kind: "server.runtime-prepare", ConfigJSON: string(configJSON), Steps: steps,
	}, login, f.Arg(0) == "apply", out)
	return err
}

func runDB(args []string, out, errOut io.Writer) error {
	f := newFlagSet("flow db", errOut)
	path := f.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	name := f.String("name", "", "server name")
	host := f.String("host", "", "server host")
	port := f.String("port", "22", "SSH port")
	user := f.String("user", "", "SSH user")
	authMethod := f.String("auth-method", "key", "authentication method: key or password")
	key := f.String("key", "", "private key path")
	knownHosts := f.String("known-hosts", "", "known-hosts path")
	secretRef := f.String("secret-ref", "", "local secret reference")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() < 1 || !oneOf(f.Arg(0), "init", "server-upsert", "server-list", "run-list", "run-show") {
		return fmt.Errorf("usage: flow db [-db path] init|server-upsert|server-list|run-list|run-show ID")
	}
	dbPath, err := filepath.Abs(*path)
	if err != nil {
		return err
	}
	store, err := flow.OpenStore(dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	switch f.Arg(0) {
	case "init":
		fmt.Fprintln(out, dbPath)
	case "server-upsert":
		if err := store.UpsertServer(flow.Server{Name: *name, Host: *host, Port: *port, User: *user, AuthMethod: *authMethod, KeyPath: *key, KnownHosts: *knownHosts, SecretRef: *secretRef}); err != nil {
			return err
		}
		fmt.Fprintf(out, "saved server %q\n", *name)
	case "server-list":
		servers, err := store.ListServers()
		if err != nil {
			return err
		}
		for _, server := range servers {
			fmt.Fprintf(out, "%-16s %s@%s:%s auth=%s secret=%s\n", server.Name, server.User, server.Host, server.Port, server.AuthMethod, server.SecretRef)
		}
	case "run-list":
		runs, err := store.ListFlowRuns()
		if err != nil {
			return err
		}
		for _, run := range runs {
			fmt.Fprintf(out, "%-4d %-18s %-16s %-10s %s\n", run.ID, run.Server, run.Kind, run.Status, run.StartedAt)
		}
	case "run-show":
		if f.NArg() != 2 {
			return fmt.Errorf("usage: flow db [-db path] run-show ID")
		}
		runID, err := strconv.ParseInt(f.Arg(1), 10, 64)
		if err != nil {
			return fmt.Errorf("run ID must be an integer")
		}
		steps, err := store.GetFlowSteps(runID)
		if err != nil {
			return err
		}
		for _, step := range steps {
			fmt.Fprintf(out, "[%d] %s (%s)\n%s", step.Position, step.Name, step.Status, step.Script)
			if step.Stdout != "" {
				fmt.Fprintf(out, "stdout:\n%s\n", step.Stdout)
			}
			if step.Stderr != "" {
				fmt.Fprintf(out, "stderr:\n%s\n", step.Stderr)
			}
		}
	}
	return nil
}

func runCommand(args []string, out, errOut io.Writer) error {
	f := newFlagSet("flow run", errOut)
	dbPath := f.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	serverName := f.String("server", "", "server name from FLOW database")
	scriptPath := f.String("script", "", "local Bash script")
	insecure := f.Bool("insecure", false, "disable SSH host-key verification (unsafe; diagnostics only)")
	timeout := f.Duration("timeout", 15*time.Minute, "maximum flow duration")
	var commands []string
	f.Func("command", "Bash command; may be repeated", func(value string) error {
		commands = append(commands, value)
		return nil
	})
	if err := f.Parse(args); err != nil {
		return err
	}
	if *serverName == "" || (*scriptPath == "" && len(commands) == 0) || (*scriptPath != "" && len(commands) > 0) {
		return fmt.Errorf("usage: flow run -db flow.db -server NAME (-script file | -command command)")
	}
	script := strings.Join(commands, "\n")
	if *scriptPath != "" {
		data, err := os.ReadFile(*scriptPath)
		if err != nil {
			return err
		}
		script = string(data)
	}
	store, err := flow.OpenStore(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	server, err := store.GetServer(*serverName)
	if err != nil {
		return err
	}
	login, err := loginForServer(server, *insecure, 15*time.Second)
	if err != nil {
		return err
	}
	ctx, cancel := commandContext(*timeout)
	defer cancel()
	client, err := login.Connect(ctx)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := (flow.BashFlow{Client: client}).Run(ctx, script); err != nil {
		var exitErr *ssh.ExitError
		if errors.As(err, &exitErr) {
			return exitCodeError{code: exitErr.ExitStatus()}
		}
		return err
	}
	return nil
}

func runBootstrap(args []string, out, errOut io.Writer) error {
	f := newFlagSet("flow bootstrap", errOut)
	dbPath := f.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	serverName := f.String("server", "", "server name from FLOW database")
	targetUser := f.String("target-user", "dev", "Linux user to create and authorize")
	publicKeyPath := f.String("public-key", "", "public SSH key (.pub)")
	withDocker := f.Bool("with-docker", false, "install Docker CE and Compose")
	minimal := f.Bool("minimal", false, "skip package installation")
	insecure := f.Bool("insecure", false, "disable SSH host-key verification (unsafe; bootstrap only)")
	packages := f.String("packages", "git,curl,wget,htop,ca-certificates,gnupg", "comma-separated Debian packages")
	timeout := f.Duration("timeout", 30*time.Minute, "maximum apply duration")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 || !oneOf(f.Arg(0), "plan", "apply") || *serverName == "" || *publicKeyPath == "" {
		return fmt.Errorf("usage: flow bootstrap -db flow.db -server NAME -public-key key.pub [options] plan|apply")
	}
	key, err := os.ReadFile(*publicKeyPath)
	if err != nil {
		return fmt.Errorf("read public key: %w", err)
	}
	config := flow.BootstrapConfig{TargetUser: *targetUser, PublicKey: string(key), Packages: splitCSV(*packages), Docker: *withDocker, SkipPackages: *minimal}
	steps, err := flow.BuildBootstrapSteps(config)
	if err != nil {
		return err
	}
	store, err := flow.OpenStore(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	server, err := store.GetServer(*serverName)
	if err != nil {
		return err
	}
	configJSON, err := json.Marshal(struct {
		TargetUser    string   `json:"target_user"`
		PublicKeyPath string   `json:"public_key_path"`
		Packages      []string `json:"packages"`
		Docker        bool     `json:"docker"`
		SkipPackages  bool     `json:"skip_packages"`
	}{config.TargetUser, *publicKeyPath, config.Packages, config.Docker, config.SkipPackages})
	if err != nil {
		return err
	}
	login := flow.SSHLogin{Host: server.Host, Port: server.Port, User: server.User, KeyPath: server.KeyPath, KnownHosts: server.KnownHosts, Insecure: *insecure, Timeout: 15 * time.Second}
	if f.Arg(0) == "apply" {
		login, err = loginForServer(server, *insecure, 15*time.Second)
		if err != nil {
			return err
		}
	}
	ctx, cancel := commandContext(*timeout)
	defer cancel()
	_, err = flow.ExecuteScenario(ctx, store, server, flow.Scenario{Kind: "server.bootstrap", ConfigJSON: string(configJSON), Steps: steps}, login, f.Arg(0) == "apply", out)
	return err
}

func runSiteSSL(args []string, out, errOut io.Writer) error {
	f := newFlagSet("flow site ssl", errOut)
	dbPath := f.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	serverName := f.String("server", "", "root server name from FLOW database")
	domain := f.String("domain", "", "public site domain")
	var aliases []string
	f.Func("alias", "additional public site domain; may be repeated", func(value string) error {
		aliases = append(aliases, value)
		return nil
	})
	email := f.String("email", "", "ACME registration email")
	webRoot := f.String("web-root", "", "remote ACME webroot")
	upstream := f.String("upstream", "http://127.0.0.1:3000", "HTTP upstream URL")
	insecure := f.Bool("insecure", false, "disable SSH host-key verification (unsafe; one-time only)")
	timeout := f.Duration("timeout", 30*time.Minute, "maximum apply duration")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 || !oneOf(f.Arg(0), "plan", "apply") || *serverName == "" || *domain == "" || *email == "" {
		return fmt.Errorf("usage: flow site ssl -db flow.db -server ROOT -domain example.com -email ops@example.com [options] plan|apply")
	}
	config := flow.SiteSSLConfig{Domain: *domain, Aliases: aliases, Email: *email, WebRoot: *webRoot, Upstream: *upstream}
	steps, err := flow.BuildSiteSSLSteps(config)
	if err != nil {
		return err
	}
	store, err := flow.OpenStore(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	server, err := store.GetServer(*serverName)
	if err != nil {
		return err
	}
	configJSON, err := json.Marshal(config)
	if err != nil {
		return err
	}
	login := flow.SSHLogin{Host: server.Host, Port: server.Port, User: server.User, KeyPath: server.KeyPath, Insecure: *insecure, Timeout: 15 * time.Second}
	if f.Arg(0) == "apply" {
		login, err = loginForServer(server, *insecure, 15*time.Second)
		if err != nil {
			return err
		}
	}
	ctx, cancel := commandContext(*timeout)
	defer cancel()
	_, err = flow.ExecuteScenario(ctx, store, server, flow.Scenario{Kind: "site.ssl", ConfigJSON: string(configJSON), Steps: steps}, login, f.Arg(0) == "apply", out)
	return err
}

func runUpload(args []string, out, errOut io.Writer) error {
	f := newFlagSet("flow upload", errOut)
	dbPath := f.String("db", flow.DefaultStorePath(), "FLOW SQLite database")
	serverName := f.String("server", "", "server name from FLOW database")
	localPath := f.String("local", "", "local file")
	remotePath := f.String("remote", "", "remote file")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *serverName == "" || *localPath == "" || *remotePath == "" {
		return fmt.Errorf("usage: flow upload -db flow.db -server NAME -local FILE -remote FILE")
	}
	store, err := flow.OpenStore(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	server, err := store.GetServer(*serverName)
	if err != nil {
		return err
	}
	login, err := loginForServer(server, false, 30*time.Second)
	if err != nil {
		return err
	}
	ctx, cancel := commandContext(30 * time.Minute)
	defer cancel()
	sshClient, err := login.Connect(ctx)
	if err != nil {
		return err
	}
	defer sshClient.Close()
	sftpClient, err := sftp.NewClient(sshClient)
	if err != nil {
		return fmt.Errorf("open SFTP: %w", err)
	}
	defer sftpClient.Close()
	input, err := os.Open(filepath.Clean(*localPath))
	if err != nil {
		return fmt.Errorf("open local file: %w", err)
	}
	defer input.Close()
	if err := sftpClient.MkdirAll(filepath.ToSlash(filepath.Dir(*remotePath))); err != nil {
		return fmt.Errorf("create remote directory: %w", err)
	}
	output, err := sftpClient.Create(*remotePath)
	if err != nil {
		return fmt.Errorf("create remote file: %w", err)
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		return fmt.Errorf("upload file: %w", err)
	}
	if err := output.Close(); err != nil {
		return fmt.Errorf("close remote file: %w", err)
	}
	fmt.Fprintf(out, "uploaded %s to %s@%s:%s\n", *localPath, server.User, server.Host, *remotePath)
	return nil
}

func loginForServer(server flow.Server, insecure bool, timeout time.Duration) (flow.SSHLogin, error) {
	login := flow.SSHLogin{Host: server.Host, Port: server.Port, User: server.User, KeyPath: server.KeyPath, KeyPassphrase: os.Getenv("SSH_KEY_PASSPHRASE"), KnownHosts: server.KnownHosts, Insecure: insecure, Timeout: timeout}
	if server.AuthMethod == "password" {
		login.Password = os.Getenv("FLOW_PASSWORD")
		if login.Password == "" {
			var err error
			login.Password, err = flow.ReadConfigSecret(server.SecretRef)
			if err != nil {
				return flow.SSHLogin{}, err
			}
		}
	}
	return login, nil
}

func commandContext(timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	return ctx, func() {
		cancel()
		stop()
	}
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

func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}
