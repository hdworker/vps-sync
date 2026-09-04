package flow

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecuteScenarioPlanPersistsOrderedStepsWithoutSSH(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "flow.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.UpsertServer(Server{Name: "plan-only", Host: "203.0.113.10", User: "root", AuthMethod: "key"}); err != nil {
		t.Fatal(err)
	}
	server, err := store.GetServer("plan-only")
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	runID, err := ExecuteScenario(context.Background(), store, server, Scenario{
		Kind:       "test.scenario",
		ConfigJSON: `{"safe":true}`,
		Steps: []ScenarioStep{
			{Name: "first", Script: "echo first"},
			{Name: "second", Script: "echo second"},
		},
	}, SSHLogin{}, false, &output)
	if err != nil {
		t.Fatal(err)
	}
	steps, err := store.GetFlowSteps(runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[0].Position != 1 || steps[1].Position != 2 {
		t.Fatalf("unexpected steps: %+v", steps)
	}
	if steps[0].Status != "planned" || !strings.Contains(output.String(), "flow run") {
		t.Fatalf("plan was not persisted/output: steps=%+v output=%q", steps, output.String())
	}
}
