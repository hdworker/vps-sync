package flow

import "fmt"

// RuntimePrepareConfig describes the privileged one-time preparation needed
// before a project deploy runs as an unprivileged user.
type RuntimePrepareConfig struct {
	TargetUser string `json:"target_user"`
	RemotePath string `json:"remote_path"`
}

func BuildRuntimePrepareSteps(config RuntimePrepareConfig) ([]ScenarioStep, error) {
	if !validLinuxName(config.TargetUser) {
		return nil, fmt.Errorf("invalid target user")
	}
	if !absoluteRemotePath(config.RemotePath) {
		return nil, fmt.Errorf("remote path must be an absolute non-root path")
	}
	return []ScenarioStep{
		{Name: "preflight", Script: fmt.Sprintf("set -Eeuo pipefail\ntest \"$(id -u)\" -eq 0 || { echo 'runtime prepare requires root' >&2; exit 1; }\ncommand -v apt-get\ncommand -v usermod\ncommand -v su\nid %s\n", shellQuote(config.TargetUser))},
		{Name: "docker_compose", Script: "set -Eeuo pipefail\ncommand -v docker || { echo 'Docker is missing; run bootstrap -with-docker first' >&2; exit 1; }\nif ! docker compose version >/dev/null 2>&1; then\n  export DEBIAN_FRONTEND=noninteractive\n  apt-get update\n  apt-get install -y docker-compose-plugin\nfi\ndocker compose version\n"},
		{Name: "permissions", Script: fmt.Sprintf("set -Eeuo pipefail\ngetent group docker >/dev/null 2>&1 || groupadd --system docker\nusermod -aG docker %s\ninstall -d -m 0755 -o %s -g %s %s\n", shellQuote(config.TargetUser), shellQuote(config.TargetUser), shellQuote(config.TargetUser), shellQuote(config.RemotePath))},
		{Name: "verify_fresh_login", Script: fmt.Sprintf("set -Eeuo pipefail\nid -nG %s | tr ' ' '\\n' | grep -qx docker\nsu -s /bin/sh - %s -c 'docker compose version'\ntest -w %s\n", shellQuote(config.TargetUser), shellQuote(config.TargetUser), shellQuote(config.RemotePath))},
	}, nil
}
