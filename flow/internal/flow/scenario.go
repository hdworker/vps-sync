package flow

import (
	"context"
	"fmt"
	"io"
)

// ScenarioStep is one ordered literal Bash action in a FLOW scenario.
type ScenarioStep struct {
	Name   string
	Script string
}

type Scenario struct {
	Kind       string
	ConfigJSON string
	Steps      []ScenarioStep
}

// ExecuteScenario owns the shared plan/apply lifecycle for all FLOW actions.
// The CLI remains an adapter: it resolves flags and secrets, while this module
// owns persistence, ordered Bash execution, and failure handling.
func ExecuteScenario(ctx context.Context, store *Store, server Server, scenario Scenario, login SSHLogin, apply bool, output io.Writer) (int64, error) {
	if store == nil {
		return 0, fmt.Errorf("FLOW store is required")
	}
	if scenario.Kind == "" {
		return 0, fmt.Errorf("scenario kind is required")
	}
	if len(scenario.Steps) == 0 {
		return 0, fmt.Errorf("scenario must contain at least one step")
	}
	if output == nil {
		output = io.Discard
	}

	status := "planned"
	if apply {
		status = "running"
	}
	runID, err := store.CreateFlowRun(server.ID, scenario.Kind, status, scenario.ConfigJSON)
	if err != nil {
		return 0, err
	}
	fmt.Fprintf(output, "flow run %d: %s\n", runID, status)
	if !apply {
		for position, step := range scenario.Steps {
			if _, err := store.CreateFlowStep(FlowStep{RunID: runID, Position: position + 1, Name: step.Name, Script: step.Script, Status: "planned"}); err != nil {
				return runID, err
			}
			fmt.Fprintf(output, "\n[%d] %s\n%s", position+1, step.Name, step.Script)
		}
		return runID, nil
	}

	client, err := login.Connect(ctx)
	if err != nil {
		_ = store.CompleteFlowRun(runID, "failed")
		return runID, err
	}
	defer client.Close()
	runner := BashFlow{Client: client}
	for position, step := range scenario.Steps {
		stepID, err := store.CreateFlowStep(FlowStep{RunID: runID, Position: position + 1, Name: step.Name, Script: step.Script, Status: "running"})
		if err != nil {
			_ = store.CompleteFlowRun(runID, "failed")
			return runID, err
		}
		fmt.Fprintf(output, "\n[%d/%d] %s\n", position+1, len(scenario.Steps), step.Name)
		result, runErr := runner.RunCapture(ctx, step.Script)
		stepStatus := "succeeded"
		if runErr != nil {
			stepStatus = "failed"
			result.Stderr += "\n" + runErr.Error()
		}
		if err := store.CompleteFlowStep(stepID, stepStatus, result.Stdout, result.Stderr); err != nil {
			_ = store.CompleteFlowRun(runID, "failed")
			return runID, err
		}
		if runErr != nil {
			_ = store.CompleteFlowRun(runID, "failed")
			return runID, runErr
		}
	}
	if err := store.CompleteFlowRun(runID, "succeeded"); err != nil {
		return runID, err
	}
	fmt.Fprintf(output, "flow run %d: succeeded\n", runID)
	return runID, nil
}
