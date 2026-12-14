package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/registry"
	"github.com/DocumentDrivenDX/ddx/internal/safewrite"
	"github.com/DocumentDrivenDX/ddx/internal/skills"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

// runUpdate refreshes the shipped `ddx` skill, the DDx block in AGENTS.md and
// the installed plugins. With a named target it touches that plugin only, and
// with --global only the machine-wide plugins. Everything is fetched first, so
// a failed download leaves the project as it was. Binary updates are
// intentionally explicit via `ddx upgrade`; `ddx update` must not replace a
// locally-built dogfood binary with the latest public release.
func (f *CommandFactory) runUpdate(cmd *cobra.Command, args []string) error {
	if cmd.Flags().Changed("discard-local") {
		return retiredNotice(cmd, "ddx update --discard-local was removed. Use ddx update --check to preview changes; ddx update backs up replaced files.")
	}
	check, _ := cmd.Flags().GetBool("check")
	force, _ := cmd.Flags().GetBool("force")
	global, _ := cmd.Flags().GetBool("global")
	target := ""
	if len(args) > 0 && args[0] != "all" {
		target = args[0]
	}
	cmd.SilenceUsage = true
	out := cmd.OutOrStdout()

	state, err := registry.LoadStateFor(global)
	if err != nil {
		return err
	}
	packages, updated, err := f.fetchUpdates(state, target, global, force, out)
	var lookupErrs pluginLookupErrors
	if err != nil && !errors.As(err, &lookupErrs) {
		return err
	}
	lookupErr := err
	w, err := f.fileWriter(global, packages, out, out)
	if err != nil {
		return err
	}
	if !check {
		if err := w.Lock(); err != nil {
			return err
		}
		defer w.Close()
	}

	var files []safewrite.File
	refreshShipped := target == "" && !global
	if refreshShipped {
		if files, err = shippedFiles(f.WorkingDir, out); err != nil {
			return err
		}
	}
	packageFiles, err := f.packageFiles(w, packages, state, global)
	if err != nil {
		return err
	}
	files = append(files, packageFiles...)

	if check {
		message := "No package updates available."
		if len(updated) > 0 {
			message = "Package updates available: " + strings.Join(updated, ", ")
		}
		_, _ = fmt.Fprintln(out, message)
		if err := w.Preview(files); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(out, "Nothing was changed.")
		return lookupErr
	}
	if err := w.Write(files); err != nil {
		return err
	}

	message := ""
	if refreshShipped {
		message = "Shipped skills refreshed. "
	}
	switch {
	case len(updated) > 0:
		message += "Updated: " + strings.Join(updated, ", ")
	case target != "" && state.FindInstalled(target) == nil:
		message += target + " is not installed. Nothing was updated."
	case len(state.Installed) == 0:
		message += "No packages installed."
	default:
		message += "All packages are up to date."
	}
	if lookupErr != nil {
		// A failed lookup is still a failure, but what shipped did get
		// refreshed; report it without the success marker.
		_, _ = fmt.Fprintln(out, message)
		return lookupErr
	}
	_, _ = color.New(color.FgGreen).Fprintln(out.(io.Writer), "✅", message)
	return nil
}

// fetchUpdates downloads every package that needs an update. It writes nothing
// to the project.
func (f *CommandFactory) fetchUpdates(state *registry.InstalledState, target string, global, force bool, notice io.Writer) (packages []*registry.Prepared, updated []string, err error) {
	installRoot, agentSkillsDir, claudeSkillsDir, err := f.resolveInstallDirs(global)
	if err != nil {
		return nil, nil, err
	}
	reg := registry.BuiltinRegistry()
	var lookupFailures []error
	for _, entry := range state.Installed {
		if target != "" && entry.Name != target {
			continue
		}
		pkg, err := reg.Find(entry.Name)
		if err != nil {
			continue // not in registry, skip
		}
		if !global && len(pkg.Install.Skills) != 0 {
			linked, err := linkedPackageSkills(f.WorkingDir, entry.Name)
			if err != nil {
				return nil, nil, err
			}
			if linked != "" {
				fmt.Fprintf(notice, "Skipped updating %s: %s is linked.\n", entry.Name, linked)
				continue
			}
		}
		latest := *pkg
		// Released binaries take the default ddx plugin from their own tag;
		// every other version comes from the latest-release lookup, and a
		// failed lookup is an error rather than a silent fallback to a pinned
		// version that may never have been published.
		version, err := f.resolvePluginVersion(pkg)
		if err != nil {
			lookupFailures = append(lookupFailures, fmt.Errorf("updating %s: %w", entry.Name, err))
			continue
		}
		latest.Version = version
		if versionIsNewer(entry.Version, latest.Version) {
			continue
		}
		if !force && entry.Version == latest.Version {
			continue
		}
		prepared, err := f.updatePreparePackage(adjustInstallTargets(&latest, entry.Name, agentSkillsDir, claudeSkillsDir), installRoot)
		if err != nil {
			return nil, nil, fmt.Errorf("updating %s, nothing was changed: %w", entry.Name, err)
		}
		packages = append(packages, prepared)
		updated = append(updated, entry.Name+" "+entry.Version+" → "+latest.Version)
	}
	if len(lookupFailures) > 0 {
		return packages, updated, pluginLookupErrors{errors.Join(lookupFailures...)}
	}
	return packages, updated, nil
}

type pluginLookupErrors struct{ err error }

func (e pluginLookupErrors) Error() string { return e.err.Error() }
func (e pluginLookupErrors) Unwrap() error { return e.err }

// shippedFiles lists the embedded `ddx` skill in both skill folders, and
// AGENTS.md if its DDx block is out of date. Only `ddx init` adds that block.
func shippedFiles(workingDir string, notice io.Writer) ([]safewrite.File, error) {
	files, err := agentsMDFile(workingDir, false, notice)
	if err != nil {
		return nil, err
	}
	copies, err := projectSkillFiles(workingDir, false, notice)
	return append(files, copies...), err
}

// projectSkillFiles refreshes both skill copies. Existing-only refreshes
// are used by forced init, which leaves fresh project skill paths unused.
func projectSkillFiles(workingDir string, existingOnly bool, notice io.Writer) ([]safewrite.File, error) {
	var files []safewrite.File
	for _, surface := range []string{".agents", ".claude"} {
		root := filepath.Join(surface, "skills")
		info, safe, err := skillPathInfo(workingDir, root)
		if err != nil {
			return nil, err
		}
		if skipSkillTree(info, filepath.Join(workingDir, root), notice) {
			continue
		}
		if !safe || (info != nil && !info.IsDir()) {
			return nil, fmt.Errorf("refusing to refresh %s: a file stands in the way", filepath.Join(workingDir, root))
		}
		retired, err := retiredSkillFiles(workingDir, root)
		if err != nil {
			return nil, err
		}
		files = append(files, retired...)

		skillDir := filepath.Join(root, "ddx")
		info, _, err = skillPathInfo(workingDir, skillDir)
		if err != nil {
			return nil, err
		}
		if skipSkillTree(info, filepath.Join(workingDir, skillDir), notice) || (existingOnly && info == nil) {
			continue
		}
		if info != nil && !info.IsDir() {
			return nil, fmt.Errorf("refusing to refresh %s: a file stands in the way", filepath.Join(workingDir, skillDir))
		}
		shipped, err := registry.EmbeddedFiles(skills.SkillFiles, filepath.Join(workingDir, root))
		if err != nil {
			return nil, err
		}
		files = append(files, shipped...)
	}
	return files, nil
}

// An installed package is updated as a unit so its version never claims that
// a linked skill tree was refreshed. The separate embedded copies can still
// be refreshed on any unlinked surface.
func linkedPackageSkills(workingDir, name string) (string, error) {
	for _, surface := range []string{".agents", ".claude"} {
		root := filepath.Join(surface, "skills", name)
		info, _, err := skillPathInfo(workingDir, root)
		if err != nil {
			return "", err
		}
		if info != nil && info.Mode()&fs.ModeSymlink != 0 {
			return root, nil
		}
	}
	return "", nil
}
