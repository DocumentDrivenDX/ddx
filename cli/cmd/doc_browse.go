package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
	"github.com/DocumentDrivenDX/ddx/internal/server"
	"github.com/spf13/cobra"
)

func (f *CommandFactory) newDocBrowseCommand() *cobra.Command {
	var flags []string
	var port int
	var workspace string
	var noTruss bool
	command := &cobra.Command{
		Use: "browse", Short: "Browse and search a temporary copy of local documents",
		Args:             cobra.NoArgs,
		PersistentPreRun: func(*cobra.Command, []string) {},
		SilenceUsage:     true,
		RunE: func(cmd *cobra.Command, _ []string) (runErr error) {
			projects := make([]scan.Config, 0, len(flags))
			for _, flag := range flags {
				name, path, ok := strings.Cut(flag, "=")
				if !ok || name == "" || path == "" {
					return fmt.Errorf("invalid --project %q: expected name=path", flag)
				}
				projects = append(projects, scan.Config{Name: name, Path: path})
			}
			if len(projects) == 0 {
				projects = append(projects, scan.Config{Path: f.WorkingDir})
			}
			if port < 1 || port > 65535 {
				return errors.New("--port must be between 1 and 65535")
			}

			var dir string
			var err error
			if !noTruss && graphstore.TrussEnabled {
				dir, port, err = docbrowser.Workspace(workspace, port, cmd.Flags().Changed("port"))
				if err != nil {
					return err
				}
			}
			listener, err := docbrowser.Listen(docbrowser.Options{Port: port, App: server.DocumentBrowserAssets()})
			if err != nil {
				return fmt.Errorf("listen for document browser: %w", err)
			}
			ctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()
			var store graphstore.ManagedStore
			var unavailable error
			if !noTruss {
				store, unavailable = graphstore.OpenTruss(ctx, dir, "")
			}
			sync := docbrowser.NewSyncWithTruss(listener, store, unavailable, projects)
			defer func() {
				cancel()
				runErr = errors.Join(runErr, sync.Close())
			}()
			done := make(chan error, 1)
			go func() { done <- listener.Serve(ctx) }()
			if err := sync.Refresh(ctx); err != nil {
				cancel()
				serveErr := <-done
				if cmd.Context().Err() != nil {
					return serveErr
				}
				return errors.Join(err, serveErr)
			}
			out := cmd.OutOrStdout()
			if _, err := fmt.Fprintln(out, listener.LaunchURL()); err != nil {
				return err
			}
			if _, err := fmt.Fprintln(out, "Press Enter for another sign-in link. Ctrl-C stops the server."); err != nil {
				return err
			}
			in := cmd.InOrStdin()
			go func() {
				input := bufio.NewScanner(in)
				for input.Scan() && ctx.Err() == nil {
					if _, err := fmt.Fprintln(out, listener.LaunchURL()); err != nil {
						return
					}
				}
			}()
			return <-done
		},
	}
	command.Flags().StringArrayVar(&flags, "project", nil, "Project checkout as name=path (repeatable, defaults to the current project)")
	command.Flags().IntVar(&port, "port", docbrowser.DefaultPort, "Loopback port")
	command.Flags().StringVar(&workspace, "workspace", "default", "Truss workspace name")
	command.Flags().BoolVar(&noTruss, "no-truss", false, "Use the in-memory graph store without starting Truss")
	return command
}
