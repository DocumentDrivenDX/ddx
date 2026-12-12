//go:build truss

package docbrowser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
	"github.com/stretchr/testify/require"
)

func TestTrussReal(t *testing.T) {
	helix, stemma := os.Getenv("DDX_TRUSS_TEST_HELIX"), os.Getenv("DDX_TRUSS_TEST_STEMMA")
	if helix == "" || stemma == "" {
		t.Skip("set DDX_TRUSS_TEST_HELIX and DDX_TRUSS_TEST_STEMMA to the read-only checkouts")
	}
	configs := []scan.Config{{Name: "helix", Path: helix}, {Name: "stemma", Path: stemma}}
	set, err := scan.Load(t.Context(), configs)
	require.NoError(t, err)
	expected, _, err := scanRecords(set)
	require.NoError(t, err)
	require.Len(t, expected, 2)
	require.Empty(t, set.Failures)
	root := t.TempDir()
	dir, cache := filepath.Join(root, "store"), filepath.Join(root, "cache")

	var prior string
	for _, phase := range []string{"cold graph", "warm graph"} {
		t.Run(phase, func(t *testing.T) {
			start := time.Now()
			store, err := graphstore.OpenTruss(t.Context(), dir, cache)
			elapsed := time.Since(start)
			require.NoError(t, err)
			defer func() { require.NoError(t, store.Close()) }()
			client := newSyncClient(t)
			s := NewSyncWithTruss(client.server, store, nil, configs)
			s.load = func(context.Context, []scan.Config) (*scan.Set, error) { return set, nil }
			start = time.Now()
			require.NoError(t, s.Refresh(t.Context()))
			replace := time.Since(start)

			start = time.Now()
			reply := client.full(t, prior)
			sync := time.Since(start)
			require.Equal(t, "truss 0.1.0-dev", reply.Source)
			require.NotEqual(t, prior, reply.Position)
			prior = reply.Position
			var nodes []graphstore.Node
			var links []graphstore.Link
			for _, project := range expected {
				nodes = append(nodes, project.Nodes...)
				links = append(links, project.Links...)
			}
			require.ElementsMatch(t, nodes, reply.Nodes)
			require.ElementsMatch(t, links, reply.Links)
			wire := client.post("/api/sync", jsonBytes(t, syncRequest{Format: copySyncFormat}), true)
			require.Equal(t, http.StatusOK, wire.Code)
			require.Equal(t, "application/x-ndjson", wire.Header().Get("Content-Type"))
			lines := bytes.Split(bytes.TrimSpace(wire.Body.Bytes()), []byte("\n"))
			require.Len(t, lines, len(nodes)+len(links)+2)
			var finish struct{ Items int }
			require.NoError(t, json.Unmarshal(lines[len(lines)-1], &finish))
			require.Equal(t, len(nodes)+len(links), finish.Items)

			t.Logf("%s: open=%v replace=%v full sync=%v nodes=%d links=%d", phase, elapsed, replace, sync, len(nodes), len(links))

			if phase == "warm graph" {
				// Simulate a failed scan of the second real checkout without
				// changing either checkout. Truss must retain its scope.
				partial := &scan.Set{
					Projects: slices.Clone(set.Projects[:1]),
					Failures: []scan.ProjectFailure{{Name: "stemma", Err: errors.New("scan failed")}},
				}
				s.load = func(context.Context, []scan.Config) (*scan.Set, error) { return partial, nil }
				require.NoError(t, s.Refresh(t.Context()))
				retained := client.full(t, prior)
				require.Equal(t, "truss 0.1.0-dev", retained.Source)
				require.ElementsMatch(t, nodes, retained.Nodes)
				require.Equal(t, []failedProjectRecord{{Name: "stemma", Reason: "scan failed"}}, retained.FailedProjects)
				prior = retained.Position

				// A configured project is intentionally removed. Its scopes
				// disappear only after one complete replacement commits.
				s.projects = configs[:1]
				one, err := scan.Load(t.Context(), s.projects)
				require.NoError(t, err)
				s.load = func(context.Context, []scan.Config) (*scan.Set, error) { return one, nil }
				require.NoError(t, s.Refresh(t.Context()))
				reply = client.full(t, prior)
				require.Equal(t, "truss 0.1.0-dev", reply.Source)
				require.Len(t, reply.Projects, 1)
				require.Equal(t, "helix", reply.Projects[0].Name)
				require.NotEmpty(t, reply.Nodes)
				for _, item := range reply.Nodes {
					require.Equal(t, "helix", item.Key[0])
				}
			}
		})
	}
}

func TestTrussIncompatibleStateDoesNotTouchWorkspace(t *testing.T) {
	// Bind fails when the private state root is a regular file. The
	// successful fallback leaves that file exactly where the owner put it.
	root := t.TempDir()
	path := filepath.Join(root, "incompatible")
	sentinel := []byte("existing state")
	require.NoError(t, os.WriteFile(path, sentinel, 0o600))
	store, err := graphstore.OpenTruss(t.Context(), path, filepath.Join(root, "cache"))
	require.Error(t, err)
	require.Nil(t, store)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, sentinel, got)
}
