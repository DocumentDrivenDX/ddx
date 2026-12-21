package registry

import (
	"fmt"
	"os"
	"path/filepath"
)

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
