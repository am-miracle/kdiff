package cmd

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/am-miracle/kdiff/internal/diff"
	"github.com/am-miracle/kdiff/internal/loader"
	"github.com/am-miracle/kdiff/internal/parser"
	"github.com/am-miracle/kdiff/internal/risk"
	"github.com/spf13/cobra"
)

// outputFormat is a named string so invalid values produce a clear error that
// echoes exactly what the user typed, rather than an opaque integer mismatch.
type outputFormat string

const (
	formatTerminal outputFormat = "terminal"
	formatJSON     outputFormat = "json"
)

func newDiffCmd() *cobra.Command {
	var outputFlag string

	cmd := &cobra.Command{
		Use:   "diff <before> <after>",
		Short: "Diff two Kubernetes manifest files",
		Long: `Compare two Kubernetes YAML files and report which resources were added,
removed, or modified. Modified resources show which fields changed and flag
operationally risky differences with severity levels.`,
		Args: cobra.ExactArgs(2),
	}

	// --output/-o controls rendering. We default to terminal because that's
	// the interactive case; CI pipelines can pass --output json explicitly.
	cmd.Flags().StringVarP(&outputFlag, "output", "o", "terminal", `output format: "terminal" or "json"`)

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return runDiff(cmd, args, outputFlag)
	}

	return cmd
}

func runDiff(cmd *cobra.Command, args []string, outputFlag string) error {
	beforePath, afterPath := args[0], args[1]

	// Validate the output format before touching any files. Failing fast here
	// gives a clearer error than letting an invalid format propagate into the
	// renderer where the context is gone.
	format := outputFormat(outputFlag)
	if format != formatTerminal && format != formatJSON {
		return fmt.Errorf("unknown output format %q: must be %q or %q", outputFlag, formatTerminal, formatJSON)
	}

	beforeDocs, err := loader.Load(beforePath)
	if err != nil {
		return err
	}
	afterDocs, err := loader.Load(afterPath)
	if err != nil {
		return err
	}

	beforeResources, err := parser.Parse(beforeDocs)
	if err != nil {
		return fmt.Errorf("%s: %w", beforePath, err)
	}
	afterResources, err := parser.Parse(afterDocs)
	if err != nil {
		return fmt.Errorf("%s: %w", afterPath, err)
	}

	changes := diff.Compare(beforeResources, afterResources)
	flags := risk.Analyze(changes)

	// TODO(week3): replace ad-hoc renderers below with render.New(format).Render(changes, flags)

	w := cmd.OutOrStdout()
	if format == formatJSON {
		return renderJSON(w, changes, flags)
	}
	return renderTerminal(w, changes, flags)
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

func renderTerminal(w io.Writer, changes []diff.Change, flags []risk.RiskFlag) error {
	if len(changes) == 0 {
		fmt.Fprintln(w, "no differences found")
		return nil
	}
	for _, c := range changes {
		fmt.Fprintf(w, "%-10s %s %s\n", changeTypeLabel[c.Type], c.Kind, resourceID(c))
		for _, f := range c.Fields {
			before, after := formatValue(f.Before), formatValue(f.After)
			fmt.Fprintf(w, "  %-55s %s → %s\n", f.Path, before, after)
		}
	}
	if len(flags) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "risk flags:")
		for _, f := range flags {
			if f.Path != "" {
				fmt.Fprintf(w, "  [%s] %s — %s (%s)\n", severityLabel[f.Severity], f.Rule, f.Message, f.Path)
			} else {
				fmt.Fprintf(w, "  [%s] %s — %s\n", severityLabel[f.Severity], f.Rule, f.Message)
			}
		}
	}
	return nil
}

func formatValue(v any) string {
	if v == nil {
		return "(removed)"
	}
	return fmt.Sprintf("%v", v)
}

type fieldChangeJSON struct {
	Path   string `json:"path"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

// changeJSON is the wire shape for a single change in JSON output.
type changeJSON struct {
	Type      string            `json:"type"`
	Kind      string            `json:"kind"`
	Namespace string            `json:"namespace,omitempty"`
	Name      string            `json:"name"`
	Fields    []fieldChangeJSON `json:"fields,omitempty"`
}

// riskFlagJSON is the wire shape for a risk flag in JSON output.
type riskFlagJSON struct {
	Severity string `json:"severity"`
	Rule     string `json:"rule"`
	Message  string `json:"message"`
	Path     string `json:"path,omitempty"`
}

func renderJSON(w io.Writer, changes []diff.Change, flags []risk.RiskFlag) error {
	out := make([]changeJSON, len(changes))
	for i, c := range changes {
		fields := make([]fieldChangeJSON, len(c.Fields))
		for j, f := range c.Fields {
			fields[j] = fieldChangeJSON{
				Path:   f.Path.String(),
				Before: f.Before,
				After:  f.After,
			}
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

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		Changes   []changeJSON   `json:"changes"`
		RiskFlags []riskFlagJSON `json:"risk_flags"`
	}{Changes: out, RiskFlags: outFlags})
}
