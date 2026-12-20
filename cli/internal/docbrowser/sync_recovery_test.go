package docbrowser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
	"github.com/DocumentDrivenDX/truss/hosts/go"
	"github.com/stretchr/testify/require"
)

func TestSyncLateFailureAndSourceReversion(t *testing.T) {
	for _, tc := range []struct {
		name       string
		injectErr  error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "late refusal",
			injectErr:  errors.New("late ApplyBatch refusal"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "scan",
		},
		{
			name:       "late HTTP timeout",
			injectErr:  context.DeadlineExceeded,
			wantStatus: http.StatusGatewayTimeout,
			wantCode:   "timeout",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			skipUnlessTrussHost(t)
			client := newSyncClient(t)
			store := openStore(t)

			gen1 := &scan.Set{Projects: []scan.Project{
				{
					Name: "a",
					Documents: []scan.Document{
						{Key: `["a","A1"]`, Title: "A1 v1", Path: "a/A1.md", Body: "# A1 v1",
							Links: []scan.Link{{Key: `["a","A2"]`, Origin: "links", Kind: "relates", State: "resolved"}}},
						{Key: `["a","A2"]`, Title: "A2 v1", Path: "a/A2.md", Body: "# A2 v1",
							Links: []scan.Link{{Key: `["a","A3"]`, Origin: "links", Kind: "relates", State: "resolved"}}},
						{Key: `["a","A3"]`, Title: "A3 v1", Path: "a/A3.md", Body: "# A3 v1"},
						{Key: `["a","A4"]`, Title: "A4 v1", Path: "a/A4.md", Body: "# A4 v1"},
					},
				},
				{
					Name: "b",
					Documents: []scan.Document{
						{Key: `["b","B1"]`, Title: "B1 v1", Path: "b/B1.md", Body: "# B1 v1"},
						{Key: `["b","B2"]`, Title: "B2 v1", Path: "b/B2.md", Body: "# B2 v1"},
					},
				},
			}}
			gen2 := &scan.Set{Projects: []scan.Project{
				{
					Name: "a",
					Documents: []scan.Document{
						{Key: `["a","A1"]`, Title: "A1 v2", Path: "a/A1.md", Body: "# A1 v2",
							Links: []scan.Link{{Key: `["a","A2"]`, Origin: "links", Kind: "relates", State: "resolved"}}},
						{Key: `["a","A2"]`, Title: "A2 v1", Path: "a/A2.md", Body: "# A2 v1",
							Links: []scan.Link{{Key: `["a","A3"]`, Origin: "links", Kind: "relates", State: "resolved"}}},
						{Key: `["a","A3"]`, Title: "A3 v1", Path: "a/A3.md", Body: "# A3 v1"},
						{Key: `["a","A5"]`, Title: "A5 v2", Path: "a/A5.md", Body: "# A5 v2"},
						{Key: `["a","A6"]`, Title: "A6 v2", Path: "a/A6.md", Body: "# A6 v2"},
					},
				},
				{
					Name: "b",
					Documents: []scan.Document{
						{Key: `["b","B1"]`, Title: "B1 v2", Path: "b/B1.md", Body: "# B1 v2"},
						{Key: `["b","B2"]`, Title: "B2 v1", Path: "b/B2.md", Body: "# B2 v1"},
					},
				},
			}}

			current := gen1
			s := attachStore(t, client, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
				return current, nil
			})
			require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
			published := client.full(t, "")
			require.Equal(t, uint64(1), s.generation)

			current = gen2
			graphstore.SetTrussBatchControl(store, graphstore.TrussBatchControl{
				MaxOps: 2,
				OnBatch: func(call int, _ truss.Batch) error {
					if call == 2 {
						return tc.injectErr
					}
					return nil
				},
			})
			failed := client.post("/api/refresh", nil, true)
			require.Equal(t, tc.wantStatus, failed.Code, failed.Body.String())
			var syncErr syncError
			require.NoError(t, json.Unmarshal(failed.Body.Bytes(), &syncErr))
			require.Equal(t, tc.wantCode, syncErr.Error)
			require.Equal(t, uint64(1), s.generation)
			require.Equal(t, published, client.full(t, ""))
			client.current(t, published.Position)

			// Source reverts back to the exact published gen 1 fingerprint.
			// Refresh must still serve exact gen 1 with zero partial gen 2 leakage.
			current = gen1
			graphstore.SetTrussBatchControl(store, graphstore.TrussBatchControl{})
			require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
			require.Equal(t, published, client.full(t, ""))
			client.current(t, published.Position)
		})
	}
}

func TestSyncInterruptedRestartAndFailedScopeRetention(t *testing.T) {
	skipUnlessTrussHost(t)
	root := t.TempDir()
	storeDir := filepath.Join(root, "store")
	cacheDir := filepath.Join(root, "cache")

	store, err := graphstore.OpenTruss(t.Context(), storeDir, cacheDir)
	require.NoError(t, err)

	gen1 := &scan.Set{Projects: []scan.Project{
		{
			Name: "a",
			Documents: []scan.Document{
				{Key: `["a","A1"]`, Title: "A1 v1", Path: "a/A1.md", Body: "# A1 v1"},
				{Key: `["a","A2"]`, Title: "A2 v1", Path: "a/A2.md", Body: "# A2 v1"},
			},
		},
		{
			Name: "b",
			Documents: []scan.Document{
				{Key: `["b","B1"]`, Title: "B1 v1", Path: "b/B1.md", Body: "# B1 v1",
					Links: []scan.Link{{Key: `["b","B2"]`, Origin: "links", Kind: "relates", State: "resolved"}}},
				{Key: `["b","B2"]`, Title: "B2 v1", Path: "b/B2.md", Body: "# B2 v1"},
				{Key: `["b","B3"]`, Title: "B3 v1", Path: "b/B3.md", Body: "# B3 v1",
					Links: []scan.Link{{Key: `["a","A1"]`, Origin: "links", Kind: "relates", State: "resolved"}}},
				{Key: `["b","B4"]`, Title: "B4 v1", Path: "b/B4.md", Body: "# B4 v1"},
			},
		},
	}}
	gen2 := &scan.Set{Projects: []scan.Project{
		gen1.Projects[0],
		{
			Name: "b",
			Documents: []scan.Document{
				{Key: `["b","B1"]`, Title: "B1 v2", Path: "b/B1.md", Body: "# B1 v2"},
				{Key: `["b","B2"]`, Title: "B2 v1", Path: "b/B2.md", Body: "# B2 v1"},
				{Key: `["b","B5"]`, Title: "B5 v2", Path: "b/B5.md", Body: "# B5 v2",
					Links: []scan.Link{{Key: `["b","B6"]`, Origin: "links", Kind: "relates", State: "resolved"}}},
				{Key: `["b","B6"]`, Title: "B6 v2", Path: "b/B6.md", Body: "# B6 v2"},
			},
		},
	}}

	client := newSyncClient(t)
	current := gen1
	attachStore(t, client, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
		return current, nil
	})
	require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)

	current = gen2
	graphstore.SetTrussBatchControl(store, graphstore.TrussBatchControl{
		MaxOps: 2,
		OnBatch: func(call int, _ truss.Batch) error {
			if call == 2 {
				return errors.New("interrupted during b update")
			}
			return nil
		},
	})
	require.Equal(t, http.StatusInternalServerError, client.post("/api/refresh", nil, true).Code)
	require.NoError(t, store.Close())

	// Restart on the same store directory. Project a updates while b fails to scan.
	restartedStore, err := graphstore.OpenTruss(t.Context(), storeDir, cacheDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, restartedStore.Close()) })
	restartedClient := newSyncClient(t)
	attachStore(t, restartedClient, restartedStore, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
		return &scan.Set{
			Projects: []scan.Project{{
				Name: "a",
				Documents: []scan.Document{
					{Key: `["a","A1"]`, Title: "A1 v1", Path: "a/A1.md", Body: "# A1 v1"},
					{Key: `["a","A2"]`, Title: "A2 v2", Path: "a/A2.md", Body: "# A2 v2"},
				},
			}},
			Failures: []scan.ProjectFailure{{Name: "b", Err: errors.New("missing root")}},
		}, nil
	})
	require.Equal(t, http.StatusNoContent, restartedClient.post("/api/refresh", nil, true).Code)
	after := restartedClient.full(t, "")
	require.Equal(t, []failedProjectRecord{{Name: "b", Reason: "missing root"}}, after.FailedProjects)
	require.Equal(t, "# A2 v2", after.BodyFor("a", "A2"))

	// Project b in the store must retain its exact complete gen 1 scope.
	var storedNodes []string
	var storedLinks []string
	var rawLines []string
	_, err = restartedStore.CopyChanges(t.Context(), "", func(raw json.RawMessage) error {
		rawLines = append(rawLines, string(raw))
		var env map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &env))
		if body, ok := env["node"]; ok {
			var item struct {
				Key []cell `json:"key"`
			}
			require.NoError(t, json.Unmarshal(body, &item))
			storedNodes = append(storedNodes, item.Key[0].Text+"/"+item.Key[1].Text)
		} else if body, ok := env["link"]; ok {
			var item struct {
				Source refCell `json:"source"`
				Target refCell `json:"target"`
			}
			require.NoError(t, json.Unmarshal(body, &item))
			storedLinks = append(storedLinks,
				item.Source.Key[0].Text+"/"+item.Source.Key[1].Text+"->"+
					item.Target.Key[0].Text+"/"+item.Target.Key[1].Text)
		}
		return nil
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"a/A1", "a/A2", "b/B1", "b/B2", "b/B3", "b/B4"}, storedNodes)
	require.ElementsMatch(t, []string{"b/B1->b/B2", "b/B3->a/A1"}, storedLinks)
	joined := strings.Join(rawLines, "\n")
	require.Contains(t, joined, "B1 v1")
	require.NotContains(t, joined, "B1 v2")
	require.NotContains(t, joined, "B5 v2")
	require.NotContains(t, joined, "B6 v2")
}

func TestSyncHTTPLockWaitHonorsContext(t *testing.T) {
	t.Run("sync behind blocked refresh", func(t *testing.T) {
		client := newSyncClient(t)
		replaceStarted := make(chan struct{})
		releaseReplace := make(chan struct{})
		fixture := &blockingStore{
			ManagedStore:   openStore(t),
			replaceStarted: replaceStarted,
			releaseReplace: releaseReplace,
		}
		body := "# v1"
		s := attachStore(t, client, fixture, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return sampleScan("sample", body), nil
		})
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)

		body = "# v2"
		fixture.blockReplace = true
		refreshDone := make(chan error, 1)
		go func() { refreshDone <- s.Refresh(t.Context()) }()
		await(t, replaceStarted)

		// Deadline expiration while waiting for s.mu.RLock must return 504 timeout promptly.
		deadlineCtx, cancelDeadline := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancelDeadline()
		req := httptest.NewRequest(http.MethodPost, "/api/sync", bytes.NewReader(jsonBytes(t, syncRequest{Format: copySyncFormat}))).WithContext(deadlineCtx)
		req.Host = client.host
		req.Header.Set("Origin", client.origin)
		req.Header.Set("Authorization", "Bearer "+client.token)
		rec := httptest.NewRecorder()
		started := time.Now()
		client.server.Handler().ServeHTTP(rec, req)
		require.Equal(t, http.StatusGatewayTimeout, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"timeout"`)
		require.Less(t, time.Since(started), 2*time.Second)

		// Cancellation while waiting for s.mu.RLock must return promptly.
		canceledCtx, cancel := context.WithCancel(t.Context())
		canceledDone := make(chan error, 1)
		go func() {
			_, err := s.syncAnswerFor(canceledCtx, "")
			canceledDone <- err
		}()
		time.Sleep(30 * time.Millisecond)
		cancel()
		require.ErrorIs(t, await(t, canceledDone), context.Canceled)

		close(releaseReplace)
		require.NoError(t, await(t, refreshDone))
	})

	t.Run("refresh behind blocked sync", func(t *testing.T) {
		client := newSyncClient(t)
		readStarted := make(chan struct{})
		releaseRead := make(chan struct{})
		fixture := &blockingStore{
			ManagedStore: openStore(t),
			readStarted:  readStarted,
			releaseRead:  releaseRead,
		}
		body := "# v1"
		_ = attachStore(t, client, fixture, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return sampleScan("sample", body), nil
		})
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)

		fixture.blockRead = true
		syncDone := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			syncDone <- client.post("/api/sync", jsonBytes(t, syncRequest{Format: copySyncFormat}), true)
		}()
		await(t, readStarted)

		// Refresh waiting for s.mu.Lock must honor ctx deadline promptly.
		body = "# v2"
		deadlineCtx, cancelDeadline := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancelDeadline()
		req := httptest.NewRequest(http.MethodPost, "/api/refresh", bytes.NewReader(nil)).WithContext(deadlineCtx)
		req.Host = client.host
		req.Header.Set("Origin", client.origin)
		req.Header.Set("Authorization", "Bearer "+client.token)
		rec := httptest.NewRecorder()
		started := time.Now()
		client.server.Handler().ServeHTTP(rec, req)
		require.Equal(t, http.StatusGatewayTimeout, rec.Code, rec.Body.String())
		require.Less(t, time.Since(started), 2*time.Second)

		close(releaseRead)
		require.Equal(t, http.StatusOK, await(t, syncDone).Code)

		// refreshMu must have been released after timeout so the next refresh works.
		fixture.blockRead = false
		require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
	})
}

type blockingStore struct {
	graphstore.ManagedStore
	blockReplace   bool
	replaceStarted chan struct{}
	releaseReplace chan struct{}
	blockRead      bool
	readStarted    chan struct{}
	releaseRead    chan struct{}
}

func (s *blockingStore) Replace(ctx context.Context, projects []graphstore.Project, retain []string) error {
	if s.blockReplace {
		s.blockReplace = false
		close(s.replaceStarted)
		<-s.releaseReplace
	}
	return s.ManagedStore.Replace(ctx, projects, retain)
}

func (s *blockingStore) CopyChanges(ctx context.Context, after graphstore.Position, each func(json.RawMessage) error) (graphstore.Position, error) {
	if s.blockRead {
		s.blockRead = false
		close(s.readStarted)
		<-s.releaseRead
	}
	return s.ManagedStore.CopyChanges(ctx, after, each)
}

func TestSyncMultiBatchHTTPRefreshNonBlockingAndBudget(t *testing.T) {
	skipUnlessTrussHost(t)
	client := newSyncClient(t)
	store := openStore(t)

	gen1 := &scan.Set{Projects: []scan.Project{{
		Name: "a",
		Documents: []scan.Document{
			{Key: `["a","A1"]`, Title: "A1 v1", Path: "a/A1.md", Body: "# A1 v1"},
			{Key: `["a","A2"]`, Title: "A2 v1", Path: "a/A2.md", Body: "# A2 v1"},
			{Key: `["a","A3"]`, Title: "A3 v1", Path: "a/A3.md", Body: "# A3 v1"},
			{Key: `["a","A4"]`, Title: "A4 v1", Path: "a/A4.md", Body: "# A4 v1"},
		},
	}}}
	gen2 := &scan.Set{Projects: []scan.Project{{
		Name: "a",
		Documents: []scan.Document{
			{Key: `["a","A1"]`, Title: "A1 v2", Path: "a/A1.md", Body: "# A1 v2"},
			{Key: `["a","A2"]`, Title: "A2 v2", Path: "a/A2.md", Body: "# A2 v2"},
			{Key: `["a","A3"]`, Title: "A3 v2", Path: "a/A3.md", Body: "# A3 v2"},
			{Key: `["a","A4"]`, Title: "A4 v2", Path: "a/A4.md", Body: "# A4 v2"},
		},
	}}}

	current := gen1
	attachStore(t, client, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
		return current, nil
	})
	require.Equal(t, http.StatusNoContent, client.post("/api/refresh", nil, true).Code)
	published := client.full(t, "")

	current = gen2
	batch2Entered := make(chan struct{})
	releaseBatch2 := make(chan struct{})
	released := false
	release := func() {
		if !released {
			released = true
			close(releaseBatch2)
		}
	}
	t.Cleanup(release)

	graphstore.SetTrussBatchControl(store, graphstore.TrussBatchControl{
		MaxOps: 2,
		OnBatch: func(call int, _ truss.Batch) error {
			if call == 2 {
				close(batch2Entered)
				<-releaseBatch2
			}
			return nil
		},
	})

	refreshDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		refreshDone <- client.post("/api/refresh", nil, true)
	}()
	select {
	case <-batch2Entered:
	case <-time.After(30 * time.Second):
		t.Fatal("timed out waiting for batch 2 in slot-b staging")
	}

	// While multi-batch refresh stages in slot-b, /api/sync must still serve gen 1 promptly.
	started := time.Now()
	syncCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, "/api/sync", bytes.NewReader(jsonBytes(t, syncRequest{Format: copySyncFormat}))).WithContext(syncCtx)
	req.Host = client.host
	req.Header.Set("Origin", client.origin)
	req.Header.Set("Authorization", "Bearer "+client.token)
	rec := httptest.NewRecorder()
	client.server.Handler().ServeHTTP(rec, req)
	elapsed := time.Since(started)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Less(t, elapsed, 2*time.Second)
	mid := parseCopy(t, rec)
	require.Equal(t, published.Position, mid.Position)
	require.Equal(t, "# A1 v1", mid.BodyFor("a", "A1"))

	release()
	require.Equal(t, http.StatusNoContent, await(t, refreshDone).Code)
	after := client.full(t, "")
	require.Equal(t, "# A1 v2", after.BodyFor("a", "A1"))

	t.Run("refresh write budget scales with corpus size", func(t *testing.T) {
		require.Equal(t, operationTimeout, refreshWriteBudget(0))
		require.Equal(t, operationTimeout, refreshWriteBudget(1_800))
		require.GreaterOrEqual(t, refreshWriteBudget(27_500), 10*time.Minute)
		require.GreaterOrEqual(t, refreshWriteBudget(110_000), 35*time.Minute)
	})

	t.Run("shorter request deadline returns 504 promptly", func(t *testing.T) {
		current = gen1
		graphstore.SetTrussBatchControl(store, graphstore.TrussBatchControl{
			MaxOps: 2,
			OnBatch: func(call int, _ truss.Batch) error {
				if call == 2 {
					return context.DeadlineExceeded
				}
				return nil
			},
		})
		shortCtx, cancelShort := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancelShort()
		req := httptest.NewRequest(http.MethodPost, "/api/refresh", nil).WithContext(shortCtx)
		req.Host = client.host
		req.Header.Set("Origin", client.origin)
		req.Header.Set("Authorization", "Bearer "+client.token)
		rec := httptest.NewRecorder()
		client.server.Handler().ServeHTTP(rec, req)
		require.Equal(t, http.StatusGatewayTimeout, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"timeout"`)
		require.Equal(t, "# A1 v2", client.full(t, "").BodyFor("a", "A1"))
	})
}

func TestSyncRestartRetainedScopeIncludedInWriteBudget(t *testing.T) {
	skipUnlessTrussHost(t)

	budget := func(items int) time.Duration {
		if items < 50 {
			return 2 * time.Second
		}
		return 30 * time.Second
	}

	makeDocs := func(prefix string, count, linkCount int, ver string) []scan.Document {
		docs := make([]scan.Document, count)
		for i := range count {
			id := fmt.Sprintf("%s%02d", prefix, i+1)
			doc := scan.Document{
				ID:    id,
				Key:   fmt.Sprintf(`[%q,%q]`, strings.ToLower(prefix), id),
				Title: id + " " + ver,
				Path:  strings.ToLower(prefix) + "/" + id + ".md",
				Body:  "# " + id + " " + ver,
			}
			if i < linkCount {
				nextID := fmt.Sprintf("%s%02d", prefix, ((i+1)%count)+1)
				doc.Links = []scan.Link{{
					Key:    fmt.Sprintf(`[%q,%q]`, strings.ToLower(prefix), nextID),
					Origin: "links",
					Kind:   "relates",
					State:  "resolved",
				}}
			}
			docs[i] = doc
		}
		return docs
	}

	t.Run("retained scope expands write budget after restart", func(t *testing.T) {
		root := t.TempDir()
		storeDir := filepath.Join(root, "store")
		cacheDir := filepath.Join(root, "cache")

		store, err := graphstore.OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		seedClient := newSyncClient(t)
		attachStore(t, seedClient, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return &scan.Set{Projects: []scan.Project{
				{Name: "a", Documents: makeDocs("A", 2, 0, "v1")},
				{Name: "b", Documents: makeDocs("B", 60, 10, "v1")},
			}}, nil
		})
		require.Equal(t, http.StatusNoContent, seedClient.post("/api/refresh", nil, true).Code)
		require.NoError(t, store.Close())

		restartedStore, err := graphstore.OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, restartedStore.Close()) })
		restartedClient := newSyncClient(t)
		ver := "v2"
		s := attachStore(t, restartedClient, restartedStore, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return &scan.Set{
				Projects: []scan.Project{
					{Name: "a", Documents: makeDocs("A", 3, 0, ver)},
				},
				Failures: []scan.ProjectFailure{{Name: "b", Err: errors.New("offline root")}},
			}, nil
		})
		s.writeBudget = budget

		graphstore.SetTrussBatchControl(restartedStore, graphstore.TrussBatchControl{
			MaxOps: 2,
			OnBatch: func(call int, _ truss.Batch) error {
				if call == 2 {
					time.Sleep(2500 * time.Millisecond)
				}
				return nil
			},
		})
		resp := restartedClient.post("/api/refresh", nil, true)
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		require.Equal(t, int64(73), s.lastItemCount.Load())

		ver = "v3"
		resp2 := restartedClient.post("/api/refresh", nil, true)
		require.Equal(t, http.StatusNoContent, resp2.Code, resp2.Body.String())

		count := 0
		_, err = restartedStore.CopyChanges(t.Context(), "", func(json.RawMessage) error {
			count++
			return nil
		})
		require.NoError(t, err)
		require.Equal(t, 73, count)
	})

	t.Run("small corpus without large retained scope still times out", func(t *testing.T) {
		root := t.TempDir()
		storeDir := filepath.Join(root, "store")
		cacheDir := filepath.Join(root, "cache")

		store, err := graphstore.OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		seedClient := newSyncClient(t)
		attachStore(t, seedClient, store, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return &scan.Set{Projects: []scan.Project{
				{Name: "a", Documents: makeDocs("A", 2, 0, "v1")},
				{Name: "b", Documents: makeDocs("B", 2, 0, "v1")},
			}}, nil
		})
		require.Equal(t, http.StatusNoContent, seedClient.post("/api/refresh", nil, true).Code)
		require.NoError(t, store.Close())

		restartedStore, err := graphstore.OpenTruss(t.Context(), storeDir, cacheDir)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, restartedStore.Close()) })
		restartedClient := newSyncClient(t)
		s := attachStore(t, restartedClient, restartedStore, nil, func(context.Context, []scan.Config) (*scan.Set, error) {
			return &scan.Set{
				Projects: []scan.Project{
					{Name: "a", Documents: makeDocs("A", 3, 0, "v2")},
				},
				Failures: []scan.ProjectFailure{{Name: "b", Err: errors.New("offline root")}},
			}, nil
		})
		s.writeBudget = budget

		graphstore.SetTrussBatchControl(restartedStore, graphstore.TrussBatchControl{
			MaxOps: 2,
			OnBatch: func(call int, _ truss.Batch) error {
				if call == 2 {
					time.Sleep(2500 * time.Millisecond)
				}
				return nil
			},
		})
		resp := restartedClient.post("/api/refresh", nil, true)
		require.Equal(t, http.StatusGatewayTimeout, resp.Code, resp.Body.String())
		require.Contains(t, resp.Body.String(), `"timeout"`)
	})
}
