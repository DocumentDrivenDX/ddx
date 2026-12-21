package registry

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/skills"
)

// AuditInstalledEntry checks one installed package entry for plugin issues.
func AuditInstalledEntry(entry InstalledEntry, fallback *Package) []ValidationIssue {
	var issues []ValidationIssue
	root := installedRootPath(entry)
	if root == "" {
		issues = append(issues, ValidationIssue{Message: fmt.Sprintf("installed entry %q has no recorded plugin root", entry.Name)})
		return issues
	}

	issues = append(issues, auditRecordedFiles(entry)...)

	manifest, manifestMissing, manifestIssues := loadPackageDefinitionForAudit(root, fallback)
	issues = append(issues, manifestIssues...)

	if manifestMissing {
		issues = append(issues, ValidationIssue{
			Path:    filepath.Join(root, "package.yaml"),
			Message: "missing package.yaml",
		})
	}

	if manifest == nil {
		manifest = &Package{}
	}

	issues = append(issues, ValidatePackageStructure(root, manifest)...)
	return issues
}

// ValidatePackageStructure checks the skill, symlink, and executable layout
// for a package root before install or after install-state recovery.
func ValidatePackageStructure(root string, pkg *Package) []ValidationIssue {
	if pkg == nil {
		return []ValidationIssue{{Path: filepath.Join(root, "package.yaml"), Message: "missing package definition"}}
	}
	return auditPluginRoot(root, pkg, nil)
}

// ValidatePackageStructureConfined audits a package using a confined root handle.
func ValidatePackageStructureConfined(cp *confinedPackage, pkg *Package) []ValidationIssue {
	if pkg == nil {
		return []ValidationIssue{{Path: filepath.Join(cp.root, "package.yaml"), Message: "missing package definition"}}
	}
	return auditPluginRoot(cp.root, pkg, cp)
}

func loadPackageDefinitionForAudit(root string, fallback *Package) (*Package, bool, []ValidationIssue) {
	manifest, manifestMissing, issues, err := LoadPackageManifestWithFallback(root, fallback)
	if err == nil || os.IsNotExist(err) {
		// Report validation issues even when package is valid, so audit shows schema problems.
		return manifest, manifestMissing, issues
	}

	// If a partial package was returned (YAML parsed but validation issues exist),
	// return it with the issues so structural audits can proceed.
	if manifest != nil {
		return manifest, false, issues
	}

	if len(issues) == 0 {
		issues = append(issues, ValidationIssue{Path: filepath.Join(root, "package.yaml"), Message: err.Error()})
	}
	return manifest, false, issues
}

func auditPluginRoot(root string, pkg *Package, cp *confinedPackage) []ValidationIssue {
	root = canonicalPackageRoot(root)
	var issues []ValidationIssue

	if pkg.APIVersion != "" && pkg.APIVersion != SupportedPackageAPIVersion {
		issues = append(issues, ValidationIssue{
			Path:    filepath.Join(root, "package.yaml"),
			Message: fmt.Sprintf("unsupported `api_version` %q (supported: %s)", pkg.APIVersion, SupportedPackageAPIVersion),
		})
	}

	ignoredBrokenSymlinkPaths := collectIgnoredBrokenSymlinkPaths(root, pkg)
	for _, symlinkIssue := range auditBrokenSymlinks(root, ignoredBrokenSymlinkPaths) {
		issues = append(issues, symlinkIssue)
	}

	for _, skillRoot := range collectSkillRoots(root, pkg) {
		issues = append(issues, auditSkillRoot(root, skillRoot, cp)...)
	}

	for _, rel := range pkg.Install.Executable {
		issues = append(issues, auditExecutable(root, rel)...)
	}

	return issues
}

func auditRecordedFiles(entry InstalledEntry) []ValidationIssue {
	var issues []ValidationIssue
	seen := map[string]bool{}
	recordedPaths := append([]string(nil), entry.Files...)
	if root := installedRootPath(entry); root != "" {
		recordedPaths = append(recordedPaths, root)
	}
	for _, recorded := range recordedPaths {
		path := ExpandHome(recorded)
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		info, err := os.Lstat(path)
		if err != nil {
			if os.IsNotExist(err) {
				// Pre-migration entries whose paths begin with ~ are outside the
				// project root; treat missing paths as no-op (no issue raised).
				if strings.HasPrefix(recorded, "~") {
					continue
				}
				issues = append(issues, ValidationIssue{Path: path, Message: "missing recorded file or symlink"})
				continue
			}
			issues = append(issues, ValidationIssue{Path: path, Message: err.Error()})
			continue
		}
		if info.Mode()&os.ModeSymlink == 0 {
			continue
		}

		target, err := os.Readlink(path)
		if err != nil {
			issues = append(issues, ValidationIssue{Path: path, Message: fmt.Sprintf("broken symlink: %v", err)})
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		if _, err := os.Stat(target); err != nil {
			issues = append(issues, ValidationIssue{Path: path, Message: fmt.Sprintf("broken symlink target %q: %v", target, err)})
		}
	}
	return issues
}

func auditBrokenSymlinks(root string, ignored map[string]bool) []ValidationIssue {
	var issues []ValidationIssue
	walkRoot := root
	if resolved, err := filepath.EvalSymlinks(root); err == nil && resolved != "" {
		walkRoot = resolved
	}

	_ = filepath.WalkDir(walkRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			issues = append(issues, ValidationIssue{Path: path, Message: err.Error()})
			return nil
		}
		if path == walkRoot {
			return nil
		}

		info, err := os.Lstat(path)
		if err != nil {
			if os.IsNotExist(err) {
				issues = append(issues, ValidationIssue{Path: path, Message: "missing installed file"})
				return nil
			}
			issues = append(issues, ValidationIssue{Path: path, Message: err.Error()})
			return nil
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return nil
		}
		if ignored != nil && ignored[path] {
			return nil
		}

		target, err := os.Readlink(path)
		if err != nil {
			issues = append(issues, ValidationIssue{Path: path, Message: fmt.Sprintf("broken symlink: %v", err)})
			return nil
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		if _, err := os.Stat(target); err != nil {
			issues = append(issues, ValidationIssue{Path: path, Message: fmt.Sprintf("broken symlink target %q: %v", target, err)})
		}
		return nil
	})

	return issues
}

func collectSkillRoots(root string, pkg *Package) []string {
	seen := map[string]bool{}
	var roots []string

	add := func(candidate string) {
		if strings.TrimSpace(candidate) == "" {
			return
		}
		if err := ensurePackagePath(root, candidate); err != nil {
			return
		}
		abs := candidate
		if resolved, err := filepath.EvalSymlinks(candidate); err == nil && resolved != "" {
			abs = resolved
		} else if resolved, err := filepath.Abs(candidate); err == nil && resolved != "" {
			abs = resolved
		}
		if !pathContained(root, abs) {
			return
		}
		if seen[abs] {
			return
		}
		if _, err := os.Stat(candidate); err != nil {
			return
		}
		seen[abs] = true
		roots = append(roots, candidate)
	}

	for _, mapping := range pkg.Install.Skills {
		sourceRoot := filepath.Join(root, filepath.FromSlash(mapping.Source))
		add(sourceRoot)

		cleanSource := filepath.Clean(filepath.FromSlash(mapping.Source))
		switch cleanSource {
		case filepath.Join(".agents", "skills"), filepath.Join(".claude", "skills"):
			add(filepath.Join(root, "skills"))
		}
	}

	return roots
}

func collectIgnoredBrokenSymlinkPaths(root string, pkg *Package) map[string]bool {
	// auditBrokenSymlinks walks the symlink-resolved form of root (so a
	// broken symlink's own path is still reported correctly even when root
	// itself sits behind a symlink), so the ignore-list keys built here must
	// use that same resolved form or they never match and auditSkillRoot's
	// tolerant recoverSkillDir handling gets double-flagged as broken here.
	if resolved, err := filepath.EvalSymlinks(root); err == nil && resolved != "" {
		root = resolved
	}
	ignored := make(map[string]bool)
	for _, mapping := range pkg.Install.Skills {
		cleanSource := filepath.Clean(filepath.FromSlash(mapping.Source))
		switch cleanSource {
		case filepath.Join(".agents", "skills"), filepath.Join(".claude", "skills"):
			skillRoot := filepath.Join(root, cleanSource)
			if err := ensurePackagePath(root, skillRoot); err != nil {
				continue
			}
			entries, err := os.ReadDir(skillRoot)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				ignored[filepath.Join(skillRoot, entry.Name())] = true
			}
		}
	}
	return ignored
}

func auditSkillRoot(packageRoot, root string, cp *confinedPackage) []ValidationIssue {
	var issues []ValidationIssue

	info, err := os.Stat(root)
	if err != nil {
		issues = append(issues, ValidationIssue{Path: root, Message: err.Error()})
		return issues
	}
	if !info.IsDir() {
		issues = append(issues, ValidationIssue{Path: root, Message: "expected a skill directory"})
		return issues
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		issues = append(issues, ValidationIssue{Path: root, Message: err.Error()})
		return issues
	}

	for _, entry := range entries {
		skillPath := filepath.Join(root, entry.Name())
		skillInfo, err := os.Lstat(skillPath)
		if err != nil {
			issues = append(issues, ValidationIssue{Path: skillPath, Message: err.Error()})
			continue
		}
		if skillInfo.Mode()&os.ModeSymlink != 0 {
			link, _ := os.Readlink(skillPath)
			resolved := resolveSymlinkTarget(filepath.Dir(skillPath), link)
			if !pathContained(packageRoot, resolved) {
				if recovered := recoverSkillDir(packageRoot, root, entry.Name()); recovered != "" {
					skillPath = recovered
					skillInfo, err = os.Stat(skillPath)
					if err != nil {
						issues = append(issues, ValidationIssue{Path: skillPath, Message: err.Error()})
						continue
					}
				} else {
					issues = append(issues, ValidationIssue{Path: skillPath, Message: "symlink points outside package"})
					continue
				}
			} else if _, err := os.Stat(skillPath); err != nil {
				if recovered := recoverSkillDir(packageRoot, root, entry.Name()); recovered != "" {
					skillPath = recovered
				} else {
					issues = append(issues, ValidationIssue{Path: skillPath, Message: fmt.Sprintf("broken symlink: %v", err)})
					continue
				}
			}
		}
		if err := ensurePackagePath(packageRoot, skillPath); err != nil {
			issues = append(issues, ValidationIssue{Path: skillPath, Message: err.Error()})
			continue
		}
		if !skillInfo.IsDir() && skillInfo.Mode()&os.ModeSymlink == 0 {
			continue
		}

		skillFile := filepath.Join(skillPath, "SKILL.md")
		var data []byte
		if cp != nil {
			data, err = cp.readFileAbs(skillFile)
		} else {
			data, err = os.ReadFile(skillFile)
		}
		if err != nil {
			if os.IsNotExist(err) {
				issues = append(issues, ValidationIssue{Path: skillPath, Message: "missing SKILL.md"})
				continue
			}
			issues = append(issues, ValidationIssue{Path: skillFile, Message: err.Error()})
			continue
		}

		for _, issue := range skills.ValidateContent(skillFile, data) {
			issues = append(issues, ValidationIssue{Path: issue.Path, Message: issue.Message})
		}
	}

	return issues
}

func recoverSkillDir(packageRoot, skillRoot, skillName string) string {
	candidate := filepath.Join(packageRoot, "skills", skillName)
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return candidate
	}

	if strings.HasSuffix(filepath.Clean(skillRoot), filepath.Join(".agents", "skills")) ||
		strings.HasSuffix(filepath.Clean(skillRoot), filepath.Join(".claude", "skills")) {
		candidate = filepath.Join(packageRoot, "skills", skillName)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}

	return ""
}

func auditExecutable(root, rel string) []ValidationIssue {
	path := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Stat(path)
	if err != nil {
		return []ValidationIssue{{Path: path, Message: err.Error()}}
	}
	if info.IsDir() {
		return []ValidationIssue{{Path: path, Message: "expected executable file, found directory"}}
	}
	if info.Mode()&0111 == 0 {
		return []ValidationIssue{{Path: path, Message: "file lost execute permission"}}
	}
	return nil
}

func installedRootPath(entry InstalledEntry) string {
	resolve := func(raw string) string {
		expanded := ExpandHome(raw)
		// Pre-migration entries with ~/... paths are outside the project root.
		// Return empty string so callers skip audit for missing home paths.
		if strings.HasPrefix(raw, "~") {
			if _, err := os.Stat(expanded); err != nil {
				return ""
			}
		}
		return expanded
	}
	if len(entry.Files) > 0 {
		return resolve(entry.Files[0])
	}
	if strings.TrimSpace(entry.Source) != "" {
		return resolve(entry.Source)
	}
	return ""
}
