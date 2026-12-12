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

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
)

const syncFormat = 1

var errRefreshBusy = errors.New("refresh already running")

// Sync publishes graph records and local data together for the browser API.
type Sync struct {
	store    graphstore.Store
	projects []scan.Config
	load     func(context.Context, []scan.Config) (*scan.Set, error)
	run      string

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

func newSync(server *Server, store graphstore.Store, projects []scan.Config, load func(context.Context, []scan.Config) (*scan.Set, error)) *Sync {
	s := &Sync{store: store, projects: slices.Clone(projects), load: load, run: rand.Text()}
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

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.store.Replace(ctx, projects); err != nil {
		return err
	}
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
	if request.Format != syncFormat {
		writeSyncError(w, http.StatusConflict, syncError{Error: "format", Format: syncFormat})
		return
	}
	answer, err := s.syncAnswer(r.Context(), request.Position)
	switch {
	case errors.Is(err, graphstore.ErrNotReady):
		writeSyncError(w, http.StatusServiceUnavailable, syncError{Error: "not_ready"})
	case err != nil:
		writeSyncError(w, http.StatusInternalServerError, syncError{Error: "store"})
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(answer)
	}
}

func (s *Sync) handleRefresh(w http.ResponseWriter, r *http.Request) {
	err := s.Refresh(r.Context())
	switch {
	case errors.Is(err, errRefreshBusy):
		writeSyncError(w, http.StatusConflict, syncError{Error: "busy"})
	case err != nil:
		writeSyncError(w, http.StatusInternalServerError, syncError{Error: "scan", Message: err.Error()})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Sync) syncAnswer(ctx context.Context, position string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.generation == 0 {
		return nil, graphstore.ErrNotReady
	}

	generation := strconv.FormatUint(s.generation, 10)
	after := storePosition(position, s.run, generation)
	result, err := s.readGraph(ctx, after)
	reset := after == ""
	// Slice 3 never sends deltas, even if a store returns changes for a cursor.
	if errors.Is(err, graphstore.ErrStartOver) || (err == nil && !reset && result.changed) {
		result, err = s.readGraph(ctx, "")
		reset = true
	}
	if err != nil {
		return nil, err
	}

	cursor := positionAnswer{Position: fmt.Sprintf("%s.%s.%s", s.run, generation, result.position)}
	if !reset {
		return json.Marshal(cursor)
	}
	// Marshal under the generation lock, but write to the network after release.
	return json.Marshal(fullAnswer{
		positionAnswer: cursor, Source: "ddx", Reset: true,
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
}

func (s *Sync) readGraph(ctx context.Context, after graphstore.Position) (graphChanges, error) {
	result := graphChanges{nodes: []graphstore.Node{}, links: []graphstore.Link{}}
	position, err := s.store.Changes(ctx, after, func(change graphstore.Change) error {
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
