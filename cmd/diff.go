package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/am-miracle/kdiff/internal/diff"
	"github.com/am-miracle/kdiff/internal/loader"
	"github.com/am-miracle/kdiff/internal/parser"
	"github.com/am-miracle/kdiff/internal/render"
	"github.com/am-miracle/kdiff/internal/risk"
	"github.com/spf13/cobra"
)

func newDiffCmd() *cobra.Command {
	var outputFlag string
	var forceColor bool

	cmd := &cobra.Command{
		Use:   "diff <before> <after>",
		Short: "Diff two Kubernetes manifest files",
		Long: `Compare two Kubernetes YAML files and report which resources were added,
removed, or modified. Modified resources show which fields changed and flag
operationally risky differences with severity levels.`,
		Args: cobra.ExactArgs(2),
	}

	cmd.Flags().StringVarP(&outputFlag, "output", "o", "terminal", `output format: "terminal" or "json"`)
	cmd.Flags().BoolVar(&forceColor, "color", false, "force color output even when not writing to a terminal")

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return runDiff(cmd, args, outputFlag, forceColor)
	}

	return cmd
}

func runDiff(cmd *cobra.Command, args []string, outputFlag string, forceColor bool) error {
	beforePath, afterPath := args[0], args[1]

	format := render.Format(outputFlag)
	if format != render.Terminal && format != render.JSON {
		return fmt.Errorf("unknown output format %q: must be %q or %q", outputFlag, render.Terminal, render.JSON)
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

	if err := diff.CheckDuplicates(beforeResources); err != nil {
		return fmt.Errorf("%s: %w", beforePath, err)
	}
	if err := diff.CheckDuplicates(afterResources); err != nil {
		return fmt.Errorf("%s: %w", afterPath, err)
	}

	changes := diff.Compare(beforeResources, afterResources)
	flags := risk.Analyze(changes)

	w := cmd.OutOrStdout()
	useColor := format == render.Terminal && (forceColor || isTerminal(w))
	return render.New(w, format).WithColor(useColor).Render(changes, flags)
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
