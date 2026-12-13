package graphstore

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func runStoreContract(t *testing.T, newStore func() Store) {
	t.Helper()
	store := newStore()

	type result struct {
		position Position
		changes  []map[string]map[string]any
	}
	read := func(store Store, after Position) (result, error) {
		out := result{}
		position, err := store.CopyChanges(t.Context(), after, func(change json.RawMessage) error {
			out.changes = append(out.changes, withoutVersion(t, change))
			return nil
		})
		out.position = position
		return out, err
	}
	before, err := read(store, "")
	require.ErrorIs(t, err, ErrNotReady)
	require.Empty(t, before)

	a := Ref{Type: "document", Key: [2]string{"a", "A"}}
	b := Ref{Type: "document", Key: [2]string{"b", "B"}}
	edge := Ref{Type: "depends_on", Key: [2]string{"a", "edge"}}
	projects := []Project{
		{
			Name: "a", Nodes: []Node{{Ref: a, Fields: json.RawMessage(`{"title":"A"}`)}},
			Links: []Link{{Ref: edge, Source: a, Target: b, Fields: json.RawMessage(`{"origin":"body","kind":""}`)}},
		},
		{Name: "b", Nodes: []Node{{Ref: b, Fields: json.RawMessage(`{"title":"B"}`)}}},
	}
	require.NoError(t, store.Replace(t.Context(), projects, nil))

	first, err := read(store, "")
	require.NoError(t, err)
	require.NotEmpty(t, first.position)
	require.ElementsMatch(t, []map[string]map[string]any{
		expectedWire(t, wireChange{Node: &projects[0].Nodes[0]}),
		expectedWire(t, wireChange{Node: &projects[1].Nodes[0]}),
		expectedWire(t, wireChange{Link: &projects[0].Links[0]}),
	}, first.changes)
	current, err := read(store, first.position)
	require.NoError(t, err)
	require.Equal(t, result{position: first.position}, current)

	for _, bad := range [][]Project{
		projects[:1], // Link target is omitted.
		{projects[0], projects[1], projects[1]},
		{{Name: "a", Nodes: []Node{{Ref: a, Fields: json.RawMessage(`"` + strings.Repeat("x", maxRecordBytes) + `"`)}}}},
	} {
		require.Error(t, store.Replace(t.Context(), bad, nil))
		unchanged, err := read(store, "")
		require.NoError(t, err)
		require.Equal(t, first.position, unchanged.position)
		require.ElementsMatch(t, first.changes, unchanged.changes)
	}

	stop := errors.New("stop")
	position, err := store.CopyChanges(t.Context(), "", func(json.RawMessage) error { return stop })
	require.ErrorIs(t, err, stop)
	require.Empty(t, position)

	// Inputs and data delivered to callbacks are owned by their callers.
	projects[0].Nodes[0].Fields[0] = '!'
	_, err = store.CopyChanges(t.Context(), "", func(raw json.RawMessage) error {
		raw[0] = '!'
		return nil
	})
	require.NoError(t, err)
	unmodified, err := read(store, "")
	require.NoError(t, err)
	require.ElementsMatch(t, first.changes, unmodified.changes)

	// A replacement may retain omitted projects whose scan failed; a retained
	// project keeps its stored scope while the others update.
	require.NoError(t, store.Replace(t.Context(), projects[1:], []string{"a"}))
	kept, err := read(store, "")
	require.NoError(t, err)
	require.NotEqual(t, first.position, kept.position)
	// The retained scope streams its stored records unchanged; only b republishes.
	require.ElementsMatch(t, first.changes, kept.changes)

	// A successful replace removes omitted projects and invalidates positions.
	require.NoError(t, store.Replace(t.Context(), projects[1:], nil))
	old, err := read(store, first.position)
	require.ErrorIs(t, err, ErrStartOver)
	require.Empty(t, old)
	next, err := read(store, "")
	require.NoError(t, err)
	require.NotEqual(t, first.position, next.position)
	require.Equal(t, []map[string]map[string]any{expectedWire(t, wireChange{Node: &projects[1].Nodes[0]})}, next.changes)

	restarted := newStore()
	require.NoError(t, restarted.Replace(t.Context(), projects[1:], nil))
	priorRun, err := read(restarted, next.position)
	require.ErrorIs(t, err, ErrStartOver)
	require.Empty(t, priorRun)
}

func expectedWire(t *testing.T, change wireChange) map[string]map[string]any {
	t.Helper()
	raw, err := encodeWireCopyChange(change)
	require.NoError(t, err)
	return withoutVersion(t, raw)
}

func withoutVersion(t *testing.T, raw json.RawMessage) map[string]map[string]any {
	t.Helper()
	var item map[string]map[string]any
	require.NoError(t, json.Unmarshal(raw, &item))
	for _, fields := range item {
		require.NotEmpty(t, fields["version"])
		delete(fields, "version") // Versions are opaque backend details.
	}
	return item
}
