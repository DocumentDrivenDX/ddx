package docbrowser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
)

const copySyncFormat = 2

const operationTimeout = 45 * time.Second

var errRefreshBusy = errors.New("refresh already running")

// trussSource names the store every sync answer reports. There is no second
// store to fall back to; a failure surfaces as an error instead.
const trussSource = "truss 0.2.0"

// Sync publishes graph records and local data together for the browser API.
type Sync struct {
	store       graphstore.ManagedStore
	diagnostics io.Writer
	projects    []scan.Config
	load        func(context.Context, []scan.Config) (*scan.Set, error)
	writeBudget func(itemCount int) time.Duration
	run         string

	refreshMu     sync.Mutex
	lastScan      *scan.Set
	mu            rwLock
	generation    uint64
	lastItemCount atomic.Int64
	local         localRecords

	// published fingerprints the last successfully published view. A refresh
	// whose scan reproduces that exact view writes nothing and starts no new
	// generation, so browsers keep their cursors and answer short.
	published string
}

// NewSync registers the authenticated sync and refresh endpoints on server.
// The caller can publish the initial scan with Refresh.
func NewSync(server *Server, store graphstore.ManagedStore, projects []scan.Config, diagnostics io.Writer) *Sync {
	return newSync(server, store, projects, scan.Load, diagnostics)
}

// Close releases the graph store when this is its last owner.
func (s *Sync) Close() error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	_ = s.mu.Lock(context.Background())
	defer s.mu.Unlock()
	return s.store.Close()
}

func newSync(server *Server, store graphstore.ManagedStore, projects []scan.Config, load func(context.Context, []scan.Config) (*scan.Set, error), diagnostics io.Writer) *Sync {
	s := &Sync{store: store, projects: slices.Clone(projects), load: load, writeBudget: refreshWriteBudget, run: rand.Text(), diagnostics: diagnostics}
	server.HandleAPI("POST /api/sync", http.HandlerFunc(s.handleSync))
	server.HandleAPI("POST /api/refresh", http.HandlerFunc(s.handleRefresh))
	return s
}

func (s *Sync) budgetFor(itemCount int) time.Duration {
	if s.writeBudget != nil {
		return s.writeBudget(itemCount)
	}
	return refreshWriteBudget(itemCount)
}

// refreshWriteBudget scales the HTTP refresh write budget with corpus size so
// multi-batch full-corpus slot rebuilds finish while small refreshes remain
// bounded by operationTimeout.
func refreshWriteBudget(itemCount int) time.Duration {
	budget := time.Duration(itemCount) * 25 * time.Millisecond
	if budget < operationTimeout {
		return operationTimeout
	}
	return budget
}

func countProjectItems(projects []graphstore.Project) int {
	total := 0
	for _, p := range projects {
		total += len(p.Nodes) + len(p.Links)
	}
	return total
}

// Refresh scans the entire project list before replacing the published view.
func (s *Sync) Refresh(ctx context.Context) error {
	return s.refresh(ctx, false)
}

func (s *Sync) refresh(ctx context.Context, httpBounded bool) error {
	if !s.refreshMu.TryLock() {
		return errRefreshBusy
	}
	defer s.refreshMu.Unlock()
	prevItems := int(s.lastItemCount.Load())
	loadCtx := ctx
	cancelLoad := func() {}
	if httpBounded {
		loadCtx, cancelLoad = context.WithTimeout(ctx, s.budgetFor(prevItems))
	}
	set, err := s.load(loadCtx, s.projects)
	loadErr := loadCtx.Err()
	cancelLoad()
	if err != nil {
		if loadErr != nil {
			return loadErr
		}
		return err
	}
	set.RetainFailedProjects(s.lastScan)
	projects, local, err := scanRecords(set)
	if err != nil {
		return err
	}
	itemCount := countProjectItems(projects)
	var defaultDocs []string
	for _, project := range set.Projects {
		if project.DefaultDocs {
			defaultDocs = append(defaultDocs, project.Name)
		}
	}
	// Configured projects whose scan failed keep their stored scope: only
	// projects dropped from the configuration are ever removed from Truss.
	retain := make([]string, 0, len(set.Failures))
	for _, failure := range set.Failures {
		retain = append(retain, failure.Name)
	}
	retainLastScan := len(s.projects) > 1 || len(set.Projects) > 1 || len(set.Failures) > 0
	if !retainLastScan {
		// Single-project runs never need RetainFailedProjects; drop scan.Set
		// before writing to Truss so GC can reclaim document buffers early.
		set = nil
	}
	fingerprint := publishFingerprint(projects, retain, local)

	withLockTimeout := func() (context.Context, context.CancelFunc) {
		if httpBounded {
			return context.WithTimeout(ctx, operationTimeout)
		}
		return ctx, func() {}
	}
	withWriteTimeout := func(prevItems int) (context.Context, context.CancelFunc) {
		if httpBounded {
			return context.WithTimeout(ctx, s.budgetFor(max(itemCount, prevItems)))
		}
		return ctx, func() {}
	}

	publishMetadata := func(storedItems int) {
		if s.generation == 0 && s.diagnostics != nil {
			for _, name := range defaultDocs {
				fmt.Fprintf(s.diagnostics, "Using the docs/ folder for %s because no document roots are configured.\n", name)
			}
		}
		s.published = fingerprint
		s.lastScan = set
		s.local = local
		s.lastItemCount.Store(int64(storedItems))
		s.generation++
	}

	if staged, ok := s.store.(graphstore.StagedStore); ok {
		readCtx, cancelRead := withLockTimeout()
		if err := s.mu.RLock(readCtx); err != nil {
			cancelRead()
			return err
		}
		gen := s.generation
		published := s.published
		s.mu.RUnlock()
		cancelRead()

		if gen != 0 && fingerprint == published {
			lockCtx, cancelLock := withLockTimeout()
			if err := s.mu.Lock(lockCtx); err != nil {
				cancelLock()
				return err
			}
			s.lastScan = set
			s.local = local
			s.mu.Unlock()
			cancelLock()
			return nil
		}

		var budgetFn func(int) time.Duration
		if httpBounded {
			budgetFn = s.budgetFor
		}
		for attempt := 0; attempt < 2; attempt++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			prepared, err := staged.PrepareReplace(ctx, projects, retain, graphstore.PrepareOptions{
				ForceStage:  attempt > 0,
				MinItems:    prevItems,
				WriteBudget: budgetFn,
			})
			if err != nil {
				return err
			}
			lockCtx, cancelLock := withLockTimeout()
			if err := s.mu.Lock(lockCtx); err != nil {
				cancelLock()
				prepared.Discard()
				return err
			}
			commitErr := prepared.Commit(lockCtx)
			if commitErr == nil {
				publishMetadata(prepared.ItemCount())
			}
			s.mu.Unlock()
			lockErr := lockCtx.Err()
			cancelLock()
			prepared.Discard()
			if errors.Is(commitErr, graphstore.ErrRetryStaged) && attempt == 0 {
				continue
			}
			if commitErr != nil && lockErr != nil {
				return lockErr
			}
			if commitErr != nil && ctx.Err() != nil {
				return ctx.Err()
			}
			return commitErr
		}
		return graphstore.ErrRetryStaged
	}

	lockCtx, cancelLock := withLockTimeout()
	defer cancelLock()
	if err := s.mu.Lock(lockCtx); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if s.generation != 0 && fingerprint == s.published {
		// Nothing changed since the last publication: do not write to Truss and
		// do not start a new generation. The published view stays valid, every
		// browser cursor stays current, and the next sync answers unchanged
		// instead of re-sending the whole copy.
		s.lastScan = set
		s.local = local
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	writeCtx, cancelWrite := withWriteTimeout(prevItems)
	defer cancelWrite()
	if err := s.store.Replace(writeCtx, projects, retain); err != nil {
		if writeCtx.Err() != nil {
			return writeCtx.Err()
		}
		return err
	}
	publishMetadata(itemCount)
	return nil
}

type syncRequest struct {
	Format   int    `json:"format"`
	Position string `json:"position"`
}

type positionAnswer struct {
	Position string `json:"position"`
}

type syncError struct {
	Error   string `json:"error"`
	Format  int    `json:"format,omitempty"`
	Message string `json:"message,omitempty"`
}

func (s *Sync) handleSync(w http.ResponseWriter, r *http.Request) {
	var request syncRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&request); err != nil {
		writeRequestError(w, err)
		return
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		writeRequestError(w, err)
		return
	}
	if request.Format != copySyncFormat {
		writeSyncError(w, http.StatusConflict, syncError{Error: "format", Format: copySyncFormat})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), operationTimeout)
	defer cancel()
	answer, err := s.syncAnswerFor(ctx, request.Position)
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		writeSyncError(w, http.StatusGatewayTimeout, syncError{Error: "timeout", Message: "ddx took too long to sync documents. Try Refresh."})
	case errors.Is(err, graphstore.ErrNotReady):
		writeSyncError(w, http.StatusServiceUnavailable, syncError{Error: "not_ready"})
	case err != nil:
		writeSyncError(w, http.StatusInternalServerError, syncError{Error: "store"})
	default:
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write(answer)
	}
}

func (s *Sync) handleRefresh(w http.ResponseWriter, r *http.Request) {
	err := s.refresh(r.Context(), true)
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(r.Context().Err(), context.DeadlineExceeded):
		writeSyncError(w, http.StatusGatewayTimeout, syncError{Error: "timeout", Message: "ddx took too long to refresh the library. Try Refresh."})
	case errors.Is(err, errRefreshBusy):
		writeSyncError(w, http.StatusConflict, syncError{Error: "busy"})
	case err != nil:
		writeSyncError(w, http.StatusInternalServerError, syncError{Error: "scan", Message: err.Error()})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Sync) syncAnswerFor(ctx context.Context, position string) ([]byte, error) {
	if err := s.mu.RLock(ctx); err != nil {
		return nil, err
	}
	defer s.mu.RUnlock()
	return s.syncAnswerLocked(ctx, position)
}

func (s *Sync) syncAnswerLocked(ctx context.Context, position string) ([]byte, error) {
	if s.generation == 0 {
		return nil, graphstore.ErrNotReady
	}

	generation := strconv.FormatUint(s.generation, 10)
	after := storePosition(position, s.run, generation)
	result, err := s.readGraph(ctx, after)
	reset := after == ""
	// A cursor from an older generation or a store that start over always
	// answers with a full copy. Deltas are never sent for a stale cursor.
	if errors.Is(err, graphstore.ErrStartOver) || (err == nil && !reset && result.changed) {
		result, err = s.readGraph(ctx, "")
		reset = true
	}
	if err != nil {
		return nil, err
	}

	cursor := positionAnswer{Position: fmt.Sprintf("%s.%s.%s", s.run, generation, result.position)}
	return s.copyAnswer(cursor, reset, result.items)
}

func storePosition(position, run, generation string) graphstore.Position {
	pageRun, rest, ok := strings.Cut(position, ".")
	if !ok || pageRun != run {
		return ""
	}
	pageGeneration, cursor, ok := strings.Cut(rest, ".")
	if !ok || pageGeneration != generation {
		return ""
	}
	return graphstore.Position(cursor)
}

type graphChanges struct {
	position graphstore.Position
	changed  bool
	items    []json.RawMessage
}

func (s *Sync) readGraph(ctx context.Context, after graphstore.Position) (graphChanges, error) {
	result := graphChanges{}
	position, err := s.store.CopyChanges(ctx, after, func(item json.RawMessage) error {
		result.changed = true
		result.items = append(result.items, item)
		return nil
	})
	result.position = position
	return result, err
}

func writeRequestError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		status = http.StatusRequestEntityTooLarge
	}
	writeSyncError(w, status, syncError{Error: "request"})
}

func writeSyncError(w http.ResponseWriter, status int, payload syncError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
