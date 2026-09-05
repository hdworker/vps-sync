package flow

import (
	"path/filepath"
	"testing"
)

func TestProjectTargetRegistry(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "flow.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if err := store.UpsertServer(Server{Name: "vps", Host: "203.0.113.10", User: "dev"}); err != nil {
		t.Fatal(err)
	}
	server, err := store.GetServer("vps")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertProject(Project{Name: "demo", Repository: "https://github.com/acme/demo.git"}); err != nil {
		t.Fatal(err)
	}
	project, err := store.GetProject("demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertProjectTarget(ProjectTarget{ProjectID: project.ID, ServerID: server.ID}); err != nil {
		t.Fatal(err)
	}
	targets, err := store.ListProjectTargets("demo", "production")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].Server != "vps" || targets[0].Environment != "production" {
		t.Fatalf("targets = %+v", targets)
	}
}
