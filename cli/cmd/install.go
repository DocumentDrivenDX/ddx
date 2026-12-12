package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	internalgit "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/DocumentDrivenDX/ddx/internal/registry"
	"github.com/DocumentDrivenDX/ddx/internal/safewrite"
	"github.com/spf13/cobra"
)

// newPluginInstallCommand creates the "ddx plugin install <name>" subcommand.
func (f *CommandFactory) newPluginInstallCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "install <name>",
		Short: "Install a plugin",
		Long: `Install a plugin from the DDx registry.

Without --global, installs into the current project:
  - In-tree mode (.ddx/ exists): <project>/.ddx/plugins/<name>/
  - Convention mode (no .ddx/): ${XDG_DATA_HOME}/ddx/projects/<identity>/plugins/<name>/

With --global, installs into the machine-wide DDx package cache:
  ${XDG_DATA_HOME}/ddx/global/plugins/<name>/

For agent-facing skills, use the DDx Library plugin marketplace package:
  npx claude-plugins install @DocumentDrivenDX/ddx-library/ddx

Examples:
  ddx plugin install helix                        # Install HELIX workflow (project-local)
  ddx plugin install helix --force                # Reinstall even if already up to date
  ddx plugin install helix --local ../helix --force
  ddx plugin install persona/strict-code-reviewer # Install a single persona

Before writing, the command lists the files it will change. It copies every
file it replaces or removes to a new folder in ${XDG_DATA_HOME}/ddx/backups/
and prints that folder. It stops if a target is reached through a link. It
never commits.`,
		Args: cobra.ExactArgs(1),
		RunE: f.runPluginInstall,
	}
	cmd.Flags().BoolP("force", "f", false, "Reinstall even if already at the latest version")
	cmd.Flags().String("local", "", "Install from a local directory instead of the registry")
	cmd.Flags().Bool("global", false, "Install into the machine-wide DDx package cache (${XDG_DATA_HOME}/ddx/global/)")
	cmd.Flags().Bool("silent", false, "Suppress all output except errors")
	return cmd
}

func (f *CommandFactory) runPluginInstall(cmd *cobra.Command, args []string) error {
	out := cmd.OutOrStdout()
	force, _ := cmd.Flags().GetBool("force")
	global, _ := cmd.Flags().GetBool("global")
	if silent, _ := cmd.Flags().GetBool("silent"); silent {
		out = io.Discard
	}
	name := args[0]
	cmd.SilenceUsage = true

	// Handle --local: install from a local directory instead of registry.
	if localPath, _ := cmd.Flags().GetString("local"); localPath != "" {
		return f.installLocal(name, localPath, global, out, cmd.ErrOrStderr())
	}

	if registry.IsResourcePath(name) {
		// Individual resource install (e.g. "persona/strict-code-reviewer")
		fmt.Fprintf(out, "Installing resource %s...\n", name)
		prepared, err := registry.PrepareResource(name, f.WorkingDir)
		if err != nil {
			return fmt.Errorf("install resource: %w", err)
		}
		if err := f.installPackages([]*registry.Prepared{prepared}, false, out, cmd.ErrOrStderr()); err != nil {
			return fmt.Errorf("install resource: %w", err)
		}
		fmt.Fprintf(out, "Installed %s\n", name)
		return nil
	}

	// Package install (e.g. "helix").
	// Determine install root and skill directories based on global vs project mode.
	installRoot, agentSkillsDir, claudeSkillsDir, err := f.resolveInstallDirs(global)
	if err != nil {
		return err
	}

	reg := registry.BuiltinRegistry()
	pkg, err := reg.Find(name)
	if err != nil {
		return err
	}

	// Fetch actual latest version from GitHub (overrides hardcoded registry version).
	if release, err := f.updateFetchLatestReleaseForRepo(pkg.Source); err == nil {
		pkg.Version = strings.TrimPrefix(release.TagName, "v")
	}

	// Check if already installed at the latest version.
	state, err := registry.LoadStateFor(global)
	if err != nil {
		return fmt.Errorf("loading state: %w", err)
	}
	if e := state.FindInstalled(name); e != nil {
		switch {
		case e.Version != pkg.Version:
			fmt.Fprintf(out, "Updating %s from %s to %s...\n", e.Name, e.Version, pkg.Version)
		case force:
			fmt.Fprintf(out, "Reinstalling %s %s...\n", e.Name, e.Version)
		default:
			fmt.Fprintf(out, "%s %s is already up to date\n", e.Name, e.Version)
			return nil
		}
	}

	fmt.Fprintf(out, "Installing %s %s from %s...\n", pkg.Name, pkg.Version, pkg.Source)

	// Adjust package targets to use the resolved install root and skill dirs.
	adjustedPkg := adjustInstallTargets(pkg, name, agentSkillsDir, claudeSkillsDir)
	prepared, err := f.updatePreparePackage(adjustedPkg, installRoot)
	if err != nil {
		return fmt.Errorf("install package: %w", err)
	}
	if err := f.installPackages([]*registry.Prepared{prepared}, global, out, cmd.ErrOrStderr()); err != nil {
		return fmt.Errorf("install package: %w", err)
	}
	fmt.Fprintf(out, "Installed %s %s (%d file(s))\n", pkg.Name, pkg.Version, len(prepared.Files))
	return nil
}

// installPackages writes fetched packages and their install record.
func (f *CommandFactory) installPackages(packages []*registry.Prepared, global bool, out, notice io.Writer) error {
	w, err := f.fileWriter(global, packages, out, notice)
	if err != nil {
		return err
	}
	if err := w.Lock(); err != nil {
		return err
	}
	defer w.Close()
	files, err := f.packageFiles(w, packages, global)
	if err != nil {
		return err
	}
	return w.Write(files)
}

// fileWriter returns the writer for everything that a project or a global
// command may change.
func (f *CommandFactory) fileWriter(global bool, packages []*registry.Prepared, out, notice io.Writer) (*safewrite.Writer, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("getting home dir: %w", err)
	}
	roots := []string{ddxroot.GlobalDir(), filepath.Join(home, ".agents", "skills"), filepath.Join(home, ".claude", "skills")}
	if !global {
		roots = []string{f.WorkingDir, ddxroot.JoinHome(home)}
		state := ddxroot.Location(context.Background(), f.WorkingDir)
		if state != ddxroot.InTree(f.WorkingDir) {
			roots = append(roots, state)
		}
	}
	for _, p := range packages {
		roots = append(roots, p.Roots...)
	}
	w, err := safewrite.New(roots...)
	if err != nil {
		return nil, err
	}
	w.Out, w.Notice = out, notice
	return w, nil
}

// packageFiles lists what installing packages changes: their files, the files
// that only their old record names, and the record itself.
func (f *CommandFactory) packageFiles(w *safewrite.Writer, packages []*registry.Prepared, global bool) ([]safewrite.File, error) {
	if len(packages) == 0 {
		return nil, nil
	}
	state, err := registry.LoadStateFor(global)
	if err != nil {
		return nil, fmt.Errorf("loading state: %w", err)
	}
	installRoot, _, _, err := f.resolveInstallDirs(global)
	if err != nil {
		return nil, err
	}
	var files []safewrite.File
	for _, p := range packages {
		written := map[string]bool{}
		for _, file := range p.Files {
			written[file.Path] = true
		}
		files = append(files, p.Files...)
		if old := state.FindInstalled(p.Entry.Name); old != nil {
			for _, recorded := range old.Files {
				path := registry.ExpandHome(recorded)
				if !filepath.IsAbs(path) {
					// Installs record paths relative to the install root. Older
					// records are relative to the project.
					path = filepath.Join(installRoot, path)
					if _, err := os.Lstat(path); err != nil {
						path = filepath.Join(f.WorkingDir, recorded)
					}
				}
				if _, err := os.Lstat(path); err != nil || written[path] {
					continue
				}
				if w.CheckRemove(path) == nil {
					files = append(files, safewrite.File{Path: path, Remove: true})
				} else if !slices.Contains(p.Entry.Files, recorded) {
					// Another project's file, or one behind a link. Keep it on
					// record so that a later run can remove it.
					p.Entry.Files = append(p.Entry.Files, recorded)
				}
			}
		}
		state.AddOrUpdate(p.Entry)
	}
	record, err := state.File(global)
	return append(files, record), err
}

// resolveInstallDirs returns the install root directory and agent/claude skill
// directories for either a global or project-local install. For project installs,
// the existing in-tree .ddx directory wins when present, otherwise we fall back
// to the convention root.
func (f *CommandFactory) resolveInstallDirs(global bool) (installRoot, agentSkillsDir, claudeSkillsDir string, err error) {
	if global {
		installRoot = ddxroot.GlobalDir()
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", "", "", fmt.Errorf("getting home dir: %w", herr)
		}
		agentSkillsDir = filepath.Join(home, ".agents", "skills")
		claudeSkillsDir = filepath.Join(home, ".claude", "skills")
		return
	}
	installRoot = ddxroot.Location(context.Background(), f.WorkingDir)
	agentSkillsDir = filepath.Join(f.WorkingDir, ".agents", "skills")
	claudeSkillsDir = filepath.Join(f.WorkingDir, ".claude", "skills")
	return
}

// adjustInstallTargets returns a shallow copy of pkg with Root.Target overridden
// to "plugins/<name>" (relative to installRoot) and Skills targets remapped to
// the provided absolute agentSkillsDir/claudeSkillsDir paths.
func adjustInstallTargets(pkg *registry.Package, name, agentSkillsDir, claudeSkillsDir string) *registry.Package {
	adjusted := *pkg
	adjustedInstall := pkg.Install

	src := "."
	if pkg.Install.Root != nil {
		src = pkg.Install.Root.Source
	}
	adjustedInstall.Root = &registry.InstallMapping{
		Source: src,
		Target: filepath.Join("plugins", name),
	}

	adjustedInstall.Skills = remapSkillTargets(pkg.Install.Skills, agentSkillsDir, claudeSkillsDir)
	adjusted.Install = adjustedInstall
	return &adjusted
}

// remapSkillTargets replaces relative .agents/skills and .claude/skills targets
// with the provided absolute directory paths.
func remapSkillTargets(mappings []registry.InstallMapping, agentSkillsDir, claudeSkillsDir string) []registry.InstallMapping {
	result := make([]registry.InstallMapping, len(mappings))
	for i, m := range mappings {
		target := m.Target
		t := filepath.ToSlash(target)
		switch {
		case strings.Contains(t, "agents/skills"):
			target = strings.TrimRight(agentSkillsDir, "/") + "/"
		case strings.Contains(t, "claude/skills"):
			target = strings.TrimRight(claudeSkillsDir, "/") + "/"
		}
		result[i] = registry.InstallMapping{
			Source: m.Source,
			Target: target,
		}
	}
	return result
}

func (f *CommandFactory) newPluginCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "plugin",
		Aliases: []string{"plugins"},
		Short:   "Manage DDx plugins",
	}
	cmd.AddCommand(f.newPluginInstallCommand())
	cmd.AddCommand(f.newPluginListCommand())
	cmd.AddCommand(f.newPluginShowCommand())
	return cmd
}

func (f *CommandFactory) newPluginListCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List installed plugins",
		Args:  cobra.NoArgs,
		RunE:  f.runPluginList,
	}
	cmd.Flags().Bool("global", false, "List from the machine-wide global plugin tree")
	return cmd
}

func (f *CommandFactory) runPluginList(cmd *cobra.Command, args []string) error {
	out := cmd.OutOrStdout()
	global, _ := cmd.Flags().GetBool("global")

	state, err := registry.LoadStateFor(global)
	if err != nil {
		return fmt.Errorf("loading state: %w", err)
	}

	if len(state.Installed) == 0 {
		fmt.Fprintln(out, "No plugins installed.")
		return nil
	}

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tVERSION\tTYPE\tSTATUS")
	for _, e := range state.Installed {
		status := "ok"
		if !e.VerifyFiles() {
			status = "BROKEN"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.Name, e.Version, string(e.Type), status)
	}
	return w.Flush()
}

func (f *CommandFactory) newPluginShowCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show <name>",
		Short: "Show details about an installed plugin",
		Args:  cobra.ExactArgs(1),
		RunE:  f.runPluginShow,
	}
	cmd.Flags().Bool("global", false, "Show from the machine-wide global plugin tree")
	return cmd
}

func (f *CommandFactory) runPluginShow(cmd *cobra.Command, args []string) error {
	out := cmd.OutOrStdout()
	name := args[0]
	global, _ := cmd.Flags().GetBool("global")

	state, err := registry.LoadStateFor(global)
	if err != nil {
		return fmt.Errorf("loading state: %w", err)
	}

	entry := state.FindInstalled(name)
	if entry == nil {
		return fmt.Errorf("plugin %q is not installed", name)
	}

	fmt.Fprintf(out, "Name:         %s\n", entry.Name)
	fmt.Fprintf(out, "Version:      %s\n", entry.Version)
	fmt.Fprintf(out, "Type:         %s\n", string(entry.Type))
	fmt.Fprintf(out, "Source:       %s\n", entry.Source)
	fmt.Fprintf(out, "Installed at: %s\n", entry.InstalledAt.Format("2006-01-02"))
	fmt.Fprintf(out, "Files:        %d\n", len(entry.Files))
	return nil
}

// installLocal installs a plugin from a local directory as a developer overlay:
// the plugin folder and each skill become links to it. Links go into the
// project, or with global into the machine-wide tree and the home skill
// folders. The install record keeps the version the project declares.
func (f *CommandFactory) installLocal(name, localPath string, global bool, out, notice io.Writer) error {
	// Resolve to absolute path. Relative paths are resolved against
	// f.WorkingDir (the project root).
	var absPath string
	var err error
	if filepath.IsAbs(localPath) {
		absPath = filepath.Clean(localPath)
	} else if f.WorkingDir != "" {
		absPath = filepath.Join(f.WorkingDir, localPath)
		if !filepath.IsAbs(absPath) {
			absPath, err = filepath.Abs(absPath)
		}
	} else {
		absPath, err = filepath.Abs(localPath)
	}
	if err != nil {
		return fmt.Errorf("resolving path %s: %w", localPath, err)
	}
	if _, err := os.Stat(absPath); os.IsNotExist(err) {
		return fmt.Errorf("local path does not exist: %s", absPath)
	}

	// Load package.yaml when present so local installs honor the manifest
	// contract. If package.yaml is absent, use the plugin manifest rather than
	// assuming a repository layout from the package name.
	reg := registry.BuiltinRegistry()
	fallbackPkg, _ := reg.Find(name)

	pkg, manifestMissing, manifestIssues, manifestErr := registry.LoadPackageManifestWithFallback(absPath, fallbackPkg)
	if manifestMissing {
		pluginPkg, ok, pluginErr := loadLocalPluginManifestPackage(absPath, name)
		if pluginErr != nil {
			return pluginErr
		}
		if ok {
			pkg = pluginPkg
		} else {
			pkg = &registry.Package{
				Name:        name,
				Version:     "local",
				Description: "local plugin package",
				Type:        registry.PackageTypePlugin,
				Source:      absPath,
			}
		}
	}
	if manifestErr == nil {
		if strings.TrimSpace(pkg.Name) != "" && pkg.Name != name {
			return fmt.Errorf("local package name %q does not match package.yaml name %q", name, pkg.Name)
		}
	} else {
		if os.IsNotExist(manifestErr) && manifestMissing {
			// Already handled through package.yaml absence fallback above.
		} else if len(manifestIssues) > 0 {
			return fmt.Errorf("validating package manifest: %w", manifestErr)
		} else {
			return fmt.Errorf("loading package manifest: %w", manifestErr)
		}
	}

	if pkg == nil {
		pkg = &registry.Package{
			Name:        name,
			Version:     "local",
			Description: "local plugin package",
			Type:        registry.PackageTypePlugin,
			Source:      absPath,
		}
	}

	if pkg.Install.Root == nil {
		pkg.Install.Root = &registry.InstallMapping{
			Source: ".",
			Target: fmt.Sprintf(".ddx/plugins/%s", pkg.Name),
		}
	}

	if strings.HasPrefix(pkg.Install.Root.Target, "~") {
		return fmt.Errorf("FEAT-015: Root.Target must be project-relative; got %s in package %s; update the manifest to use a relative path", pkg.Install.Root.Target, pkg.Name)
	}

	if issues := filterLocalInstallValidationIssues(absPath, registry.ValidatePackageStructure(absPath, pkg)); len(issues) > 0 {
		return fmt.Errorf("validating package structure: %s", registry.JoinValidationIssues(issues))
	}

	// The manifest's Root.Target is only validated above; the plugin always
	// goes to plugins/<name> in the project or global tree.
	ddxRootDir, agentSkillsDir, claudeSkillsDir, err := f.resolveInstallDirs(global)
	if err != nil {
		return err
	}
	pluginDir := filepath.Join(ddxRootDir, "plugins", name)
	files := []safewrite.File{{Path: pluginDir, Link: absPath}}
	for _, surface := range []string{agentSkillsDir, claudeSkillsDir} {
		links, err := localSkillLinks(absPath, surface, pkg.Install.Skills)
		if err != nil {
			return fmt.Errorf("installing skills: %w", err)
		}
		files = append(files, links...)
	}
	scripts := &registry.Prepared{}
	if pkg.Install.Scripts != nil {
		if err := scripts.AddScript(absPath, *pkg.Install.Scripts); err != nil {
			return fmt.Errorf("installing scripts: %w", err)
		}
		files = append(files, scripts.Files...)
	}

	w, err := f.fileWriter(global, []*registry.Prepared{scripts}, out, notice)
	if err != nil {
		return err
	}
	if err := w.Lock(); err != nil {
		return err
	}
	defer w.Close()
	if err := w.Write(files); err != nil {
		return err
	}
	fmt.Fprintf(out, "Linked %s -> %s\n", pluginDir, absPath)
	fmt.Fprintf(out, "Installed %s from local path %s — %d file(s); recorded plugin pin unchanged\n", pkg.Name, absPath, len(files))
	return nil
}

// localSkillLinks lists the links in one skill folder for a local install.
func localSkillLinks(pluginRoot, surface string, mappings []registry.InstallMapping) ([]safewrite.File, error) {
	sourceRoots, err := localSkillSourceRoots(pluginRoot, mappings)
	if err != nil {
		return nil, err
	}
	var links []safewrite.File
	seenSkills := map[string]bool{}
	for _, sourceRoot := range sourceRoots {
		entries, err := os.ReadDir(sourceRoot)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			name := entry.Name()
			if (!entry.IsDir() && entry.Type()&os.ModeSymlink == 0) || seenSkills[name] {
				continue
			}
			src := filepath.Join(sourceRoot, name)
			if _, err := os.Stat(filepath.Join(src, "SKILL.md")); err != nil {
				return nil, fmt.Errorf("%s: missing SKILL.md: %w", src, err)
			}
			target, err := filepath.Rel(surface, src)
			if err != nil {
				target = src
			}
			links = append(links, safewrite.File{Path: filepath.Join(surface, name), Link: target})
			seenSkills[name] = true
		}
	}
	return links, nil
}

func localSkillSourceRoots(pluginRoot string, mappings []registry.InstallMapping) ([]string, error) {
	var roots []string
	seen := map[string]bool{}
	for _, mapping := range mappings {
		source := strings.TrimSpace(mapping.Source)
		if source == "" {
			continue
		}
		candidate := filepath.Clean(filepath.Join(pluginRoot, filepath.FromSlash(source)))
		info, err := os.Stat(candidate)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("%s: skill source is not a directory", candidate)
		}
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		roots = append(roots, candidate)
	}
	return roots, nil
}

type localPluginJSONManifest struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Repository  string `json:"repository"`
	Skills      any    `json:"skills"`
}

func loadLocalPluginManifestPackage(root, expectedName string) (*registry.Package, bool, error) {
	for _, rel := range []string{
		filepath.Join(".codex-plugin", "plugin.json"),
		filepath.Join(".claude-plugin", "plugin.json"),
	} {
		path := filepath.Join(root, rel)
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, false, fmt.Errorf("loading plugin manifest %s: %w", path, err)
		}
		var manifest localPluginJSONManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			return nil, false, fmt.Errorf("loading plugin manifest %s: invalid JSON: %w", path, err)
		}
		name := strings.TrimSpace(manifest.Name)
		if name == "" {
			name = expectedName
		}
		if name != expectedName {
			return nil, false, fmt.Errorf("local package name %q does not match plugin manifest name %q", expectedName, name)
		}
		sources, err := pluginManifestSkillSources(manifest.Skills)
		if err != nil {
			return nil, false, fmt.Errorf("loading plugin manifest %s: %w", path, err)
		}
		pkg := &registry.Package{
			Name:        name,
			Version:     defaultString(strings.TrimSpace(manifest.Version), "local"),
			Description: defaultString(strings.TrimSpace(manifest.Description), "local plugin package"),
			Type:        registry.PackageTypePlugin,
			Source:      defaultString(strings.TrimSpace(manifest.Repository), root),
			Install: registry.PackageInstall{
				Root: &registry.InstallMapping{
					Source: ".",
					Target: fmt.Sprintf(".ddx/plugins/%s", name),
				},
			},
		}
		for _, source := range sources {
			pkg.Install.Skills = append(pkg.Install.Skills, registry.InstallMapping{
				Source: source,
				Target: ".agents/skills/",
			})
		}
		return pkg, true, nil
	}
	return nil, false, nil
}

func pluginManifestSkillSources(raw any) ([]string, error) {
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case string:
		source := cleanPluginManifestPath(v)
		if source == "" {
			return nil, nil
		}
		return []string{source}, nil
	case []any:
		var sources []string
		for _, item := range v {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("skills entries must be strings")
			}
			source := cleanPluginManifestPath(text)
			if source != "" {
				sources = append(sources, source)
			}
		}
		return sources, nil
	default:
		return nil, fmt.Errorf("skills must be a string or array of strings")
	}
}

func cleanPluginManifestPath(raw string) string {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "./")
	if cleaned == "" || cleaned == "." {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(filepath.FromSlash(cleaned)))
}

func defaultString(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func filterLocalInstallValidationIssues(root string, issues []registry.ValidationIssue) []registry.ValidationIssue {
	filtered := issues[:0]
	roots := localInstallRootAliases(root)
	ignoreCache := map[string]bool{}
	for _, issue := range issues {
		if rel, ok := localInstallIssueRel(roots, issue.Path); ok &&
			(shouldSkipLocalInstallIssue(rel) || localInstallPathIsGitIgnored(root, rel, ignoreCache)) {
			continue
		}
		filtered = append(filtered, issue)
	}
	return filtered
}

// localInstallPathIsGitIgnored reports whether rel (a slash path relative to
// the local install source root) is gitignored in the source repository.
// ddx plugin install --local must not fail validation on broken symlinks that live
// under gitignored scratch/tmp paths (e.g. doctor/home/.codex/tmp/...) the
// operator never intended to ship. Returns false when the source is not a git
// repo or git is unavailable, leaving the well-known-prefix skip list as the
// fallback.
func localInstallPathIsGitIgnored(root, rel string, cache map[string]bool) bool {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return false
	}
	if cached, ok := cache[rel]; ok {
		return cached
	}
	// git check-ignore exits 0 when the path is ignored, 1 when it is not, and
	// 128 when the source is not a git repository — treat anything but 0 as
	// "not ignored" so non-git sources fall through to the prefix skip list.
	cmd := internalgit.Command(context.Background(), root, "check-ignore", "-q", "--", filepath.FromSlash(rel))
	ignored := cmd.Run() == nil
	cache[rel] = ignored
	return ignored
}

func localInstallRootAliases(root string) []string {
	seen := map[string]bool{}
	var roots []string
	add := func(path string) {
		if strings.TrimSpace(path) == "" {
			return
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			abs = path
		}
		if !seen[abs] {
			seen[abs] = true
			roots = append(roots, abs)
		}
		if resolved, err := filepath.EvalSymlinks(abs); err == nil && resolved != "" && !seen[resolved] {
			seen[resolved] = true
			roots = append(roots, resolved)
		}
	}
	add(root)
	return roots
}

func localInstallIssueRel(roots []string, path string) (string, bool) {
	for _, candidate := range localInstallPathAliases(path) {
		for _, root := range roots {
			rel, err := filepath.Rel(root, candidate)
			if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
				continue
			}
			return filepath.ToSlash(rel), true
		}
	}
	return "", false
}

func localInstallPathAliases(path string) []string {
	seen := map[string]bool{}
	var aliases []string
	add := func(candidate string) {
		if strings.TrimSpace(candidate) == "" {
			return
		}
		abs, err := filepath.Abs(candidate)
		if err != nil {
			abs = candidate
		}
		if !seen[abs] {
			seen[abs] = true
			aliases = append(aliases, abs)
		}
	}
	add(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved != "" {
		add(resolved)
	}
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	if resolvedDir, err := filepath.EvalSymlinks(dir); err == nil && resolvedDir != "" {
		add(filepath.Join(resolvedDir, base))
	}
	return aliases
}

func shouldSkipLocalInstallIssue(rel string) bool {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "./")
	for _, prefix := range []string{
		".git/",
		".ddx/plugins/",
		".ddx/agent-logs/",
		".ddx/executions/",
		".ddx/exec-runs.d/",
		".ddx/server/",
		".ddx/tsnet/",
		".ddx/workers/",
		".ddx/coordination/",
		"node_modules/",
		"tmp/",
		"website/node_modules/",
		"website/public/",
		"website/resources/",
		"website/test-results/",
		"website/playwright-report/",
	} {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	return false
}

// newVerifyCommand creates the "ddx verify" command.
func (f *CommandFactory) newVerifyCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "verify",
		Short: "Verify installed package integrity",
		Long:  `Check that all files recorded for installed packages still exist and symlinks resolve correctly.`,
		Args:  cobra.NoArgs,
		RunE:  f.runVerify,
	}
}

func (f *CommandFactory) runVerify(cmd *cobra.Command, args []string) error {
	out := cmd.OutOrStdout()

	state, err := registry.LoadState()
	if err != nil {
		return fmt.Errorf("loading state: %w", err)
	}

	if len(state.Installed) == 0 {
		fmt.Fprintln(out, "No packages installed.")
		return nil
	}

	var totalIssues int
	for _, entry := range state.Installed {
		var issues []string
		for _, f := range entry.Files {
			expanded := registry.ExpandHome(f)
			info, err := os.Lstat(expanded)
			if os.IsNotExist(err) {
				issues = append(issues, fmt.Sprintf("  missing: %s", f))
				continue
			}
			if err != nil {
				issues = append(issues, fmt.Sprintf("  error: %s: %v", f, err))
				continue
			}
			// Check symlinks resolve.
			if info.Mode()&os.ModeSymlink != 0 {
				target, err := os.Readlink(expanded)
				if err != nil {
					issues = append(issues, fmt.Sprintf("  broken symlink: %s", f))
					continue
				}
				// Resolve relative symlinks against their parent directory.
				if !filepath.IsAbs(target) {
					target = filepath.Join(filepath.Dir(expanded), target)
				}
				if _, err := os.Stat(target); os.IsNotExist(err) {
					issues = append(issues, fmt.Sprintf("  broken symlink: %s -> %s", f, target))
				}
			}
		}

		if len(issues) == 0 {
			fmt.Fprintf(out, "%s %s: OK (%d files)\n", entry.Name, entry.Version, len(entry.Files))
		} else {
			fmt.Fprintf(out, "%s %s: %d issue(s)\n", entry.Name, entry.Version, len(issues))
			for _, issue := range issues {
				fmt.Fprintln(out, issue)
			}
			totalIssues += len(issues)
		}
	}

	if totalIssues > 0 {
		return fmt.Errorf("%d integrity issue(s) found — run 'ddx plugin install <name> --force' to repair", totalIssues)
	}
	return nil
}

// newSearchCommand creates the "ddx search <query>" command.
func (f *CommandFactory) newSearchCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "search <query>",
		Short: "Search available packages",
		Long:  `Search the DDx registry for packages matching the given query.`,
		Args:  cobra.ExactArgs(1),
		RunE:  f.runSearch,
	}
}

func (f *CommandFactory) runSearch(cmd *cobra.Command, args []string) error {
	query := args[0]
	out := cmd.OutOrStdout()

	reg := registry.BuiltinRegistry()
	results := reg.Search(query)

	if len(results) == 0 {
		fmt.Fprintf(out, "No packages found matching %q\n", query)
		return nil
	}

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tVERSION\tTYPE\tDESCRIPTION")
	for _, pkg := range results {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
			pkg.Name,
			pkg.Version,
			string(pkg.Type),
			pkg.Description,
		)
	}
	return w.Flush()
}

func (f *CommandFactory) newOutdatedCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "outdated",
		Short: "List installed packages with available updates",
		Long:  `Check installed packages against the registry and list those with newer versions available.`,
		Args:  cobra.NoArgs,
		RunE:  f.runOutdated,
	}
	cmd.Flags().Bool("json", false, "Output as JSON")
	return cmd
}

func (f *CommandFactory) runOutdated(cmd *cobra.Command, args []string) error {
	out := cmd.OutOrStdout()
	asJSON, _ := cmd.Flags().GetBool("json")

	state, err := registry.LoadState()
	if err != nil {
		return fmt.Errorf("reading installed state: %w", err)
	}
	if len(state.Installed) == 0 {
		fmt.Fprintln(out, "No packages installed.")
		return nil
	}

	reg := registry.BuiltinRegistry()

	type outdatedEntry struct {
		Name             string `json:"name"`
		InstalledVersion string `json:"installed_version"`
		LatestVersion    string `json:"latest_version"`
	}

	var outdated []outdatedEntry
	for _, entry := range state.Installed {
		pkg, err := reg.Find(entry.Name)
		if err != nil {
			continue // not in registry, skip
		}
		if pkg.Version != entry.Version {
			outdated = append(outdated, outdatedEntry{
				Name:             entry.Name,
				InstalledVersion: entry.Version,
				LatestVersion:    pkg.Version,
			})
		}
	}

	if len(outdated) == 0 {
		fmt.Fprintln(out, "All installed packages are up to date.")
		return nil
	}

	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(outdated)
	}

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tINSTALLED\tLATEST")
	for _, o := range outdated {
		fmt.Fprintf(w, "%s\t%s\t%s\n", o.Name, o.InstalledVersion, o.LatestVersion)
	}
	return w.Flush()
}
