package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/am-miracle/kdiff/internal/diff"
	"github.com/am-miracle/kdiff/internal/risk"
)

// helpers

func mustRender(t *testing.T, format Format, changes []diff.Change, flags []risk.RiskFlag) string {
	t.Helper()
	var buf bytes.Buffer
	if err := New(&buf, format).Render(changes, flags); err != nil {
		t.Fatalf("Render(%q): %v", format, err)
	}
	return buf.String()
}

var sampleChange = diff.Change{
	Kind: "Deployment", Namespace: "prod", Name: "api", Type: diff.Modified,
	Fields: []diff.FieldChange{
		{Path: diff.ParsePath("spec.replicas"), Before: 3, After: 1},
	},
}

var sampleFlag = risk.RiskFlag{
	Severity: risk.High,
	Rule:     "replica-decreased",
	Message:  "replicas decreased from 3 to 1",
	Path:     "spec.replicas",
}

// terminal

func TestTerminal_NoChanges(t *testing.T) {
	out := mustRender(t, Terminal, nil, nil)
	if !strings.Contains(out, "no differences found") {
		t.Errorf("expected 'no differences found', got: %q", out)
	}
}

func TestTerminal_ShowsResourceAndField(t *testing.T) {
	out := mustRender(t, Terminal, []diff.Change{sampleChange}, nil)
	if !strings.Contains(out, "spec.replicas") {
		t.Errorf("expected spec.replicas in output, got: %q", out)
	}
	if !strings.Contains(out, "prod/api") {
		t.Errorf("expected namespace/name in output, got: %q", out)
	}
}

func TestTerminal_RiskFlagsSection(t *testing.T) {
	out := mustRender(t, Terminal, []diff.Change{sampleChange}, []risk.RiskFlag{sampleFlag})
	if !strings.Contains(out, "risk flags:") {
		t.Errorf("expected 'risk flags:' section, got: %q", out)
	}
	if !strings.Contains(out, "replica-decreased") {
		t.Errorf("expected rule name in output, got: %q", out)
	}
}

func TestTerminal_NoRiskSectionWhenNoFlags(t *testing.T) {
	out := mustRender(t, Terminal, []diff.Change{sampleChange}, nil)
	if strings.Contains(out, "risk flags:") {
		t.Errorf("expected no risk flags section when flags is empty, got: %q", out)
	}
}

// JSON

func TestJSON_ValidJSON(t *testing.T) {
	out := mustRender(t, JSON, nil, nil)
	if !json.Valid([]byte(out)) {
		t.Fatalf("output is not valid JSON: %s", out)
	}
}

func TestJSON_EmptyInputProducesArraysNotNull(t *testing.T) {
	out := mustRender(t, JSON, nil, nil)
	var result struct {
		Changes   []any `json:"changes"`
		RiskFlags []any `json:"risk_flags"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if result.Changes == nil {
		t.Error("changes must be [] not null for empty input")
	}
	if result.RiskFlags == nil {
		t.Error("risk_flags must be [] not null for empty input")
	}
}

func TestJSON_ChangeShape(t *testing.T) {
	out := mustRender(t, JSON, []diff.Change{sampleChange}, nil)
	var result struct {
		Changes []struct {
			Type      string `json:"type"`
			Kind      string `json:"kind"`
			Namespace string `json:"namespace"`
			Name      string `json:"name"`
			Fields    []struct {
				Path string `json:"path"`
			} `json:"fields"`
		} `json:"changes"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON: %v\n%s", err, out)
	}
	if len(result.Changes) != 1 {
		t.Fatalf("expected 1 change, got %d", len(result.Changes))
	}
	c := result.Changes[0]
	if c.Type != "modified" || c.Kind != "Deployment" || c.Namespace != "prod" || c.Name != "api" {
		t.Errorf("unexpected change metadata: %+v", c)
	}
	if len(c.Fields) != 1 || c.Fields[0].Path != "spec.replicas" {
		t.Errorf("unexpected fields: %+v", c.Fields)
	}
}

func TestJSON_RiskFlagShape(t *testing.T) {
	out := mustRender(t, JSON, nil, []risk.RiskFlag{sampleFlag})
	var result struct {
		RiskFlags []struct {
			Severity string `json:"severity"`
			Rule     string `json:"rule"`
			Path     string `json:"path"`
		} `json:"risk_flags"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("could not parse JSON: %v", err)
	}
	if len(result.RiskFlags) != 1 {
		t.Fatalf("expected 1 risk flag, got %d", len(result.RiskFlags))
	}
	f := result.RiskFlags[0]
	if f.Severity != "HIGH" || f.Rule != "replica-decreased" || f.Path != "spec.replicas" {
		t.Errorf("unexpected flag shape: %+v", f)
	}
}

func TestJSON_RemovedResourceHasNoNamespace(t *testing.T) {
	// Namespace is omitempty — a cluster-scoped or namespace-omitted resource
	// must not emit a "namespace": "" key.
	c := diff.Change{Kind: "Node", Name: "worker-1", Type: diff.Removed}
	out := mustRender(t, JSON, []diff.Change{c}, nil)
	if strings.Contains(out, `"namespace"`) {
		t.Errorf("expected no namespace key for empty namespace, got: %s", out)
	}
}

// format helper functions

func TestFormatBeforeValue_NilIsAdded(t *testing.T) {
	if got := formatBeforeValue(nil); got != "(added)" {
		t.Fatalf("formatBeforeValue(nil) = %q, want %q", got, "(added)")
	}
}

func TestFormatAfterValue_NilIsRemoved(t *testing.T) {
	if got := formatAfterValue(nil); got != "(removed)" {
		t.Fatalf("formatAfterValue(nil) = %q, want %q", got, "(removed)")
	}
}

// color

func TestTerminal_Color_Off_ProducesNoANSI(t *testing.T) {
	out := mustRender(t, Terminal, []diff.Change{sampleChange}, []risk.RiskFlag{sampleFlag})
	if strings.Contains(out, "\033[") {
		t.Errorf("expected no ANSI codes with color disabled, got: %q", out)
	}
}

func TestTerminal_Color_ChangeTypeLabelColored(t *testing.T) {
	var buf bytes.Buffer
	if err := New(&buf, Terminal).WithColor(true).Render([]diff.Change{sampleChange}, nil); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, ansiYellow) {
		t.Errorf("expected yellow ANSI code for 'modified' label, got: %q", out)
	}
	// Text must still be present after stripping codes.
	if !strings.Contains(out, "modified") {
		t.Errorf("expected 'modified' text to remain in output, got: %q", out)
	}
}

func TestTerminal_Color_AddedResourceIsGreen(t *testing.T) {
	c := diff.Change{Kind: "Deployment", Name: "new", Type: diff.Added}
	var buf bytes.Buffer
	if err := New(&buf, Terminal).WithColor(true).Render([]diff.Change{c}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), ansiGreen) {
		t.Errorf("expected green ANSI code for added resource, got: %q", buf.String())
	}
}

func TestTerminal_Color_RemovedResourceIsRed(t *testing.T) {
	c := diff.Change{Kind: "Deployment", Name: "old", Type: diff.Removed}
	var buf bytes.Buffer
	if err := New(&buf, Terminal).WithColor(true).Render([]diff.Change{c}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), ansiRed) {
		t.Errorf("expected red ANSI code for removed resource, got: %q", buf.String())
	}
}

func TestTerminal_Color_HighRiskIsBoldRed(t *testing.T) {
	var buf bytes.Buffer
	if err := New(&buf, Terminal).WithColor(true).Render([]diff.Change{sampleChange}, []risk.RiskFlag{sampleFlag}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), ansiBoldRed) {
		t.Errorf("expected bold red ANSI code for HIGH severity, got: %q", buf.String())
	}
}

func TestTerminal_Color_AlignmentPreserved(t *testing.T) {
	// The padded label must be the same visual width with and without color.
	// We verify by stripping ANSI codes and checking the plain-text alignment.
	withColor := func(out string) string {
		// Crude ANSI stripper sufficient for this test.
		result := strings.ReplaceAll(out, ansiYellow, "")
		result = strings.ReplaceAll(result, ansiRed, "")
		result = strings.ReplaceAll(result, ansiGreen, "")
		result = strings.ReplaceAll(result, ansiReset, "")
		return result
	}
	var noColorBuf, colorBuf bytes.Buffer
	if err := New(&noColorBuf, Terminal).Render([]diff.Change{sampleChange}, nil); err != nil {
		t.Fatal(err)
	}
	if err := New(&colorBuf, Terminal).WithColor(true).Render([]diff.Change{sampleChange}, nil); err != nil {
		t.Fatal(err)
	}
	if withColor(colorBuf.String()) != noColorBuf.String() {
		t.Errorf("color output does not match plain output after stripping ANSI codes.\nplain:   %q\nstripped:%q",
			noColorBuf.String(), withColor(colorBuf.String()))
	}
}

// unknown format

func TestRender_UnknownFormat(t *testing.T) {
	var buf bytes.Buffer
	err := New(&buf, "xml").Render(nil, nil)
	if err == nil {
		t.Fatal("expected error for unknown format, got nil")
	}
}
