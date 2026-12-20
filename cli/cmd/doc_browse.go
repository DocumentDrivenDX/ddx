package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/web"
	"github.com/spf13/cobra"
)

func (f *CommandFactory) newDocBrowseCommand() *cobra.Command {
	var flags []string
	var port int
	var workspace string
	command := &cobra.Command{
		Use:              "browse",
		Short:            "Browse and search a temporary copy of local documents",
		Long:             "The browser serves a sanitized copy of the project's documents from the Truss store carried inside the DDx binary. It starts on Linux (amd64, arm64) and Apple-silicon Macs running as a non-root user; on Windows, Intel Macs and root sessions it stops with the reason. Every other ddx doc command works unchanged on all platforms.",
		Args:             cobra.NoArgs,
		PersistentPreRun: func(*cobra.Command, []string) {},
		SilenceUsage:     true,
		RunE: func(cmd *cobra.Command, _ []string) (runErr error) {
			// Keep Go heap and page scavenging bounded on large libraries (25k–100k
			// documents) so Go + private PostgreSQL stays well under the 1,200 MB
			// first-start memory cap unless the operator sets GOMEMLIMIT explicitly.
			if os.Getenv("GOMEMLIMIT") == "" {
				prev := debug.SetMemoryLimit(768 << 20)
				defer debug.SetMemoryLimit(prev)
			}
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

			app, err := web.BrowserBundle()
			if err != nil {
				return err
			}
			plan, err := docbrowser.PrepareWorkspace(workspace, port, cmd.Flags().Changed("port"))
			if err != nil {
				return err
			}
			port = plan.Port
			listener, err := docbrowser.Listen(docbrowser.Options{Port: port, App: app})
			if err != nil {
				return fmt.Errorf("listen for document browser: %w", err)
			}
			defer func() { _ = listener.Close() }()
			ctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()
			release, err := plan.Reserve()
			if err != nil {
				return err
			}
			store, err := graphstore.OpenTruss(ctx, plan.Dir, "")
			if err != nil {
				// A failed start leaves no port reservation behind.
				return errors.Join(fmt.Errorf("open the document graph store: %w", err), release())
			}
			sync := docbrowser.NewSync(listener, store, projects, cmd.ErrOrStderr())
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
	return command
}
