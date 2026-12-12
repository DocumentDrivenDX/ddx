package docbrowser

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
	"github.com/stretchr/testify/require"
)

type failingManagedStore struct {
	graphstore.Memory
	failWrite, failRead bool
	closed              bool
	writes              int
}

func (s *failingManagedStore) Replace(ctx context.Context, items []graphstore.Project) error {
	s.writes++
	if s.failWrite {
		return errors.New("write failed")
	}
	return s.Memory.Replace(ctx, items)
}

func (s *failingManagedStore) Changes(ctx context.Context, cursor graphstore.Position, each func(graphstore.Change) error) (graphstore.Position, error) {
	if s.failRead {
		return "", errors.New("read failed")
	}
	return s.Memory.Changes(ctx, cursor, each)
}

func (s *failingManagedStore) Close() error {
	s.closed = true
	return nil
}

func TestTrussFallback(t *testing.T) {
	for _, kind := range []string{"open", "write", "read"} {
		t.Run(kind, func(t *testing.T) {
			client := newSyncClient(t)
			configs := []scan.Config{{Name: "a"}}
			managed := &failingManagedStore{failWrite: kind == "write"}
			var backend graphstore.ManagedStore = managed
			var unavailable error
			if kind == "open" {
				backend, unavailable = nil, errors.New("open failed")
			}
			var terminal bytes.Buffer
			s := NewSyncWithTruss(client.server, backend, unavailable, configs, &terminal)
			s.load = func(context.Context, []scan.Config) (*scan.Set, error) {
				set := &scan.Set{Projects: []scan.Project{{Name: "a", Documents: []scan.Document{{
					Key: `["a","doc"]`, ID: "doc", Title: "A", Path: "docs/a.md", Body: "Text",
				}}}}}
				return set, nil
			}
			require.NoError(t, s.Refresh(t.Context()))
			prior := ""
			if kind == "read" {
				initial := client.full(t, "")
				require.Equal(t, "truss 0.1.0-dev", initial.Source)
				prior = initial.Position
				managed.failRead = true
			}
			fallback := client.full(t, prior)
			require.Equal(t, fallbackSource, fallback.Source)
			require.NotContains(t, fallback.Source, kind+" failed")
			require.Contains(t, terminal.String(), kind+" failed")
			require.NotEqual(t, prior, fallback.Position)
			require.Equal(t, "Text", fallback.BodyFor("a", "doc"))
			if backend != nil {
				require.True(t, managed.closed)
			}
		})
	}
}

func TestTrussRefreshRecoversAfterMissingAndEmptyScans(t *testing.T) {
	client := newSyncClient(t)
	backend := &failingManagedStore{}
	projects := []scan.Config{{Name: "a"}, {Name: "b"}}
	s := NewSyncWithTruss(client.server, backend, nil, projects, nil)
	unreadable := sampleScan("a", "A")
	unreadable.Failures = []scan.ProjectFailure{{Name: "b", Err: errors.New("missing root")}}
	complete := sampleScan("a", "A")
	complete.Projects = append(complete.Projects, sampleScan("b", "B").Projects...)
	empty := &scan.Set{Projects: []scan.Project{{Name: "a"}, {Name: "b"}}}
	for _, run := range []struct {
		set    *scan.Set
		source string
		writes int
	}{
		{unreadable, "ddx", 0},
		{empty, "ddx", 0},
		{complete, trussSource, 1},
		{empty, "ddx", 1},
		{complete, trussSource, 2},
	} {
		s.load = func(context.Context, []scan.Config) (*scan.Set, error) { return run.set, nil }
		require.NoError(t, s.Refresh(t.Context()))
		reply := client.full(t, "")
		require.Equal(t, run.source, reply.Source)
		require.Equal(t, backend.writes, run.writes)
		require.False(t, backend.closed)
	}
}
