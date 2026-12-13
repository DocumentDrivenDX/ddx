package cmd

import (
	"github.com/spf13/cobra"
)

func (f *CommandFactory) newArtifactCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "artifact",
		Aliases: []string{"artifacts"},
		Short:   "Check artifacts in and out",
		Long: `check-in and check-out drive the authoring cycle of an artifact whose
ddx.authoring.home is external-tool: check-out marks the body as not dependable
while the document is edited in its tool, and check-in extracts the committed
export back into the body so the Markdown is once again the read surface.`,
		Run: func(cmd *cobra.Command, args []string) {
			_ = cmd.Help()
		},
	}

	cmd.AddCommand(f.newArtifactCheckInCommand())
	cmd.AddCommand(f.newArtifactCheckOutCommand())
	return cmd
}
