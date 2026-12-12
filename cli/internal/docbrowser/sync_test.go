package docbrowser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
	"github.com/stretchr/testify/require"
)

func TestSync(t *testing.T) {
	t.Run("complete shape and failed scan", func(t *testing.T) {
		root := t.TempDir()
		var projects []scan.Config
		for _, name := range []string{"a", "b"} {
			path := filepath.Join(root, name)
			require.NoError(t, os.CopyFS(path, os.DirFS("scan/testdata/.corpora/corpus-"+name)))
			projects = append(projects, scan.Config{Name: name, Path: path})
		}
		first, err := scan.Load(t.Context(), projects)
		require.NoError(t, err)
		second, err := scan.Load(t.Context(), projects)
		require.NoError(t, err)
		firstGraph, firstLocal, err := scanRecords(first)
		require.NoError(t, err)
		secondGraph, secondLocal, err := scanRecords(second)
		require.NoError(t, err)
		require.Equal(t, jsonBytes(t, firstGraph), jsonBytes(t, secondGraph))
		require.Equal(t, jsonBytes(t, firstLocal.Content), jsonBytes(t, secondLocal.Content))
		require.Equal(t, firstLocal.Assets, secondLocal.Assets)
		require.Equal(t, firstLocal.Issues, secondLocal.Issues)

		client := newSyncClient(t)
		s := NewSync(client.server, &graphstore.Memory{}, projects)
		for _, endpoint := range []string{"/api/sync", "/api/refresh"} {
			require.Equal(t, http.StatusUnauthorized, client.post(endpoint, []byte(`{"format":1}`), false).Code)
		}
		for _, version := range []int{syncFormat - 1, copySyncFormat + 1} {
			r := client.post("/api/sync", jsonBytes(t, syncRequest{Format: version}), true)
			require.Equal(t, http.StatusConflict, r.Code)
			require.JSONEq(t, fmt.Sprintf(`{"error":"format","format":%d}`, syncFormat), r.Body.String())
		}
		require.Equal(t, http.StatusBadRequest, client.post("/api/sync", []byte(`{"format":1} {}`), true).Code)
		ready := client.sync(t, "", http.StatusServiceUnavailable)
		require.JSONEq(t, `{"error":"not_ready"}`, ready.Body.String())

		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		initial := client.full(t, "")
		require.Equal(t, "ddx", initial.Source)
		require.True(t, initial.Reset)
		require.Len(t, initial.Nodes, 7)
		require.Len(t, initial.Projects, 2)
		require.NotNil(t, initial.FailedProjects)
		require.Empty(t, initial.FailedProjects)
		require.Len(t, initial.Content, len(initial.Nodes))
		require.Len(t, initial.Assets, 1)
		require.Equal(t, "docs/img/p.png", initial.Assets[0].Path)
		require.Equal(t, []string{"docs/feat.md"}, initial.Assets[0].Documents)
		require.Contains(t, initial.BodyFor("a", "FEAT-1"), "# A Feature")

		nodes := make(map[graphstore.Ref]bool)
		for _, node := range initial.Nodes {
			nodes[node.Ref] = true
		}
		var crossProjectLink bool
		for _, link := range initial.Links {
			require.True(t, nodes[link.Source], "missing source: %v", link.Source)
			require.True(t, nodes[link.Target], "missing target: %v", link.Target)
			require.Equal(t, link.Source.Key[0], link.Key[0])
			require.NotEqual(t, "DUP", link.Target.Key[1], "ambiguous references must not be links")
			if link.Source.Key == [2]string{"a", "FEAT-1"} && link.Target.Key == [2]string{"b", "SD-1"} {
				crossProjectLink = true
				require.JSONEq(t, `{"origin":"links","kind":"informed_by"}`, string(link.Fields))
			}
		}
		require.True(t, crossProjectLink)
		var unresolved []string
		for _, issue := range initial.Issues {
			if issue.Kind == "unresolved" {
				unresolved = append(unresolved, issue.Message)
			}
		}
		require.ElementsMatch(t, []string{
			`FEAT-9: not found`, `SD-1: not found; did you mean b:SD-1 ("B Design")?`,
			`b:DUP: defined more than once in "b"`, `b:NOPE: not found in "b"`,
			`c:X: project "c" is not loaded`, `No Such Page: not found`,
		}, unresolved)

		// The missing root retains b's last copy. The healthy project's copy
		// advances, and its cross-project references still resolve against b.
		require.NoError(t, os.Rename(filepath.Join(projects[1].Path, "docs"), filepath.Join(root, "b-disappeared")))
		require.NoError(t, os.WriteFile(filepath.Join(projects[0].Path, "docs", "new.md"),
			[]byte("---\nddx: {id: new, depends_on: ['b:FEAT-1']}\n---\n# New\n"), 0o644))
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		partial := client.full(t, initial.Position)
		require.NotEqual(t, initial.Position, partial.Position)
		require.Equal(t, initial.Projects[1], partial.Projects[1])
		require.Equal(t, initial.BodyFor("b", "FEAT-1"), partial.BodyFor("b", "FEAT-1"))
		require.Equal(t, "# New\n", partial.BodyFor("a", "new"))
		require.Len(t, partial.Links, len(initial.Links)+1)
		reason := "no readable document root: \"docs\": document root does not exist"
		require.Equal(t, []failedProjectRecord{{Name: "b", Reason: reason}}, partial.FailedProjects)
		require.Contains(t, partial.Issues, issueRecord{
			Project: "b", Path: ".", Kind: "project_scan_error", Message: reason,
		})

		// A new run has no in-memory copy of b. Its full response names b
		// explicitly so the browser can keep its previous copy.
		restarted := newSyncClient(t)
		NewSync(restarted.server, &graphstore.Memory{}, projects)
		require.Equal(t, http.StatusNoContent, restarted.post("/api/refresh", nil, true).Code)
		afterRestart := restarted.full(t, partial.Position)
		require.True(t, afterRestart.Reset)
		require.Len(t, afterRestart.Projects, 1)
		require.Equal(t, "a", afterRestart.Projects[0].Name)
		require.Equal(t, "# New\n", afterRestart.BodyFor("a", "new"))
		require.Equal(t, partial.FailedProjects, afterRestart.FailedProjects)
		// If every root fails, keep the last published graph and cursor.
		require.NoError(t, os.Rename(filepath.Join(projects[0].Path, "docs"), filepath.Join(root, "a-disappeared")))
		failed := client.post("/api/refresh", nil, true)
		require.Equal(t, http.StatusInternalServerError, failed.Code)
		var scanFailure syncError
		require.NoError(t, json.Unmarshal(failed.Body.Bytes(), &scanFailure))
		require.Equal(t, "scan", scanFailure.Error)
		require.NotEmpty(t, scanFailure.Message)
		require.Equal(t, partial, client.full(t, ""))
		client.current(t, partial.Position)
		require.Equal(t, uint64(2), s.generation)
	})

	t.Run("text-only changes invalidate the ddx generation", func(t *testing.T) {
		client := newSyncClient(t)
		const stable graphstore.Position = "stable.store.position"
		var calls []graphstore.Position
		store := &syncStoreFixture{
			changes: func(after graphstore.Position, each func(graphstore.Change) error) (graphstore.Position, error) {
				calls = append(calls, after)
				if after == stable {
					return stable, nil
				}
				if after != "" {
					return "", errors.New("unexpected position")
				}
				node := sampleNode("sample")
				return stable, each(graphstore.Change{Node: &node})
			},
		}
		body := "# Original body"
		attachFixture(client, store, func() *scan.Set { return sampleScan("sample", body) })
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		initial := client.full(t, "")
		client.current(t, initial.Position)
		require.Equal(t, []graphstore.Position{"", stable}, calls)
		body = "# New body"
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		calls = nil

		updated := client.full(t, initial.Position)
		require.Equal(t, []graphstore.Position{""}, calls, "older generation must go straight to a full Store read")
		require.NotEqual(t, initial.Position, updated.Position)
		require.Equal(t, initial.Nodes, updated.Nodes)
		require.Equal(t, body, updated.BodyFor("sample", "doc"))
		client.current(t, updated.Position)
	})

	t.Run("store ready fence and restart", func(t *testing.T) {
		const position graphstore.Position = "store-pos"
		var calls []graphstore.Position
		store := &syncStoreFixture{
			changes: func(after graphstore.Position, each func(graphstore.Change) error) (graphstore.Position, error) {
				calls = append(calls, after)
				node := sampleNode("sample")
				return position, each(graphstore.Change{Node: &node})
			},
		}
		client := newSyncClient(t)
		fixture := func() *scan.Set { return sampleScan("sample", "# Body") }
		attachFixture(client, store, fixture)
		// This store would return records, but this run has published no local view.
		ready := client.sync(t, "", http.StatusServiceUnavailable)
		require.JSONEq(t, `{"error":"not_ready"}`, ready.Body.String())
		require.Empty(t, calls)
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		old := client.full(t, "")
		calls = nil

		restarted := newSyncClient(t)
		attachFixture(restarted, store, fixture)
		require.Equal(t, http.StatusNoContent, restarted.post("/api/refresh", nil, true).Code)
		answer := restarted.full(t, old.Position)
		require.NotEqual(t, old.Position, answer.Position)
		require.Equal(t, []graphstore.Position{""}, calls)
		require.Equal(t, old.Nodes, answer.Nodes)
	})

	t.Run("discard partial store results", func(t *testing.T) {
		client := newSyncClient(t)
		const position graphstore.Position = "store-pos"
		var mode string
		var calls []graphstore.Position
		store := &syncStoreFixture{
			changes: func(after graphstore.Position, each func(graphstore.Change) error) (graphstore.Position, error) {
				calls = append(calls, after)
				if mode == "not ready" {
					return "", graphstore.ErrNotReady
				}
				if after != "" || mode == "broken" {
					bad := sampleNode("discard")
					if err := each(graphstore.Change{Node: &bad}); err != nil {
						return "", err
					}
					if mode == "broken" {
						return "", errors.New("partial store failure")
					}
					return "", graphstore.ErrStartOver
				}
				node := sampleNode("sample")
				return position, each(graphstore.Change{Node: &node})
			},
		}
		attachFixture(client, store, func() *scan.Set { return sampleScan("sample", "# Body") })
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		mode = "not ready"
		notReady := client.sync(t, "", http.StatusServiceUnavailable)
		require.JSONEq(t, `{"error":"not_ready"}`, notReady.Body.String())

		mode = ""
		initial := client.full(t, "")
		calls = nil
		retried := client.full(t, initial.Position)
		require.Equal(t, []graphstore.Position{position, ""}, calls)
		require.Equal(t, initial, retried)
		mode = "broken"
		failed := client.sync(t, "", http.StatusInternalServerError)
		require.JSONEq(t, `{"error":"store"}`, failed.Body.String())
	})

	t.Run("publication during a read", func(t *testing.T) {
		client := newSyncClient(t)
		scanAgain := make(chan struct{})
		reading := make(chan struct{})
		resume := make(chan struct{})
		t.Cleanup(func() {
			select {
			case <-resume:
			default:
				close(resume)
			}
		})
		var memory graphstore.Memory
		store := &syncStoreFixture{
			replace: memory.Replace,
			changes: func(after graphstore.Position, each func(graphstore.Change) error) (graphstore.Position, error) {
				select {
				case <-reading:
				default:
					close(reading)
					<-resume
				}
				return memory.Changes(t.Context(), after, each)
			},
		}
		// The refresh gate makes each fixture scan exclusive.
		scans := 0
		s := attachFixture(client, store, func() *scan.Set {
			scans++
			if scans == 2 {
				close(scanAgain)
				return sampleScan("new", "# New")
			}
			return sampleScan("old", "# Old")
		})
		require.NoError(t, s.Refresh(t.Context()))
		readAnswer := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			readAnswer <- client.post("/api/sync", []byte(`{"format":1}`), true)
		}()
		await(t, reading)
		if s.mu.TryLock() {
			s.mu.Unlock()
			t.Fatal("the endpoint released the generation lock during a store read")
		}
		refreshed := make(chan error, 1)
		go func() { refreshed <- s.Refresh(t.Context()) }()
		await(t, scanAgain)
		busy := client.post("/api/refresh", nil, true)
		require.Equal(t, http.StatusConflict, busy.Code)
		require.JSONEq(t, `{"error":"busy"}`, busy.Body.String())

		close(resume)
		previous := readFull(t, await(t, readAnswer))
		require.NoError(t, await(t, refreshed))
		require.Equal(t, "old", previous.Nodes[0].Key[0])
		require.Equal(t, "# Old", previous.BodyFor("old", "doc"))
		current := client.full(t, previous.Position)
		require.Equal(t, "new", current.Nodes[0].Key[0])
		require.Equal(t, "# New", current.BodyFor("new", "doc"))
	})
}

type syncStoreFixture struct {
	replace func(context.Context, []graphstore.Project) error
	changes func(graphstore.Position, func(graphstore.Change) error) (graphstore.Position, error)
}

func (s *syncStoreFixture) Replace(ctx context.Context, projects []graphstore.Project) error {
	if s.replace != nil {
		return s.replace(ctx, projects)
	}
	return nil
}

func (s *syncStoreFixture) CopyChanges(context.Context, graphstore.Position, func(json.RawMessage) error) (graphstore.Position, error) {
	return "", errors.New("this fixture tests legacy sync")
}

func (s *syncStoreFixture) Changes(_ context.Context, after graphstore.Position, each func(graphstore.Change) error) (graphstore.Position, error) {
	return s.changes(after, each)
}

type syncClient struct {
	server *Server
	host   string
	origin string
	token  string
}

func newSyncClient(t *testing.T) syncClient {
	t.Helper()
	server, link, launch := browserForTest(t, nil)
	return syncClient{server: server, host: link.Host, origin: link.String(), token: signIn(t, server, link, launch)}
}

func (c syncClient) post(path string, body []byte, authenticated bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	r.Host = c.host
	r.Header.Set("Origin", c.origin)
	if authenticated {
		r.Header.Set("Authorization", "Bearer "+c.token)
	}
	w := httptest.NewRecorder()
	c.server.Handler().ServeHTTP(w, r)
	return w
}

func (c syncClient) sync(t *testing.T, position string, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := c.post("/api/sync", jsonBytes(t, syncRequest{Format: syncFormat, Position: position}), true)
	require.Equal(t, status, r.Code, r.Body.String())
	require.Equal(t, "no-store", r.Header().Get("Cache-Control"))
	return r
}

func (c syncClient) full(t *testing.T, position string) fullAnswer {
	t.Helper()
	return readFull(t, c.sync(t, position, http.StatusOK))
}

func (c syncClient) current(t *testing.T, position string) {
	t.Helper()
	got := c.sync(t, position, http.StatusOK)
	require.JSONEq(t, string(jsonBytes(t, positionAnswer{Position: position})), got.Body.String())
}

func readFull(t *testing.T, r *httptest.ResponseRecorder) fullAnswer {
	t.Helper()
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &fields))
	require.Len(t, fields, 10)
	for _, key := range []string{"nodes", "links", "projects", "failed_projects", "content", "issues", "assets"} {
		require.True(t, bytes.HasPrefix(fields[key], []byte("[")), "%s must be an array", key)
	}
	var answer fullAnswer
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &answer))
	require.True(t, answer.Reset)
	require.NotEmpty(t, answer.Position)
	return answer
}

func (a fullAnswer) BodyFor(project, id string) string {
	for _, doc := range a.Content {
		if doc.Key == [2]string{project, id} {
			return doc.Body
		}
	}
	return ""
}

func jsonBytes(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return data
}

func attachFixture(client syncClient, store graphstore.Store, fixture func() *scan.Set) *Sync {
	return newSync(client.server, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
		return fixture(), nil
	})
}

func sampleScan(project, body string) *scan.Set {
	return &scan.Set{Projects: []scan.Project{{
		Name: project, Documents: []scan.Document{{Key: fmt.Sprintf(`[%q,"doc"]`, project), Title: "Same title", Path: "doc.md", Body: body}},
	}}}
}

func sampleNode(project string) graphstore.Node {
	return graphstore.Node{
		Ref:    graphstore.Ref{Type: "document", Key: [2]string{project, "doc"}},
		Fields: json.RawMessage(`{"path":"doc.md","title":"Same title"}`),
	}
}

func await[T any](t *testing.T, channel <-chan T) T {
	t.Helper()
	select {
	case value := <-channel:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for sync fixture")
		var zero T
		return zero
	}
}
