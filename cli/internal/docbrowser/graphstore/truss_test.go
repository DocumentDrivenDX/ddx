//go:build truss

package graphstore

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTrussStore(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "cache")
	runStoreContract(t, func() Store {
		store, err := OpenTruss(t.Context(), filepath.Join(t.TempDir(), "store"), cache)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, store.Close()) })
		return store
	})
}
