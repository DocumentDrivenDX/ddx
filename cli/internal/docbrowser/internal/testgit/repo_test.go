package testgit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixtureRefusesRepositoryDiscoveredOutsideItsDirectory(t *testing.T) {
	outer := t.TempDir()
	Init(t, outer)
	nested := filepath.Join(outer, "nested")
	require.NoError(t, os.Mkdir(nested, 0o755))

	require.ErrorContains(t, checkInit(t, nested), "already resolves to Git repository")
	require.ErrorContains(t, checkRepo(t, nested), "outside the fixture repository")
	assert.NoDirExists(t, filepath.Join(nested, ".git"))
	assert.Empty(t, Run(t, outer, "for-each-ref"))
}
