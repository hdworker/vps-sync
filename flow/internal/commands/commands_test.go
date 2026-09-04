package commands

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunDispatchesDBSubcommand(t *testing.T) {
	var out, errOut bytes.Buffer
	dbPath := filepath.Join(t.TempDir(), "flow.db")
	code := Run([]string{"db", "-db", dbPath, "init"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, errOut.String())
	}
	if !strings.Contains(out.String(), dbPath) {
		t.Fatalf("init output = %q, want database path", out.String())
	}
}

func TestRunRejectsUnknownSubcommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run([]string{"unknown"}, &out, &errOut); code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "unknown flow command") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}
