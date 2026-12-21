package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

// preserveSkillMappings keeps the manifest's sources but only destinations the
// caller approved: the caller's own, or the two project skill folders when the
// caller names none. Other manifest mappings are dropped.
func preserveSkillMappings(caller, manifest []InstallMapping) []InstallMapping {
	allowed := caller
	if len(allowed) == 0 {
		allowed = []InstallMapping{{Target: ".agents/skills/"}, {Target: ".claude/skills/"}}
	}
	bySurface := map[string]string{}
	exact := map[string]bool{}
	for _, a := range allowed {
		exact[filepath.Clean(a.Target)] = true
		if surf := harnessSurface(a.Target); surf != "" {
			bySurface[surf] = a.Target
		}
	}

	var out []InstallMapping
	used := map[string]bool{}
	for _, m := range manifest {
		surf := harnessSurface(m.Source)
		if surf == "" {
			surf = harnessSurface(m.Target)
		}
		target := m.Target
		if approved, ok := bySurface[surf]; ok {
			target = approved
		} else if !exact[filepath.Clean(target)] {
			continue
		}
		used[filepath.Clean(target)] = true
		out = append(out, InstallMapping{Source: m.Source, Target: target})
	}
	for _, c := range caller {
		if !used[filepath.Clean(c.Target)] {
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

func hasDotDot(path string) bool {
	return slices.Contains(strings.Split(filepath.ToSlash(path), "/"), "..")
}

// checkManifestDestinations keeps a manifest from naming destinations outside
// its own plugin folder, through a root target the caller left unset or through
// symlinks the caller did not ask for.
func checkManifestDestinations(name string, caller, merged PackageInstall) error {
	own := defaultPackageRootTarget(name)
	if caller.Root != nil && caller.Root.Target != "" {
		own = caller.Root.Target
	} else if merged.Root != nil && merged.Root.Target != "" && !pathContained(own, merged.Root.Target) {
		return fmt.Errorf("manifest root target %q must be under %s", merged.Root.Target, own)
	}
	for _, sym := range merged.Symlinks {
		if !slices.Contains(caller.Symlinks, sym) && (!pathContained(own, sym.Target) || filepath.Clean(sym.Target) == filepath.Clean(own)) {
			return fmt.Errorf("manifest symlink %q must be under %s", sym.Target, own)
		}
	}
	return nil
}

// validateInstallTarget accepts project-relative targets, absolute targets
// inside an approved folder, and the package's own ~/.local/bin executable.
func validateInstallTarget(pkgName, target string, approved []string) error {
	if hasDotDot(target) {
		return fmt.Errorf("install target %q must not use ..", target)
	}
	if strings.HasPrefix(target, "~") {
		return validateHomeExecutableTarget(pkgName, target)
	}
	if filepath.IsAbs(target) {
		for _, dir := range approved {
			if pathContained(dir, target) {
				return nil
			}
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
	if hasDotDot(target) {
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

func validateScriptTarget(pkgName, pluginRelRoot, target string, approved []string) error {
	if err := validateInstallTarget(pkgName, target, approved); err != nil {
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
// project or name disallowed home locations. approved lists the absolute folders
// the caller chose.
func ValidatePackageDestinations(pkg *Package, approved ...string) error {
	pluginRel := defaultPackageRootTarget(pkg.Name)
	if pkg.Install.Root != nil && pkg.Install.Root.Target != "" {
		pluginRel = pkg.Install.Root.Target
		if err := validateInstallTarget(pkg.Name, pkg.Install.Root.Target, approved); err != nil {
			return err
		}
	}
	for _, m := range pkg.Install.Skills {
		if err := validateInstallTarget(pkg.Name, m.Target, approved); err != nil {
			return err
		}
	}
	if pkg.Install.Scripts != nil {
		if err := validateScriptTarget(pkg.Name, pluginRel, pkg.Install.Scripts.Target, approved); err != nil {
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
