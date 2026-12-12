package cmd

import "github.com/spf13/cobra"

func registerRetiredCommands(root *cobra.Command) {
	messages := map[string]string{
		"server": "ddx server was removed. Remove any installed background service using the README instructions at https://github.com/DocumentDrivenDX/ddx#upgrading-from-a-release-with-the-server. Use ddx doc browse for documents.",
		"worker": "ddx worker was removed with the DDx work loop. Run your agent directly.",
		"try":    "ddx try was removed with the DDx work loop. Run your agent directly.",
		"work":   "ddx work was removed. Run your agent directly.",
		"run":    "ddx run was removed. Run your agent directly.",
	}
	for name, message := range messages {
		root.AddCommand(&cobra.Command{
			Use:                name,
			Hidden:             true,
			DisableFlagParsing: true,
			SilenceErrors:      true,
			SilenceUsage:       true,
			PersistentPreRun:   func(*cobra.Command, []string) {},
			RunE: func(cmd *cobra.Command, _ []string) error {
				cmd.PrintErrln(message)
				return NewExitError(ExitCodeGeneralError, "")
			},
		})
	}

	root.InitDefaultHelpCmd()
	for _, help := range root.Commands() {
		if help.Name() != "help" {
			continue
		}
		defaultHelp := help.Run
		help.PersistentPreRun = func(*cobra.Command, []string) {}
		help.RunE = func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				if message, retired := messages[args[0]]; retired {
					cmd.SilenceErrors = true
					cmd.SilenceUsage = true
					cmd.PrintErrln(message)
					return NewExitError(ExitCodeGeneralError, "")
				}
			}
			defaultHelp(cmd, args)
			return nil
		}
		break
	}
}
