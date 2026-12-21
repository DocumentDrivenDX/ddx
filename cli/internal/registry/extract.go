package registry

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// downloadAndExtract downloads a .tar.gz from url into destDir and returns
// the path of the single top-level directory extracted from the archive.
func downloadAndExtract(url, destDir string) (string, error) {
	resp, err := http.Get(url) //nolint:noctx
	if err != nil {
		return "", fmt.Errorf("fetching %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetching %s: HTTP %s", url, resp.Status)
	}

	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading gzip: %w", err)
	}
	defer func() { _ = gz.Close() }()

	return extractTar(gz, destDir, true)
}

// extractTar expands a tar archive stream into destDir using os.Root so
// regular-file writes cannot follow a symlink out of destDir. Symlink entries
// whose targets are absolute or resolve outside destDir are not kept; other
// relative links are.
func extractTar(r io.Reader, destDir string, restoreMirrors bool) (string, error) {
	root, err := os.OpenRoot(destDir)
	if err != nil {
		return "", fmt.Errorf("opening extract root: %w", err)
	}
	defer func() { _ = root.Close() }()

	tr := tar.NewReader(r)
	var topDir string
	var links []string

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("reading tar: %w", err)
		}

		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}

		rel, ok := archiveEntryRel(hdr.Name)
		if !ok {
			continue
		}

		parts := strings.SplitN(rel, string(filepath.Separator), 2)
		if topDir == "" && parts[0] != "" && parts[0] != "." {
			topDir = parts[0]
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(rel, 0o755); err != nil {
				return "", fmt.Errorf("mkdir %q: %w", rel, err)
			}
		case tar.TypeReg:
			if err := root.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
				return "", err
			}
			f, err := root.OpenFile(rel, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, hdr.FileInfo().Mode())
			if err != nil {
				return "", err
			}
			if _, err := io.Copy(f, tr); err != nil {
				_ = f.Close()
				return "", err
			}
			_ = f.Close()
		case tar.TypeSymlink:
			if err := root.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
				return "", err
			}
			// Not filepath.Join: cleaning would drop "x/.." before x is resolved.
			if filepath.IsAbs(hdr.Linkname) || !staysInRoot(root, filepath.Dir(rel)+"/"+hdr.Linkname, false) {
				continue
			}
			_ = root.Remove(rel)
			if err := root.Symlink(hdr.Linkname, rel); err != nil {
				return "", fmt.Errorf("symlink %q -> %q: %w", rel, hdr.Linkname, err)
			}
			links = append(links, rel)
		}
	}

	if restoreMirrors {
		pkgDir := topDir
		if pkgDir == "" {
			pkgDir = "."
		}
		pkgRoot, err := root.OpenRoot(pkgDir)
		if err != nil {
			return "", fmt.Errorf("opening extracted package: %w", err)
		}
		defer func() { _ = pkgRoot.Close() }()
		restored, err := restoreHelixSkillMirrors(pkgRoot)
		if err != nil {
			return "", err
		}
		for _, rel := range restored {
			links = append(links, filepath.Join(pkgDir, rel))
		}
	}

	// A later entry can change where an earlier link leads, so check them all
	// again against the finished tree.
	for _, rel := range links {
		if info, err := root.Lstat(rel); err != nil || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		if !staysInRoot(root, rel, true) {
			if err := root.Remove(rel); err != nil {
				return "", fmt.Errorf("removing symlink %q: %w", rel, err)
			}
		}
	}

	if topDir == "" {
		return destDir, nil
	}
	return filepath.Join(destDir, topDir), nil
}

// restoreHelixSkillMirrors recreates harness skill mirrors under .agents/skills
// and .claude/skills when they are missing in the package tree. It returns the
// links it created.
func restoreHelixSkillMirrors(root *os.Root) ([]string, error) {
	entries, err := fs.ReadDir(root.FS(), "skills")
	if err != nil {
		return nil, nil
	}

	var created []string
	for _, surf := range []string{filepath.Join(".agents", "skills"), filepath.Join(".claude", "skills")} {
		if err := root.MkdirAll(surf, 0o755); err != nil {
			return nil, err
		}
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			linkRel := filepath.Join(surf, ent.Name())
			if _, err := root.Lstat(linkRel); err == nil {
				continue
			}
			target := filepath.Join("..", "..", "skills", ent.Name())
			if err := root.Symlink(target, linkRel); err != nil {
				return nil, fmt.Errorf("restoring %s: %w", linkRel, err)
			}
			created = append(created, linkRel)
		}
	}
	return created, nil
}

func archiveEntryRel(name string) (string, bool) {
	clean := filepath.Clean(filepath.FromSlash(name))
	if filepath.IsAbs(clean) {
		return "", false
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	return clean, true
}

// staysInRoot resolves path the way the kernel does, one component at a time
// with links expanded before any "..", and reports whether it stays in root.
// A ".." after a missing component cannot be judged yet: a later archive entry
// may supply it. It passes until the tree is finished, and is then rejected.
func staysInRoot(root *os.Root, path string, finished bool) bool {
	todo := strings.Split(filepath.ToSlash(path), "/")
	var done []string
	missing := false
	for hops := 0; len(todo) > 0; {
		part := todo[0]
		todo = todo[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if missing {
				return !finished
			}
			if len(done) == 0 {
				return false
			}
			done = done[:len(done)-1]
			continue
		}
		next := filepath.Join(filepath.Join(done...), part)
		info, err := root.Lstat(next)
		if err != nil {
			missing = true
		} else if info.Mode()&os.ModeSymlink != 0 {
			link, err := root.Readlink(next)
			if hops++; err != nil || filepath.IsAbs(link) || hops > 40 {
				return false
			}
			todo = append(strings.Split(filepath.ToSlash(link), "/"), todo...)
			continue
		}
		done = append(done, part)
	}
	return true
}
