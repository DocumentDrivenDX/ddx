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

// commandStatePath never creates the state folder.
func commandStatePath(workingDir string, elems ...string) string {
	root := ddxroot.Location(context.Background(), resolveDDxProjectRoot(workingDir))
	return filepath.Join(append([]string{root}, elems...)...)
}
