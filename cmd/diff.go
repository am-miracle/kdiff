package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

// outputFormat is a named string so invalid values produce a clear error that
// echoes exactly what the user typed, rather than an opaque integer mismatch.
type outputFormat string

const (
	formatTerminal outputFormat = "terminal"
	formatJSON     outputFormat = "json"
)

var outputFlag string

var diffCmd = &cobra.Command{
	Use:   "diff <before> <after>",
	Short: "Diff two Kubernetes manifest files",
	Long: `Compare two Kubernetes YAML files and report added, removed, and modified
resources. Modified resources show exactly which fields changed and flag
any operationally risky differences.`,
	Args: cobra.ExactArgs(2),
	RunE: runDiff,
}

func init() {
	// --output/-o controls rendering. We default to terminal because that's
	// the interactive case; CI pipelines can pass --output json explicitly.
	diffCmd.Flags().StringVarP(&outputFlag, "output", "o", "terminal", `output format: "terminal" or "json"`)
	rootCmd.AddCommand(diffCmd)
}

func runDiff(cmd *cobra.Command, args []string) error {
	beforePath, afterPath := args[0], args[1]

	// validate the output format before touching any files. Failing fast here
	// gives a clearer error than letting an invalid format propagate into the
	// renderer where the context is gone.
	format := outputFormat(outputFlag)
	if format != formatTerminal && format != formatJSON {
		return fmt.Errorf("unknown output format %q: must be %q or %q", outputFlag, formatTerminal, formatJSON)
	}

	// each stage is a pure function over its inputs; errors surface here and
	// are returned to Cobra, which handles printing and exit codes.

	_, _ = beforePath, afterPath
	return nil
}
