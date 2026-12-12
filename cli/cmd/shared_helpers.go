package cmd

import (
	"context"
	"os"
	"path/filepath"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
)

// resolveProjectRoot resolves the target project root from CLI flags,
// environment, or the current working directory.
func resolveProjectRoot(projectFlag, workingDir string) string {
	if projectFlag != "" {
		return projectFlag
	}
	if env := os.Getenv("DDX_PROJECT_ROOT"); env != "" {
		return env
	}
	return gitpkg.FindProjectRoot(workingDir)
}

func resolveDDxProjectRoot(workingDir string) string {
	if workingDir == "" {
		return ""
	}
	if workspaceRoot := gitpkg.FindNearestDDxWorkspace(workingDir); workspaceRoot != "" {
		return workspaceRoot
	}
	return workingDir
}

// resolveBeadStoreRoot prefers an existing in-tree .ddx directory when one is
// already present, which keeps command fixtures that seed a bare tracker store
// in-tree from drifting to the XDG convention root.
func resolveBeadStoreRoot(projectRoot string) string {
	if projectRoot == "" {
		return ddxroot.JoinProject(projectRoot)
	}
	inTree := filepath.Join(projectRoot, ddxroot.DirName)
	if info, err := os.Stat(inTree); err == nil && info.IsDir() {
		return inTree
	}
	return ddxroot.JoinProject(projectRoot)
}

func (f *CommandFactory) commandBeadStoreRoot(projectFlag, projectRoot string) string {
	if projectFlag != "" || os.Getenv("DDX_PROJECT_ROOT") != "" {
		return resolveBeadStoreRoot(projectRoot)
	}
	if root := f.beadStoreRoot(); root != "" {
		return root
	}
	return resolveBeadStoreRoot(projectRoot)
}

// commandStatePath never creates the state folder.
func commandStatePath(workingDir string, elems ...string) string {
	root := ddxroot.Location(context.Background(), resolveDDxProjectRoot(workingDir))
	return filepath.Join(append([]string{root}, elems...)...)
}
