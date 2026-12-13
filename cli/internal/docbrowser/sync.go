package docbrowser

import (
	"bytes"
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

const syncFormat = 1
const copySyncFormat = 2

const operationTimeout = 45 * time.Second

var (
	errRefreshBusy = errors.New("refresh already running")
	errSyncFormat  = errors.New("this store requires sync format 2")
)

const trussSource = "truss 0.1.0-dev"
const fallbackSource = "ddx (Truss unavailable; using the in-memory store)"

// Sync publishes graph records and local data together for the browser API.
type Sync struct {
	store       graphstore.Store
	truss       graphstore.ManagedStore
	diagnostics io.Writer
	source      string
	projects    []scan.Config
	load        func(context.Context, []scan.Config) (*scan.Set, error)
	run         string

	refreshMu  sync.Mutex
	lastScan   *scan.Set
	mu         sync.RWMutex
	generation uint64
	local      localRecords
}

// NewSync registers the authenticated sync and refresh endpoints on server.
// The caller can publish the initial scan with Refresh.
func NewSync(server *Server, store graphstore.Store, projects []scan.Config) *Sync {
	return newSync(server, store, projects, scan.Load)
}

// NewSyncWithTruss owns store when it is available. Otherwise it starts with
// Memory and includes the startup reason in the full sync answer.
func NewSyncWithTruss(server *Server, store graphstore.ManagedStore, unavailable error, projects []scan.Config, diagnostics io.Writer) *Sync {
	s := NewSync(server, &graphstore.Memory{}, projects)
	s.diagnostics = diagnostics
	if store != nil {
		s.store, s.truss, s.source = store, store, trussSource
	} else if unavailable != nil {
		s.reportFallback(unavailable)
	}
	return s
}

// Close releases the Truss process when this is its last open store.
func (s *Sync) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.truss == nil {
		return nil
	}
	return s.truss.Close()
}

func newSync(server *Server, store graphstore.Store, projects []scan.Config, load func(context.Context, []scan.Config) (*scan.Set, error)) *Sync {
	s := &Sync{store: store, source: "ddx", projects: slices.Clone(projects), load: load, run: rand.Text()}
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
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	set, err := s.load(ctx, s.projects)
	if err != nil {
		return err
	}
	set.RetainFailedProjects(s.lastScan)
	projects, local, err := scanRecords(set)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	target, source := s.store, s.source
	if s.truss != nil {
		switch {
		case len(set.Projects) < len(s.projects) || !hasGraphNodes(projects):
			// There is no complete Truss replacement yet. Keep its scopes,
			// publish this scan with Memory, and retry Truss next refresh.
			target, source = &graphstore.Memory{}, "ddx"
		default:
			target, source = s.truss, trussSource
		}
	}
	if err := target.Replace(ctx, projects); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if target != s.truss {
			return err
		}
		if err := s.useMemory(ctx, projects, err); err != nil {
			return err
		}
	} else {
		s.store, s.source = target, source
	}
	if s.generation == 0 && s.diagnostics != nil {
		for _, project := range set.Projects {
			if project.DefaultDocs {
				fmt.Fprintf(s.diagnostics, "Using the docs/ folder for %s because no document roots are configured.\n", project.Name)
			}
		}
	}
	s.lastScan = set
	s.local = local
	s.generation++
	return nil
}

func hasGraphNodes(projects []graphstore.Project) bool {
	return slices.ContainsFunc(projects, func(p graphstore.Project) bool { return len(p.Nodes) != 0 })
}

func (s *Sync) reportFallback(reason error) {
	s.source = fallbackSource
	if s.diagnostics != nil {
		_, _ = fmt.Fprintf(s.diagnostics, "Document browser is using Memory. Truss: %q\n", reason.Error())
	}
}

// useMemory is called with mu held, after validating a complete scan for ddx.
func (s *Sync) useMemory(ctx context.Context, projects []graphstore.Project, reason error) error {
	store := &graphstore.Memory{}
	if err := store.Replace(ctx, projects); err != nil {
		return errors.Join(reason, err)
	}
	reason = errors.Join(reason, s.truss.Close())
	s.store, s.truss = store, nil
	s.reportFallback(reason)
	return nil
}

type syncRequest struct {
	Format   int    `json:"format"`
	Position string `json:"position"`
}

type positionAnswer struct {
	Position string `json:"position"`
}

type fullAnswer struct {
	positionAnswer
	Source string            `json:"source"`
	Reset  bool              `json:"reset"`
	Nodes  []graphstore.Node `json:"nodes"`
	Links  []graphstore.Link `json:"links"`
	localRecords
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
	if request.Format != syncFormat && request.Format != copySyncFormat {
		writeSyncError(w, http.StatusConflict, syncError{Error: "format", Format: syncFormat})
		return
	}
	copy := request.Format == copySyncFormat
	ctx, cancel := context.WithTimeout(r.Context(), operationTimeout)
	defer cancel()
	answer, err := s.syncAnswerFor(ctx, request.Position, copy)
	switch {
	case errors.Is(err, errSyncFormat):
		writeSyncError(w, http.StatusConflict, syncError{Error: "format", Format: copySyncFormat})
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		writeSyncError(w, http.StatusGatewayTimeout, syncError{Error: "timeout", Message: "ddx took too long to sync documents. Try Refresh."})
	case errors.Is(err, graphstore.ErrNotReady):
		writeSyncError(w, http.StatusServiceUnavailable, syncError{Error: "not_ready"})
	case err != nil:
		writeSyncError(w, http.StatusInternalServerError, syncError{Error: "store"})
	default:
		if copy {
			w.Header().Set("Content-Type", "application/x-ndjson")
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		_, _ = w.Write(answer)
	}
}

func (s *Sync) handleRefresh(w http.ResponseWriter, r *http.Request) {
	err := s.Refresh(r.Context())
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		writeSyncError(w, http.StatusGatewayTimeout, syncError{Error: "timeout", Message: "ddx took too long to refresh the library. Try Refresh."})
	case errors.Is(err, errRefreshBusy):
		writeSyncError(w, http.StatusConflict, syncError{Error: "busy"})
	case err != nil:
		writeSyncError(w, http.StatusInternalServerError, syncError{Error: "scan", Message: err.Error()})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Sync) syncAnswerFor(ctx context.Context, position string, copy bool) ([]byte, error) {
	s.mu.RLock()
	answer, err := s.syncAnswerLocked(ctx, position, copy)
	generation := s.generation
	canFallback := s.truss != nil && s.store == s.truss && generation != 0
	s.mu.RUnlock()
	if err == nil || errors.Is(err, errSyncFormat) || !canFallback || ctx.Err() != nil {
		return answer, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.truss != nil && s.store == s.truss && s.generation == generation {
		projects, _, scanErr := scanRecords(s.lastScan)
		if scanErr != nil {
			return nil, errors.Join(err, scanErr)
		}
		if fallbackErr := s.useMemory(ctx, projects, err); fallbackErr != nil {
			return nil, fallbackErr
		}
		s.generation++
	}
	return s.syncAnswerLocked(ctx, "", copy)
}

func (s *Sync) syncAnswerLocked(ctx context.Context, position string, copy bool) ([]byte, error) {
	if s.generation == 0 {
		return nil, graphstore.ErrNotReady
	}

	generation := strconv.FormatUint(s.generation, 10)
	after := storePosition(position, s.run, generation)
	result, err := s.readGraph(ctx, after, copy)
	reset := after == ""
	// Slice 3 never sends deltas, even if a store returns changes for a cursor.
	if errors.Is(err, graphstore.ErrStartOver) || (err == nil && !reset && result.changed) {
		result, err = s.readGraph(ctx, "", copy)
		reset = true
	}
	if err != nil {
		return nil, err
	}

	cursor := positionAnswer{Position: fmt.Sprintf("%s.%s.%s", s.run, generation, result.position)}
	if copy {
		return s.copyAnswer(cursor, reset, result.items)
	}
	if !reset {
		return json.Marshal(cursor)
	}
	// Marshal under the generation lock, but write to the network after release.
	return json.Marshal(fullAnswer{
		positionAnswer: cursor, Source: s.source, Reset: true,
		Nodes: result.nodes, Links: result.links, localRecords: s.local,
	})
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
	nodes    []graphstore.Node
	links    []graphstore.Link
	items    []json.RawMessage
}

func (s *Sync) readGraph(ctx context.Context, after graphstore.Position, copy bool) (graphChanges, error) {
	result := graphChanges{nodes: []graphstore.Node{}, links: []graphstore.Link{}}
	if copy {
		position, err := s.store.CopyChanges(ctx, after, func(item json.RawMessage) error {
			result.changed = true
			result.items = append(result.items, item)
			return nil
		})
		result.position = position
		return result, err
	}
	legacy, ok := s.store.(graphstore.LegacyStore)
	if !ok {
		return graphChanges{}, errSyncFormat
	}
	position, err := legacy.Changes(ctx, after, func(change graphstore.Change) error {
		result.changed = true
		if after != "" {
			return nil
		}
		if change.DeletedNode != nil || change.DeletedLink != nil || (change.Node == nil) == (change.Link == nil) {
			return errors.New("invalid record in a full graph read")
		}
		if change.Node != nil {
			node := *change.Node
			node.Fields = bytes.Clone(node.Fields)
			result.nodes = append(result.nodes, node)
		} else {
			link := *change.Link
			link.Fields = bytes.Clone(link.Fields)
			result.links = append(result.links, link)
		}
		return nil
	})
	if err != nil {
		return graphChanges{}, err
	}
	result.position = position
	return result, nil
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
