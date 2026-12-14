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
	"runtime"
	"slices"
	"strings"
	"sync"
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
		client := newSyncClient(t)
		s := attachStore(t, client, openStore(t), projects, scan.Load)

		for _, endpoint := range []string{"/api/sync", "/api/refresh"} {
			require.Equal(t, http.StatusUnauthorized, client.post(endpoint, []byte(`{"format":2}`), false).Code)
		}
		require.Equal(t, http.StatusBadRequest, client.post("/api/sync", []byte(`{"format":2,"position"`), true).Code)
		require.Equal(t, http.StatusBadRequest, client.post("/api/sync", append(jsonBytes(t, syncRequest{Format: copySyncFormat}), " {}"...), true).Code)
		ready := client.sync(t, "", http.StatusServiceUnavailable)
		require.JSONEq(t, `{"error":"not_ready"}`, ready.Body.String())

		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		initial := client.full(t, "")
		require.Equal(t, trussSource, initial.Source)
		require.Len(t, initial.Projects, 2)
		require.NotNil(t, initial.FailedProjects)
		require.Empty(t, initial.FailedProjects)
		require.Len(t, initial.Content, 7)
		require.Len(t, initial.Assets, 1)
		require.Equal(t, "docs/img/p.png", initial.Assets[0].Path)
		require.Equal(t, []string{"docs/feat.md"}, initial.Assets[0].Documents)
		require.Contains(t, initial.BodyFor("a", "FEAT-1"), "# A Feature")
		nodes, links := wireRefs(t, initial.Items)
		require.Len(t, nodes, len(initial.Content))
		for _, link := range links {
			require.True(t, slices.Contains(nodes, link.Source), "missing source: %v", link.Source)
			require.True(t, slices.Contains(nodes, link.Target), "missing target: %v", link.Target)
			if link.Source == [2]string{"a", "FEAT-1"} && link.Target == [2]string{"b", "SD-1"} {
				require.JSONEq(t, `{"origin":"links","kind":"informed_by"}`, link.Payload)
			}
		}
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

		// The missing root retains b's last copy. A new document in the healthy
		// project publishes normally beside them, referencing b across projects.
		rename(t, filepath.Join(projects[1].Path, "docs"), filepath.Join(root, "b-disappeared"))
		require.NoError(t, os.WriteFile(filepath.Join(projects[0].Path, "docs", "new.md"),
			[]byte("---\nddx: {id: new, depends_on: ['b:FEAT-1']}\n---\n# New\n"), 0o644))
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		partial := client.full(t, initial.Position)
		require.NotEqual(t, initial.Position, partial.Position)
		require.Equal(t, initial.Projects[1], partial.Projects[1])
		require.Equal(t, initial.BodyFor("b", "FEAT-1"), partial.BodyFor("b", "FEAT-1"))
		require.Equal(t, "# New\n", partial.BodyFor("a", "new"))
		reason := "no readable document root: \"docs\": document root does not exist"
		require.Equal(t, []failedProjectRecord{{Name: "b", Reason: reason}}, partial.FailedProjects)
		require.Contains(t, partial.Issues, issueRecord{
			Project: "b", Path: ".", Kind: "project_scan_error", Message: reason,
		})
		client.current(t, partial.Position)

		// An entirely empty project list is publishable: the library empties
		// while the catalog keeps its project metadata.
		emptyClient := newSyncClient(t)
		emptySync := attachStore(t, emptyClient, openStore(t), projects, func(context.Context, []scan.Config) (*scan.Set, error) {
			return &scan.Set{Projects: []scan.Project{{Name: "a"}, {Name: "b"}}}, nil
		})
		require.NoError(t, emptySync.Refresh(t.Context()))
		empty := emptyClient.full(t, "")
		require.Equal(t, trussSource, empty.Source)
		require.Len(t, empty.Projects, 2)
		require.Empty(t, empty.Content)
		require.Zero(t, empty.Items)
		require.NotEmpty(t, empty.Position)

		// A new run has no in-memory copy of b. Its full response names b
		// explicitly so the browser can keep its previous copy.
		restarted := newSyncClient(t)
		NewSync(restarted.server, openStore(t), projects, nil)
		require.Equal(t, http.StatusNoContent, restarted.post("/api/refresh", nil, true).Code)
		afterRestart := restarted.full(t, partial.Position)
		require.True(t, afterRestart.Reset)
		require.Len(t, afterRestart.Projects, 1)
		require.Equal(t, "a", afterRestart.Projects[0].Name)
		require.Equal(t, "# New\n", afterRestart.BodyFor("a", "new"))
		require.Equal(t, partial.FailedProjects, afterRestart.FailedProjects)

		// If every root fails, keep the last published graph and cursor.
		rename(t, filepath.Join(projects[0].Path, "docs"), filepath.Join(root, "a-disappeared"))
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

	t.Run("text-only changes invalidate the generation", func(t *testing.T) {
		client := newSyncClient(t)
		body := "# Original body"
		s := attachStore(t, client, openStore(t), nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return sampleScan("sample", body), nil
		})
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		initial := client.full(t, "")
		client.current(t, initial.Position)

		body = "# New body"
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		updated := client.full(t, initial.Position)
		require.True(t, updated.Reset)
		require.NotEqual(t, initial.Position, updated.Position)
		initialNodes, _ := wireRefs(t, initial.Items)
		updatedNodes, _ := wireRefs(t, updated.Items)
		require.ElementsMatch(t, initialNodes, updatedNodes)
		require.Equal(t, body, updated.BodyFor("sample", "doc"))
		client.current(t, updated.Position)
		require.Equal(t, uint64(2), s.generation)
	})

	t.Run("store ready fence and restart", func(t *testing.T) {
		client := newSyncClient(t)
		store := openStore(t)
		s := attachStore(t, client, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return sampleScan("sample", "# Body"), nil
		})
		// This store would return records, but this run has published no local view.
		ready := client.sync(t, "", http.StatusServiceUnavailable)
		require.JSONEq(t, `{"error":"not_ready"}`, ready.Body.String())
		require.NoError(t, s.Refresh(t.Context()))
		old := client.full(t, "")
		require.Equal(t, trussSource, old.Source)
		require.Len(t, old.Content, 1)

		restarted := newSyncClient(t)
		second := attachStore(t, restarted, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return sampleScan("sample", "# Body"), nil
		})
		require.NoError(t, second.Refresh(t.Context()))
		answer := restarted.full(t, old.Position)
		require.True(t, answer.Reset)
		require.NotEqual(t, old.Position, answer.Position)
		oldNodes, _ := wireRefs(t, old.Items)
		answerNodes, _ := wireRefs(t, answer.Items)
		require.ElementsMatch(t, oldNodes, answerNodes)
	})

	t.Run("discard partial store results", func(t *testing.T) {
		client := newSyncClient(t)
		fixture := &faultStore{ManagedStore: openStore(t)}
		_ = attachStore(t, client, fixture, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return sampleScan("sample", "# Body"), nil
		})
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		fixture.mode = "not ready"
		notReady := client.sync(t, "", http.StatusServiceUnavailable)
		require.JSONEq(t, `{"error":"not_ready"}`, notReady.Body.String())

		fixture.mode = ""
		initial := client.full(t, "")
		// Every failed read discards any items already delivered and reports
		// one error per request; the store itself is untouched.
		fixture.mode = "broken"
		failed := client.sync(t, "", http.StatusInternalServerError)
		require.JSONEq(t, `{"error":"store"}`, failed.Body.String())
		fixture.mode = ""
		retried := client.full(t, "")
		require.Equal(t, initial, retried)
		client.current(t, initial.Position)
	})

	t.Run("publication during a read", func(t *testing.T) {
		client := newSyncClient(t)
		scanAgain := make(chan struct{})
		reading := make(chan struct{})
		gate := make(chan struct{})
		fixture := &faultStore{ManagedStore: openStore(t), gate: gate, started: reading}
		t.Cleanup(fixture.release)
		var mu sync.Mutex
		scans := 0
		s := attachStore(t, client, fixture, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			mu.Lock()
			scans++
			now := scans == 2
			mu.Unlock()
			if now {
				close(scanAgain)
				return sampleScan("new", "# New"), nil
			}
			return sampleScan("old", "# Old"), nil
		})
		require.NoError(t, s.Refresh(t.Context()))
		readAnswer := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			readAnswer <- client.post("/api/sync", jsonBytes(t, syncRequest{Format: copySyncFormat}), true)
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

		fixture.release()
		previous := parseCopy(t, await(t, readAnswer))
		require.True(t, previous.Reset)
		require.Equal(t, "# Old", previous.BodyFor("old", "doc"))
		require.NoError(t, await(t, refreshed))
		current := client.full(t, previous.Position)
		require.True(t, current.Reset)
		require.Equal(t, "# New", current.BodyFor("new", "doc"))
	})

	t.Run("a failed scan keeps its scope in Truss but leaves it out of the copy", func(t *testing.T) {
		both := &scan.Set{Projects: []scan.Project{
			{Name: "a", Documents: []scan.Document{{Key: `["a","A"]`, Title: "A", Path: "a.md", Body: "# A"}}},
			{Name: "b", Documents: []scan.Document{{Key: `["b","B"]`, Title: "B", Path: "b.md", Body: "# B",
				Links: []scan.Link{{Key: `["a","A"]`, Origin: "links", Kind: "informed_by", State: "resolved"}}}}},
		}}
		client := newSyncClient(t)
		store := openStore(t)
		attachStore(t, client, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return both, nil
		})
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		initial := client.full(t, "")
		nodes, _ := wireRefs(t, initial.Items)
		require.ElementsMatch(t, [][2]string{{"a", "A"}, {"b", "B"}}, nodes)

		// A restarted run holds no prior scan to retain: b's root fails and
		// only a is scanned. b's stored scope survives the refresh, but the
		// answer must not carry b's records again: they would collide with the
		// copy a browser already holds and would list documents the header
		// carries no content for.
		restarted := newSyncClient(t)
		second := attachStore(t, restarted, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return &scan.Set{
				Projects: []scan.Project{both.Projects[0]},
				Failures: []scan.ProjectFailure{{Name: "b", Err: errors.New("missing root")}},
			}, nil
		})
		refreshed := restarted.post("/api/refresh", nil, true)
		require.Equal(t, http.StatusNoContent, refreshed.Code, refreshed.Body.String())
		after := restarted.full(t, initial.Position)
		require.True(t, after.Reset)
		require.Len(t, after.Projects, 1)
		require.Equal(t, "a", after.Projects[0].Name)
		require.Equal(t, "# A", after.BodyFor("a", "A"))
		require.Equal(t, []failedProjectRecord{{Name: "b", Reason: "missing root"}}, after.FailedProjects)
		nodesAfter, linksAfter := wireRefs(t, after.Items)
		require.Equal(t, [][2]string{{"a", "A"}}, nodesAfter)
		require.Empty(t, after.BodyFor("b", "B"))
		// b's records stay out of the answer, including the link b owns back
		// into a; a browser holding b keeps its saved copy of all of them.
		require.Empty(t, linksAfter)
		// The restarted run published exactly once; its own count starts over.
		require.Equal(t, uint64(1), second.generation)

		// The retained scope is still in Truss: the store itself streams b's
		// records back until the project is dropped from the configuration.
		stored := map[string]bool{}
		_, err := store.CopyChanges(t.Context(), "", func(raw json.RawMessage) error {
			name, ok := itemProject(raw)
			require.True(t, ok, "undecoded copy item %s", raw)
			stored[name] = true
			return nil
		})
		require.NoError(t, err)
		require.True(t, stored["a"])
		require.True(t, stored["b"], "the retained project's records must stay in Truss")

		// Dropping b from the configuration removes its scope for real.
		dropped := newSyncClient(t)
		attachStore(t, dropped, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return &scan.Set{Projects: []scan.Project{both.Projects[0]}}, nil
		})
		require.Equal(t, http.StatusNoContent, dropped.post("/api/refresh", nil, true).Code)
		final := dropped.full(t, "")
		nodesFinal, linksFinal := wireRefs(t, final.Items)
		require.Equal(t, [][2]string{{"a", "A"}}, nodesFinal)
		require.Empty(t, linksFinal) // b's scope, with its link, is gone
		require.Empty(t, final.FailedProjects)
	})

	t.Run("a retained failure after a restart does not swallow healthy changes", func(t *testing.T) {
		both := &scan.Set{Projects: []scan.Project{
			{Name: "a", Documents: []scan.Document{
				{Key: `["a","one"]`, Title: "One", Path: "a/one.md", Body: "# One"},
				{Key: `["a","two"]`, Title: "Two", Path: "a/two.md", Body: "# Two"},
				{Key: `["a","gone"]`, Title: "Gone", Path: "a/gone.md", Body: "# Gone"},
			}},
			{Name: "b", Documents: []scan.Document{
				{Key: `["b","bee"]`, Title: "Bee", Path: "b/bee.md", Body: "# Bee"},
			}},
		}}
		client := newSyncClient(t)
		store := openStore(t)
		attachStore(t, client, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return both, nil
		})
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		initial := client.full(t, "")

		// A restarted run holds no prior scan: b's root fails again, and a
		// changed since the last publication — one is retitled, two keeps its id
		// but moves path, three is new, and gone was deleted.
		restarted := newSyncClient(t)
		attachStore(t, restarted, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return &scan.Set{
				Projects: []scan.Project{{Name: "a", Documents: []scan.Document{
					{Key: `["a","one"]`, Title: "One renamed", Path: "a/one.md", Body: "# One renamed"},
					{Key: `["a","two"]`, Title: "Two", Path: "a/TWO.md", Body: "# Two"},
					{Key: `["a","three"]`, Title: "Three", Path: "a/three.md", Body: "# Three"},
				}}},
				Failures: []scan.ProjectFailure{{Name: "b", Err: errors.New("missing root")}},
			}, nil
		})
		require.Equal(t, http.StatusNoContent, restarted.post("/api/refresh", nil, true).Code)

		// The fresh answer carries a's new state and still leaves b out...
		after := restarted.full(t, initial.Position)
		nodesAfter, _ := wireRefs(t, after.Items)
		require.ElementsMatch(t, [][2]string{{"a", "one"}, {"a", "two"}, {"a", "three"}}, nodesAfter)

		// ...and Truss itself holds it: the retained scope stayed, while a's
		// retitle, rename, addition and deletion all reached the store. Skipping
		// the write because b was retained would strand every healthy change.
		type record struct{ title, path string }
		stored := map[string]record{}
		_, err := store.CopyChanges(t.Context(), "", func(raw json.RawMessage) error {
			var envelope map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(raw, &envelope))
			for kind, part := range envelope {
				var item struct {
					Key    []cell          `json:"key"`
					Values map[string]cell `json:"values"`
				}
				require.NoError(t, json.Unmarshal(part, &item))
				require.GreaterOrEqual(t, len(item.Key), 1)
				name := item.Key[0].Text
				switch kind {
				case "node":
					require.Len(t, item.Key, 2)
					var payload struct {
						Title string `json:"title"`
						Path  string `json:"path"`
					}
					require.NoError(t, json.Unmarshal([]byte(item.Values["payload"].Text), &payload))
					stored[name+"/"+item.Key[1].Text] = record{title: payload.Title, path: payload.Path}
				case "deletedNode":
					require.Len(t, item.Key, 2)
					delete(stored, name+"/"+item.Key[1].Text)
				default:
					t.Fatalf("unexpected copy item kind %q", kind)
				}
			}
			return nil
		})
		require.NoError(t, err)
		require.Equal(t, record{title: "Bee", path: "b/bee.md"}, stored["b/bee"], "the retained project's records must stay in Truss")
		require.Equal(t, record{title: "One renamed", path: "a/one.md"}, stored["a/one"], "the retitle must reach Truss")
		require.Equal(t, record{title: "Two", path: "a/TWO.md"}, stored["a/two"], "the rename must reach Truss")
		require.Equal(t, record{title: "Three", path: "a/three.md"}, stored["a/three"], "the added document must reach Truss")
		require.NotContains(t, stored, "a/gone", "the deleted document must leave Truss")
	})

	t.Run("a retained failure's link to a deleted document drops instead of failing the write", func(t *testing.T) {
		both := &scan.Set{Projects: []scan.Project{
			{Name: "a", Documents: []scan.Document{
				{Key: `["a","one"]`, Title: "One", Path: "a/one.md", Body: "# One"},
				{Key: `["a","gone"]`, Title: "Gone", Path: "a/gone.md", Body: "# Gone"},
			}},
			{Name: "b", Documents: []scan.Document{
				{Key: `["b","bee"]`, Title: "Bee", Path: "b/bee.md", Body: "# Bee",
					Links: []scan.Link{{Key: `["a","gone"]`, Origin: "links", Kind: "informed_by", State: "resolved"}}},
			}},
		}}
		client := newSyncClient(t)
		store := openStore(t)
		attachStore(t, client, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return both, nil
		})
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		initial := client.full(t, "")
		_, linksInit := wireRefs(t, initial.Items)
		require.Len(t, linksInit, 1, "b's link to a/gone exists before the deletion")
		require.Equal(t, [2]string{"b", "bee"}, linksInit[0].Source)
		require.Equal(t, [2]string{"a", "gone"}, linksInit[0].Target)

		// A restarted run holds no prior scan: b fails again while a deletes
		// gone — the very document b's stored link points at. Restoring b's
		// records must drop only that dangling link; resubmitting it would fail
		// the whole Replace with missing_end and strand a's deletion until b
		// scans again.
		restarted := newSyncClient(t)
		attachStore(t, restarted, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return &scan.Set{
				Projects: []scan.Project{{Name: "a", Documents: []scan.Document{
					{Key: `["a","one"]`, Title: "One", Path: "a/one.md", Body: "# One"},
				}}},
				Failures: []scan.ProjectFailure{{Name: "b", Err: errors.New("missing root")}},
			}, nil
		})
		refreshed := restarted.post("/api/refresh", nil, true)
		require.Equal(t, http.StatusNoContent, refreshed.Code, refreshed.Body.String())

		after := restarted.full(t, initial.Position)
		nodesAfter, linksAfter := wireRefs(t, after.Items)
		require.ElementsMatch(t, [][2]string{{"a", "one"}}, nodesAfter)
		require.Empty(t, linksAfter, "the retained project stays out of the answer entirely")

		// Truss itself published a's deletion and kept b's documents; the stale
		// edge is simply gone from the live set, and b's scope otherwise intact.
		liveNodes := map[string]bool{}
		liveLinks := map[string]bool{}
		_, err := store.CopyChanges(t.Context(), "", func(raw json.RawMessage) error {
			var envelope map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(raw, &envelope))
			for kind, part := range envelope {
				var item struct {
					Key []cell `json:"key"`
				}
				require.NoError(t, json.Unmarshal(part, &item))
				switch kind {
				case "node":
					require.Len(t, item.Key, 2)
					liveNodes[item.Key[0].Text+"/"+item.Key[1].Text] = true
				case "link":
					require.Len(t, item.Key, 1)
					liveLinks[item.Key[0].Text] = true
				default:
					t.Fatalf("unexpected copy item kind %q", kind)
				}
			}
			return nil
		})
		require.NoError(t, err)
		require.True(t, liveNodes["a/one"], "a's surviving document is in Truss")
		require.False(t, liveNodes["a/gone"], "a's deletion reaches Truss")
		require.True(t, liveNodes["b/bee"], "the retained project's documents stay in Truss")
		require.Empty(t, liveLinks, "only the dangling link leaves the library")
	})

	t.Run("an unchanged refresh writes nothing and answers short", func(t *testing.T) {
		client := newSyncClient(t)
		fixture := &faultStore{ManagedStore: openStore(t)}
		body := "# Body"
		s := attachStore(t, client, fixture, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return sampleScan("sample", body), nil
		})
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		published := client.full(t, "")
		require.Equal(t, uint64(1), s.generation)
		require.Equal(t, 1, fixture.replaceCalls)

		// Identical files scan to the identical view even though the scan reruns
		// and its timestamp differs: the second refresh must not write to Truss
		// nor start a new generation.
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		require.Equal(t, 1, fixture.replaceCalls, "an unchanged refresh wrote to the store")
		require.Equal(t, uint64(1), s.generation)

		// Browsers keep their cursors: syncing with the published position
		// answers the stored position and zero items — no copy header, no resend.
		client.current(t, published.Position)
		lines := strings.Split(strings.TrimSpace(client.sync(t, published.Position, http.StatusOK).Body.String()), "\n")
		require.Len(t, lines, 1, "an unchanged sync must not carry a reset header")
		require.JSONEq(t, fmt.Sprintf(`{"position":%q,"items":0}`, published.Position), lines[0])

		// A changed document publishes normally again.
		body = "# Changed"
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		require.Equal(t, 2, fixture.replaceCalls)
		require.Equal(t, uint64(2), s.generation)
		updated := client.full(t, "")
		require.True(t, updated.Reset)
		require.Equal(t, "# Changed", updated.BodyFor("sample", "doc"))
	})

	t.Run("a failing replace keeps the last published view", func(t *testing.T) {
		client := newSyncClient(t)
		fixture := &faultStore{ManagedStore: openStore(t)}
		body := "# Body"
		s := attachStore(t, client, fixture, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return sampleScan("sample", body), nil
		})
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		published := client.full(t, "")
		require.Equal(t, uint64(1), s.generation)

		// An unchanged refresh would skip the store entirely, so change the body:
		// the next refresh attempts a real write, and the broken store refuses it.
		body = "# Changed while the store is broken"
		fixture.mode = "replace broken"
		failed := client.post("/api/refresh", nil, true)
		require.Equal(t, http.StatusInternalServerError, failed.Code)
		var scanFailure syncError
		require.NoError(t, json.Unmarshal(failed.Body.Bytes(), &scanFailure))
		require.Equal(t, "scan", scanFailure.Error)
		require.NotEmpty(t, scanFailure.Message)

		// The failure leaves the last published view, its cursor and the
		// generation untouched; the next refresh publishes normally.
		require.Equal(t, published, client.full(t, ""))
		require.Equal(t, uint64(1), s.generation)
		client.current(t, published.Position)
		fixture.mode = ""
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
		require.Equal(t, uint64(2), s.generation)
	})
}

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

// openStore creates a real Truss-backed store under a throwaway directory.
func openStore(t *testing.T) graphstore.ManagedStore {
	t.Helper()
	skipUnlessTrussHost(t)
	root := t.TempDir()
	store, err := graphstore.OpenTruss(t.Context(), filepath.Join(root, "store"), filepath.Join(root, "cache"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store
}

func attachStore(t *testing.T, client syncTestClient, store graphstore.ManagedStore, projects []scan.Config, load func(context.Context, []scan.Config) (*scan.Set, error)) *Sync {
	t.Helper()
	return newSync(client.server, store, projects, load, nil)
}

// faultStore injects failures into an otherwise real Truss store.
type faultStore struct {
	graphstore.ManagedStore
	mode         string
	replaceCalls int
	gate         chan struct{}
	started      chan struct{}
	announced    sync.Once
	released     sync.Once
}

func (s *faultStore) Replace(ctx context.Context, projects []graphstore.Project, retain []string) error {
	s.replaceCalls++
	if s.mode == "replace broken" {
		return errors.New("replace failed")
	}
	return s.ManagedStore.Replace(ctx, projects, retain)
}

func (s *faultStore) CopyChanges(ctx context.Context, after graphstore.Position, each func(json.RawMessage) error) (graphstore.Position, error) {
	switch s.mode {
	case "not ready":
		return "", graphstore.ErrNotReady
	case "broken":
		if err := each(json.RawMessage(`{"broken":true}`)); err != nil {
			return "", err
		}
		return "", errors.New("partial store failure")
	}
	if s.gate != nil {
		s.announced.Do(func() { close(s.started) })
		<-s.gate
	}
	return s.ManagedStore.CopyChanges(ctx, after, each)
}

func (s *faultStore) release() {
	s.released.Do(func() { close(s.gate) })
}

type syncTestClient struct {
	server *Server
	host   string
	origin string
	token  string
}

func newSyncClient(t *testing.T) syncTestClient {
	t.Helper()
	server, link, launch := browserForTest(t, nil)
	return syncTestClient{server: server, host: link.Host, origin: link.String(), token: signIn(t, server, link, launch)}
}

func (c syncTestClient) post(path string, body []byte, authenticated bool) *httptest.ResponseRecorder {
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

func (c syncTestClient) sync(t *testing.T, position string, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := c.post("/api/sync", jsonBytes(t, syncRequest{Format: copySyncFormat, Position: position}), true)
	require.Equal(t, status, r.Code, r.Body.String())
	require.Equal(t, "no-store", r.Header().Get("Cache-Control"))
	return r
}

func (c syncTestClient) full(t *testing.T, position string) copyReply {
	t.Helper()
	return readFull(t, c.sync(t, position, http.StatusOK))
}

func (c syncTestClient) current(t *testing.T, position string) {
	t.Helper()
	got := c.sync(t, position, http.StatusOK)
	reply := parseCopy(t, got)
	require.False(t, reply.Reset)
	require.Equal(t, position, reply.Position)
	require.Zero(t, reply.Items)
}

func readFull(t *testing.T, r *httptest.ResponseRecorder) copyReply {
	t.Helper()
	reply := parseCopy(t, r)
	require.True(t, reply.Reset, "expected a complete answer")
	require.NotEmpty(t, reply.Position)
	return reply
}

// copyReply is one parsed /api/sync answer: the header record, the item lines
// between, and the trailing position record.
type copyReply struct {
	localRecords
	Reset    bool              `json:"reset"`
	Source   string            `json:"source"`
	Position string            `json:"position"`
	Items    []json.RawMessage `json:"-"`
}

func parseCopy(t *testing.T, response *httptest.ResponseRecorder) copyReply {
	t.Helper()
	lines := splitLines(response.Body.Bytes())
	require.NotEmpty(t, lines)
	var reply copyReply
	if bytes.HasPrefix(bytes.TrimSpace(lines[0]), []byte(`{"reset"`)) {
		require.NoError(t, json.Unmarshal(lines[0], &reply))
		lines = lines[1:]
	}
	require.NotEmpty(t, lines)
	for _, line := range lines[:len(lines)-1] {
		var item json.RawMessage
		require.NoError(t, json.Unmarshal(line, &item))
		reply.Items = append(reply.Items, item)
	}
	var tail struct {
		Position string `json:"position"`
		Items    int    `json:"items"`
	}
	require.NoError(t, json.Unmarshal(lines[len(lines)-1], &tail))
	require.Equal(t, len(reply.Items), tail.Items)
	reply.Position = tail.Position
	return reply
}

func splitLines(body []byte) [][]byte {
	body = bytes.TrimSuffix(body, []byte("\n"))
	if len(body) == 0 {
		return nil
	}
	return bytes.Split(body, []byte("\n"))
}

func (r copyReply) BodyFor(project, id string) string {
	for _, doc := range r.Content {
		if doc.Key == [2]string{project, id} {
			return doc.Body
		}
	}
	return ""
}

// wireRefs decodes the graph item lines into document keys and link endpoints.
func wireRefs(t *testing.T, items []json.RawMessage) ([][2]string, []wireLink) {
	t.Helper()
	var nodes [][2]string
	var links []wireLink
	for _, raw := range items {
		var envelope map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &envelope))
		for kind, part := range envelope {
			switch kind {
			case "node":
				var item struct {
					Key []struct {
						Text string `json:"text"`
					} `json:"key"`
				}
				require.NoError(t, json.Unmarshal(part, &item))
				require.Len(t, item.Key, 2)
				nodes = append(nodes, [2]string{item.Key[0].Text, item.Key[1].Text})
			case "link":
				var item struct {
					Source refCell         `json:"source"`
					Target refCell         `json:"target"`
					Values map[string]cell `json:"values"`
				}
				require.NoError(t, json.Unmarshal(part, &item))
				payload := ""
				if value, ok := item.Values["payload"]; ok {
					payload = value.Text
				}
				links = append(links, wireLink{
					Source:  [2]string{item.Source.Key[0].Text, item.Source.Key[1].Text},
					Target:  [2]string{item.Target.Key[0].Text, item.Target.Key[1].Text},
					Payload: payload,
				})
			default:
				t.Fatalf("unexpected graph item kind %q", kind)
			}
		}
	}
	return nodes, links
}

type refCell struct {
	Key []struct {
		Text string `json:"text"`
	} `json:"key"`
}

type cell struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type wireLink struct {
	Source  [2]string
	Target  [2]string
	Payload string
}

func jsonBytes(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return data
}

func rename(t *testing.T, from, to string) {
	t.Helper()
	require.NoError(t, os.Rename(from, to))
}

func sampleScan(project, body string) *scan.Set {
	return &scan.Set{Projects: []scan.Project{{
		Name: project, Documents: []scan.Document{{Key: fmt.Sprintf(`[%q,"doc"]`, project), Title: "Same title", Path: "doc.md", Body: body}},
	}}}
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
