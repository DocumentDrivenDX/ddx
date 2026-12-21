package registry

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// confinedPackage limits reads and metadata lookups to one package tree.
type confinedPackage struct {
	root string
	fs   *os.Root
}

func openConfinedPackage(sourceDir string) (*confinedPackage, error) {
	root := canonicalPackageRoot(sourceDir)
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("opening package root: %w", err)
	}
	return &confinedPackage{root: root, fs: r}, nil
}

func (c *confinedPackage) Close() error {
	if c == nil || c.fs == nil {
		return nil
	}
	return c.fs.Close()
}

func (c *confinedPackage) rel(absPath string) (string, error) {
	if err := ensurePackagePath(c.root, absPath); err != nil {
		return "", err
	}
	return relUnderPackageRoot(c.root, absPath)
}

// loadManifest is LoadPackageManifestWithFallback reading through the root, so
// that a linked package.yaml cannot name a file outside the package.
func (c *confinedPackage) loadManifest(fallback *Package) (*Package, bool, []ValidationIssue, error) {
	data, err := c.fs.ReadFile("package.yaml")
	if os.IsNotExist(err) {
		return fallback, true, nil, err
	}
	if err != nil {
		return nil, false, nil, err
	}
	pkg, issues, err := ParsePackageManifest(filepath.Join(c.root, "package.yaml"), data)
	if pkg != nil {
		return pkg, false, issues, nil
	}
	return fallback, false, issues, err
}

func relUnderPackageRoot(packageRoot, absPath string) (string, error) {
	root := canonicalPackageRoot(packageRoot)
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = filepath.Clean(resolved)
	}
	target, err := filepath.Abs(absPath)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = filepath.Clean(resolved)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("path %q is outside package root", absPath)
	}
	return rel, nil
}

func (c *confinedPackage) statAbs(absPath string) (fs.FileInfo, error) {
	rel, err := c.rel(absPath)
	if err != nil {
		return nil, err
	}
	return c.fs.Stat(rel)
}

func (c *confinedPackage) lstatAbs(absPath string) (fs.FileInfo, error) {
	rel, err := c.rel(absPath)
	if err != nil {
		return nil, err
	}
	return c.fs.Lstat(rel)
}

func (c *confinedPackage) readFileAbs(absPath string) ([]byte, error) {
	rel, err := c.rel(absPath)
	if err != nil {
		return nil, err
	}
	return c.fs.ReadFile(rel)
}

func (c *confinedPackage) readDirAbs(absPath string) ([]os.DirEntry, error) {
	rel, err := c.rel(absPath)
	if err != nil {
		return nil, err
	}
	return fs.ReadDir(c.fs.FS(), rel)
}

func (c *confinedPackage) readlinkAbs(absPath string) (string, error) {
	rel, err := c.rel(absPath)
	if err != nil {
		return "", err
	}
	return c.fs.Readlink(rel)
}
