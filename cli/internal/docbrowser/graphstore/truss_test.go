package graphstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/DocumentDrivenDX/truss/hosts/go"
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
// empty-batch refusal: a fresh store can publish an empty library via a no-op
// batch, a populated one can be emptied by deleting its stored records, and
// both answer a full read with a valid position and zero items.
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

	// Emptying again removes every stored record; positions from before the
	// replacement are invalidated.
	require.NoError(t, store.Replace(t.Context(), []Project{{Name: "a"}, {Name: "b"}}, nil))
	emptied, items, err := read("")
	require.NoError(t, err)
	require.Zero(t, items)
	require.NotEqual(t, filled, emptied)
	_, _, err = read(filled)
	require.ErrorIs(t, err, ErrStartOver)

	// Repopulating after emptying works.
	require.NoError(t, store.Replace(t.Context(), []Project{{Name: "a", Nodes: []Node{node("a", "A")}}}, nil))
	refilled, items, err := read("")
	require.NoError(t, err)
	require.Equal(t, 1, items)
	require.NotEqual(t, emptied, refilled)
}

// TestTrussOver16MiB confirms that ApplyBatch lifts the 16 MiB single-Replace
// ceiling: a ~20 MiB library with cross-document links publishes cleanly and
// reads back intact via CopyChanges.
func TestTrussOver16MiB(t *testing.T) {
	skipUnlessTrussHost(t)
	root := t.TempDir()
	storeAny, err := OpenTruss(t.Context(), filepath.Join(root, "store"), filepath.Join(root, "cache"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, storeAny.Close()) })
	store := storeAny.(*trussStore)

	// Forty 512 KiB documents carry ~20 MiB of payload, past the old 16 MiB Replace cap.
	payload := strings.Repeat("x", (512<<10)-128)
	nodes := make([]Node, 0, 40)
	links := make([]Link, 0, 40)
	for i := range 40 {
		id := fmt.Sprintf("DOC-%02d", i)
		nextID := fmt.Sprintf("DOC-%02d", (i+1)%40)
		nodes = append(nodes, Node{
			Ref:    Ref{Type: "document", Key: [2]string{"big", id}},
			Fields: json.RawMessage(`{"path":"big/` + id + `.md","title":"` + payload + `"}`),
		})
		links = append(links, Link{
			Ref:    Ref{Type: "depends_on", Key: [2]string{"big", fmt.Sprintf("link-%02d", i)}},
			Source: Ref{Type: "document", Key: [2]string{"big", id}},
			Target: Ref{Type: "document", Key: [2]string{"big", nextID}},
			Fields: json.RawMessage(`{"origin":"depends_on","kind":""}`),
		})
	}
	require.NoError(t, store.Replace(t.Context(), []Project{{Name: "big", Nodes: nodes, Links: links}}, nil))

	gotNodes, gotLinks := 0, 0
	var sampleLen int
	_, err = store.CopyChanges(t.Context(), "", func(raw json.RawMessage) error {
		var env map[string]json.RawMessage
		if err := json.Unmarshal(raw, &env); err != nil {
			return err
		}
		if body, ok := env["node"]; ok {
			gotNodes++
			if sampleLen == 0 {
				var item struct {
					Values map[string]copyCell `json:"values"`
				}
				if err := json.Unmarshal(body, &item); err != nil {
					return err
				}
				sampleLen = len(item.Values["payload"].Text)
			}
		} else if _, ok := env["link"]; ok {
			gotLinks++
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 40, gotNodes)
	require.Equal(t, 40, gotLinks)
	require.Equal(t, len(nodes[0].Fields), sampleLen)
}

// TestTrussManyOpsBatching exercises batch splitting past Truss's 2,048-op
// per-batch ceiling and verifies warm incremental updates, edits, additions,
// deletions, and link target changes.
func TestTrussManyOpsBatching(t *testing.T) {
	skipUnlessTrussHost(t)
	root := t.TempDir()
	storeAny, err := OpenTruss(t.Context(), filepath.Join(root, "store"), filepath.Join(root, "cache"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, storeAny.Close()) })
	store := storeAny.(*trussStore)

	const count = 2500
	makeNode := func(i int, title string) Node {
		id := fmt.Sprintf("D-%04d", i)
		return Node{
			Ref:    Ref{Type: "document", Key: [2]string{"many", id}},
			Fields: json.RawMessage(`{"path":"docs/` + id + `.md","title":"` + title + `"}`),
		}
	}
	makeLink := func(i, target int) Link {
		return Link{
			Ref:    Ref{Type: "depends_on", Key: [2]string{"many", fmt.Sprintf("L-%04d", i)}},
			Source: Ref{Type: "document", Key: [2]string{"many", fmt.Sprintf("D-%04d", i)}},
			Target: Ref{Type: "document", Key: [2]string{"many", fmt.Sprintf("D-%04d", target)}},
			Fields: json.RawMessage(`{"origin":"depends_on","kind":""}`),
		}
	}

	nodes := make([]Node, count)
	links := make([]Link, count)
	for i := range count {
		nodes[i] = makeNode(i, fmt.Sprintf("Doc %04d", i))
		links[i] = makeLink(i, (i+1)%count)
	}
	require.NoError(t, store.Replace(t.Context(), []Project{{Name: "many", Nodes: nodes, Links: links}}, nil))

	readState := func() (map[string]string, map[string]string) {
		n := make(map[string]string)
		l := make(map[string]string)
		_, err := store.CopyChanges(t.Context(), "", func(raw json.RawMessage) error {
			var env map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(raw, &env))
			if body, ok := env["node"]; ok {
				var item struct {
					Key    []copyCell          `json:"key"`
					Values map[string]copyCell `json:"values"`
				}
				require.NoError(t, json.Unmarshal(body, &item))
				n[item.Key[0].Text+"/"+item.Key[1].Text] = item.Values["payload"].Text
			} else if body, ok := env["link"]; ok {
				var item struct {
					Key    []copyCell  `json:"key"`
					Target copyAddress `json:"target"`
				}
				require.NoError(t, json.Unmarshal(body, &item))
				l[item.Key[0].Text] = item.Target.Key[0].Text + "/" + item.Target.Key[1].Text
			} else {
				t.Fatalf("unexpected change item: %s", raw)
			}
			return nil
		})
		require.NoError(t, err)
		return n, l
	}

	gotNodes, gotLinks := readState()
	require.Len(t, gotNodes, count)
	require.Len(t, gotLinks, count)

	// Warm refresh: edit D-0001, retarget L-0002 to D-0005, delete D-0000 and L-0000
	// (plus L-2499 which pointed to D-0000), and add D-2500 + L-2500.
	updatedNodes := append(append([]Node{}, nodes[1:]...), makeNode(count, "Doc 2500"))
	updatedNodes[0] = makeNode(1, "Doc 0001 edited")
	updatedLinks := make([]Link, 0, count)
	for i := 1; i < count-1; i++ {
		if i == 2 {
			updatedLinks = append(updatedLinks, makeLink(2, 5))
		} else {
			updatedLinks = append(updatedLinks, links[i])
		}
	}
	updatedLinks = append(updatedLinks, makeLink(count, 1))
	require.NoError(t, store.Replace(t.Context(), []Project{{Name: "many", Nodes: updatedNodes, Links: updatedLinks}}, nil))

	gotNodes, gotLinks = readState()
	require.Len(t, gotNodes, count)
	require.Len(t, gotLinks, count-1)
	require.NotContains(t, gotNodes, "many/D-0000")
	require.Contains(t, gotNodes["many/D-0001"], "Doc 0001 edited")
	require.Contains(t, gotNodes["many/D-2500"], "Doc 2500")
	require.NotContains(t, gotLinks, "many/L-0000")
	require.NotContains(t, gotLinks, "many/L-2499")
	require.Equal(t, "many/D-0005", gotLinks["many/L-0002"])
	require.Equal(t, "many/D-0001", gotLinks["many/L-2500"])
}

// TestTrussAdaptiveBatchSplit verifies that an oversized batch splits cleanly
// after a too_large refusal, and that a singleton item exceeding Truss's 1 MiB
// rendered copy-item limit fails cleanly without publishing anything.
func TestTrussAdaptiveBatchSplit(t *testing.T) {
	skipUnlessTrussHost(t)
	root := t.TempDir()
	storeAny, err := OpenTruss(t.Context(), filepath.Join(root, "store"), filepath.Join(root, "cache"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, storeAny.Close()) })
	store := storeAny.(*trussStore)

	// Force the initial batch attempt past BatchMaxBytes so applyBatch must split.
	store.batchMaxBytes = truss.BatchMaxBytes + 4096
	store.batchMaxOps = truss.BatchMaxOperations + 10

	payload := strings.Repeat("y", (512<<10)-128)
	nodes := make([]Node, 0, 10)
	for i := range 10 {
		id := fmt.Sprintf("S-%02d", i)
		nodes = append(nodes, Node{
			Ref:    Ref{Type: "document", Key: [2]string{"split", id}},
			Fields: json.RawMessage(`{"path":"split/` + id + `.md","title":"` + payload + `"}`),
		})
	}
	require.NoError(t, store.Replace(t.Context(), []Project{{Name: "split", Nodes: nodes}}, nil))

	count := 0
	_, err = store.CopyChanges(t.Context(), "", func(json.RawMessage) error {
		count++
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 10, count)

	// A single document whose JSON-escaped payload crosses Truss's 1 MiB rendered
	// item limit (while staying under validateProjects' raw 1 MiB cap) must fail
	// cleanly before mutating the store.
	store2Any, err := OpenTruss(t.Context(), filepath.Join(root, "store2"), filepath.Join(root, "cache"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store2Any.Close()) })
	store2 := store2Any.(*trussStore)

	escaped := strings.Repeat(`\"`, (512<<10)-1024)
	err = store2.Replace(t.Context(), []Project{{
		Name: "oversize",
		Nodes: []Node{{
			Ref:    Ref{Type: "document", Key: [2]string{"oversize", "BIG"}},
			Fields: json.RawMessage(`{"path":"oversize/BIG.md","title":"` + escaped + `"}`),
		}},
	}}, nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "rendered item limit")
	_, err = store2.CopyChanges(t.Context(), "", func(json.RawMessage) error { return nil })
	require.ErrorIs(t, err, ErrNotReady)
}
