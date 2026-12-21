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
	root := canonicalPackageRoot(packageRoot)
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	resolved := abs
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		resolved = filepath.Clean(r)
	} else if !os.IsNotExist(err) {
		return err
	}
	if !pathContained(root, resolved) {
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

	out.Skills = preserveSkillMappings(caller.Skills, manifest.Skills)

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

func preserveSkillMappings(caller, manifest []InstallMapping) []InstallMapping {
	if len(caller) == 0 {
		return manifest
	}
	callerTargets := map[string]string{}
	for _, c := range caller {
		if surf := harnessSurface(c.Target); surf != "" {
			callerTargets[surf] = c.Target
		}
	}

	var out []InstallMapping
	seen := map[string]bool{}
	for _, m := range manifest {
		surf := harnessSurface(m.Source)
		if surf == "" {
			surf = harnessSurface(m.Target)
		}
		target := m.Target
		if surf != "" {
			if callerTarget, ok := callerTargets[surf]; ok {
				target = callerTarget
				seen[surf] = true
			} else {
				continue
			}
		}
		out = append(out, InstallMapping{Source: m.Source, Target: target})
	}
	for _, c := range caller {
		surf := harnessSurface(c.Target)
		if surf != "" && !seen[surf] {
			out = append(out, c)
		}
	}
	return out
}

func harnessSurface(path string) string {
	slash := filepath.ToSlash(path)
	switch {
	case strings.Contains(slash, ".agents/skills"):
		return "agents"
	case strings.Contains(slash, ".claude/skills"):
		return "claude"
	default:
		return ""
	}
}

func validateInstallTarget(pkgName, projectBase, target string) error {
	slash := filepath.ToSlash(target)
	if slash == ".." || strings.HasPrefix(slash, "../") || strings.Contains(slash, "/../") {
		return fmt.Errorf("install target %q must not use ..", target)
	}
	if strings.HasPrefix(target, "~") {
		return validateHomeExecutableTarget(pkgName, target)
	}
	expanded := ExpandHome(target)
	if filepath.IsAbs(expanded) {
		if isAllowedAbsoluteHarnessTarget(expanded) {
			return nil
		}
		return fmt.Errorf("install target %q must be relative to the install root", target)
	}
	return nil
}

func validateHomeExecutableTarget(pkgName, target string) error {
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

func validateSymlinkEndpoint(target string) error {
	if strings.HasPrefix(target, "~") {
		return fmt.Errorf("symlink endpoint %q must not use ~", target)
	}
	if filepath.IsAbs(ExpandHome(target)) {
		return fmt.Errorf("symlink endpoint %q must be project-relative", target)
	}
	slash := filepath.ToSlash(target)
	if slash == ".." || strings.HasPrefix(slash, "../") || strings.Contains(slash, "/../") {
		return fmt.Errorf("symlink endpoint %q must not use ..", target)
	}
	return nil
}

// verifiedLocalBinDirectory returns $HOME/.local/bin after rejecting symlinked parents.
func verifiedLocalBinDirectory() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	path := home
	for _, part := range []string{".local", "bin"} {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%s must not be a symlink", path)
		}
	}
	return filepath.Join(home, ".local", "bin"), nil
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
		if err := validateSymlinkEndpoint(sym.Target); err != nil {
			return err
		}
		if err := validateSymlinkEndpoint(sym.Source); err != nil {
			return err
		}
	}
	return nil
}
