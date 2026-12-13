package docbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
	"github.com/stretchr/testify/require"
)

// TestTrussReal exercises the browser against two real document corpora. It
// stays opt-in because the checkouts belong to other repositories.
func TestTrussReal(t *testing.T) {
	helix, stemma := os.Getenv("DDX_TRUSS_TEST_HELIX"), os.Getenv("DDX_TRUSS_TEST_STEMMA")
	if helix == "" || stemma == "" {
		t.Skip("set DDX_TRUSS_TEST_HELIX and DDX_TRUSS_TEST_STEMMA to the read-only checkouts")
	}
	skipUnlessTrussHost(t)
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
			s := NewSync(client.server, store, configs, nil)
			s.load = func(context.Context, []scan.Config) (*scan.Set, error) { return set, nil }
			start = time.Now()
			require.NoError(t, s.Refresh(t.Context()))
			replace := time.Since(start)

			start = time.Now()
			reply, items := readTrussCopy(t, client, prior)
			sync := time.Since(start)
			require.Equal(t, trussSource, reply.Source)
			require.NotEqual(t, prior, reply.Position)
			prior = reply.Position
			requireTrussWire(t, expected, items)
			nodes, links := 0, 0
			for _, project := range expected {
				nodes += len(project.Nodes)
				links += len(project.Links)
			}
			t.Logf("%s: open=%v replace=%v full sync=%v nodes=%d links=%d", phase, elapsed, replace, sync, nodes, links)

			if phase == "warm graph" {
				// Simulate a failed scan of the second real checkout without
				// changing either checkout. Truss must retain its scope.
				partial := &scan.Set{
					Projects: slices.Clone(set.Projects[:1]),
					Failures: []scan.ProjectFailure{{Name: "stemma", Err: errors.New("scan failed")}},
				}
				s.load = func(context.Context, []scan.Config) (*scan.Set, error) { return partial, nil }
				require.NoError(t, s.Refresh(t.Context()))
				retained, items := readTrussCopy(t, client, prior)
				require.Equal(t, trussSource, retained.Source)
				requireTrussWire(t, expected, items)
				require.Equal(t, []failedProjectRecord{{Name: "stemma", Reason: "scan failed"}}, retained.FailedProjects)
				prior = retained.Position

				one, err := scan.Load(t.Context(), configs[:1])
				require.NoError(t, err)
				oneGraph, _, err := scanRecords(one)
				require.NoError(t, err)

				// A now-empty project has metadata but its scope is removed.
				empty := *one
				empty.Projects = append(slices.Clone(one.Projects), scan.Project{Name: "stemma"})
				s.load = func(context.Context, []scan.Config) (*scan.Set, error) { return &empty, nil }
				require.NoError(t, s.Refresh(t.Context()))
				reply, items = readTrussCopy(t, client, prior)
				require.Equal(t, trussSource, reply.Source)
				require.Len(t, reply.Projects, 2)
				requireTrussWire(t, oneGraph, items)

				// An entirely empty scan empties the library while local
				// records keep their catalog metadata.
				s.load = func(context.Context, []scan.Config) (*scan.Set, error) {
					return &scan.Set{Projects: []scan.Project{{Name: "helix"}}}, nil
				}
				require.NoError(t, s.Refresh(t.Context()))
				reply, items = readTrussCopy(t, client, reply.Position)
				require.Equal(t, trussSource, reply.Source)
				require.Len(t, reply.Projects, 1)
				require.Empty(t, items)

				// A project removed from the configuration has no metadata.
				s.projects = configs[:1]
				s.load = func(context.Context, []scan.Config) (*scan.Set, error) { return one, nil }
				require.NoError(t, s.Refresh(t.Context()))
				reply, items = readTrussCopy(t, client, reply.Position)
				require.Equal(t, trussSource, reply.Source)
				require.Len(t, reply.Projects, 1)
				require.Equal(t, "helix", reply.Projects[0].Name)
				requireTrussWire(t, oneGraph, items)
			}
		})
	}
}

func readTrussCopy(t *testing.T, client syncTestClient, prior string) (copyReply, []json.RawMessage) {
	t.Helper()
	wire := client.post("/api/sync", jsonBytes(t, syncRequest{Format: copySyncFormat, Position: prior}), true)
	require.Equal(t, 200, wire.Code, wire.Body.String())
	reply := parseCopy(t, wire)
	require.NotEmpty(t, reply.Position)
	return reply, reply.Items
}

// requireTrussWire compares store output against the canonical wire format
// built literally in wire_test.go, independent of any encoding path in the
// store implementation.
func requireTrussWire(t *testing.T, graph []graphstore.Project, raw []json.RawMessage) {
	t.Helper()
	type item map[string]map[string]any
	normalize := func(raw []byte) item {
		var value item
		require.NoError(t, json.Unmarshal(raw, &value))
		for _, record := range value {
			require.NotEmpty(t, record["version"])
			delete(record, "version") // Versions are opaque backend details.
		}
		return value
	}
	want := []item{}
	for _, project := range graph {
		for i := range project.Nodes {
			encoded, err := encodeWireCopyChange(wireChange{Node: &project.Nodes[i]})
			require.NoError(t, err)
			want = append(want, normalize(encoded))
		}
		for i := range project.Links {
			encoded, err := encodeWireCopyChange(wireChange{Link: &project.Links[i]})
			require.NoError(t, err)
			want = append(want, normalize(encoded))
		}
	}
	got := []item{}
	for _, line := range raw {
		got = append(got, normalize(line))
	}
	require.ElementsMatch(t, want, got)
}

func TestTrussIncompatibleStateDoesNotTouchWorkspace(t *testing.T) {
	skipUnlessTrussHost(t)
	// Bind fails when the private state root is a regular file. The command
	// reports the failure instead of silently switching stores; the file the
	// owner placed stays exactly where it is.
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
