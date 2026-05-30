package cmd

import (
	"os"

	"github.com/spf13/cobra"
)

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "kdiff",
		Short: "Semantic diff for Kubernetes manifests",
		Long: `kdiff compares two Kubernetes YAML manifests and reports what changed.

Unlike a raw text diff, it understands resource identity and flags operationally
risky changes, replica decreases, image mutations, removed health checks, and more.

Think terraform plan, but for Kubernetes YAML.`,
	}
	root.AddCommand(newDiffCmd())
	return root
}

// execute is the single entry point called from main.
func Execute() {
	if err := newRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}
