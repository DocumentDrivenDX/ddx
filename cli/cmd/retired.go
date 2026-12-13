package cmd

import (
	"strings"

	"github.com/spf13/cobra"
)

const (
	upgradeNotesURL  = "https://github.com/DocumentDrivenDX/ddx/blob/main/CHANGELOG.md#upgrade-notes-for-the-document-tool-release"
	retiredDoctorFix = "ddx doctor --fix was removed. See " + upgradeNotesURL + " for manual Git config repair."
)

func retiredNotice(cmd *cobra.Command, message string) error {
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.PrintErrln(message)
	return NewExitError(ExitCodeGeneralError, "")
}

func registerRetiredCommands(root *cobra.Command) {
	messages := map[string]string{
		"server": "ddx server was removed. Remove any installed background service using the upgrade instructions at " + upgradeNotesURL + ". Use ddx doc browse for documents.",
		"worker": "ddx worker was removed with the DDx work loop. Run your agent directly.",
		"try":    "ddx try was removed with the DDx work loop. Run your agent directly.",
		"work":   "ddx work was removed. Run your agent directly.",
		"run":    "ddx run was removed. Run your agent directly.",

		"exec":                "ddx exec was removed. Run your agent directly.",
		"metric":              "ddx metric was removed. Use your agent's reporting.",
		"metrics":             "ddx metrics was removed. Use your agent's reporting.",
		"ac":                  "ddx ac was removed. Run the acceptance checks directly.",
		"log":                 "ddx log was removed. Use ddx doc history for document history or your agent's logs for runs.",
		"status":              "ddx status was removed. Use ddx doc changed to inspect document changes.",
		"sync":                "ddx sync was removed. Use your usual Git workflow.",
		"bead":                "ddx bead was removed. Existing project records can still be read as files or from Git history.",
		"checkpoint":          "ddx checkpoint was removed. Review and commit the files using Git.",
		"project":             "ddx project was removed. Run DDx from the desired project directory.",
		"cleanup":             "ddx cleanup was removed. See " + upgradeNotesURL + " for manual cleanup.",
		"artifact regenerate": "ddx artifact regenerate was removed. Update the artifact directly and use ddx artifact check-in.",
	}
	for path, message := range messages {
		parent := root
		name := path
		if group, child, nested := strings.Cut(path, " "); nested {
			parent, _, _ = root.Find([]string{group})
			name = child
		}
		var aliases []string
		if name == "bead" {
			aliases = []string{"beads"}
		}
		parent.AddCommand(&cobra.Command{
			Use:                name,
			Aliases:            aliases,
			Hidden:             true,
			DisableFlagParsing: true,
			PersistentPreRun:   func(*cobra.Command, []string) {},
			RunE: func(cmd *cobra.Command, _ []string) error {
				return retiredNotice(cmd, message)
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
			target, _, err := root.Find(args)
			if err == nil && target != root {
				path := strings.TrimPrefix(target.CommandPath(), root.Name()+" ")
				if message, retired := messages[path]; retired {
					return retiredNotice(cmd, message)
				}
			}
			defaultHelp(cmd, args)
			return nil
		}
		break
	}
}
