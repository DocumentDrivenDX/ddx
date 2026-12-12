package graphstore

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStore(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		newStore := func() Store { return &Memory{} }
		store := newStore()

		type result struct {
			position Position
			changes  []Change
		}
		read := func(store Store, after Position) (result, error) {
			out := result{}
			position, err := store.Changes(t.Context(), after, func(change Change) error {
				out.changes = append(out.changes, change)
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
		require.NoError(t, store.Replace(t.Context(), projects))

		first, err := read(store, "")
		require.NoError(t, err)
		require.NotEmpty(t, first.position)
		require.ElementsMatch(t, []Change{
			{Node: &projects[0].Nodes[0]}, {Node: &projects[1].Nodes[0]}, {Link: &projects[0].Links[0]},
		}, first.changes)
		current, err := read(store, first.position)
		require.NoError(t, err)
		require.Equal(t, result{position: first.position}, current)

		for _, bad := range [][]Project{
			nil,
			projects[:1], // Link target is omitted.
			{projects[0], projects[1], projects[1]},
			{{Name: "a", Nodes: []Node{{Ref: a, Fields: json.RawMessage(`"` + strings.Repeat("x", maxRecordBytes) + `"`)}}}},
		} {
			require.Error(t, store.Replace(t.Context(), bad))
			unchanged, err := read(store, "")
			require.NoError(t, err)
			require.Equal(t, first, unchanged)
		}

		stop := errors.New("stop")
		position, err := store.Changes(t.Context(), "", func(Change) error { return stop })
		require.ErrorIs(t, err, stop)
		require.Empty(t, position)

		// Inputs and data delivered to callbacks are owned by their callers.
		projects[0].Nodes[0].Fields[0] = '!'
		for _, item := range first.changes {
			if item.Node != nil && item.Node.Ref == a {
				item.Node.Fields[0] = '?'
			}
		}
		unmodified, err := read(store, "")
		require.NoError(t, err)
		for _, item := range unmodified.changes {
			if item.Node != nil && item.Node.Ref == a {
				require.JSONEq(t, `{"title":"A"}`, string(item.Node.Fields))
			}
		}
		require.Len(t, unmodified.changes, 3)

		// A successful replace removes omitted projects and invalidates positions.
		require.NoError(t, store.Replace(t.Context(), projects[1:]))
		old, err := read(store, first.position)
		require.ErrorIs(t, err, ErrStartOver)
		require.Empty(t, old)
		next, err := read(store, "")
		require.NoError(t, err)
		require.NotEqual(t, first.position, next.position)
		require.Equal(t, []Change{{Node: &projects[1].Nodes[0]}}, next.changes)

		restarted := newStore()
		require.NoError(t, restarted.Replace(t.Context(), projects[1:]))
		priorRun, err := read(restarted, next.position)
		require.ErrorIs(t, err, ErrStartOver)
		require.Empty(t, priorRun)
	})
}
