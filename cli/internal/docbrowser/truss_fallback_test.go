package docbrowser

import (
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
	for _, kind := range []string{"open", "write", "read", "missing scan"} {
		t.Run(kind, func(t *testing.T) {
			client := newSyncClient(t)
			configs := []scan.Config{{Name: "a"}}
			managed := &failingManagedStore{failWrite: kind == "write"}
			var backend graphstore.ManagedStore = managed
			var unavailable error
			if kind == "open" {
				backend, unavailable = nil, errors.New("open failed")
			}
			if kind == "missing scan" {
				configs = append(configs, scan.Config{Name: "missing"})
			}
			s := NewSyncWithTruss(client.server, backend, unavailable, configs)
			s.load = func(context.Context, []scan.Config) (*scan.Set, error) {
				set := &scan.Set{Projects: []scan.Project{{Name: "a", Documents: []scan.Document{{
					Key: `["a","doc"]`, ID: "doc", Title: "A", Path: "docs/a.md", Body: "Text",
				}}}}}
				if kind == "missing scan" {
					set.Failures = []scan.ProjectFailure{{Name: "missing", Err: errors.New("missing root")}}
				}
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
			require.Contains(t, fallback.Source, "ddx (truss unavailable:")
			require.NotEqual(t, prior, fallback.Position)
			require.Equal(t, "Text", fallback.BodyFor("a", "doc"))
			if backend != nil {
				require.True(t, managed.closed)
			}
			if kind == "missing scan" {
				require.Zero(t, managed.writes)
				require.Equal(t, []failedProjectRecord{{Name: "missing", Reason: "missing root"}}, fallback.FailedProjects)
			}
		})
	}
}
