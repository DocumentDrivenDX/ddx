package graphstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// skipUnlessTrussHost skips a test that needs the Truss store's private
// PostgreSQL. The Truss module builds that host only for linux/amd64,
// linux/arm64 and darwin/arm64, and refuses to run as root; everywhere else
// the test skips with a stated reason instead of failing (TP-022).
func skipUnlessTrussHost(t *testing.T) {
	t.Helper()
	supported := (runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")) ||
		(runtime.GOOS == "darwin" && runtime.GOARCH == "arm64")
	if !supported {
		t.Skipf("Truss runs only on linux/amd64, linux/arm64 and darwin/arm64; skipping on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if uid := os.Geteuid(); uid == 0 {
		t.Skip("Truss refuses to run as root; skipping")
	}
}

func TestTrussStore(t *testing.T) {
	skipUnlessTrussHost(t)
	cache := filepath.Join(t.TempDir(), "cache")
	runStoreContract(t, func() Store {
		store, err := OpenTruss(t.Context(), filepath.Join(t.TempDir(), "store"), cache)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, store.Close()) })
		return store
	})
}

// TestTrussEmptyLibrary covers the published-library states around Truss's
// own refusal of a bare empty replacement: a fresh store can publish an empty
// library, a populated one can be emptied through explicit removal, and both
// answer a full read with a valid position and zero items.
func TestTrussEmptyLibrary(t *testing.T) {
	skipUnlessTrussHost(t)
	root := t.TempDir()
	storeAny, err := OpenTruss(t.Context(), filepath.Join(root, "store"), filepath.Join(root, "cache"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, storeAny.Close()) })
	store := storeAny.(*trussStore)

	read := func(after Position) (Position, int, error) {
		items := 0
		position, err := store.CopyChanges(t.Context(), after, func(json.RawMessage) error {
			items++
			return nil
		})
		return position, items, err
	}

	// A fresh store publishes an empty library without complaint.
	require.NoError(t, store.Replace(t.Context(), []Project{{Name: "a"}, {Name: "b"}}, nil))
	position, items, err := read("")
	require.NoError(t, err)
	require.Zero(t, items)
	require.NotEmpty(t, position)
	current, items, err := read(position)
	require.NoError(t, err)
	require.Equal(t, position, current)
	require.Zero(t, items)

	// Populating works as usual.
	node := func(project, id string) Node {
		return Node{Ref: Ref{Type: "document", Key: [2]string{project, id}}, Fields: json.RawMessage(`{"title":"` + id + `"}`)}
	}
	require.NoError(t, store.Replace(t.Context(), []Project{
		{Name: "a", Nodes: []Node{node("a", "A")}},
		{Name: "b", Nodes: []Node{node("b", "B")}},
	}, nil))
	filled, items, err := read("")
	require.NoError(t, err)
	require.Equal(t, 2, items)
	require.NotEqual(t, position, filled)

	// Emptying again removes every stored scope; positions from before the
	// replacement are invalidated.
	require.NoError(t, store.Replace(t.Context(), []Project{{Name: "a"}, {Name: "b"}}, nil))
	emptied, items, err := read("")
	require.NoError(t, err)
	require.Zero(t, items)
	require.NotEqual(t, filled, emptied)
	_, _, err = read(filled)
	require.ErrorIs(t, err, ErrStartOver)

	// Repopulating after empting works.
	require.NoError(t, store.Replace(t.Context(), []Project{{Name: "a", Nodes: []Node{node("a", "A")}}}, nil))
	refilled, items, err := read("")
	require.NoError(t, err)
	require.Equal(t, 1, items)
	require.NotEqual(t, emptied, refilled)
}

// TestTrussReplaceTooLarge pins the plain report for a library past Truss's
// single-Replace ceiling: the error names the document and link counts, the
// 16777216-byte limit, and that the ceiling counts serialized bytes so how
// many documents fit depends on their size — it must not present ddx's own
// encoding as the measure — and nothing is published when the refusal lands.
func TestTrussReplaceTooLarge(t *testing.T) {
	skipUnlessTrussHost(t)
	root := t.TempDir()
	storeAny, err := OpenTruss(t.Context(), filepath.Join(root, "store"), filepath.Join(root, "cache"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, storeAny.Close()) })
	store := storeAny.(*trussStore)

	// Each record stays under ddx's own 1 MiB per-record cap while twenty of
	// them carry roughly 20 MiB of payload, past Truss's 16 MiB Replace ceiling.
	payload := strings.Repeat("x", (1<<20)-256)
	nodes := make([]Node, 0, 20)
	for i := range 20 {
		id := fmt.Sprintf("DOC-%02d", i)
		nodes = append(nodes, Node{
			Ref:    Ref{Type: "document", Key: [2]string{"big", id}},
			Fields: json.RawMessage(`{"path":"big/` + id + `.md","title":"` + payload + `"}`),
		})
	}
	err = store.Replace(t.Context(), []Project{{Name: "big", Nodes: nodes}}, nil)
	require.Error(t, err)
	message := err.Error()
	require.Contains(t, message, "too large")
	require.Contains(t, message, "16777216")
	require.Contains(t, message, "20 documents")
	require.Contains(t, message, "MiB")
	require.Contains(t, message, "serialized bytes")
	require.Contains(t, message, "depends on their size")

	// The refusal published nothing: the store still answers not-ready rather
	// than serving a half-written library.
	_, err = store.CopyChanges(t.Context(), "", func(json.RawMessage) error { return nil })
	require.ErrorIs(t, err, ErrNotReady)
}
