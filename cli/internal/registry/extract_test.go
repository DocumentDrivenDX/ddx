package registry

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractTarBlocksSymlinkThenFileEscape(t *testing.T) {
	parent := t.TempDir()
	outside := filepath.Join(parent, "outside")
	secret := filepath.Join(outside, "pwned")
	require.NoError(t, os.MkdirAll(outside, 0o755))

	destDir := filepath.Join(parent, "extract")
	require.NoError(t, os.MkdirAll(destDir, 0o755))

	// Symlink destDir/p/l -> ../../outside, then place a file at p/l/pwned.
	tarball := buildEscapeTarball(t, "pkg-1.0.0", filepath.Join("..", "..", "..", "outside"))

	_, err := extractTar(gzReader(t, tarball), destDir)
	require.NoError(t, err)

	_, statErr := os.Stat(secret)
	assert.True(t, os.IsNotExist(statErr), "extract must not write through an escaping symlink")
}

func TestExtractTarKeepsInPackageSymlink(t *testing.T) {
	destDir := t.TempDir()
	top := "pkg-1.0.0"
	linkName := filepath.Join(top, "link")
	targetName := filepath.Join(top, "dir", "file.txt")

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	writeTarDir(t, tw, top)
	writeTarDir(t, tw, filepath.Join(top, "dir"))
	writeTarFile(t, tw, targetName, []byte("ok"))
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name:     filepath.ToSlash(linkName),
		Mode:     0o777,
		Typeflag: tar.TypeSymlink,
		Linkname: "dir",
	}))
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())

	extracted, err := extractTar(gzReader(t, &buf), destDir)
	require.NoError(t, err)

	data, err := os.ReadFile(filepath.Join(extracted, "link", "file.txt"))
	require.NoError(t, err)
	assert.Equal(t, "ok", string(data))
}

func gzReader(t *testing.T, buf *bytes.Buffer) io.Reader {
	t.Helper()
	gz, err := gzip.NewReader(buf)
	require.NoError(t, err)
	t.Cleanup(func() { _ = gz.Close() })
	return gz
}

func buildEscapeTarball(t *testing.T, topDir, linkTarget string) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	writeTarDir(t, tw, topDir)
	writeTarDir(t, tw, filepath.Join(topDir, "p"))
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name:     filepath.ToSlash(filepath.Join(topDir, "p", "l")),
		Mode:     0o777,
		Typeflag: tar.TypeSymlink,
		Linkname: linkTarget,
	}))
	writeTarFile(t, tw, filepath.Join(topDir, "p", "l", "pwned"), []byte("owned"))

	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return &buf
}
