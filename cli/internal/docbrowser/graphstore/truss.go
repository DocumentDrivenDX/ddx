//go:build truss

package graphstore

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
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

const TrussEnabled = true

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
		return nil, err
	}
	return &trussStore{local: db, run: rand.Text()}, nil
}

func (s *trussStore) Close() error { return s.local.Close() }

func (s *trussStore) Replace(ctx context.Context, projects []Project) error {
	if _, err := buildGeneration(ctx, projects); err != nil {
		return err
	}
	scopes, err := encodeScopes(projects)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	replace := func(remove []string) error {
		return s.local.Write(ctx, func(tx pgx.Tx) error {
			_, err := s.local.Graph().Replace(ctx, tx, scopes, truss.ReplaceOptions{Remove: remove})
			return err
		})
	}
	err = replace(nil)
	var refused *truss.ReplaceError
	if errors.As(err, &refused) && refused.Reason == "unlisted_scope" && len(refused.Scopes) != 0 {
		listed := make(map[string]bool, len(projects))
		for _, project := range projects {
			listed[project.Name] = true
		}
		for _, name := range refused.Scopes {
			if listed[name] {
				return fmt.Errorf("Truss requested removal of listed project %q: %w", name, err)
			}
		}
		err = replace(refused.Scopes)
	}
	if err == nil {
		s.generation++
	}
	return err
}

func (s *trussStore) Changes(ctx context.Context, after Position, each func(Change) error) (Position, error) {
	return s.nativeChanges(ctx, after, func(item truss.Change) error {
		change, err := decodeChange(item)
		if err != nil {
			return err
		}
		return each(change)
	})
}

func (s *trussStore) copyChanges(ctx context.Context, after Position, each func(json.RawMessage) error) (Position, error) {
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

// decodeChange is the only translation from Truss changes to browser records.
func decodeChange(item truss.Change) (Change, error) {
	node := func(r truss.Ref) (Ref, error) {
		if r.Type != nodeType || len(r.Key) != 2 || r.Key[0].Kind() != "string" || r.Key[1].Kind() != "string" {
			return Ref{}, errors.New("invalid Truss document key")
		}
		return Ref{Type: "document", Key: [2]string{r.Key[0].Text(), r.Key[1].Text()}}, nil
	}
	link := func(r truss.LinkRef) (Ref, error) {
		project, id, ok := strings.Cut(r.Key.Text(), "/")
		if r.Type != linkType || r.Key.Kind() != "string" || !ok || project == "" || id == "" {
			return Ref{}, errors.New("invalid Truss link key")
		}
		return Ref{Type: "depends_on", Key: [2]string{project, id}}, nil
	}
	fields := func(values []truss.Field) (json.RawMessage, error) {
		if len(values) == 0 {
			return nil, nil
		}
		for _, field := range values {
			if field.Name == "payload" && field.Value.Kind() == "string" {
				if raw := json.RawMessage(field.Value.Text()); json.Valid(raw) {
					return raw, nil
				}
			}
		}
		return nil, errors.New("invalid Truss record payload")
	}
	switch {
	case item.Node != nil:
		ref, keyErr := node(item.Node.Ref)
		payload, fieldErr := fields(item.Node.Fields)
		return Change{Node: &Node{Ref: ref, Fields: payload}}, errors.Join(keyErr, fieldErr)
	case item.Link != nil:
		ref, keyErr := link(item.Link.LinkRef)
		source, sourceErr := node(item.Link.Source)
		target, targetErr := node(item.Link.Target)
		payload, fieldErr := fields(item.Link.Fields)
		return Change{Link: &Link{Ref: ref, Source: source, Target: target, Fields: payload}}, errors.Join(keyErr, sourceErr, targetErr, fieldErr)
	case item.DeletedNode != nil:
		ref, err := node(*item.DeletedNode)
		return Change{DeletedNode: &ref}, err
	case item.DeletedLink != nil:
		ref, err := link(*item.DeletedLink)
		return Change{DeletedLink: &ref}, err
	default:
		return Change{}, errors.New("empty Truss change")
	}
}

var _ ManagedStore = (*trussStore)(nil)
