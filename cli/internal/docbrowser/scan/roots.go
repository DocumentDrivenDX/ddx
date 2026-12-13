package scan

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	"github.com/DocumentDrivenDX/ddx/internal/docgraph"
	"gopkg.in/yaml.v3"
)

const helixConfig = ".helix.yml"

func projectPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func loadRoots(project *os.Root, dir string, digests map[string][sha256.Size]byte) ([]string, []Issue, bool, error) {
	graphs := ddxroot.JoinRelative("graphs")
	entries, err := fs.ReadDir(project.FS(), filepath.ToSlash(graphs))
	var issues []Issue
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		issues = append(issues, Issue{Kind: "scan_error", Path: filepath.ToSlash(graphs), Message: err.Error()})
	}
	var declared []string
	for _, entry := range entries {
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if entry.IsDir() || (ext != ".yml" && ext != ".yaml") {
			continue
		}
		var config docgraph.GraphConfig
		path := filepath.Join(graphs, entry.Name())
		if err := readRootConfig(project, path, &config, digests); err != nil {
			issues = append(issues, Issue{Kind: "scan_error", Path: filepath.ToSlash(path), Message: err.Error()})
			continue
		}
		declared = append(declared, config.Roots...)
	}

	type flow struct {
		Root string `yaml:"root"`
	}
	var helix struct {
		Flows         []flow `yaml:"flows"`
		Methodologies []flow `yaml:"methodologies"`
	}
	if err := readRootConfig(project, helixConfig, &helix, digests); err != nil && !errors.Is(err, fs.ErrNotExist) {
		issues = append(issues, Issue{Kind: "scan_error", Path: helixConfig, Message: err.Error()})
	}
	flows := helix.Flows
	if flows == nil {
		flows = helix.Methodologies
	}
	for _, flow := range flows {
		declared = append(declared, flow.Root)
	}

	declared = slices.DeleteFunc(declared, func(path string) bool { return strings.TrimSpace(path) == "" })
	defaultDocs := len(declared) == 0
	if defaultDocs {
		if len(issues) > 0 {
			return nil, issues, false, unusableRoots(issues)
		}
		info, err := project.Lstat("docs")
		if err != nil || !info.IsDir() {
			return nil, issues, false, errors.New("no document folder found. Create a docs/ folder, or add roots: [path/to/documents] to .ddx/graphs/project.yml")
		}
		declared = []string{"docs"}
	}

	var roots []string
	var identities []fs.FileInfo
	for _, raw := range declared {
		target := filepath.Clean(raw)
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		rel, inside := containedPath(dir, target)
		if !inside {
			issues = append(issues, Issue{Kind: "outside_project", Path: filepath.ToSlash(raw), Message: "document root leaves the project"})
			continue
		}
		resolved, err := filepath.EvalSymlinks(target)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			issues = append(issues, Issue{Kind: "invalid_root", Path: filepath.ToSlash(rel), Message: "document root does not exist"})
			continue
		case err != nil:
			issues = append(issues, Issue{Kind: "invalid_root", Path: filepath.ToSlash(rel), Message: err.Error()})
			continue
		}
		if _, inside := containedPath(dir, resolved); !inside {
			issues = append(issues, Issue{Kind: "outside_project", Path: filepath.ToSlash(rel), Message: "document root leaves the project"})
			continue
		}
		if target != resolved || excludedPath(rel) {
			issues = append(issues, Issue{Kind: "invalid_root", Path: filepath.ToSlash(rel), Message: "document root is hidden, tool-managed, or symlinked"})
			continue
		}
		info, err := project.Stat(rel)
		if err != nil {
			issues = append(issues, Issue{Kind: "invalid_root", Path: filepath.ToSlash(rel), Message: err.Error()})
			continue
		}
		if !info.IsDir() {
			issues = append(issues, Issue{Kind: "invalid_root", Path: filepath.ToSlash(rel), Message: "document root is not a directory"})
			continue
		}
		if !slices.ContainsFunc(identities, func(other fs.FileInfo) bool { return os.SameFile(info, other) }) {
			roots = append(roots, rel)
			identities = append(identities, info)
		}
	}
	if len(roots) == 0 {
		return nil, issues, false, unusableRoots(issues)
	}
	slices.Sort(roots)
	return roots, issues, defaultDocs, nil
}

func unusableRoots(issues []Issue) error {
	reasons := make([]string, 0, len(issues))
	for _, issue := range issues {
		reasons = append(reasons, fmt.Sprintf("%q: %s", issue.Path, issue.Message))
	}
	return fmt.Errorf("no readable document root: %s", strings.Join(reasons, "; "))
}

func readRootConfig(project *os.Root, path string, out any, digests map[string][sha256.Size]byte) error {
	raw, err := project.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read root configuration %s: %w", path, err)
	}
	digests[path] = sha256.Sum256(raw)
	if err := yaml.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("parse root configuration %s: %w", path, err)
	}
	return nil
}

func containedPath(root, target string) (string, bool) {
	rel, err := filepath.Rel(root, target)
	return rel, err == nil && filepath.IsLocal(rel)
}

func excludedPath(path string) bool {
	for segment := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		if (segment != "." && strings.HasPrefix(segment, ".")) || segment == "worktrees" {
			return true
		}
	}
	return false
}

func excludedImagePath(path string) bool {
	for segment := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		if strings.EqualFold(segment, ".git") || strings.EqualFold(segment, ddxroot.DirName) {
			return true
		}
	}
	return false
}
