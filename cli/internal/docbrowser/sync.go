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
	run         string

	refreshMu  sync.Mutex
	lastScan   *scan.Set
	mu         rwLock
	generation uint64
	local      localRecords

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
	_ = s.mu.Lock(context.Background())
	defer s.mu.Unlock()
	return s.store.Close()
}

func newSync(server *Server, store graphstore.ManagedStore, projects []scan.Config, load func(context.Context, []scan.Config) (*scan.Set, error), diagnostics io.Writer) *Sync {
	s := &Sync{store: store, projects: slices.Clone(projects), load: load, run: rand.Text(), diagnostics: diagnostics}
	server.HandleAPI("POST /api/sync", http.HandlerFunc(s.handleSync))
	server.HandleAPI("POST /api/refresh", http.HandlerFunc(s.handleRefresh))
	return s
}

// Refresh scans the entire project list before replacing the published view.
func (s *Sync) Refresh(ctx context.Context) error {
	if !s.refreshMu.TryLock() {
		return errRefreshBusy
	}
	defer s.refreshMu.Unlock()
	set, err := s.load(ctx, s.projects)
	if err != nil {
		return err
	}
	set.RetainFailedProjects(s.lastScan)
	projects, local, err := scanRecords(set)
	if err != nil {
		return err
	}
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

	if err := s.mu.Lock(ctx); err != nil {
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
	if err := s.store.Replace(ctx, projects, retain); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	if s.generation == 0 && s.diagnostics != nil {
		for _, name := range defaultDocs {
			fmt.Fprintf(s.diagnostics, "Using the docs/ folder for %s because no document roots are configured.\n", name)
		}
	}
	s.published = fingerprint
	s.lastScan = set
	s.local = local
	s.generation++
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
	ctx, cancel := context.WithTimeout(r.Context(), operationTimeout)
	defer cancel()
	err := s.Refresh(ctx)
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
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
