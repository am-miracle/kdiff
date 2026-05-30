package cmd

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// execute runs a fresh command tree with the given args and captures stdout.
// Using newRootCmd() per call ensures no state leaks between tests.
func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	buf := &bytes.Buffer{}
	root := newRootCmd()
	root.SetOut(buf)
	root.SetErr(buf) // capture cobra error messages too
	root.SetArgs(args)
	err := root.Execute()
	return buf.String(), err
}

// terminal output

func TestDiffCmd_ModifiedDeployment(t *testing.T) {
	out, err := execute(t, "diff",
		"../testdata/before/deployment.yaml",
		"../testdata/after/deployment.yaml",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "modified") {
		t.Errorf("expected 'modified' in output, got:\n%s", out)
	}
	if !strings.Contains(out, "Deployment") {
		t.Errorf("expected 'Deployment' in output, got:\n%s", out)
	}
}

func TestDiffCmd_UnchangedService(t *testing.T) {
	out, err := execute(t, "diff",
		"../testdata/before/service.yaml",
		"../testdata/after/service.yaml",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "no differences found") {
		t.Errorf("expected 'no differences found', got:\n%s", out)
	}
}

// JSON output

func TestDiffCmd_JSONOutput_IsValidJSON(t *testing.T) {
	out, err := execute(t, "diff",
		"../testdata/before/deployment.yaml",
		"../testdata/after/deployment.yaml",
		"--output", "json",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("--output json produced invalid JSON:\n%s", out)
	}
}

func TestDiffCmd_JSONOutput_Schema(t *testing.T) {
	out, err := execute(t, "diff",
		"../testdata/before/deployment.yaml",
		"../testdata/after/deployment.yaml",
		"--output", "json",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var result struct {
		Changes   []changeJSON   `json:"changes"`
		RiskFlags []riskFlagJSON `json:"risk_flags"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON output: %v\noutput was:\n%s", err, out)
	}
	if len(result.Changes) == 0 {
		t.Fatal("expected at least one change in JSON output, got none")
	}
	c := result.Changes[0]
	if c.Type == "" {
		t.Error("change.type must not be empty")
	}
	if c.Kind == "" {
		t.Error("change.kind must not be empty")
	}
	if c.Name == "" {
		t.Error("change.name must not be empty")
	}
	// risk_flags must be present as an array (even if empty) so CI parsers
	// can rely on the key existing without a nil check.
	if result.RiskFlags == nil {
		t.Error("risk_flags must be an array, not null")
	}
}

func TestDiffCmd_JSONOutput_NoChanges(t *testing.T) {
	out, err := execute(t, "diff",
		"../testdata/before/service.yaml",
		"../testdata/after/service.yaml",
		"--output", "json",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var result struct {
		Changes   []changeJSON   `json:"changes"`
		RiskFlags []riskFlagJSON `json:"risk_flags"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON output: %v\noutput was:\n%s", err, out)
	}
	// Identical files must produce an empty changes array ([] not null).
	// make([]changeJSON, 0) serialises to [] so this must always hold.
	if len(result.Changes) != 0 {
		t.Errorf("expected 0 changes for identical files, got %d", len(result.Changes))
	}
	if len(result.RiskFlags) != 0 {
		t.Errorf("expected 0 risk flags for identical files, got %d", len(result.RiskFlags))
	}
}

// error cases

func TestDiffCmd_MissingFile(t *testing.T) {
	_, err := execute(t, "diff", "nonexistent.yaml", "../testdata/after/deployment.yaml")
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

func TestDiffCmd_InvalidOutputFormat(t *testing.T) {
	_, err := execute(t, "diff",
		"../testdata/before/deployment.yaml",
		"../testdata/after/deployment.yaml",
		"--output", "xml",
	)
	if err == nil {
		t.Fatal("expected error for invalid output format, got nil")
	}
}

func TestDiffCmd_TooFewArgs(t *testing.T) {
	_, err := execute(t, "diff", "../testdata/before/deployment.yaml")
	if err == nil {
		t.Fatal("expected error when only one file is provided, got nil")
	}
}
