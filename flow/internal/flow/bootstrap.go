package flow

import (
	"encoding/base64"
	"fmt"
	"strings"
)

type BootstrapConfig struct {
	TargetUser   string   `json:"target_user"`
	PublicKey    string   `json:"-"`
	Packages     []string `json:"packages"`
	Docker       bool     `json:"docker"`
	SkipPackages bool     `json:"skip_packages"`
}

func BuildBootstrapSteps(config BootstrapConfig) ([]ScenarioStep, error) {
	if config.TargetUser == "" {
		return nil, fmt.Errorf("target user is required")
	}
	if !validLinuxName(config.TargetUser) {
		return nil, fmt.Errorf("invalid target user %q", config.TargetUser)
	}
	if strings.TrimSpace(config.PublicKey) == "" {
		return nil, fmt.Errorf("public key is required")
	}
	if len(config.Packages) == 0 {
		config.Packages = []string{"git", "curl", "wget", "htop", "ca-certificates", "gnupg"}
	}
	for _, pkg := range config.Packages {
		if !validLinuxName(pkg) {
			return nil, fmt.Errorf("invalid package %q", pkg)
		}
	}
	key := base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(config.PublicKey)))
	user := config.TargetUser
	steps := []ScenarioStep{
		{Name: "preflight", Script: "set -Eeuo pipefail\ntest \"$(id -u)\" -eq 0 || { echo \"bootstrap must connect as root\" >&2; exit 1; }\n. /etc/os-release\ncase \"${ID}\" in debian|ubuntu) ;; *) echo \"expected Debian or Ubuntu, got ${ID}\" >&2; exit 1 ;; esac\ncommand -v apt-get\n"},
		{Name: "access", Script: fmt.Sprintf("set -Eeuo pipefail\nid -u %s >/dev/null 2>&1 || useradd --create-home --shell /bin/bash %s\nusermod -aG sudo %s\ninstall -d -m 0700 -o %s -g %s /home/%s/.ssh\nkey=$(printf '%%s' %s | base64 --decode)\ntouch /home/%s/.ssh/authorized_keys\ngrep -qxF \"$key\" /home/%s/.ssh/authorized_keys || printf '%%s\\n' \"$key\" >> /home/%s/.ssh/authorized_keys\nchown %s:%s /home/%s/.ssh/authorized_keys\nchmod 0600 /home/%s/.ssh/authorized_keys\nprintf '%%s\\n' %s > /etc/sudoers.d/%s\nchmod 0440 /etc/sudoers.d/%s\nvisudo -cf /etc/sudoers.d/%s\n", user, user, user, user, user, user, shellQuote(key), user, user, user, user, user, user, user, shellQuote(user+" ALL=(root) NOPASSWD: /usr/bin/docker, /usr/bin/systemctl, /usr/sbin/nginx"), user, user, user)},
	}
	if !config.SkipPackages {
		steps = append(steps, ScenarioStep{Name: "packages", Script: "set -Eeuo pipefail\nexport DEBIAN_FRONTEND=noninteractive\napt-get update\napt-get install -y " + strings.Join(config.Packages, " ") + "\n"})
	}
	if config.Docker {
		steps = append(steps, ScenarioStep{Name: "docker", Script: fmt.Sprintf("set -Eeuo pipefail\n. /etc/os-release\ncase \"${ID}\" in debian|ubuntu) ;; *) echo \"unsupported Docker distribution: ${ID}\" >&2; exit 1 ;; esac\ninstall -m 0755 -d /etc/apt/keyrings\ncurl -fsSL https://download.docker.com/linux/${ID}/gpg | gpg --dearmor --yes -o /etc/apt/keyrings/docker.gpg\nchmod a+r /etc/apt/keyrings/docker.gpg\necho \"deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] https://download.docker.com/linux/${ID} ${VERSION_CODENAME} stable\" > /etc/apt/sources.list.d/docker.list\napt-get update\napt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin\nsystemctl enable --now docker\nusermod -aG docker %s\n", user)})
	}
	steps = append(steps, ScenarioStep{Name: "verify", Script: fmt.Sprintf("set -Eeuo pipefail\nid %s\ntest -s /home/%s/.ssh/authorized_keys\nvisudo -cf /etc/sudoers.d/%s\n", user, user, user)})
	return steps, nil
}

func validLinuxName(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if !(char == '-' || char == '_' || char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9') {
			return false
		}
	}
	return true
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
