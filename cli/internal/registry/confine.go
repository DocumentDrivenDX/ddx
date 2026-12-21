package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func canonicalPackageRoot(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return filepath.Clean(dir)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(abs)
}

func pathContained(root, target string) bool {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	rel, err := filepath.Rel(root, target)
	return err == nil && filepath.IsLocal(rel)
}

// ensurePackagePath rejects paths that leave the package root, including after
// symlink resolution.
func ensurePackagePath(packageRoot, path string) error {
	path = filepath.Clean(path)
	if !pathContained(packageRoot, path) {
		return fmt.Errorf("path %q escapes package root", path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !pathContained(packageRoot, resolved) {
		return fmt.Errorf("path %q resolves outside package root", path)
	}
	return nil
}

func resolveSymlinkTarget(linkDir, linkname string) string {
	if filepath.IsAbs(linkname) {
		return filepath.Clean(linkname)
	}
	return filepath.Clean(filepath.Join(linkDir, linkname))
}

// preserveInstallTargets keeps caller-chosen install destinations while allowing
// a tarball manifest to supply sources and other install metadata.
func preserveInstallTargets(caller, manifest PackageInstall) PackageInstall {
	out := manifest

	rootSrc := "."
	switch {
	case manifest.Root != nil && manifest.Root.Source != "":
		rootSrc = manifest.Root.Source
	case caller.Root != nil:
		rootSrc = caller.Root.Source
	}
	rootTgt := ""
	if caller.Root != nil {
		rootTgt = caller.Root.Target
	} else if manifest.Root != nil {
		rootTgt = manifest.Root.Target
	}
	if rootTgt != "" {
		out.Root = &InstallMapping{Source: rootSrc, Target: rootTgt}
	}

	if len(manifest.Skills) > 0 {
		out.Skills = make([]InstallMapping, len(manifest.Skills))
		for i, m := range manifest.Skills {
			target := m.Target
			if i < len(caller.Skills) && caller.Skills[i].Target != "" {
				target = caller.Skills[i].Target
			}
			out.Skills[i] = InstallMapping{Source: m.Source, Target: target}
		}
	} else {
		out.Skills = caller.Skills
	}

	if manifest.Scripts != nil {
		target := manifest.Scripts.Target
		if caller.Scripts != nil && caller.Scripts.Target != "" {
			target = caller.Scripts.Target
		}
		out.Scripts = &InstallMapping{Source: manifest.Scripts.Source, Target: target}
	} else if caller.Scripts != nil {
		out.Scripts = caller.Scripts
	}

	if len(manifest.Symlinks) == 0 {
		out.Symlinks = caller.Symlinks
	}

	return out
}

func validateInstallTarget(pkgName, projectBase, target string) error {
	slash := filepath.ToSlash(target)
	if slash == ".." || strings.HasPrefix(slash, "../") || strings.Contains(slash, "/../") {
		return fmt.Errorf("install target %q must not use ..", target)
	}
	if strings.HasPrefix(target, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		allowed := filepath.Join(home, ".local", "bin", pkgName)
		if filepath.Clean(ExpandHome(target)) != filepath.Clean(allowed) {
			return fmt.Errorf("install target %q is not allowed", target)
		}
		return nil
	}
	expanded := ExpandHome(target)
	if filepath.IsAbs(expanded) {
		if projectBase != "" && pathContained(projectBase, expanded) {
			return nil
		}
		if isAllowedAbsoluteHarnessTarget(expanded) {
			return nil
		}
		return fmt.Errorf("install target %q must be relative to the install root", target)
	}
	return nil
}

func supplementSkillEntries(packageRoot, skillSrc string, entries []os.DirEntry) []os.DirEntry {
	clean := filepath.Clean(skillSrc)
	if !strings.HasSuffix(clean, filepath.Join(".agents", "skills")) &&
		!strings.HasSuffix(clean, filepath.Join(".claude", "skills")) {
		return entries
	}
	alt := filepath.Join(packageRoot, "skills")
	altEntries, err := os.ReadDir(alt)
	if err != nil {
		return entries
	}
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		seen[e.Name()] = true
	}
	for _, e := range altEntries {
		if !seen[e.Name()] {
			entries = append(entries, e)
		}
	}
	return entries
}

func isAllowedAbsoluteHarnessTarget(target string) bool {
	slash := filepath.ToSlash(filepath.Clean(target))
	return strings.Contains(slash, "/.agents/skills") || strings.Contains(slash, "/.claude/skills")
}

func validateScriptTarget(pkgName, projectBase, pluginRelRoot, target string) error {
	if err := validateInstallTarget(pkgName, projectBase, target); err != nil {
		return err
	}
	if strings.HasPrefix(target, "~") {
		return nil
	}
	rel := filepath.ToSlash(filepath.Clean(target))
	prefix := filepath.ToSlash(filepath.Clean(pluginRelRoot))
	if rel == prefix || strings.HasPrefix(rel, prefix+"/") {
		return nil
	}
	return fmt.Errorf("script target must be under %s or ~/.local/bin/%s", pluginRelRoot, pkgName)
}

// ValidatePackageDestinations rejects manifest install targets that escape the
// project or name disallowed home locations.
func ValidatePackageDestinations(pkg *Package, projectBase string) error {
	pluginRel := defaultPackageRootTarget(pkg.Name)
	if pkg.Install.Root != nil && pkg.Install.Root.Target != "" {
		pluginRel = pkg.Install.Root.Target
		if err := validateInstallTarget(pkg.Name, projectBase, pkg.Install.Root.Target); err != nil {
			return err
		}
	}
	for _, m := range pkg.Install.Skills {
		if err := validateInstallTarget(pkg.Name, projectBase, m.Target); err != nil {
			return err
		}
	}
	if pkg.Install.Scripts != nil {
		if err := validateScriptTarget(pkg.Name, projectBase, pluginRel, pkg.Install.Scripts.Target); err != nil {
			return err
		}
	}
	for _, sym := range pkg.Install.Symlinks {
		if err := validateInstallTarget(pkg.Name, projectBase, sym.Target); err != nil {
			return err
		}
		if err := validateInstallTarget(pkg.Name, projectBase, sym.Source); err != nil {
			return err
		}
	}
	return nil
}
