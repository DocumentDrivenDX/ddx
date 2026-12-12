package cmd

import "github.com/spf13/cobra"

func registerRetiredCommands(root *cobra.Command) {
	for _, command := range []struct {
		name    string
		message string
	}{
		{"server", "ddx server was removed. Use ddx doc browse to browse documents."},
		{"worker", "ddx worker was removed with the DDx work loop. Run your agent directly."},
		{"try", "ddx try was removed with the DDx work loop. Run your agent directly."},
		{"work", "ddx work was removed. Run your agent directly."},
		{"run", "ddx run was removed. Run your agent directly."},
	} {
		root.AddCommand(&cobra.Command{
			Use:                command.name,
			Hidden:             true,
			DisableFlagParsing: true,
			SilenceErrors:      true,
			SilenceUsage:       true,
			PersistentPreRun:   func(*cobra.Command, []string) {},
			RunE: func(cmd *cobra.Command, _ []string) error {
				cmd.PrintErrln(command.message)
				return NewExitError(ExitCodeGeneralError, "")
			},
		})
	}
}
