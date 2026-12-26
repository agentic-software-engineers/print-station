package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	printstation "github.com/agentic-software-engineers/print-station"
)

// newLicenses is the command that prints the licenses.
func newLicenses() *cobra.Command {
	return &cobra.Command{
		Use:   "licenses",
		Short: "Show the licenses of Print Station and of the works it contains",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), printstation.Licenses())
			return err
		},
	}
}
