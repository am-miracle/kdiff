package cmd

import (
	"os"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "kdiff",
	Short: "Semantic diff for Kubernetes manifests",
	Long: `kdiff compares two Kubernetes YAML manifests and reports what changed.

Unlike a raw text diff, it understands resource identity and flags operationally
risky changes, replica decreases, image mutations, removed health checks, and more.

Think terraform plan, but for Kubernetes YAML.`,
}

// execute is the single entry point called from main. Cobra handles printing
// its own errors, so we only need to exit non-zero when something went wrong.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
