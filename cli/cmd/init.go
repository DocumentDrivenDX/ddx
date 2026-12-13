package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/config"
	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/DocumentDrivenDX/ddx/internal/metaprompt"
	"github.com/DocumentDrivenDX/ddx/internal/registry"
	"github.com/DocumentDrivenDX/ddx/internal/registry/defaultplugin"
	"github.com/DocumentDrivenDX/ddx/internal/safewrite"
	"github.com/spf13/cobra"
)

var initGitignoreRules = []string{
	// Keep legacy private run output ignored on existing installations.
	".ddx/agent-logs/",
	".ddx/executions/",
	".ddx/runs/",
	".ddx/*.lock",
	".ddx/*.tmp",
	".ddx/server.env",
	".ddx/server/",
	".ddx/run-state.json",
	".ddx/run-state/",
	".ddx/dirty-root-guard.json",
	// Skills target links — rewritten per-machine, not tracked
	".claude/skills/*/",
	".agents/skills/*/",
	// Other agent scratch
	".codex/",
	".agent/logs/",
	".agent/sessions/",
}

// InitOptions contains all configuration options for project initialization
type InitOptions struct {
	Force               bool   // Force initialization even if config exists
	NoGit               bool   // Skip git-related operations
	Silent              bool   // Suppress all output except errors
	SkipClaudeInjection bool   // Skip injecting meta-prompts into CLAUDE.md
	Repository          string // Custom repository URL (overrides default)
	Branch              string // Custom repository branch (overrides default)
	DDxVersion          string // Binary version to stamp into versions.yaml

	Out    io.Writer // Receives the list of changed files; nil for none
	Notice io.Writer // Names the backup folder, also when Silent
}

// Command registration is now handled by command_factory.go
// This file contains the CLI interface layer and pure business logic functions

// InitResult contains the result of an initialization operation
type InitResult struct {
	ConfigCreated bool
	LibraryExists bool
	Config        *config.Config
}

// runInit implements the CLI interface layer for the init command
func (f *CommandFactory) runInit(cmd *cobra.Command, args []string) error {
	// --global mode: one-time machine setup, bypasses project checks.
	if globalMode, _ := cmd.Flags().GetBool("global"); globalMode {
		silent, _ := cmd.Flags().GetBool("silent")
		out := cmd.OutOrStdout()
		if silent {
			out = nil
		}
		if err := initGlobal(out, cmd.ErrOrStderr()); err != nil {
			cmd.SilenceUsage = true
			return err
		}
		if !silent {
			_, _ = fmt.Fprint(cmd.OutOrStdout(), "✅ DDx global machine setup complete.\n")
		}
		return nil
	}

	// Extract flags from cobra.Command
	initForce, _ := cmd.Flags().GetBool("force")
	initNoGit, _ := cmd.Flags().GetBool("no-git")
	initSilent, _ := cmd.Flags().GetBool("silent")
	initSkipClaude, _ := cmd.Flags().GetBool("skip-claude-injection")
	initRepository, _ := cmd.Flags().GetString("repository")
	initBranch, _ := cmd.Flags().GetString("branch")

	// Create options struct for business logic
	opts := InitOptions{
		Force:               initForce,
		NoGit:               initNoGit,
		Silent:              initSilent,
		SkipClaudeInjection: initSkipClaude,
		Repository:          initRepository,
		Branch:              initBranch,
		DDxVersion:          f.Version,
		Notice:              cmd.ErrOrStderr(),
	}

	// Handle user output
	if !opts.Silent {
		opts.Out = cmd.OutOrStdout()
		_, _ = fmt.Fprint(cmd.OutOrStdout(), "🚀 Initializing DDx in current project...\n")
		_, _ = fmt.Fprintln(cmd.OutOrStdout())
	}

	// Call pure business logic function
	_, err := initProject(f.WorkingDir, opts)
	if err != nil {
		cmd.SilenceUsage = true
		return err
	}

	// Handle user output based on results
	if !opts.Silent {
		_, _ = fmt.Fprint(cmd.OutOrStdout(), "✅ DDx initialized successfully!\n")
		_, _ = fmt.Fprintln(cmd.OutOrStdout())
		_, _ = fmt.Fprint(cmd.OutOrStdout(), "Next steps:\n")
		_, _ = fmt.Fprint(cmd.OutOrStdout(), "  ddx plugin install helix   - Install HELIX workflow (optional)\n")
		_, _ = fmt.Fprint(cmd.OutOrStdout(), "  ddx doctor          - Check installation health\n")
		_, _ = fmt.Fprintln(cmd.OutOrStdout())
	}

	return nil
}

// initProject is the pure business logic function for project initialization
func initProject(workingDir string, opts InitOptions) (*InitResult, error) {
	result := &InitResult{}

	// Validate git repository unless --no-git flag is used
	if !opts.NoGit {
		if err := validateGitRepo(workingDir); err != nil {
			return nil, NewExitError(1, err.Error())
		}
	}

	// Guard against nested workspaces: if a parent directory already has a
	// .ddx/ workspace, refuse to create a second one in a subdirectory.
	if parent := findParentDDxWorkspace(workingDir); parent != "" {
		return nil, NewExitError(1, fmt.Sprintf(
			".ddx/ workspace already exists at %s. "+
				"DDx anchors to the git repository root; run commands from any directory.",
			parent))
	}

	w, err := safewrite.New(workingDir)
	if err != nil {
		return nil, err
	}
	w.Out, w.Notice = opts.Out, opts.Notice
	if err := w.Lock(); err != nil {
		return nil, err
	}
	defer w.Close()

	// Check if config already exists. With --force it is edited in place.
	configPath := filepath.Join(ddxroot.Location(context.Background(), workingDir), "config.yaml")
	existing, err := os.ReadFile(configPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, NewExitError(1, fmt.Sprintf("Failed to read configuration: %v", err))
	}
	if err == nil && !opts.Force {
		// Config exists and --force not used - exit code 2 per contract
		return nil, NewExitError(2, ".ddx/config.yaml already exists. Use --force to overwrite.")
	}
	if cfg, err := config.LoadWithWorkingDir(workingDir); err == nil && cfg.Library != nil && cfg.Library.Path != "" {
		_, statErr := os.Stat(filepath.Join(workingDir, cfg.Library.Path))
		result.LibraryExists = !os.IsNotExist(statErr)
	}

	// Keep every setting the flags do not name. A file that cannot be loaded
	// starts over from the defaults; the writer backs it up.
	if _, err := config.ParseSettings(configPath, existing); err != nil {
		if existing, err = config.ResetSettings(existing); err != nil {
			return nil, NewExitError(1, fmt.Sprintf("Failed to create configuration: %v", err))
		}
	}
	var edits []config.Setting
	if opts.Repository != "" {
		edits = append(edits, config.Setting{Key: "library.repository.url", Value: opts.Repository})
	}
	if opts.Branch != "" {
		edits = append(edits, config.Setting{Key: "library.repository.branch", Value: opts.Branch})
	}
	settings, err := config.EditSettings(existing, edits...)
	if err != nil {
		return nil, NewExitError(1, fmt.Sprintf("Configuration validation failed: %v", err))
	}
	if result.Config, err = config.ParseSettings(configPath, settings); err != nil {
		return nil, NewExitError(1, fmt.Sprintf("Configuration validation failed: %v", err))
	}

	files, err := initFiles(workingDir, opts, result.Config)
	if err != nil {
		return nil, NewExitError(1, err.Error())
	}
	// The settings go last: they mark the project as initialized.
	files = append(files, safewrite.File{Path: ddxroot.InTree(workingDir, "config.yaml"), Data: settings})
	if err := w.Write(files); err != nil {
		return nil, NewExitError(1, err.Error())
	}
	result.ConfigCreated = true
	return result, nil
}

// initFiles lists the files besides the settings that init writes.
func initFiles(workingDir string, opts InitOptions, cfg *config.Config) ([]safewrite.File, error) {
	// versions.yaml is system-managed. Commit it so the version gate covers everyone.
	version := opts.DDxVersion
	if version == "" {
		version = "dev"
	}
	files := []safewrite.File{{
		Path: ddxroot.InTree(workingDir, "versions.yaml"),
		Data: []byte(fmt.Sprintf("ddx_version: %q\n", version)),
	}}
	ignore, err := gitignoreFile(workingDir, initGitignoreRules)
	if err != nil {
		return nil, fmt.Errorf("reading .gitignore: %w", err)
	}
	files = append(files, ignore...)
	if opts.Force {
		skills, err := projectSkillFiles(workingDir, true, opts.Notice)
		if err != nil {
			return nil, err
		}
		files = append(files, skills...)
	}
	if opts.NoGit {
		return files, nil
	}
	if promptPath := cfg.GetMetaPrompt(); promptPath != "" && !opts.SkipClaudeInjection &&
		!skipLink(filepath.Join(workingDir, "CLAUDE.md"), opts.Notice) {
		// The meta-prompt is optional: skip it when the library lacks it.
		content, err := metaprompt.Render("CLAUDE.md", cfg.Library.Path, workingDir, promptPath)
		if err == nil {
			files = append(files, safewrite.File{Path: filepath.Join(workingDir, "CLAUDE.md"), Data: []byte(content)})
		} else if !errors.Is(err, fs.ErrNotExist) {
			_, _ = fmt.Fprintf(os.Stderr, "Warning: Failed to inject meta-prompt: %v\n", err)
		}
	}
	agents, err := agentsMDFile(workingDir, true, opts.Notice)
	if err != nil {
		return nil, fmt.Errorf("reading AGENTS.md: %w", err)
	}
	return append(files, agents...), nil
}

// initGlobal performs one-time per-machine DDx setup:
//  1. Installs the bundled default ddx plugin into ${XDG_DATA_HOME}/ddx/global/plugins/ddx.
//  2. Links ~/.claude/skills/ddx and ~/.agents/skills/ddx to the skill in it, so
//     every harness on this machine discovers it. Where a folder already
//     stands, refresh its shipped files and back up retired ones.
//  3. Writes ${XDG_DATA_HOME}/ddx/global/config.yaml with convention defaults.
func initGlobal(out, notice io.Writer) error {
	globalDir := ddxroot.GlobalDir()
	pluginDir := filepath.Join(globalDir, "plugins", "ddx")
	plugin := defaultplugin.FS()
	files, err := registry.EmbeddedFiles(plugin, pluginDir)
	if err != nil {
		return fmt.Errorf("reading bundled plugin: %w", err)
	}
	skill, err := fs.Sub(plugin, "skills/ddx")
	if err != nil {
		return fmt.Errorf("reading bundled skill: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolving home directory: %w", err)
	}
	var surfaces []string
	for _, surface := range []string{".claude", ".agents"} {
		root, err := globalSkillRoot(home, surface)
		if err != nil {
			return err
		}
		if !slices.Contains(surfaces, root) {
			surfaces = append(surfaces, root)
		}
	}
	roots := append([]string{globalDir}, surfaces...)
	w, err := safewrite.New("", roots...)
	if err != nil {
		return err
	}
	w.Out, w.Notice = out, notice
	if err := w.Lock(); err != nil {
		return err
	}
	defer w.Close()
	retired, err := retiredSkillFiles(globalDir, filepath.Join("plugins", "ddx", "skills"))
	if err != nil {
		return err
	}
	files = append(files, retired...)
	for _, root := range surfaces {
		// The user may place the harness folder behind a dotfiles link.
		// Inspect retired paths below that folder without following more links.
		retired, err := retiredSkillFiles(root, ".")
		if err != nil {
			return err
		}
		files = append(files, retired...)

		dst := filepath.Join(root, "ddx")
		info, err := os.Lstat(dst)
		if errors.Is(err, fs.ErrNotExist) {
			files = append(files, safewrite.File{Path: dst, Link: filepath.Join(pluginDir, "skills", "ddx")})
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			// Leave an existing link in place. The bundled target is refreshed above.
			continue
		}
		if !info.IsDir() {
			return fmt.Errorf("refusing to refresh %s: a file stands in the way", dst)
		}
		copied, err := registry.EmbeddedFiles(skill, dst)
		if err != nil {
			return fmt.Errorf("reading bundled skill: %w", err)
		}
		files = append(files, copied...)
	}
	configPath := filepath.Join(globalDir, "config.yaml")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		content := "# DDx global machine configuration — written by ddx init --global\nversion: \"1.0\"\n"
		files = append(files, safewrite.File{Path: configPath, Data: []byte(content)})
	}
	return w.Write(files)
}

// globalSkillRoot accepts the user's configured harness directory, including
// dotfiles checkouts. The safe writer still checks every path below this root.
func globalSkillRoot(home, surface string) (string, error) {
	parent := filepath.Join(home, surface)
	root := filepath.Join(parent, "skills")
	if _, err := os.Lstat(root); !errors.Is(err, fs.ErrNotExist) {
		info, err := os.Stat(root)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("refusing to refresh %s: a file stands in the way", root)
		}
		return filepath.EvalSymlinks(root)
	}
	if _, err := os.Lstat(parent); errors.Is(err, fs.ErrNotExist) {
		return root, nil
	}
	real, err := filepath.EvalSymlinks(parent)
	return filepath.Join(real, "skills"), err
}

// readProjectVersions reads ddx_version from .ddx/versions.yaml.
// Returns empty string if the file doesn't exist or can't be parsed.
func readProjectVersions(workingDir string) string {
	versionsPath := filepath.Join(ddxroot.Location(context.Background(), workingDir), "versions.yaml")
	data, err := os.ReadFile(versionsPath)
	if err != nil {
		return ""
	}
	// Simple parse: look for ddx_version: "x.y.z" or ddx_version: x.y.z
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ddx_version:") {
			val := strings.TrimPrefix(line, "ddx_version:")
			val = strings.TrimSpace(val)
			val = strings.Trim(val, `"'`)
			return val
		}
	}
	return ""
}

// gitignoreFile returns .gitignore with the missing rules added, or nothing
// when it has them all.
func gitignoreFile(workingDir string, rules []string) ([]safewrite.File, error) {
	path := filepath.Join(workingDir, ".gitignore")
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	content := string(raw)
	added := ""
	for _, rule := range rules {
		if !containsExactLine(content, rule) {
			added += rule + "\n"
		}
	}
	if added == "" {
		return nil, nil
	}
	if content = strings.TrimRight(content, "\n"); content != "" {
		content += "\n"
	}
	return []safewrite.File{{Path: path, Data: []byte(content + "# DDx runtime scratch\n" + added)}}, nil
}

func containsExactLine(content, target string) bool {
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == target {
			return true
		}
	}
	return false
}

// validateGitRepo is the pure business logic for git repository validation
func validateGitRepo(workingDir string) error {
	if gitpkg.RepositoryRoot(workingDir) == "" {
		return fmt.Errorf("Error: ddx init must be run inside a git repository. Please run 'git init' first")
	}
	return nil
}

// findParentDDxWorkspace walks up from dir looking for a .ddx/ directory in
// any ancestor within the same git repository. Returns the ancestor path if
// found, or "" if none exists. Only checks within the git repo boundary to
// avoid false positives from stale .ddx/ directories elsewhere on the system.
func findParentDDxWorkspace(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}

	// Determine the git root to bound the upward walk.
	gitRoot := gitpkg.FindProjectRoot(abs)
	if gitRoot == abs {
		// dir is already the git root — no parent to check within the repo.
		return ""
	}

	// Walk up from the parent to the git root (inclusive).
	current := filepath.Dir(abs)
	for {
		candidate := ddxroot.InTree(current)
		if info, statErr := os.Stat(candidate); statErr == nil && info.IsDir() {
			return current
		}
		if current == gitRoot {
			break
		}
		parent := filepath.Dir(current)
		if parent == current {
			break // filesystem root — shouldn't happen if gitRoot is set
		}
		current = parent
	}
	return ""
}

// AGENTS.md marker-delimited injection. Codex and other harnesses read
// AGENTS.md as primary guidance before work; users (and other tools) may
// add content of their own. We own only the content between markers —
// everything outside is preserved across re-runs of ddx init / ddx update.
const (
	agentsMarkerStart = "<!-- DDX-AGENTS:START -->"
	agentsMarkerEnd   = "<!-- DDX-AGENTS:END -->"
)

// ddxAgentsBlock returns the DDx-owned block that gets injected between
// markers. Harness-neutral — says "the `ddx` skill", not "/ddx" (which
// would only mean something to Claude Code).
func ddxAgentsBlock() string {
	return agentsMarkerStart + `
<!-- Managed by ddx init / ddx update. Edit outside these markers. -->

# DDx

This project uses [DDx](https://github.com/DocumentDrivenDX/ddx) for
document-driven development. Use the DDx skill for documents, personas,
and review.

## Working with documents

- Read governing documents before editing. Use ` + "`" + `ddx doc deps <id>` + "`" + `
  to find the documents a specification depends on.
- Review and plan without edits unless the user authorizes implementation.
- Run ` + "`" + `ddx doc validate` + "`" + ` to check the document graph and
  ` + "`" + `ddx doc stale` + "`" + ` to find documents that need review.
- Review changes and commit project settings and documents with Git.
- Preserve commit IDs on branches with historical execution audit trails.
` + agentsMarkerEnd + "\n"
}

// agentsMDFile returns AGENTS.md with a current DDx block, or nothing when it
// is current. Everything outside the markers is preserved. Without a block, it
// is appended, or the file created, only if add is set.
func agentsMDFile(workingDir string, add bool, notice io.Writer) ([]safewrite.File, error) {
	path := filepath.Join(workingDir, "AGENTS.md")
	if skipLink(path, notice) {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	content := string(data)
	updated, ok := replaceAgentsBlock(content)
	if !ok && add {
		if updated = content; content != "" {
			updated = strings.TrimSuffix(content, "\n") + "\n"
			if !strings.HasSuffix(content, "\n\n") {
				updated += "\n"
			}
		}
		updated += ddxAgentsBlock()
		ok = true
	}
	if !ok || updated == content {
		return nil, nil
	}
	return []safewrite.File{{Path: path, Data: []byte(updated)}}, nil
}

// skipLink reports whether path is a link, dangling or not. Guidance files that
// are links belong to whoever made the link, so ddx leaves them alone.
func skipLink(path string, notice io.Writer) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return false
	}
	if notice != nil {
		_, _ = fmt.Fprintf(notice, "Skipped %s: it is a link.\n", path)
	}
	return true
}

// replaceAgentsBlock swaps the block between the DDx markers. It reports false
// when the markers are absent or malformed.
func replaceAgentsBlock(content string) (string, bool) {
	startIdx := strings.Index(content, agentsMarkerStart)
	endIdx := strings.Index(content, agentsMarkerEnd)
	if startIdx == -1 || endIdx < startIdx {
		return "", false
	}
	endOfEndMarker := endIdx + len(agentsMarkerEnd)
	// Include trailing newline after the end marker if present.
	if endOfEndMarker < len(content) && content[endOfEndMarker] == '\n' {
		endOfEndMarker++
	}
	return content[:startIdx] + ddxAgentsBlock() + content[endOfEndMarker:], true
}
