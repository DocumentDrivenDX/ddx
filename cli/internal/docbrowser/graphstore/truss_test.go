package graphstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/truss/hosts/go"
	"github.com/DocumentDrivenDX/truss/hosts/go/local"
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

func testDocNode(project, id, title string) Node {
	return Node{
		Ref:    Ref{Type: "document", Key: [2]string{project, id}},
		Fields: json.RawMessage(`{"path":"` + project + `/` + id + `.md","title":"` + title + `"}`),
	}
}

func testDocLink(project, key, srcProj, srcID, dstProj, dstID string) Link {
	return Link{
		Ref:    Ref{Type: "depends_on", Key: [2]string{project, key}},
		Source: Ref{Type: "document", Key: [2]string{srcProj, srcID}},
		Target: Ref{Type: "document", Key: [2]string{dstProj, dstID}},
		Fields: json.RawMessage(`{"origin":"depends_on","kind":""}`),
	}
}

func readAllChanges(t *testing.T, store Store, after Position) (Position, []string) {
	t.Helper()
	var items []string
	pos, err := store.CopyChanges(t.Context(), after, func(raw json.RawMessage) error {
		items = append(items, string(raw))
		return nil
	})
	require.NoError(t, err)
	return pos, items
}

func batchOpCount(b truss.Batch) int {
	return len(b.PutNodes) + len(b.PutLinks) + len(b.DeleteNodes) + len(b.DeleteLinks)
}

// TestTrussLateFailurePreservesPriorView verifies that a failure on a later
// ApplyBatch leaves the previous complete generation intact on warm updates
// and keeps a fresh store unready on cold starts (even after reopening).
func TestTrussLateFailurePreservesPriorView(t *testing.T) {
	skipUnlessTrussHost(t)

	t.Run("warm update", func(t *testing.T) {
		root := t.TempDir()
		store, err := OpenTruss(t.Context(), filepath.Join(root, "store"), filepath.Join(root, "cache"))
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, store.Close()) })

		gen1 := []Project{{
			Name: "a",
			Nodes: []Node{
				testDocNode("a", "A1", "A1 v1"),
				testDocNode("a", "A2", "A2 v1"),
				testDocNode("a", "A3", "A3 v1"),
				testDocNode("a", "A4", "A4 v1"),
			},
			Links: []Link{
				testDocLink("a", "L1", "a", "A1", "a", "A2"),
				testDocLink("a", "L2", "a", "A2", "a", "A3"),
			},
		}}
		require.NoError(t, store.Replace(t.Context(), gen1, nil))
		pos1, items1 := readAllChanges(t, store, "")
		require.Len(t, items1, 6)

		gen2 := []Project{{
			Name: "a",
			Nodes: []Node{
				testDocNode("a", "A1", "A1 v2"),
				testDocNode("a", "A2", "A2 v1"),
				testDocNode("a", "A3", "A3 v1"),
				testDocNode("a", "A5", "A5 v2"),
				testDocNode("a", "A6", "A6 v2"),
			},
			Links: []Link{
				testDocLink("a", "L1", "a", "A1", "a", "A2"),
				testDocLink("a", "L2", "a", "A2", "a", "A3"),
			},
		}}
		SetTrussBatchControl(store, TrussBatchControl{
			MaxOps: 2,
			OnBatch: func(call int, _ truss.Batch) error {
				if call == 2 {
					return errors.New("injected late refusal")
				}
				return nil
			},
		})
		err = store.Replace(t.Context(), gen2, nil)
		require.Error(t, err)

		gotPos, gotItems := readAllChanges(t, store, "")
		require.Equal(t, pos1, gotPos)
		require.ElementsMatch(t, items1, gotItems)

		unchangedPos, unchangedItems := readAllChanges(t, store, pos1)
		require.Equal(t, pos1, unchangedPos)
		require.Empty(t, unchangedItems)
	})

	t.Run("cold start", func(t *testing.T) {
		root := t.TempDir()
		storeDir := filepath.Join(root, "store")
		cacheDir := filepath.Join(root, "cache")
		store, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)

		cold := []Project{{
			Name: "b",
			Nodes: []Node{
				testDocNode("b", "B1", "B1"),
				testDocNode("b", "B2", "B2"),
				testDocNode("b", "B3", "B3"),
				testDocNode("b", "B4", "B4"),
			},
		}}
		SetTrussBatchControl(store, TrussBatchControl{
			MaxOps: 2,
			OnBatch: func(call int, _ truss.Batch) error {
				if call == 2 {
					return errors.New("injected cold late refusal")
				}
				return nil
			},
		})
		require.Error(t, store.Replace(t.Context(), cold, nil))
		_, err = store.CopyChanges(t.Context(), "", func(json.RawMessage) error { return nil })
		require.ErrorIs(t, err, ErrNotReady)
		require.NoError(t, store.Close())

		// Reopening after a failed cold start must not surface uncommitted b records.
		reopened, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, reopened.Close()) })
		_, err = reopened.CopyChanges(t.Context(), "", func(json.RawMessage) error { return nil })
		require.ErrorIs(t, err, ErrNotReady)

		require.NoError(t, reopened.Replace(t.Context(), []Project{{
			Name:  "a",
			Nodes: []Node{testDocNode("a", "X", "X")},
		}}, []string{"b"}))
		_, items := readAllChanges(t, reopened, "")
		require.Len(t, items, 1)
		require.Contains(t, items[0], `"text":"X"`)
		require.NotContains(t, items[0], `"text":"b"`)
	})
}

// TestTrussInterruptedRestartPreservesPriorView verifies that both a failed
// multi-batch refresh and an abandoned inactive slot directory left on disk
// leave the prior complete generation intact across restart and clean up the
// abandoned slot.
func TestTrussInterruptedRestartPreservesPriorView(t *testing.T) {
	skipUnlessTrussHost(t)
	root := t.TempDir()
	storeDir := filepath.Join(root, "store")
	cacheDir := filepath.Join(root, "cache")

	store, err := OpenTruss(t.Context(), storeDir, cacheDir)
	require.NoError(t, err)

	gen1 := []Project{
		{
			Name: "a",
			Nodes: []Node{
				testDocNode("a", "A1", "A1 v1"),
				testDocNode("a", "A2", "A2 v1"),
				testDocNode("a", "A3", "A3 v1"),
				testDocNode("a", "A4", "A4 v1"),
			},
		},
		{
			Name: "b",
			Nodes: []Node{
				testDocNode("b", "B1", "B1 v1"),
				testDocNode("b", "B2", "B2 v1"),
			},
		},
	}
	require.NoError(t, store.Replace(t.Context(), gen1, nil))

	// First interrupt a warm multi-batch refresh mid-flight.
	gen2 := []Project{
		{
			Name: "a",
			Nodes: []Node{
				testDocNode("a", "A1", "A1 v2"),
				testDocNode("a", "A2", "A2 v2"),
				testDocNode("a", "A3", "A3 v2"),
				testDocNode("a", "A5", "A5 v2"),
				testDocNode("a", "A6", "A6 v2"),
			},
		},
		{
			Name: "b",
			Nodes: []Node{
				testDocNode("b", "B1", "B1 v2"),
				testDocNode("b", "B3", "B3 v2"),
			},
		},
	}
	SetTrussBatchControl(store, TrussBatchControl{
		MaxOps: 2,
		OnBatch: func(call int, _ truss.Batch) error {
			if call == 2 {
				return errors.New("interrupted before commit")
			}
			return nil
		},
	})
	require.Error(t, store.Replace(t.Context(), gen2, nil))
	require.NoError(t, store.Close())

	// Also plant an abandoned inactive slot-b directory directly on disk to
	// simulate a hard crash before cleanup.
	abandoned := filepath.Join(storeDir, "slot-b")
	catalog, err := truss.OpenCatalog(trussCatalog, truss.CatalogOptions{})
	require.NoError(t, err)
	orphanDB, err := local.Open(t.Context(), local.Options{Dir: abandoned, Cache: cacheDir, Catalog: catalog})
	require.NoError(t, err)
	require.NoError(t, orphanDB.Close())
	require.DirExists(t, abandoned)

	reopened, err := OpenTruss(t.Context(), storeDir, cacheDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })
	require.NoDirExists(t, abandoned)

	// New run stays unready until it publishes its own first generation.
	_, err = reopened.CopyChanges(t.Context(), "", func(json.RawMessage) error { return nil })
	require.ErrorIs(t, err, ErrNotReady)

	// Retaining b must preserve exact gen 1 b records with zero partial gen 2 items.
	require.NoError(t, reopened.Replace(t.Context(), gen1[:1], []string{"b"}))
	_, items := readAllChanges(t, reopened, "")
	joined := strings.Join(items, "\n")
	require.Len(t, items, 6)
	require.Contains(t, joined, "B1 v1")
	require.Contains(t, joined, "B2 v1")
	require.NotContains(t, joined, "B1 v2")
	require.NotContains(t, joined, "B3 v2")
	require.NotContains(t, joined, "A5 v2")
}

// TestTrussWorkLimitSplitAndSingletonRefusal verifies adaptive splitting on
// work_limit (including falling back from the single-batch warm fast path)
// and verifies that a singleton work_limit refusal preserves the prior view.
func TestTrussWorkLimitSplitAndSingletonRefusal(t *testing.T) {
	skipUnlessTrussHost(t)
	root := t.TempDir()
	store, err := OpenTruss(t.Context(), filepath.Join(root, "store"), filepath.Join(root, "cache"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	makeSet := func(prefix string, count int) []Project {
		nodes := make([]Node, count)
		links := make([]Link, count)
		for i := range count {
			id := fmt.Sprintf("%s%d", prefix, i+1)
			nextID := fmt.Sprintf("%s%d", prefix, ((i+1)%count)+1)
			nodes[i] = testDocNode("w", id, id+" title")
			links[i] = testDocLink("w", fmt.Sprintf("L%s%d", prefix, i+1), "w", id, "w", nextID)
		}
		return []Project{{Name: "w", Nodes: nodes, Links: links}}
	}

	// Cold start: force work_limit whenever batch has >2 ops.
	cold := makeSet("C", 6)
	sawSplit := false
	SetTrussBatchControl(store, TrussBatchControl{
		MaxOps: 100,
		OnBatch: func(_ int, b truss.Batch) error {
			if batchOpCount(b) > 2 {
				sawSplit = true
				return &truss.BatchError{Reason: "work_limit"}
			}
			return nil
		},
	})
	require.NoError(t, store.Replace(t.Context(), cold, nil))
	require.True(t, sawSplit)
	_, coldItems := readAllChanges(t, store, "")
	require.Len(t, coldItems, 12)

	// Warm update: single-batch fast path hits work_limit (>2 ops) and must
	// fall back cleanly to the staging slot without altering active on failure.
	warm := makeSet("W", 6)
	sawWarmSplit := false
	SetTrussBatchControl(store, TrussBatchControl{
		MaxOps: 100,
		OnBatch: func(_ int, b truss.Batch) error {
			if batchOpCount(b) > 2 {
				sawWarmSplit = true
				return &truss.BatchError{Reason: "work_limit"}
			}
			return nil
		},
	})
	require.NoError(t, store.Replace(t.Context(), warm, nil))
	require.True(t, sawWarmSplit)
	warmPos, warmItems := readAllChanges(t, store, "")
	require.Len(t, warmItems, 12)
	require.Contains(t, strings.Join(warmItems, "\n"), "W6 title")

	// Singleton work_limit refusal (after an earlier batch in the staging slot
	// already succeeded) must surface work_limit and preserve warmItems intact.
	withPoison := append([]Node{}, warm[0].Nodes...)
	withPoison[0] = testDocNode("w", "W1", "W1 mutated")
	withPoison = append(withPoison, testDocNode("w", "EXTRA", "extra title"), testDocNode("w", "POISON", "poison title"))
	SetTrussBatchControl(store, TrussBatchControl{
		MaxOps: 2,
		OnBatch: func(_ int, b truss.Batch) error {
			for _, n := range b.PutNodes {
				if len(n.Key) == 2 && n.Key[1].Text() == "POISON" {
					return &truss.BatchError{Reason: "work_limit"}
				}
			}
			return nil
		},
	})
	err = store.Replace(t.Context(), []Project{{Name: "w", Nodes: withPoison, Links: warm[0].Links}}, nil)
	require.Error(t, err)
	var batchErr *truss.BatchError
	require.ErrorAs(t, err, &batchErr)
	require.Equal(t, "work_limit", batchErr.Reason)

	afterPos, afterItems := readAllChanges(t, store, "")
	require.Equal(t, warmPos, afterPos)
	require.ElementsMatch(t, warmItems, afterItems)
	require.NotContains(t, strings.Join(afterItems, "\n"), "W1 mutated")
}

// TestTrussSlotSemantics verifies the Option 1 dual-slot layout: cold start
// activates slot-a with no slot-b, single-batch warm updates stay in place on
// slot-a, multi-batch warm refreshes swap to slot-b and delete slot-a, and a
// failed multi-batch refresh leaves slot-b active and cleans up failed slot-a.
func TestTrussSlotSemantics(t *testing.T) {
	skipUnlessTrussHost(t)
	root := t.TempDir()
	storeDir := filepath.Join(root, "store")
	cacheDir := filepath.Join(root, "cache")
	store, err := OpenTruss(t.Context(), storeDir, cacheDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	readSlot := func() string {
		data, err := os.ReadFile(filepath.Join(storeDir, "active"))
		require.NoError(t, err)
		return strings.TrimSpace(string(data))
	}

	gen1 := []Project{{
		Name: "s",
		Nodes: []Node{
			testDocNode("s", "S1", "S1 v1"),
			testDocNode("s", "S2", "S2 v1"),
			testDocNode("s", "S3", "S3 v1"),
			testDocNode("s", "S4", "S4 v1"),
			testDocNode("s", "S5", "S5 v1"),
			testDocNode("s", "S6", "S6 v1"),
		},
	}}
	positionEpoch := func(pos Position) string {
		// Position is <run>.<gen>.truss-graph-copy/0.1:<install>:<epoch>:<xid>.
		parts := strings.Split(string(pos), ":")
		require.Len(t, parts, 4, "unexpected Truss position %q", pos)
		return parts[2]
	}

	require.NoError(t, store.Replace(t.Context(), gen1, nil))
	require.Equal(t, "slot-a", readSlot())
	require.NoDirExists(t, filepath.Join(storeDir, "slot-b"))
	ts := store.(*trussStore)
	ptrBefore := ts.active
	pos1, _ := readAllChanges(t, store, "")
	epochBefore := positionEpoch(pos1)
	require.NotEmpty(t, epochBefore)

	// Single-batch warm edit stays in place on slot-a with no slot-b or epoch swap.
	singleEdit := []Project{{Name: "s", Nodes: append([]Node{}, gen1[0].Nodes...)}}
	singleEdit[0].Nodes[0] = testDocNode("s", "S1", "S1 v2")
	require.NoError(t, store.Replace(t.Context(), singleEdit, nil))
	require.Equal(t, "slot-a", readSlot())
	require.NoDirExists(t, filepath.Join(storeDir, "slot-b"))
	require.Same(t, ptrBefore, ts.active)
	posSingle, _ := readAllChanges(t, store, "")
	require.Equal(t, epochBefore, positionEpoch(posSingle))

	// Multi-batch warm refresh swaps atomically to slot-b and deletes slot-a.
	multiEdit := []Project{{Name: "s", Nodes: append([]Node{}, singleEdit[0].Nodes...)}}
	multiEdit[0].Nodes[1] = testDocNode("s", "S2", "S2 v3")
	multiEdit[0].Nodes[2] = testDocNode("s", "S3", "S3 v3")
	multiEdit[0].Nodes[3] = testDocNode("s", "S4", "S4 v3")
	SetTrussBatchControl(store, TrussBatchControl{MaxOps: 2})
	require.NoError(t, store.Replace(t.Context(), multiEdit, nil))
	require.Equal(t, "slot-b", readSlot())
	require.NoDirExists(t, filepath.Join(storeDir, "slot-a"))
	require.NotSame(t, ptrBefore, ts.active)
	posB, itemsB := readAllChanges(t, store, "")
	require.NotEqual(t, epochBefore, positionEpoch(posB))
	require.Contains(t, strings.Join(itemsB, "\n"), "S4 v3")

	// Failed multi-batch warm refresh leaves slot-b active and cleans up slot-a.
	failedEdit := []Project{{Name: "s", Nodes: append([]Node{}, multiEdit[0].Nodes...)}}
	failedEdit[0].Nodes[1] = testDocNode("s", "S2", "S2 v4")
	failedEdit[0].Nodes[2] = testDocNode("s", "S3", "S3 v4")
	failedEdit[0].Nodes[3] = testDocNode("s", "S4", "S4 v4")
	SetTrussBatchControl(store, TrussBatchControl{
		MaxOps: 2,
		OnBatch: func(call int, _ truss.Batch) error {
			if call == 2 {
				return errors.New("late failure")
			}
			return nil
		},
	})
	require.Error(t, store.Replace(t.Context(), failedEdit, nil))
	require.Equal(t, "slot-b", readSlot())
	require.NoDirExists(t, filepath.Join(storeDir, "slot-a"))
	afterPos, afterItems := readAllChanges(t, store, "")
	require.Equal(t, posB, afterPos)
	require.ElementsMatch(t, itemsB, afterItems)
}

// TestTrussSwitchErrorPaths walks every error path of the cold and warm
// active-pointer switch and verifies fail-closed durability: uncertain pointer
// states preserve both slots without deleting or mutating either until the
// pointer is durably confirmed and reconciled.
func TestTrussSwitchErrorPaths(t *testing.T) {
	skipUnlessTrussHost(t)

	readSlotIfExists := func(t *testing.T, storeDir string) (string, bool) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(storeDir, "active"))
		if errors.Is(err, os.ErrNotExist) {
			return "", false
		}
		require.NoError(t, err)
		return strings.TrimSpace(string(data)), true
	}

	requireSlotNonEmpty := func(t *testing.T, storeDir, slot string) {
		t.Helper()
		path := filepath.Join(storeDir, slot)
		require.DirExists(t, path, "slot %s was deleted", slot)
		entries, err := os.ReadDir(path)
		require.NoError(t, err)
		require.NotEmpty(t, entries, "slot %s was emptied", slot)
	}

	makeGen := func(ver string) []Project {
		return []Project{{
			Name: "a",
			Nodes: []Node{
				testDocNode("a", "A1", "A1 "+ver),
				testDocNode("a", "A2", "A2 "+ver),
				testDocNode("a", "A3", "A3 "+ver),
				testDocNode("a", "A4", "A4 "+ver),
			},
		}}
	}

	t.Run("cold/forward_rename_and_confirm_failures", func(t *testing.T) {
		root := t.TempDir()
		storeDir := filepath.Join(root, "store")
		cacheDir := filepath.Join(root, "cache")
		store, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		t.Cleanup(func() { _ = store.Close() })

		// Forward rename fails, confirmation sync succeeds -> clean rollback removes slot-a.
		SetTrussBatchControl(store, TrussBatchControl{
			RenameActive: func(string, string) error { return errors.New("injected forward rename error") },
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v1"), nil))
		_, exists := readSlotIfExists(t, storeDir)
		require.False(t, exists)
		require.NoDirExists(t, filepath.Join(storeDir, "slot-a"))
		_, err = store.CopyChanges(t.Context(), "", func(json.RawMessage) error { return nil })
		require.ErrorIs(t, err, ErrNotReady)

		// Forward rename fails, confirmation sync also fails -> fail closed, keep slot-a.
		SetTrussBatchControl(store, TrussBatchControl{
			RenameActive: func(string, string) error { return errors.New("injected forward rename error") },
			SyncDir:      func(string) error { return errors.New("injected confirm sync error") },
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v2"), nil))
		requireSlotNonEmpty(t, storeDir, "slot-a")

		// Retry while confirmation sync still fails -> fail closed without mutating or deleting slot-a.
		batchCalled := false
		SetTrussBatchControl(store, TrussBatchControl{
			SyncDir: func(string) error { return errors.New("injected confirm sync error") },
			OnBatch: func(int, truss.Batch) error {
				batchCalled = true
				return nil
			},
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v3"), nil))
		require.False(t, batchCalled, "retry mutated slot-a while pointer state was uncertain")
		requireSlotNonEmpty(t, storeDir, "slot-a")

		// Clear faults -> confirms active absent and publishes cleanly.
		SetTrussBatchControl(store, TrussBatchControl{})
		require.NoError(t, store.Replace(t.Context(), makeGen("v3"), nil))
		slot, ok := readSlotIfExists(t, storeDir)
		require.True(t, ok)
		require.Equal(t, "slot-a", slot)
		_, items := readAllChanges(t, store, "")
		require.Contains(t, strings.Join(items, "\n"), "A1 v3")
	})

	t.Run("cold/forward_sync_rollback_paths", func(t *testing.T) {
		root := t.TempDir()
		storeDir := filepath.Join(root, "store")
		cacheDir := filepath.Join(root, "cache")
		store, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)

		// Forward sync fails, rollback remove succeeds, rollback sync succeeds -> clean delete.
		syncCalls := 0
		SetTrussBatchControl(store, TrussBatchControl{
			SyncDir: func(string) error {
				syncCalls++
				if syncCalls == 1 {
					return errors.New("injected forward sync error")
				}
				return nil
			},
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v1"), nil))
		_, exists := readSlotIfExists(t, storeDir)
		require.False(t, exists)
		require.NoDirExists(t, filepath.Join(storeDir, "slot-a"))
		_, err = store.CopyChanges(t.Context(), "", func(json.RawMessage) error { return nil })
		require.ErrorIs(t, err, ErrNotReady)

		// Forward sync fails, rollback remove succeeds, rollback sync fails -> fail closed, keep slot-a!
		SetTrussBatchControl(store, TrussBatchControl{
			SyncDir: func(string) error { return errors.New("injected sync error") },
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v2"), nil))
		requireSlotNonEmpty(t, storeDir, "slot-a")

		// Retry while syncDir still fails -> fail closed without mutating or deleting slot-a.
		batchCalled := false
		SetTrussBatchControl(store, TrussBatchControl{
			SyncDir: func(string) error { return errors.New("injected sync error") },
			OnBatch: func(int, truss.Batch) error {
				batchCalled = true
				return nil
			},
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v3"), nil))
		require.False(t, batchCalled, "retry mutated slot-a while rollback sync was unconfirmed")
		requireSlotNonEmpty(t, storeDir, "slot-a")

		// Clear syncDir, then trigger forward sync failure + rollback remove failure -> fail closed, active=slot-a.
		SetTrussBatchControl(store, TrussBatchControl{})
		syncCalls = 0
		SetTrussBatchControl(store, TrussBatchControl{
			SyncDir: func(string) error {
				syncCalls++
				if syncCalls == 2 {
					return errors.New("injected forward sync error after reconcile")
				}
				return nil
			},
			RemoveActive: func(string) error { return errors.New("injected rollback remove error") },
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v4"), nil))
		slot, ok := readSlotIfExists(t, storeDir)
		require.True(t, ok)
		require.Equal(t, "slot-a", slot)
		requireSlotNonEmpty(t, storeDir, "slot-a")

		// Retry while remove still fails -> fail closed without mutating slot-a.
		batchCalled = false
		SetTrussBatchControl(store, TrussBatchControl{
			RemoveActive: func(string) error { return errors.New("injected rollback remove error") },
			OnBatch: func(int, truss.Batch) error {
				batchCalled = true
				return nil
			},
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v5"), nil))
		require.False(t, batchCalled, "retry mutated slot-a while active still named slot-a")
		requireSlotNonEmpty(t, storeDir, "slot-a")
		require.NoError(t, store.Close())

		// Reopen sees intact slot-a with v4.
		reopened, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, reopened.Close()) })
		require.NoError(t, reopened.Replace(t.Context(), nil, []string{"a"}))
		_, reopenedItems := readAllChanges(t, reopened, "")
		require.Contains(t, strings.Join(reopenedItems, "\n"), "A1 v4")
		require.NotContains(t, strings.Join(reopenedItems, "\n"), "A1 v5")
	})

	t.Run("cold/rollback_remove_recovers_before_midbatch_failure", func(t *testing.T) {
		root := t.TempDir()
		storeDir := filepath.Join(root, "store")
		cacheDir := filepath.Join(root, "cache")
		store, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)

		SetTrussBatchControl(store, TrussBatchControl{
			SyncDir:      func(string) error { return errors.New("injected forward sync error") },
			RemoveActive: func(string) error { return errors.New("injected rollback remove error") },
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v1"), nil))
		slot, ok := readSlotIfExists(t, storeDir)
		require.True(t, ok)
		require.Equal(t, "slot-a", slot)
		requireSlotNonEmpty(t, storeDir, "slot-a")

		// Clear pointer faults; fail retry mid-batch on batch 2.
		// Reconcile must durably remove active before mutating slot-a.
		SetTrussBatchControl(store, TrussBatchControl{
			MaxOps: 2,
			OnBatch: func(call int, _ truss.Batch) error {
				if call == 2 {
					return errors.New("injected mid-batch error")
				}
				return nil
			},
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v2"), nil))
		_, exists := readSlotIfExists(t, storeDir)
		require.False(t, exists, "active still pointed to slot-a after mid-batch retry failure")
		require.NoDirExists(t, filepath.Join(storeDir, "slot-a"))
		require.NoError(t, store.Close())

		reopened, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, reopened.Close()) })
		_, err = reopened.CopyChanges(t.Context(), "", func(json.RawMessage) error { return nil })
		require.ErrorIs(t, err, ErrNotReady)
	})

	t.Run("warm/commit_cancel_and_forward_rename_failures", func(t *testing.T) {
		root := t.TempDir()
		storeDir := filepath.Join(root, "store")
		cacheDir := filepath.Join(root, "cache")
		store, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		t.Cleanup(func() { _ = store.Close() })

		require.NoError(t, store.Replace(t.Context(), makeGen("v1"), nil))
		pos1, items1 := readAllChanges(t, store, "")

		// Commit canceled before pointer rename -> slot-b cleaned up, slot-a intact.
		ts := store.(*trussStore)
		prepared, err := ts.PrepareReplace(t.Context(), makeGen("v2"), nil, PrepareOptions{ForceStage: true})
		require.NoError(t, err)
		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()
		require.ErrorIs(t, prepared.Commit(canceledCtx), context.Canceled)
		prepared.Discard()
		slot, ok := readSlotIfExists(t, storeDir)
		require.True(t, ok)
		require.Equal(t, "slot-a", slot)
		require.NoDirExists(t, filepath.Join(storeDir, "slot-b"))
		afterPos, afterItems := readAllChanges(t, store, "")
		require.Equal(t, pos1, afterPos)
		require.ElementsMatch(t, items1, afterItems)

		// Forward rename fails, confirmation sync succeeds -> slot-b deleted, slot-a intact.
		SetTrussBatchControl(store, TrussBatchControl{
			MaxOps:       2,
			RenameActive: func(string, string) error { return errors.New("injected forward rename error") },
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v2"), nil))
		slot, ok = readSlotIfExists(t, storeDir)
		require.True(t, ok)
		require.Equal(t, "slot-a", slot)
		require.NoDirExists(t, filepath.Join(storeDir, "slot-b"))

		// Forward rename fails, confirmation sync also fails -> fail closed, keep slot-b.
		SetTrussBatchControl(store, TrussBatchControl{
			MaxOps:       2,
			RenameActive: func(string, string) error { return errors.New("injected forward rename error") },
			SyncDir:      func(string) error { return errors.New("injected confirm sync error") },
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v2"), nil))
		requireSlotNonEmpty(t, storeDir, "slot-b")

		// Both single-batch and multi-batch retries fail closed while syncDir fails.
		batchCalled := false
		SetTrussBatchControl(store, TrussBatchControl{
			SyncDir: func(string) error { return errors.New("injected confirm sync error") },
			OnBatch: func(int, truss.Batch) error {
				batchCalled = true
				return nil
			},
		})
		singleEdit := makeGen("v1")
		singleEdit[0].Nodes[0] = testDocNode("a", "A1", "A1 single")
		require.Error(t, store.Replace(t.Context(), singleEdit, nil))
		require.False(t, batchCalled, "single-batch retry mutated slot-a while pointer was uncertain")
		SetTrussBatchControl(store, TrussBatchControl{
			MaxOps:  2,
			SyncDir: func(string) error { return errors.New("injected confirm sync error") },
			OnBatch: func(int, truss.Batch) error {
				batchCalled = true
				return nil
			},
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v3"), nil))
		require.False(t, batchCalled, "multi-batch retry mutated slot-b while pointer was uncertain")
		requireSlotNonEmpty(t, storeDir, "slot-b")

		// Clear faults -> confirms active=slot-a and succeeds cleanly on slot-b.
		SetTrussBatchControl(store, TrussBatchControl{MaxOps: 2})
		require.NoError(t, store.Replace(t.Context(), makeGen("v3"), nil))
		slot, ok = readSlotIfExists(t, storeDir)
		require.True(t, ok)
		require.Equal(t, "slot-b", slot)
		require.NoDirExists(t, filepath.Join(storeDir, "slot-a"))
		_, items3 := readAllChanges(t, store, "")
		require.Contains(t, strings.Join(items3, "\n"), "A1 v3")
	})

	t.Run("warm/rollback_sync_succeeds_vs_fails", func(t *testing.T) {
		root := t.TempDir()
		storeDir := filepath.Join(root, "store")
		cacheDir := filepath.Join(root, "cache")
		store, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		t.Cleanup(func() { _ = store.Close() })

		require.NoError(t, store.Replace(t.Context(), makeGen("v1"), nil))
		pos1, items1 := readAllChanges(t, store, "")

		// Forward sync fails, rollback rename succeeds, rollback sync succeeds -> clean rollback.
		syncCalls := 0
		SetTrussBatchControl(store, TrussBatchControl{
			MaxOps: 2,
			SyncDir: func(string) error {
				syncCalls++
				if syncCalls == 1 {
					return errors.New("injected forward sync error")
				}
				return nil
			},
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v2"), nil))
		slot, ok := readSlotIfExists(t, storeDir)
		require.True(t, ok)
		require.Equal(t, "slot-a", slot)
		require.NoDirExists(t, filepath.Join(storeDir, "slot-b"))
		afterPos, afterItems := readAllChanges(t, store, "")
		require.Equal(t, pos1, afterPos)
		require.ElementsMatch(t, items1, afterItems)

		// Forward sync fails, rollback rename succeeds, rollback sync fails -> fail closed, keep slot-b!
		SetTrussBatchControl(store, TrussBatchControl{
			MaxOps:  2,
			SyncDir: func(string) error { return errors.New("injected sync error") },
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v2"), nil))
		requireSlotNonEmpty(t, storeDir, "slot-b")

		// Single-batch and multi-batch retries fail closed while syncDir fails.
		batchCalled := false
		SetTrussBatchControl(store, TrussBatchControl{
			SyncDir: func(string) error { return errors.New("injected sync error") },
			OnBatch: func(int, truss.Batch) error {
				batchCalled = true
				return nil
			},
		})
		singleEdit := makeGen("v1")
		singleEdit[0].Nodes[0] = testDocNode("a", "A1", "A1 single")
		require.Error(t, store.Replace(t.Context(), singleEdit, nil))
		require.False(t, batchCalled, "single-batch retry ran while rollback sync was unconfirmed")

		SetTrussBatchControl(store, TrussBatchControl{
			MaxOps:  2,
			SyncDir: func(string) error { return errors.New("injected sync error") },
			OnBatch: func(int, truss.Batch) error {
				batchCalled = true
				return nil
			},
		})
		require.Error(t, store.Replace(t.Context(), makeGen("v3"), nil))
		require.False(t, batchCalled, "multi-batch retry mutated slot-b while rollback sync was unconfirmed")
		requireSlotNonEmpty(t, storeDir, "slot-b")
		afterPos, afterItems = readAllChanges(t, store, "")
		require.Equal(t, pos1, afterPos)
		require.ElementsMatch(t, items1, afterItems)

		// Clear syncDir -> confirms active=slot-a durably and swaps cleanly to slot-b with v3.
		SetTrussBatchControl(store, TrussBatchControl{MaxOps: 2})
		require.NoError(t, store.Replace(t.Context(), makeGen("v3"), nil))
		slot, ok = readSlotIfExists(t, storeDir)
		require.True(t, ok)
		require.Equal(t, "slot-b", slot)
		require.NoDirExists(t, filepath.Join(storeDir, "slot-a"))
		_, items3 := readAllChanges(t, store, "")
		require.Contains(t, strings.Join(items3, "\n"), "A1 v3")
	})

	t.Run("warm/rollback_rename_fails_fail_closed_and_recovery", func(t *testing.T) {
		t.Run("fail closed and reopen intact slot-b", func(t *testing.T) {
			root := t.TempDir()
			storeDir := filepath.Join(root, "store")
			cacheDir := filepath.Join(root, "cache")
			store, err := OpenTruss(t.Context(), storeDir, cacheDir)
			require.NoError(t, err)

			require.NoError(t, store.Replace(t.Context(), makeGen("v1"), nil))
			pos1, items1 := readAllChanges(t, store, "")

			renameCalls := 0
			SetTrussBatchControl(store, TrussBatchControl{
				MaxOps:  2,
				SyncDir: func(string) error { return errors.New("injected forward sync error") },
				RenameActive: func(oldPath, newPath string) error {
					renameCalls++
					if renameCalls == 2 {
						return errors.New("injected rollback rename error")
					}
					return os.Rename(oldPath, newPath)
				},
			})
			require.Error(t, store.Replace(t.Context(), makeGen("v2"), nil))
			slot, ok := readSlotIfExists(t, storeDir)
			require.True(t, ok)
			require.Equal(t, "slot-b", slot)
			requireSlotNonEmpty(t, storeDir, "slot-b")

			// Both single-batch and multi-batch retries fail closed while rollback rename fails.
			batchCalled := false
			SetTrussBatchControl(store, TrussBatchControl{
				RenameActive: func(string, string) error { return errors.New("injected rollback rename error") },
				OnBatch: func(int, truss.Batch) error {
					batchCalled = true
					return nil
				},
			})
			singleEdit := makeGen("v1")
			singleEdit[0].Nodes[0] = testDocNode("a", "A1", "A1 v3")
			require.Error(t, store.Replace(t.Context(), singleEdit, nil))
			require.False(t, batchCalled, "single-batch retry ran while on-disk pointer named slot-b")

			SetTrussBatchControl(store, TrussBatchControl{
				MaxOps:       2,
				RenameActive: func(string, string) error { return errors.New("injected rollback rename error") },
				OnBatch: func(int, truss.Batch) error {
					batchCalled = true
					return nil
				},
			})
			require.Error(t, store.Replace(t.Context(), makeGen("v3"), nil))
			require.False(t, batchCalled, "multi-batch retry mutated slot-b while on-disk pointer named slot-b")
			requireSlotNonEmpty(t, storeDir, "slot-b")
			afterPos, afterItems := readAllChanges(t, store, "")
			require.Equal(t, pos1, afterPos)
			require.ElementsMatch(t, items1, afterItems)
			require.NoError(t, store.Close())

			// Reopen reads active=slot-b and retains intact gen 2 (no v3 mutation).
			reopened, err := OpenTruss(t.Context(), storeDir, cacheDir)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, reopened.Close()) })
			require.NoError(t, reopened.Replace(t.Context(), nil, []string{"a"}))
			_, reopenedItems := readAllChanges(t, reopened, "")
			joined := strings.Join(reopenedItems, "\n")
			require.Contains(t, joined, "A1 v2")
			require.NotContains(t, joined, "A1 v3")
		})

		t.Run("recovers active to slot-a before mid-batch retry failure", func(t *testing.T) {
			root := t.TempDir()
			storeDir := filepath.Join(root, "store")
			cacheDir := filepath.Join(root, "cache")
			store, err := OpenTruss(t.Context(), storeDir, cacheDir)
			require.NoError(t, err)

			require.NoError(t, store.Replace(t.Context(), makeGen("v1"), nil))
			pos1, items1 := readAllChanges(t, store, "")

			renameCalls := 0
			SetTrussBatchControl(store, TrussBatchControl{
				MaxOps:  2,
				SyncDir: func(string) error { return errors.New("injected forward sync error") },
				RenameActive: func(oldPath, newPath string) error {
					renameCalls++
					if renameCalls == 2 {
						return errors.New("injected rollback rename error")
					}
					return os.Rename(oldPath, newPath)
				},
			})
			require.Error(t, store.Replace(t.Context(), makeGen("v2"), nil))
			slot, ok := readSlotIfExists(t, storeDir)
			require.True(t, ok)
			require.Equal(t, "slot-b", slot)

			// Clear pointer faults; fail retry mid-batch on batch 2.
			// Reconcile must durably restore active=slot-a before touching slot-b.
			SetTrussBatchControl(store, TrussBatchControl{
				MaxOps: 2,
				OnBatch: func(call int, _ truss.Batch) error {
					if call == 2 {
						return errors.New("injected mid-batch error")
					}
					return nil
				},
			})
			require.Error(t, store.Replace(t.Context(), makeGen("v3"), nil))
			slot, ok = readSlotIfExists(t, storeDir)
			require.True(t, ok)
			require.Equal(t, "slot-a", slot)
			require.NoDirExists(t, filepath.Join(storeDir, "slot-b"))
			afterPos, afterItems := readAllChanges(t, store, "")
			require.Equal(t, pos1, afterPos)
			require.ElementsMatch(t, items1, afterItems)
			require.NoError(t, store.Close())

			reopened, err := OpenTruss(t.Context(), storeDir, cacheDir)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, reopened.Close()) })
			require.NoError(t, reopened.Replace(t.Context(), nil, []string{"a"}))
			_, reopenedItems := readAllChanges(t, reopened, "")
			joined := strings.Join(reopenedItems, "\n")
			require.Contains(t, joined, "A1 v1")
			require.NotContains(t, joined, "A1 v2")
			require.NotContains(t, joined, "A1 v3")
		})
	})
}

func TestTrussAbandonedCleanupTimeoutPreservesSlot(t *testing.T) {
	skipUnlessTrussHost(t)

	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "context deadline exceeded", err: context.DeadlineExceeded},
		{name: "lifecycle timeout", err: local.ErrLifecycleTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			storeDir := filepath.Join(root, "store")
			cacheDir := filepath.Join(root, "cache")
			slotPath := filepath.Join(storeDir, "slot-b")
			catalog, err := truss.OpenCatalog(trussCatalog, truss.CatalogOptions{})
			require.NoError(t, err)
			db, err := local.Open(t.Context(), local.Options{Dir: slotPath, Cache: cacheDir, Catalog: catalog})
			require.NoError(t, err)
			require.NoError(t, db.Close())
			require.DirExists(t, slotPath)

			prev := testOpenLocalSlot
			testOpenLocalSlot = func(context.Context, string, string, *truss.Catalog) (*local.Store, error) {
				return nil, tc.err
			}
			t.Cleanup(func() { testOpenLocalSlot = prev })

			cleanupAbandonedSlot(t.Context(), storeDir, "slot-b", cacheDir, catalog)
			require.DirExists(t, slotPath)
		})
	}
}

func TestTrussOverlappingOpenDoesNotDeleteLiveSlot(t *testing.T) {
	skipUnlessTrussHost(t)
	root := t.TempDir()
	storeDir := filepath.Join(root, "store")
	cacheDir := filepath.Join(root, "cache")

	store1, err := OpenTruss(t.Context(), storeDir, cacheDir)
	require.NoError(t, err)

	gen1 := []Project{
		{
			Name: "a",
			Nodes: []Node{
				testDocNode("a", "A1", "A1 v1"),
				testDocNode("a", "A2", "A2 v1"),
				testDocNode("a", "A3", "A3 v1"),
				testDocNode("a", "A4", "A4 v1"),
			},
		},
		{
			Name:  "b",
			Nodes: []Node{testDocNode("b", "B1", "B1 v1")},
		},
	}
	require.NoError(t, store1.Replace(t.Context(), gen1, nil))

	gen2 := []Project{
		{
			Name: "a",
			Nodes: []Node{
				testDocNode("a", "A1", "A1 v2"),
				testDocNode("a", "A2", "A2 v2"),
				testDocNode("a", "A3", "A3 v2"),
				testDocNode("a", "A4", "A4 v2"),
			},
		},
		{
			Name:  "b",
			Nodes: []Node{testDocNode("b", "B1", "B1 v2")},
		},
	}

	batch2Entered := make(chan struct{})
	releaseBatch2 := make(chan struct{})
	released := false
	release := func() {
		if !released {
			released = true
			close(releaseBatch2)
		}
	}
	t.Cleanup(func() {
		release()
		_ = store1.Close()
	})

	SetTrussBatchControl(store1, TrussBatchControl{
		MaxOps: 2,
		OnBatch: func(call int, _ truss.Batch) error {
			if call == 2 {
				close(batch2Entered)
				<-releaseBatch2
			}
			return nil
		},
	})
	replaceDone := make(chan error, 1)
	go func() {
		replaceDone <- store1.Replace(t.Context(), gen2, nil)
	}()
	select {
	case <-batch2Entered:
	case <-time.After(30 * time.Second):
		t.Fatal("timed out waiting for batch 2 in slot-b staging")
	}
	require.DirExists(t, filepath.Join(storeDir, "slot-b"))

	// Bounded overlapping open must fail with DeadlineExceeded without touching live slot-b.
	shortCtx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	overlap, overlapErr := OpenTruss(shortCtx, storeDir, cacheDir)
	if overlap != nil {
		_ = overlap.Close()
	}
	require.ErrorIs(t, overlapErr, context.DeadlineExceeded)
	require.DirExists(t, filepath.Join(storeDir, "slot-b"))

	// Blocking overlapping open must wait until Handle 1 finishes swapping and closes.
	type openResult struct {
		store ManagedStore
		err   error
	}
	open2Done := make(chan openResult, 1)
	go func() {
		s, err := OpenTruss(t.Context(), storeDir, cacheDir)
		open2Done <- openResult{store: s, err: err}
	}()
	select {
	case res := <-open2Done:
		if res.store != nil {
			_ = res.store.Close()
		}
		t.Fatalf("overlapping OpenTruss returned before Handle 1 closed: %v", res.err)
	case <-time.After(150 * time.Millisecond):
	}
	require.DirExists(t, filepath.Join(storeDir, "slot-b"))

	release()
	require.NoError(t, <-replaceDone)
	require.NoError(t, store1.Close())

	res := <-open2Done
	require.NoError(t, res.err)
	store2 := res.store
	t.Cleanup(func() { require.NoError(t, store2.Close()) })

	data, err := os.ReadFile(filepath.Join(storeDir, "active"))
	require.NoError(t, err)
	require.Equal(t, "slot-b", strings.TrimSpace(string(data)))
	require.NoDirExists(t, filepath.Join(storeDir, "slot-a"))

	// Retain b to confirm gen 2 committed intact on slot-b.
	require.NoError(t, store2.Replace(t.Context(), gen2[:1], []string{"b"}))
	_, items := readAllChanges(t, store2, "")
	joined := strings.Join(items, "\n")
	require.Contains(t, joined, "B1 v2")
	require.NotContains(t, joined, "B1 v1")
}

func TestTrussOpenFailsClosedOnDirSyncError(t *testing.T) {
	skipUnlessTrussHost(t)

	t.Run("active pointer present", func(t *testing.T) {
		root := t.TempDir()
		storeDir := filepath.Join(root, "store")
		cacheDir := filepath.Join(root, "cache")

		store, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		require.NoError(t, store.Replace(t.Context(), []Project{{
			Name:  "a",
			Nodes: []Node{testDocNode("a", "A1", "A1 v1")},
		}}, nil))
		require.NoError(t, store.Close())

		// Plant an inactive slot-b sentinel to confirm OpenTruss touches neither slot.
		sentinelPath := filepath.Join(storeDir, "slot-b", "sentinel")
		require.NoError(t, os.MkdirAll(filepath.Dir(sentinelPath), 0o700))
		require.NoError(t, os.WriteFile(sentinelPath, []byte("keep"), 0o600))

		prevSync := testOpenSyncDir
		prevOpen := testOpenLocalSlot
		openCalled := false
		testOpenSyncDir = func(string) error { return errors.New("injected open syncDir error") }
		testOpenLocalSlot = func(context.Context, string, string, *truss.Catalog) (*local.Store, error) {
			openCalled = true
			return nil, errors.New("must not open slot before dir sync confirms active")
		}
		t.Cleanup(func() {
			testOpenSyncDir = prevSync
			testOpenLocalSlot = prevOpen
		})

		reopened, err := OpenTruss(t.Context(), storeDir, cacheDir)
		if reopened != nil {
			_ = reopened.Close()
		}
		require.Nil(t, reopened)
		require.ErrorContains(t, err, "injected open syncDir error")
		require.False(t, openCalled, "OpenTruss opened a slot before confirming directory sync")

		data, readErr := os.ReadFile(filepath.Join(storeDir, "active"))
		require.NoError(t, readErr)
		require.Equal(t, "slot-a", strings.TrimSpace(string(data)))
		require.DirExists(t, filepath.Join(storeDir, "slot-a"))
		require.FileExists(t, sentinelPath)

		// Once dir sync recovers, reopening succeeds and serves intact gen 1.
		testOpenSyncDir = nil
		testOpenLocalSlot = nil
		recovered, err := OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, recovered.Close()) })
		require.NoDirExists(t, filepath.Join(storeDir, "slot-b"))
		require.NoError(t, recovered.Replace(t.Context(), nil, []string{"a"}))
		_, items := readAllChanges(t, recovered, "")
		require.Contains(t, strings.Join(items, "\n"), "A1 v1")
	})

	t.Run("active pointer absent", func(t *testing.T) {
		root := t.TempDir()
		storeDir := filepath.Join(root, "store")
		cacheDir := filepath.Join(root, "cache")
		sentinelPath := filepath.Join(storeDir, "slot-a", "sentinel")
		require.NoError(t, os.MkdirAll(filepath.Dir(sentinelPath), 0o700))
		require.NoError(t, os.WriteFile(sentinelPath, []byte("keep"), 0o600))

		prevSync := testOpenSyncDir
		prevOpen := testOpenLocalSlot
		openCalled := false
		testOpenSyncDir = func(string) error { return errors.New("injected open syncDir error") }
		testOpenLocalSlot = func(context.Context, string, string, *truss.Catalog) (*local.Store, error) {
			openCalled = true
			return nil, errors.New("must not open slot before dir sync confirms absent pointer")
		}
		t.Cleanup(func() {
			testOpenSyncDir = prevSync
			testOpenLocalSlot = prevOpen
		})

		reopened, err := OpenTruss(t.Context(), storeDir, cacheDir)
		if reopened != nil {
			_ = reopened.Close()
		}
		require.Nil(t, reopened)
		require.ErrorContains(t, err, "injected open syncDir error")
		require.False(t, openCalled, "OpenTruss opened a slot before confirming directory sync")
		require.FileExists(t, sentinelPath)
	})
}
