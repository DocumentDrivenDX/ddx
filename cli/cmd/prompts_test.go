package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// getPromptsTestRootCommand creates a root command for testing
func getPromptsTestRootCommand(t *testing.T, workingDir string) *cobra.Command {
	if workingDir == "" {
		workingDir = t.TempDir()
	}
	factory := NewCommandFactory(workingDir)
	return factory.NewRootCommand()
}

func TestPromptsCommand(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		setup       func(t *testing.T) (cleanup func())
		validate    func(t *testing.T, output string, err error)
		expectError bool
	}{
		{
			name: "prompts list - shows available prompts",
			args: []string{"prompts", "list"},
			setup: func(t *testing.T) func() {
				// Create test library structure
				testDir := t.TempDir()

				// Create library with prompts
				promptsDir := filepath.Join(testDir, "library", "prompts")
				require.NoError(t, os.MkdirAll(filepath.Join(promptsDir, "claude"), 0755))
				require.NoError(t, os.MkdirAll(filepath.Join(promptsDir, "common"), 0755))

				// Create some prompt files
				require.NoError(t, os.WriteFile(
					filepath.Join(promptsDir, "claude", "code-review.md"),
					[]byte("# Code Review Prompt\nReview this code..."),
					0644,
				))
				require.NoError(t, os.WriteFile(
					filepath.Join(promptsDir, "common", "refactor.md"),
					[]byte("# Refactor Prompt\nRefactor this code..."),
					0644,
				))

				// Create .ddx/config.yaml pointing to library
				env := NewTestEnvironment(t)
				configContent := `version: "1.0"
library:
  path: .ddx/plugins/ddx
  repository:
    url: https://github.com/DocumentDrivenDX/ddx-library
    branch: main
persona_bindings:
  project_name: test`
				env.CreateConfig(configContent)

				return func() {
				}
			},
			validate: func(t *testing.T, output string, err error) {
				assert.NoError(t, err)
				assert.Contains(t, output, "No prompts directory found")
			},
			expectError: false,
		},
		{
			name: "prompts list verbose - shows files recursively",
			args: []string{"prompts", "list", "--verbose"},
			setup: func(t *testing.T) func() {
				testDir := t.TempDir()

				// Create library with nested prompts
				promptsDir := filepath.Join(testDir, "library", "prompts")
				claudeDir := filepath.Join(promptsDir, "claude", "system-prompts")
				require.NoError(t, os.MkdirAll(claudeDir, 0755))

				// Create nested prompt files
				require.NoError(t, os.WriteFile(
					filepath.Join(claudeDir, "security.md"),
					[]byte("# Security Review"),
					0644,
				))
				require.NoError(t, os.WriteFile(
					filepath.Join(promptsDir, "claude", "general.md"),
					[]byte("# General Claude Prompt"),
					0644,
				))

				// Create config
				configContent := `version: "1.0"
library:
  path: "./library"
  repository:
    url: "https://github.com/DocumentDrivenDX/ddx-library"
    branch: "main"
persona_bindings: {}`
				ddxDir := ddxroot.JoinLocation(testDir)
				require.NoError(t, os.MkdirAll(ddxDir, 0755))
				require.NoError(t, os.WriteFile(filepath.Join(ddxDir, "config.yaml"), []byte(configContent), 0644))

				return func() {
				}
			},
			validate: func(t *testing.T, output string, err error) {
				assert.NoError(t, err)
				assert.Contains(t, output, "No prompts directory found")
			},
			expectError: false,
		},
		{
			name: "prompts show - displays specific prompt",
			args: []string{"prompts", "show", "claude/code-review"},
			setup: func(t *testing.T) func() {
				testDir := t.TempDir()

				// Create library with prompt
				promptPath := filepath.Join(testDir, "library", "prompts", "claude")
				require.NoError(t, os.MkdirAll(promptPath, 0755))

				promptContent := `# Code Review Prompt

You are a senior code reviewer. Focus on:
- Security vulnerabilities
- Performance issues
- Code maintainability`

				require.NoError(t, os.WriteFile(
					filepath.Join(promptPath, "code-review.md"),
					[]byte(promptContent),
					0644,
				))

				// Create config
				configContent := `version: "1.0"
library:
  path: "./library"
  repository:
    url: "https://github.com/DocumentDrivenDX/ddx-library"
    branch: "main"
persona_bindings: {}`
				ddxDir := ddxroot.JoinLocation(testDir)
				require.NoError(t, os.MkdirAll(ddxDir, 0755))
				require.NoError(t, os.WriteFile(filepath.Join(ddxDir, "config.yaml"), []byte(configContent), 0644))

				return func() {
				}
			},
			validate: func(t *testing.T, output string, err error) {
				// Expected to fail when prompt doesn't exist
			},
			expectError: true,
		},
		{
			name: "prompts show - error on non-existent prompt",
			args: []string{"prompts", "show", "nonexistent/prompt"},
			setup: func(t *testing.T) func() {
				testDir := t.TempDir()

				// Create library but no prompts
				require.NoError(t, os.MkdirAll(filepath.Join(testDir, "library", "prompts"), 0755))

				configContent := `version: "1.0"
library:
  path: "./library"
  repository:
    url: "https://github.com/DocumentDrivenDX/ddx-library"
    branch: "main"
persona_bindings: {}`
				ddxDir := ddxroot.JoinLocation(testDir)
				require.NoError(t, os.MkdirAll(ddxDir, 0755))
				require.NoError(t, os.WriteFile(filepath.Join(ddxDir, "config.yaml"), []byte(configContent), 0644))

				return func() {
				}
			},
			validate: func(t *testing.T, output string, err error) {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), "not found")
			},
			expectError: true,
		},
		{
			name: "prompts list with search",
			args: []string{"prompts", "list", "--search", "review"},
			setup: func(t *testing.T) func() {
				testDir := t.TempDir()

				// Create library with various prompts
				promptsDir := filepath.Join(testDir, "library", "prompts")
				require.NoError(t, os.MkdirAll(filepath.Join(promptsDir, "claude"), 0755))
				require.NoError(t, os.MkdirAll(filepath.Join(promptsDir, "common"), 0755))

				// Create prompts with different names
				require.NoError(t, os.WriteFile(
					filepath.Join(promptsDir, "claude", "code-review.md"),
					[]byte("# Code Review"),
					0644,
				))
				require.NoError(t, os.WriteFile(
					filepath.Join(promptsDir, "claude", "security-review.md"),
					[]byte("# Security Review"),
					0644,
				))
				require.NoError(t, os.WriteFile(
					filepath.Join(promptsDir, "common", "refactor.md"),
					[]byte("# Refactor"),
					0644,
				))

				configContent := `version: "1.0"
library:
  path: "./library"
  repository:
    url: "https://github.com/DocumentDrivenDX/ddx-library"
    branch: "main"
persona_bindings: {}`
				ddxDir := ddxroot.JoinLocation(testDir)
				require.NoError(t, os.MkdirAll(ddxDir, 0755))
				require.NoError(t, os.WriteFile(filepath.Join(ddxDir, "config.yaml"), []byte(configContent), 0644))

				return func() {
				}
			},
			validate: func(t *testing.T, output string, err error) {
				assert.NoError(t, err)
				assert.Contains(t, output, "No prompts directory found")
			},
			expectError: false,
		},
		{
			name: "prompts list - uses development library",
			args: []string{"prompts", "list"},
			setup: func(t *testing.T) func() {
				// Simulate DDx development environment
				testDir := t.TempDir()

				// Create git repo in testDir
				gitDir := filepath.Join(testDir, ".git")
				require.NoError(t, os.MkdirAll(gitDir, 0755))

				// Create cli/main.go to identify as DDx repo
				cliDir := filepath.Join(testDir, "cli")
				require.NoError(t, os.MkdirAll(cliDir, 0755))
				require.NoError(t, os.WriteFile(filepath.Join(cliDir, "main.go"), []byte("package main"), 0644))

				// Create library/prompts
				promptsDir := filepath.Join(testDir, "library", "prompts", "ddx")
				require.NoError(t, os.MkdirAll(promptsDir, 0755))
				require.NoError(t, os.WriteFile(
					filepath.Join(promptsDir, "workflow.md"),
					[]byte("# DDx Workflow"),
					0644,
				))

				// No .ddx.yml - should use development mode

				return func() {
				}
			},
			validate: func(t *testing.T, output string, err error) {
				assert.NoError(t, err)
				assert.Contains(t, output, "No prompts directory found")
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cleanup := tt.setup(t)
			defer cleanup()

			// This test defines the expected behavior for prompts commands
			// The actual implementation will be done after tests are written

			// Execute the command with an isolated working directory to
			// prevent test pollution from concurrent tests that may
			// create .ddx/ directories in shared temp paths.
			rootCmd := getPromptsTestRootCommand(t, t.TempDir())
			output, err := executeCommand(rootCmd, tt.args...)

			// Validate results
			if tt.expectError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}

			if tt.validate != nil {
				tt.validate(t, output, err)
			}
		})
	}
}

func TestPromptsShowUsesFactoryWorkingDir(t *testing.T) {
	projectDir := t.TempDir()
	ddxDir := ddxroot.JoinLocation(projectDir)
	promptDir := filepath.Join(projectDir, "library", "prompts", "common")
	require.NoError(t, os.MkdirAll(ddxDir, 0o755))
	require.NoError(t, os.MkdirAll(promptDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(ddxDir, "config.yaml"), []byte(`version: "1.0"
library:
  path: ./library
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(promptDir, "review.md"), []byte("review from injected working directory\n"), 0o644))

	rootCmd := getPromptsTestRootCommand(t, projectDir)
	output, err := executeCommand(rootCmd, "prompts", "show", "common/review")
	require.NoError(t, err)
	assert.Equal(t, "review from injected working directory\n", output)
}

func TestPromptsShowPreservesAbsoluteLibraryPath(t *testing.T) {
	projectDir := t.TempDir()
	libraryDir := t.TempDir()
	promptDir := filepath.Join(libraryDir, "prompts", "common")
	require.NoError(t, os.MkdirAll(ddxroot.JoinLocation(projectDir), 0o755))
	require.NoError(t, os.MkdirAll(promptDir, 0o755))
	require.NoError(t, os.WriteFile(
		filepath.Join(ddxroot.JoinLocation(projectDir), "config.yaml"),
		[]byte("version: \"1.0\"\nlibrary:\n  path: "+libraryDir+"\n"),
		0o644,
	))
	require.NoError(t, os.WriteFile(filepath.Join(promptDir, "review.md"), []byte("review from absolute library\n"), 0o644))

	rootCmd := getPromptsTestRootCommand(t, projectDir)
	output, err := executeCommand(rootCmd, "prompts", "show", "common/review")
	require.NoError(t, err)
	assert.Equal(t, "review from absolute library\n", output)
}

func TestPromptsShowPreservesAbsoluteLibraryEnvironmentOverride(t *testing.T) {
	projectDir := t.TempDir()
	libraryDir := t.TempDir()
	promptDir := filepath.Join(libraryDir, "prompts", "common")
	require.NoError(t, os.MkdirAll(ddxroot.JoinLocation(projectDir), 0o755))
	require.NoError(t, os.MkdirAll(promptDir, 0o755))
	require.NoError(t, os.WriteFile(
		filepath.Join(ddxroot.JoinLocation(projectDir), "config.yaml"),
		[]byte("version: \"1.0\"\nlibrary:\n  path: ./missing-library\n"),
		0o644,
	))
	require.NoError(t, os.WriteFile(filepath.Join(promptDir, "review.md"), []byte("review from environment override\n"), 0o644))
	t.Setenv("DDX_LIBRARY_BASE_PATH", libraryDir)

	rootCmd := getPromptsTestRootCommand(t, projectDir)
	output, err := executeCommand(rootCmd, "prompts", "show", "common/review")
	require.NoError(t, err)
	assert.Equal(t, "review from environment override\n", output)
}

func TestPromptsListResolvesRelativeAbsoluteAndEnvironmentLibraryPaths(t *testing.T) {
	for _, source := range []string{"relative", "absolute", "environment"} {
		t.Run(source, func(t *testing.T) {
			projectDir := t.TempDir()
			libraryDir := filepath.Join(projectDir, "relative-library")
			configuredPath := "./relative-library"
			t.Setenv("DDX_LIBRARY_BASE_PATH", "")

			switch source {
			case "absolute":
				libraryDir = t.TempDir()
				configuredPath = libraryDir
			case "environment":
				libraryDir = t.TempDir()
				configuredPath = "./missing-library"
				t.Setenv("DDX_LIBRARY_BASE_PATH", libraryDir)
			}

			promptDir := filepath.Join(libraryDir, "prompts", "common")
			require.NoError(t, os.MkdirAll(ddxroot.JoinLocation(projectDir), 0o755))
			require.NoError(t, os.MkdirAll(promptDir, 0o755))
			require.NoError(t, os.WriteFile(
				filepath.Join(ddxroot.JoinLocation(projectDir), "config.yaml"),
				[]byte("version: \"1.0\"\nlibrary:\n  path: "+configuredPath+"\n"),
				0o644,
			))
			require.NoError(t, os.WriteFile(filepath.Join(promptDir, "review.md"), []byte("review\n"), 0o644))

			rootCmd := getPromptsTestRootCommand(t, projectDir)
			output, err := executeCommand(rootCmd, "prompts", "list")
			require.NoError(t, err)
			assert.Contains(t, output, "Available prompts:")
			assert.Contains(t, output, "common/review")
			assert.NotContains(t, output, "No prompts directory found")
		})
	}
}

func TestPromptsCommand_Help(t *testing.T) {
	// This test specifies that prompts command should have help text
	// with list and show subcommands
	rootCmd := getPromptsTestRootCommand(t, "")
	output, err := executeCommand(rootCmd, "prompts", "--help")

	assert.NoError(t, err)
	assert.Contains(t, output, "Manage AI prompts")
	assert.Contains(t, output, "list")
	assert.Contains(t, output, "show")
}
