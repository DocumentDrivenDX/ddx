package cmd

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/DocumentDrivenDX/ddx/internal/persona"
)

var (
	Version = "dev"
	Commit  = "unknown"
	Date    = "unknown"
)

// Banner for DDx
const banner = `
██████  ██████  ██   ██
██   ██ ██   ██  ██ ██
██   ██ ██   ██   ███
██   ██ ██   ██  ██ ██
██████  ██████  ██   ██

Document-Driven Development eXperience
`

// Global root command is only used for the main executable.
// Tests should use NewRootCommand() from command_factory.go instead.
var rootCmd *cobra.Command

// Execute adds all child commands to the root command and sets flags appropriately.
func Execute(workingDir string) error {
	// Initialize the global root command for the main executable
	if rootCmd == nil {
		factory := NewCommandFactory(workingDir)
		rootCmd = factory.NewRootCommand()
	}
	// Keep the persona package on the production graph so deadcode RTA sees
	// the CLI-backed constructors and methods that cobra callbacks use.
	persona.KeepReachabilityForDeadcode()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := executeRootCommand(rootCmd, ctx, stop)
	if err != nil && errors.Is(err, context.Canceled) {
		return NewExitError(130, "")
	}
	return err
}
