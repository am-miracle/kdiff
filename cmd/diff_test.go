package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// local types for JSON unmarshaling — the wire shape lives in render, these
// are just enough structure for the assertions each test needs.
type testChange struct {
	Type      string `json:"type"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Fields    []any  `json:"fields"`
}

type testRiskFlag struct {
	Severity string `json:"severity"`
	Rule     string `json:"rule"`
	Message  string `json:"message"`
	Path     string `json:"path"`
}

// execute runs a fresh command tree with the given args and captures stdout.
// Using newRootCmd() per call ensures no state leaks between tests.
func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	buf := &bytes.Buffer{}
	root := newRootCmd()
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs(args)
	err := root.Execute()
	return buf.String(), err
}

// terminal output

func TestDiffCmd_ModifiedDeployment_Terminal(t *testing.T) {
	out, err := execute(t, "diff",
		"../testdata/before/deployment.yaml",
		"../testdata/after/deployment.yaml",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "spec.replicas") {
		t.Errorf("expected field diff line for spec.replicas, got:\n%s", out)
	}
	if !strings.Contains(out, "risk flags:") {
		t.Errorf("expected risk flags section, got:\n%s", out)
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

func TestDiffCmd_ModifiedDeployment_Identity(t *testing.T) {
	out, err := execute(t, "diff",
		"../testdata/before/deployment.yaml",
		"../testdata/after/deployment.yaml",
		"--output", "json",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var result struct {
		Changes []testChange `json:"changes"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON: %v\n%s", err, out)
	}
	if len(result.Changes) != 1 {
		t.Fatalf("expected exactly 1 change, got %d — extra entries would indicate a false add/remove: %+v",
			len(result.Changes), result.Changes)
	}
	c := result.Changes[0]
	if c.Type != "modified" {
		t.Errorf("type: want %q, got %q", "modified", c.Type)
	}
	if c.Kind != "Deployment" {
		t.Errorf("kind: want %q, got %q", "Deployment", c.Kind)
	}
	if c.Name != "api" {
		t.Errorf("name: want %q, got %q", "api", c.Name)
	}
	if c.Namespace != "production" {
		t.Errorf("namespace: want %q, got %q", "production", c.Namespace)
	}
	if len(c.Fields) == 0 {
		t.Error("fields must be non-empty for a modified resource")
	}
}

func TestDiffCmd_NamespaceEquivalence(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	before := writeFile("before.yaml", `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  replicas: 3
`)
	after := writeFile("after.yaml", `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: default
spec:
  replicas: 3
`)

	out, err := execute(t, "diff", before, after, "--output", "json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var result struct {
		Changes []testChange `json:"changes"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON: %v\n%s", err, out)
	}
	if len(result.Changes) != 0 {
		t.Errorf("expected no changes when only difference is omitted vs explicit 'default' namespace, got %d: %+v",
			len(result.Changes), result.Changes)
	}
}

func TestDiffCmd_RiskyChange_ProducesFlags(t *testing.T) {
	out, err := execute(t, "diff",
		"../testdata/before/deployment.yaml",
		"../testdata/after/deployment.yaml",
		"--output", "json",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var result struct {
		RiskFlags []testRiskFlag `json:"risk_flags"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON: %v\n%s", err, out)
	}
	if len(result.RiskFlags) == 0 {
		t.Fatal("expected non-empty risk_flags for testdata with known risky changes")
	}

	fired := make(map[string]bool, len(result.RiskFlags))
	for _, f := range result.RiskFlags {
		fired[f.Rule] = true
	}
	for _, rule := range []string{
		"replica-decreased",
		"image-unpinned",
		"probe-removed",
		"strategy-type-changed",
		"env-var-removed",
		"termination-grace-period-decreased",
	} {
		if !fired[rule] {
			t.Errorf("expected risk rule %q to fire; rules that did fire: %v", rule, ruleNames(result.RiskFlags))
		}
	}
}

func ruleNames(flags []testRiskFlag) []string {
	names := make([]string, len(flags))
	for i, f := range flags {
		names[i] = f.Rule
	}
	return names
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
		Changes   []testChange   `json:"changes"`
		RiskFlags []testRiskFlag `json:"risk_flags"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON output: %v\noutput was:\n%s", err, out)
	}
	if len(result.Changes) != 0 {
		t.Errorf("expected 0 changes for identical files, got %d", len(result.Changes))
	}
	if len(result.RiskFlags) != 0 {
		t.Errorf("expected 0 risk flags for identical files, got %d", len(result.RiskFlags))
	}
}

// directory input

func TestDiffCmd_DirectoryInput(t *testing.T) {
	out, err := execute(t, "diff",
		"../testdata/before",
		"../testdata/after",
		"--output", "json",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var result struct {
		Changes []testChange `json:"changes"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON: %v\n%s", err, out)
	}
	// deployment.yaml changed, service.yaml unchanged → exactly 1 Modified
	if len(result.Changes) != 1 || result.Changes[0].Type != "modified" {
		t.Errorf("expected 1 modified change from directory diff, got %+v", result.Changes)
	}
}

func TestDiffCmd_DirectoryMissingYAML(t *testing.T) {
	_, err := execute(t, "diff", t.TempDir(), "../testdata/after")
	if err == nil {
		t.Fatal("expected error for directory with no YAML files, got nil")
	}
	if !strings.Contains(err.Error(), "no YAML") {
		t.Errorf("expected 'no YAML' in error, got: %v", err)
	}
}

// color output

func TestDiffCmd_Terminal_NoANSIWhenNotATTY(t *testing.T) {
	// bytes.Buffer is not a TTY — colors must be suppressed automatically.
	out, err := execute(t, "diff",
		"../testdata/before/deployment.yaml",
		"../testdata/after/deployment.yaml",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(out, "\033[") {
		t.Errorf("expected no ANSI codes when output is not a TTY, got:\n%s", out)
	}
}

func TestDiffCmd_ColorFlag_ProducesANSI(t *testing.T) {
	// --color forces ANSI output regardless of TTY status.
	out, err := execute(t, "diff",
		"--color",
		"../testdata/before/deployment.yaml",
		"../testdata/after/deployment.yaml",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "\033[") {
		t.Errorf("expected ANSI codes with --color flag, got:\n%s", out)
	}
}

func TestDiffCmd_ColorFlag_IgnoredForJSON(t *testing.T) {
	// --color must have no effect when --output json is set.
	out, err := execute(t, "diff",
		"--color",
		"--output", "json",
		"../testdata/before/deployment.yaml",
		"../testdata/after/deployment.yaml",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(out, "\033[") {
		t.Errorf("expected no ANSI codes in JSON output even with --color, got:\n%s", out)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("--color --output json produced invalid JSON:\n%s", out)
	}
}

// malformed-but-parseable resource shapes

func TestDiffCmd_NonStringImageField_DoesNotCrash(t *testing.T) {
	// image: [list] is valid YAML but not a valid image reference. The CLI must
	// return clean output rather than panicking on interface{} comparison.
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	before := write("before.yaml", `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: prod
spec:
  template:
    spec:
      containers:
        - name: api
          image: [old, value]
`)
	after := write("after.yaml", `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: prod
spec:
  template:
    spec:
      containers:
        - name: api
          image: [new, value]
`)
	out, err := execute(t, "diff", before, after, "--output", "json")
	if err != nil {
		t.Fatalf("non-string image field caused an error: %v", err)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("expected valid JSON output for non-string image, got:\n%s", out)
	}
	// The image-changed and image-unpinned rules must not fire for non-string values.
	var result struct {
		RiskFlags []testRiskFlag `json:"risk_flags"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON: %v", err)
	}
	for _, f := range result.RiskFlags {
		if f.Rule == "image-changed" || f.Rule == "image-unpinned" {
			t.Errorf("risk rule %q must not fire for non-string image values, got: %+v", f.Rule, f)
		}
	}
}

func TestDiffCmd_NonIntReplicas_DoesNotCrash(t *testing.T) {
	// replicas: "three" is parseable YAML. The replica-decreased rule must skip
	// it cleanly via toInt64 rather than panicking or producing a spurious flag.
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	before := write("before.yaml", `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  replicas: "three"
`)
	after := write("after.yaml", `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  replicas: "one"
`)
	out, err := execute(t, "diff", before, after, "--output", "json")
	if err != nil {
		t.Fatalf("non-int replicas caused an error: %v", err)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("expected valid JSON output for non-int replicas, got:\n%s", out)
	}
	var result struct {
		RiskFlags []testRiskFlag `json:"risk_flags"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON: %v", err)
	}
	for _, f := range result.RiskFlags {
		if f.Rule == "replica-decreased" {
			t.Errorf("replica-decreased must not fire for non-integer replicas, got: %+v", f)
		}
	}
}

// error cases

func TestDiffCmd_DuplicateResourceInBefore(t *testing.T) {
	dir := t.TempDir()
	dup := filepath.Join(dir, "dup.yaml")
	if err := os.WriteFile(dup, []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: prod
spec:
  replicas: 3
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: prod
spec:
  replicas: 1
`), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := execute(t, "diff", dup, "../testdata/after/deployment.yaml")
	if err == nil {
		t.Fatal("expected error for duplicate resource, got nil")
	}
	if !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("error should mention 'duplicate', got: %v", err)
	}
}

func TestDiffCmd_DuplicateResource_OmittedNamespaceAndExplicitDefault(t *testing.T) {
	dir := t.TempDir()
	dup := filepath.Join(dir, "dup.yaml")
	if err := os.WriteFile(dup, []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  replicas: 1
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: default
spec:
  replicas: 2
`), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := execute(t, "diff", dup, "../testdata/after/deployment.yaml")
	if err == nil {
		t.Fatal("expected duplicate error for omitted vs explicit default namespace, got nil")
	}
	if !strings.Contains(err.Error(), "Deployment/default/api") {
		t.Errorf("error should mention canonical duplicate identity, got: %v", err)
	}
}

func TestDiffCmd_DuplicateResourceInAfter(t *testing.T) {
	dir := t.TempDir()
	dup := filepath.Join(dir, "dup.yaml")
	if err := os.WriteFile(dup, []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: production
spec:
  replicas: 1
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: production
spec:
  replicas: 2
`), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := execute(t, "diff", "../testdata/before/deployment.yaml", dup)
	if err == nil {
		t.Fatal("expected error for duplicate resource in after file, got nil")
	}
	if !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("error should mention 'duplicate', got: %v", err)
	}
}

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
