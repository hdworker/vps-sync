package flow

import (
	"fmt"
	"strings"
)

// ProjectDeployConfig is the resolved, non-secret deployment intent.
type ProjectDeployConfig struct {
	Project       string `json:"project"`
	Repository    string `json:"repository"`
	Environment   string `json:"environment"`
	RemotePath    string `json:"remote_path"`
	Template      string `json:"template"`
	ReleaseID     string `json:"release_id"`
	HealthCommand string `json:"health_command"`
}

// BuildProjectDeploySteps builds the first project deployment path. The
// repository must be reachable by Git from the target server. Template body
// is intentionally literal Bash and is executed from the new release.
func BuildProjectDeploySteps(config ProjectDeployConfig, templateBody string) ([]ScenarioStep, error) {
	if config.Project == "" || config.Repository == "" || config.Environment == "" {
		return nil, fmt.Errorf("project, repository and environment are required")
	}
	if !absoluteRemotePath(config.RemotePath) {
		return nil, fmt.Errorf("remote path must be an absolute remote path")
	}
	if config.Template == "" || templateBody == "" {
		return nil, fmt.Errorf("deployment template and body are required")
	}
	if config.ReleaseID == "" || !safeToken(config.ReleaseID) {
		return nil, fmt.Errorf("invalid release ID")
	}
	if config.HealthCommand == "" {
		config.HealthCommand = "containers=$(docker compose ps --status running --quiet)\ntest -n \"$containers\""
	}
	if strings.ContainsAny(config.Repository, "\r\n'") || strings.ContainsAny(templateBody, "\x00") || strings.ContainsAny(config.HealthCommand, "\x00") {
		return nil, fmt.Errorf("deployment values contain unsafe control characters")
	}

	releases := shellQuote(config.RemotePath + "/releases")
	release := shellQuote(config.RemotePath + "/releases/" + config.ReleaseID)
	releaseGit := shellQuote(config.RemotePath + "/releases/" + config.ReleaseID + "/.git")
	current := shellQuote(config.RemotePath + "/current")
	repository := shellQuote(config.Repository)
	templateScript := "cd " + release + "\n" + templateBody + "\n"
	return []ScenarioStep{
		{Name: "preflight", Script: "set -Eeuo pipefail\ncommand -v git\ncommand -v docker\ndocker compose version\n"},
		{Name: "source_sync", Script: fmt.Sprintf("set -Eeuo pipefail\ninstall -d -m 0755 %s\ntest ! -e %s\ngit clone --depth 1 %s %s\ntest -d %s\n", releases, release, repository, release, releaseGit)},
		{Name: "runtime_apply", Script: "set -Eeuo pipefail\n" + templateScript},
		{Name: "health_check", Script: "set -Eeuo pipefail\ncd " + release + "\n" + config.HealthCommand + "\n"},
		{Name: "release_activate", Script: fmt.Sprintf("set -Eeuo pipefail\nln -sfn %s %s\nprintf 'DEPLOY_OK %s\\n'\n", release, current, config.Project)},
	}, nil
}

func absoluteRemotePath(value string) bool {
	return value != "/" && strings.HasPrefix(value, "/") && !strings.ContainsAny(value, "\r\n\x00'")
}

func safeToken(value string) bool {
	for _, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '-' || char == '_') {
			return false
		}
	}
	return true
}
