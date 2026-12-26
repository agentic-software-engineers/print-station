// Package cli holds the commands of the command line.
package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/print-station/internal/config"
)

// New is the command print-station with all its commands.
func New(version string) *cobra.Command {
	root := &cobra.Command{
		Use:   "print-station",
		Short: "One simple page for the 3D printers at home",
		Long: "One simple page for the 3D printers at home.\n\n" +
			"The settings and files are in ~/.config/print-station. " + config.HomeVariable + " names another folder.",
		Version: version,
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
		// main prints the error, without the usage text.
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetVersionTemplate(fmt.Sprintf("print-station %s\n", version))
	root.AddCommand(newServe(version), newService(), newUninstall(), newLicenses())
	return root
}
