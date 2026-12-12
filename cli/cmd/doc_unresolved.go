package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
	"github.com/spf13/cobra"
)

func (f *CommandFactory) newDocUnresolvedCommand() *cobra.Command {
	var flags []string
	command := &cobra.Command{
		Use:   "unresolved",
		Short: "List unresolved document references in the selected projects",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			projects := make([]scan.Config, 0, len(flags))
			for _, arg := range flags {
				name, path, named := strings.Cut(arg, "=")
				if !named {
					name, path = "", name
				} else if name == "" {
					return errors.New("project name is required before '='")
				}
				projects = append(projects, scan.Config{Name: name, Path: path})
			}
			if len(projects) == 0 {
				projects = append(projects, scan.Config{Path: f.WorkingDir})
			}
			set, err := scan.Load(cmd.Context(), projects)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(set.Unresolved) == 0 {
				_, err := fmt.Fprintln(out, "No unresolved references.")
				return err
			}
			for _, unresolved := range set.Unresolved {
				var line strings.Builder
				fmt.Fprintf(&line, "%s: %s: %s: %s", unresolved.Project, unresolved.Path, unresolved.Reference, unresolved.Reason)
				for _, suggestion := range unresolved.Suggestions {
					fmt.Fprintf(&line, "; did you mean %s (%q)?", suggestion.Ref, suggestion.Title)
				}
				if _, err := fmt.Fprintln(out, line.String()); err != nil {
					return err
				}
			}
			return nil
		},
	}
	command.Flags().StringArrayVar(&flags, "project", nil, "Project checkout, as [name=]path (repeatable)")
	return command
}
