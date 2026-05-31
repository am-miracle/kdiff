package render

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/am-miracle/kdiff/internal/diff"
	"github.com/am-miracle/kdiff/internal/risk"
)

type Format string

const (
	Terminal Format = "terminal"
	JSON     Format = "json"
)

const (
	ansiReset   = "\033[0m"
	ansiRed     = "\033[31m"
	ansiGreen   = "\033[32m"
	ansiYellow  = "\033[33m"
	ansiBoldRed = "\033[1;31m"
)

var changeTypeColor = map[diff.ChangeType]string{
	diff.Added:    ansiGreen,
	diff.Removed:  ansiRed,
	diff.Modified: ansiYellow,
}

var severityColor = map[risk.Severity]string{
	risk.High:   ansiBoldRed,
	risk.Medium: ansiYellow,
}

type Renderer struct {
	w            io.Writer
	format       Format
	colorEnabled bool
}

func New(w io.Writer, format Format) *Renderer {
	return &Renderer{w: w, format: format}
}

func (r *Renderer) WithColor(enabled bool) *Renderer {
	r.colorEnabled = enabled
	return r
}

func (r *Renderer) Render(changes []diff.Change, flags []risk.RiskFlag) error {
	switch r.format {
	case JSON:
		return r.renderJSON(changes, flags)
	case Terminal:
		return r.renderTerminal(changes, flags)
	default:
		return fmt.Errorf("unknown output format %q", r.format)
	}
}

func (r *Renderer) colorize(code, s string) string {
	if !r.colorEnabled {
		return s
	}
	return code + s + ansiReset
}

var changeTypeLabel = map[diff.ChangeType]string{
	diff.Added:    "added",
	diff.Removed:  "removed",
	diff.Modified: "modified",
}

var severityLabel = map[risk.Severity]string{
	risk.High:   "HIGH",
	risk.Medium: "MEDIUM",
}

func resourceID(c diff.Change) string {
	if c.Namespace != "" {
		return c.Namespace + "/" + c.Name
	}
	return c.Name
}

func formatBeforeValue(v any) string {
	if v == nil {
		return "(added)"
	}
	return fmt.Sprintf("%v", v)
}

func formatAfterValue(v any) string {
	if v == nil {
		return "(removed)"
	}
	return fmt.Sprintf("%v", v)
}

func (r *Renderer) renderTerminal(changes []diff.Change, flags []risk.RiskFlag) error {
	if len(changes) == 0 {
		fmt.Fprintln(r.w, "no differences found")
		return nil
	}
	for _, c := range changes {
		label := r.colorize(changeTypeColor[c.Type], fmt.Sprintf("%-10s", changeTypeLabel[c.Type]))
		fmt.Fprintf(r.w, "%s %s %s\n", label, c.Kind, resourceID(c))
		for _, f := range c.Fields {
			before := r.colorize(ansiRed, formatBeforeValue(f.Before))
			after := r.colorize(ansiGreen, formatAfterValue(f.After))
			fmt.Fprintf(r.w, "  %-55s %s → %s\n", f.Path, before, after)
		}
	}
	if len(flags) > 0 {
		fmt.Fprintln(r.w)
		fmt.Fprintln(r.w, "risk flags:")
		for _, f := range flags {
			sev := r.colorize(severityColor[f.Severity], "["+severityLabel[f.Severity]+"]")
			if f.Path != "" {
				fmt.Fprintf(r.w, "  %s %s — %s (%s)\n", sev, f.Rule, f.Message, f.Path)
			} else {
				fmt.Fprintf(r.w, "  %s %s — %s\n", sev, f.Rule, f.Message)
			}
		}
	}
	return nil
}

type fieldChangeJSON struct {
	Path   string `json:"path"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

type changeJSON struct {
	Type      string            `json:"type"`
	Kind      string            `json:"kind"`
	Namespace string            `json:"namespace,omitempty"`
	Name      string            `json:"name"`
	Fields    []fieldChangeJSON `json:"fields,omitempty"`
}

type riskFlagJSON struct {
	Severity string `json:"severity"`
	Rule     string `json:"rule"`
	Message  string `json:"message"`
	Path     string `json:"path,omitempty"`
}

func (r *Renderer) renderJSON(changes []diff.Change, flags []risk.RiskFlag) error {
	out := make([]changeJSON, len(changes))
	for i, c := range changes {
		fields := make([]fieldChangeJSON, len(c.Fields))
		for j, f := range c.Fields {
			fields[j] = fieldChangeJSON{Path: f.Path.String(), Before: f.Before, After: f.After}
		}
		out[i] = changeJSON{
			Type:      changeTypeLabel[c.Type],
			Kind:      c.Kind,
			Namespace: c.Namespace,
			Name:      c.Name,
			Fields:    fields,
		}
	}

	outFlags := make([]riskFlagJSON, len(flags))
	for i, f := range flags {
		outFlags[i] = riskFlagJSON{
			Severity: severityLabel[f.Severity],
			Rule:     f.Rule,
			Message:  f.Message,
			Path:     f.Path,
		}
	}

	enc := json.NewEncoder(r.w)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		Changes   []changeJSON   `json:"changes"`
		RiskFlags []riskFlagJSON `json:"risk_flags"`
	}{Changes: out, RiskFlags: outFlags})
}
