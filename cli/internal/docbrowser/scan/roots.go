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

func loadRoots(project *os.Root, dir string, digests map[string][sha256.Size]byte) ([]string, []Issue, error) {
	graphs := ddxroot.JoinRelative("graphs")
	entries, err := fs.ReadDir(project.FS(), filepath.ToSlash(graphs))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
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
			return nil, nil, err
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
		return nil, nil, err
	}
	flows := helix.Flows
	if flows == nil {
		flows = helix.Methodologies
	}
	for _, flow := range flows {
		declared = append(declared, flow.Root)
	}

	declared = slices.DeleteFunc(declared, func(path string) bool { return strings.TrimSpace(path) == "" })
	if len(declared) == 0 {
		return nil, nil, fmt.Errorf("no document roots declared in %s/*.yml or %s", filepath.ToSlash(graphs), helixConfig)
	}

	var roots []string
	var issues []Issue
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
			return nil, nil, err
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
			return nil, nil, err
		}
		if !info.IsDir() {
			issues = append(issues, Issue{Kind: "invalid_root", Path: filepath.ToSlash(rel), Message: "document root is not a directory"})
			continue
		}
		roots = append(roots, rel)
	}
	slices.Sort(roots)
	return slices.Compact(roots), issues, nil
}

func readRootConfig(project *os.Root, path string, out any, digests map[string][sha256.Size]byte) error {
	raw, err := project.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read root configuration %s: %w", path, err)
	}
	if err := yaml.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("parse root configuration %s: %w", path, err)
	}
	digests[path] = sha256.Sum256(raw)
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
