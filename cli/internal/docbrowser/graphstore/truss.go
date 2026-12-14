package graphstore

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/DocumentDrivenDX/truss/hosts/go"
	"github.com/DocumentDrivenDX/truss/hosts/go/local"
	"github.com/jackc/pgx/v5"
)

// trussCatalog is built from truss.umf.json with the pinned Truss catalog tooling.
//
//go:embed truss.catalog
var trussCatalog []byte

const catalogDocument = "ddx-doc-browser"

var (
	nodeType = truss.NodeType{DocumentID: catalogDocument, ModuleID: "docs", RecordID: "Document"}
	linkType = truss.LinkType{DocumentID: catalogDocument, ModuleID: "docs", RelationshipID: "links"}
)

type trussStore struct {
	local      *local.Store
	run        string
	mu         sync.RWMutex
	generation uint64
}

func OpenTruss(ctx context.Context, dir, cache string) (ManagedStore, error) {
	catalog, err := truss.OpenCatalog(trussCatalog, truss.CatalogOptions{})
	if err != nil {
		return nil, err
	}
	db, err := local.Open(ctx, local.Options{Dir: dir, Cache: cache, Catalog: catalog})
	if err != nil {
		var refused *local.RefusedError
		if errors.As(err, &refused) && (refused.Reason == "platform" || refused.Reason == "root") {
			return nil, fmt.Errorf("%w: ddx doc browse does not run here; the Truss store needs Linux (amd64 or arm64) or an Apple Silicon Mac running as a non-root user, so Intel Macs, Windows and root sessions are unsupported", err)
		}
		return nil, err
	}
	return &trussStore{local: db, run: rand.Text()}, nil
}

func (s *trussStore) Close() error { return s.local.Close() }

func (s *trussStore) Replace(ctx context.Context, projects []Project, retain []string) error {
	if err := validateProjects(ctx, projects); err != nil {
		return err
	}
	scopes, err := encodeScopes(projects)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	replace := func(submitted []truss.Scope, remove []string) error {
		// The module refuses an empty scope set unless the caller says so;
		// an emptied library still needs its stored scopes removed.
		options := truss.ReplaceOptions{Remove: remove, AllowEmpty: len(submitted) == 0}
		return s.local.Write(ctx, func(tx pgx.Tx) error {
			_, err := s.local.Graph().Replace(ctx, tx, submitted, options)
			return err
		})
	}
	submitted := scopes
	err = replace(submitted, nil)
	var refused *truss.ReplaceError
	if errors.As(err, &refused) && refused.Reason == "unlisted_scope" && len(refused.Scopes) != 0 {
		listed := make(map[string]bool, len(projects))
		for _, scope := range scopes {
			listed[scope.Name] = true
		}
		kept := make(map[string]bool, len(retain))
		for _, name := range retain {
			kept[name] = true
		}
		var remove []string
		var keep []string
		for _, name := range refused.Scopes {
			switch {
			case listed[name]:
				return fmt.Errorf("Truss requested removal of listed project %q: %w", name, err)
			case kept[name]:
				// A configured project whose scan failed keeps its stored
				// scope; only projects dropped from the configuration go.
				keep = append(keep, name)
			default:
				remove = append(remove, name)
			}
		}
		// Truss holds stored scopes this submission neither lists nor removes.
		// Skipping the write would silently strand every healthy project's new
		// content, so retained scopes ride along in the same Replace: their live
		// records come back out of the change log and join the submission,
		// while dropped scopes go into Remove. Retried once; a second refusal
		// surfaces as an error instead of a published lie.
		if len(keep) != 0 {
			restored, restoreErr := s.restoreScopes(ctx, keep)
			if restoreErr != nil {
				return fmt.Errorf("publish the library while keeping %s: %w", strings.Join(keep, ", "), restoreErr)
			}
			submitted = append(slices.Clone(scopes), restored...)
			// A retained scope's links can point at documents another project
			// deleted since the last publication. Truss refuses any Replace
			// carrying a link whose end is missing from the submitted set
			// (missing_end), which would fail the whole refresh over one stale
			// edge, so those links ride out omitted and return when their
			// project scans again; everything else in the scope stays.
			dropDanglingLinks(submitted, len(scopes))
		}
		err = replace(submitted, remove)
	}
	var tooLarge *truss.ReplaceError
	if errors.As(err, &tooLarge) && tooLarge.Reason == "too_large" {
		// Truss 0.1.1 caps one complete Replace at 16 MiB of serialized set
		// (release/_catalog_runtime/graph-replace.sql, runtime_graph_replace_check).
		// Report the counts and the limit plainly. The ceiling bounds total
		// serialized bytes, so how many documents fit depends on their size;
		// ddx's own encoding is not the measure Truss uses and must not be
		// presented as one.
		docs, links := 0, 0
		for _, scope := range submitted {
			docs += len(scope.Nodes)
			links += len(scope.Links)
		}
		return fmt.Errorf("Truss refuses this library as too large: %d documents and %d links exceed the 16777216-byte (16 MiB) ceiling one Replace accepts in Truss 0.1.1; the ceiling counts serialized bytes, so how many documents fit depends on their size — tens of thousands of small ones, far fewer large ones — and ddx publishes the whole set in a single Replace and cannot write it in parts", docs, links)
	}
	if err == nil {
		s.generation++
	}
	return err
}

// restoreScopes replays the live records of named scopes out of Truss's change
// log so a retained scope can join the same Replace as healthy projects' new
// content. A full read answers only live records, so the result matches what
// the store holds today and the retried Replace diffs the retained scope back
// to no change. One store, no second source of truth.
func (s *trussStore) restoreScopes(ctx context.Context, names []string) ([]truss.Scope, error) {
	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[name] = true
	}
	keyOf := func(key []truss.Value) (string, bool) {
		if len(key) == 0 || key[0].Kind() != "string" {
			return "", false
		}
		texts := make([]string, len(key))
		for i, value := range key {
			if value.Kind() != "string" {
				return "", false
			}
			texts[i] = value.Text()
		}
		return strings.Join(texts, "\x00"), true
	}
	nodes := make(map[string]truss.Node)
	links := make(map[string]truss.Link)
	err := s.local.Read(ctx, func(tx pgx.Tx) error {
		_, err := s.local.Graph().Changes(ctx, tx, "", func(change truss.Change) error {
			switch {
			case change.Node != nil:
				if key, ok := keyOf(change.Node.Key); ok {
					if name, _, found := strings.Cut(key, "\x00"); found && wanted[name] {
						nodes[key] = *change.Node
					}
				}
			case change.DeletedNode != nil:
				if key, ok := keyOf(change.DeletedNode.Key); ok {
					delete(nodes, key)
				}
			case change.Link != nil:
				name, _, ok := strings.Cut(change.Link.Key.Text(), "/")
				if ok && wanted[name] {
					links[change.Link.Key.Text()] = *change.Link
				}
			case change.DeletedLink != nil:
				delete(links, change.DeletedLink.Key.Text())
			}
			return nil
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	byProject := make(map[string][]truss.Node)
	for key, node := range nodes {
		name, _, _ := strings.Cut(key, "\x00")
		byProject[name] = append(byProject[name], node)
	}
	linkByProject := make(map[string][]truss.Link)
	for key, link := range links {
		name, _, _ := strings.Cut(key, "/")
		linkByProject[name] = append(linkByProject[name], link)
	}
	scopes := make([]truss.Scope, 0, len(names))
	for _, name := range names {
		scope := truss.Scope{Name: name, Nodes: byProject[name], Links: linkByProject[name]}
		if len(scope.Nodes) == 0 {
			return nil, fmt.Errorf("Truss lists the retained scope %q but its change log holds no stored records", name)
		}
		slices.SortFunc(scope.Nodes, func(a, b truss.Node) int {
			ka, _ := keyOf(a.Key)
			kb, _ := keyOf(b.Key)
			return strings.Compare(ka, kb)
		})
		slices.SortFunc(scope.Links, func(a, b truss.Link) int {
			return strings.Compare(a.Key.Text(), b.Key.Text())
		})
		scopes = append(scopes, scope)
	}
	return scopes, nil
}

// dropDanglingLinks omits, from the scopes appended past split, every link
// whose source or target is absent from the complete submitted set. Restoring a
// retained scope replays what Truss held at its last publication, and a healthy
// project may have deleted a document that scope linked to since; such an edge
// would fail the retried Replace with missing_end and strand the deletion, so
// only the dangling links leave — the documents and the other links stay, and
// the edges return when their project scans again.
func dropDanglingLinks(submitted []truss.Scope, split int) {
	present := make(map[string]bool)
	endKey := func(r truss.Ref) (string, bool) {
		if len(r.Key) != 2 || r.Key[0].Kind() != "string" || r.Key[1].Kind() != "string" {
			return "", false
		}
		return r.Key[0].Text() + "\x00" + r.Key[1].Text(), true
	}
	for _, scope := range submitted {
		for _, node := range scope.Nodes {
			if key, ok := endKey(node.Ref); ok {
				present[key] = true
			}
		}
	}
	for i := split; i < len(submitted); i++ {
		kept := submitted[i].Links[:0]
		for _, link := range submitted[i].Links {
			source, sok := endKey(link.Source)
			target, tok := endKey(link.Target)
			if sok && tok && present[source] && present[target] {
				kept = append(kept, link)
			}
		}
		submitted[i].Links = kept
	}
}

func (s *trussStore) CopyChanges(ctx context.Context, after Position, each func(json.RawMessage) error) (Position, error) {
	return s.nativeChanges(ctx, after, func(item truss.Change) error {
		raw, err := json.Marshal(item)
		if err != nil {
			return err
		}
		return each(raw)
	})
}

func (s *trussStore) nativeChanges(ctx context.Context, after Position, each func(truss.Change) error) (Position, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s.generation == 0 {
		return "", ErrNotReady
	}
	prefix := s.run + "." + strconv.FormatUint(s.generation, 10) + "."
	cursor := ""
	if after != "" {
		var ok bool
		cursor, ok = strings.CutPrefix(string(after), prefix)
		if !ok || cursor == "" {
			return "", ErrStartOver
		}
	}
	var next string
	err := s.local.Read(ctx, func(tx pgx.Tx) error {
		var err error
		next, err = s.local.Graph().Changes(ctx, tx, cursor, each)
		return err
	})
	var startOver *truss.StartOverError
	switch {
	case errors.As(err, &startOver):
		return "", ErrStartOver
	case errors.Is(err, truss.ErrNotReady):
		return "", ErrNotReady
	case err != nil:
		return "", err
	default:
		return Position(prefix + next), nil
	}
}

func encodeScopes(projects []Project) ([]truss.Scope, error) {
	ref := func(r Ref) truss.Ref {
		return truss.Ref{Type: nodeType, Key: []truss.Value{truss.String(r.Key[0]), truss.String(r.Key[1])}}
	}
	fields := func(raw json.RawMessage) []truss.Field {
		if raw == nil {
			return nil
		}
		return []truss.Field{{Name: "payload", Value: truss.String(string(raw))}}
	}
	scopes := make([]truss.Scope, 0, len(projects))
	for _, project := range projects {
		// Empty projects still have DDx catalog metadata but no Truss scope.
		if len(project.Nodes) == 0 {
			continue
		}
		scope := truss.Scope{Name: project.Name}
		for _, node := range project.Nodes {
			if node.Type != "document" {
				return nil, fmt.Errorf("unsupported Truss node type %q", node.Type)
			}
			scope.Nodes = append(scope.Nodes, truss.Node{Ref: ref(node.Ref), Fields: fields(node.Fields)})
		}
		for _, link := range project.Links {
			if link.Type != "depends_on" || link.Source.Type != "document" || link.Target.Type != "document" {
				return nil, errors.New("unsupported Truss link type")
			}
			if strings.Contains(link.Key[0], "/") {
				return nil, fmt.Errorf("invalid Truss project name %q", link.Key[0])
			}
			scope.Links = append(scope.Links, truss.Link{
				LinkRef: truss.LinkRef{Type: linkType, Key: truss.String(link.Key[0] + "/" + link.Key[1])},
				Source:  ref(link.Source), Target: ref(link.Target), Fields: fields(link.Fields),
			})
		}
		scopes = append(scopes, scope)
	}
	return scopes, nil
}

var _ ManagedStore = (*trussStore)(nil)
