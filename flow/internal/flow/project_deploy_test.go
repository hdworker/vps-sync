package flow

import (
	"strings"
	"testing"
)

func TestBuildProjectDeploySteps(t *testing.T) {
	steps, err := BuildProjectDeploySteps(ProjectDeployConfig{
		Project:     "demo",
		Repository:  "https://github.com/acme/demo.git",
		Environment: "production",
		RemotePath:  "/srv/demo",
		Template:    "compose",
		ReleaseID:   "flow-abc123",
	}, "docker compose up -d --remove-orphans")
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 5 {
		t.Fatalf("steps = %d, want 5", len(steps))
	}
	all := ""
	for _, step := range steps {
		all += step.Script + "\n"
	}
	for _, want := range []string{
		"git clone --depth 1",
		"git ls-remote",
		"deploy user is not in docker group",
		"deploy remote path parent is not writable",
		"docker compose up -d --remove-orphans",
		"docker compose ps --status running --quiet",
		"/srv/demo/releases/flow-abc123",
		"'/srv/demo/current'",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("generated deploy flow does not contain %q", want)
		}
	}
}

func TestBuildProjectDeployRejectsUnsafePath(t *testing.T) {
	_, err := BuildProjectDeploySteps(ProjectDeployConfig{
		Project:     "demo",
		Repository:  "https://github.com/acme/demo.git",
		Environment: "production",
		RemotePath:  "/",
		Template:    "compose",
		ReleaseID:   "flow-abc123",
	}, "docker compose up")
	if err == nil {
		t.Fatal("root remote path was accepted")
	}
}
