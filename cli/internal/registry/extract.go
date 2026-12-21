package registry

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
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

	return extractTar(gz, destDir)
}

// extractTar expands a tar archive stream into destDir using os.Root so
// regular-file writes cannot follow a symlink out of destDir. Symlink entries
// whose targets are absolute or resolve outside destDir are skipped so they
// stay unmaterialized; in-package relative links are created.
func extractTar(r io.Reader, destDir string) (string, error) {
	root, err := os.OpenRoot(destDir)
	if err != nil {
		return "", fmt.Errorf("opening extract root: %w", err)
	}
	defer func() { _ = root.Close() }()

	destAbs, err := filepath.Abs(destDir)
	if err != nil {
		return "", err
	}

	tr := tar.NewReader(r)
	var topDir string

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
			if !symlinkTargetContained(destAbs, rel, hdr.Linkname) {
				continue
			}
			if err := root.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
				return "", err
			}
			_ = root.Remove(rel)
			if err := root.Symlink(hdr.Linkname, rel); err != nil {
				return "", fmt.Errorf("symlink %q -> %q: %w", rel, hdr.Linkname, err)
			}
		}
	}

	if topDir == "" {
		return destDir, nil
	}
	return filepath.Join(destDir, topDir), nil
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

func symlinkTargetContained(destAbs, linkRel, linkname string) bool {
	if filepath.IsAbs(linkname) {
		return false
	}
	linkBase := filepath.Join(destAbs, filepath.Dir(linkRel))
	resolved := filepath.Clean(filepath.Join(linkBase, linkname))
	return pathContained(destAbs, resolved)
}

func pathContained(root, target string) bool {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	rel, err := filepath.Rel(root, target)
	return err == nil && filepath.IsLocal(rel)
}
