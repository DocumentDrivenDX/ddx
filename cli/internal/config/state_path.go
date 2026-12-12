package config

import (
	"context"
	"os"
	"path/filepath"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
)

func resolveDDxProjectRoot(workingDir string) string {
	if workingDir == "" {
		return ""
	}
	if workspaceRoot := gitpkg.FindNearestDDxWorkspace(workingDir); workspaceRoot != "" {
		return workspaceRoot
	}
	return workingDir
}

func projectStatePath(workingDir string, elems ...string) string {
	if workingDir == "" {
		if cwd, err := os.Getwd(); err == nil {
			workingDir = cwd
		}
	}
	// Looking for settings must not create a state folder.
	root := ddxroot.Location(context.Background(), resolveDDxProjectRoot(workingDir))
	return filepath.Join(append([]string{root}, elems...)...)
}
