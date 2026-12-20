package graphstore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/DocumentDrivenDX/truss/hosts/go"
	"github.com/DocumentDrivenDX/truss/hosts/go/local"
	"github.com/jackc/pgx/v5"
)

// trussCatalog is built from truss.umf.json with the pinned Truss catalog tooling.
//
//go:embed truss.catalog
var trussCatalog []byte

const (
	catalogDocument = "ddx-doc-browser"

	// batchEnvelopeMargin covers {"putNodes":[],"putLinks":[],"deleteNodes":[],
	// "deleteLinks":[]} (63 bytes), the Weft-injected interfaceVersion field
	// (52 bytes), and safety slack.
	batchEnvelopeMargin = 256

	// defaultBatchOps caps operations per ApplyBatch below Truss's 1000-op
	// recommended default because Truss 0.2.0's graph_apply_batch mutates a
	// jsonb[] array in 1..n loops; measured throughput peaks near 128 ops/batch.
	defaultBatchOps = 128

	// maxTrussLinkKeyBytes mirrors the UTF-8 byte cap enforced in
	// release/_catalog_runtime/graph-apply-batch.sql.
	maxTrussLinkKeyBytes = 2688

	// maxRenderedItemBytes mirrors the UTF-8 byte cap enforced on the stored
	// JSON text of each copy item (including PostgreSQL jsonb::text spacing).
	maxRenderedItemBytes = 1 << 20
)

var (
	nodeType = truss.NodeType{DocumentID: catalogDocument, ModuleID: "docs", RecordID: "Document"}
	linkType = truss.LinkType{DocumentID: catalogDocument, ModuleID: "docs", RelationshipID: "links"}

	nodeTypeTupleCost = quotedWireLen(catalogDocument) + quotedWireLen("docs") + quotedWireLen("Document") + 2
	linkTypeTupleCost = quotedWireLen(catalogDocument) + quotedWireLen("docs") + quotedWireLen("links") + 2
	payloadKeyCost    = quotedWireLen("payload") + 1
)

type trussStore struct {
	local         *local.Store
	run           string
	mu            sync.RWMutex
	generation    uint64
	batchMaxBytes int
	batchMaxOps   int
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
	return &trussStore{
		local:         db,
		run:           rand.Text(),
		batchMaxBytes: truss.BatchDefaultBytes,
		batchMaxOps:   defaultBatchOps,
	}, nil
}

func (s *trussStore) Close() error { return s.local.Close() }

type payloadDigest struct {
	present bool
	length  int
	sum     [sha256.Size]byte
}

type linkDigest struct {
	source, target [2]string
	payload        payloadDigest
}

type retainedLink struct {
	key            string
	source, target [2]string
}

type liveDiff struct {
	ready       bool
	nodeDigests map[[2]string]payloadDigest
	linkDigests map[string]linkDigest
	deleteNodes [][2]string
	deleteLinks []string
}

func digestBytes(b []byte) payloadDigest {
	return payloadDigest{present: true, length: len(b), sum: sha256.Sum256(b)}
}

func digestRawPayload(raw json.RawMessage) payloadDigest {
	if raw == nil {
		return payloadDigest{}
	}
	return digestBytes(raw)
}

func digestTrussPayload(fields []truss.Field) payloadDigest {
	for _, f := range fields {
		if f.Name == "payload" && f.Value.Kind() == "string" {
			return digestBytes([]byte(f.Value.Text()))
		}
	}
	return payloadDigest{}
}

func (s *trussStore) Replace(ctx context.Context, projects []Project, retain []string) error {
	if err := validateProjects(ctx, projects); err != nil {
		return err
	}
	if err := validateTrussProjects(ctx, projects); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	diff, err := s.readLiveDiff(ctx, projects, retain)
	if err != nil {
		return err
	}

	maxBytes := s.batchMaxBytes
	if maxBytes <= 0 {
		maxBytes = truss.BatchDefaultBytes
	}
	maxOps := s.batchMaxOps
	if maxOps <= 0 {
		maxOps = defaultBatchOps
	}

	batchesWritten := 0
	flush := func(batch truss.Batch) error {
		if err := s.applyBatch(ctx, batch); err != nil {
			return err
		}
		batchesWritten++
		return nil
	}

	// Phase 1: PutNodes.
	var putNodes []truss.Node
	used := batchEnvelopeMargin
	for _, project := range projects {
		for _, node := range project.Nodes {
			if err := ctx.Err(); err != nil {
				return err
			}
			if diff.ready {
				if existing, ok := diff.nodeDigests[node.Key]; ok && existing == digestRawPayload(node.Fields) {
					continue
				}
			}
			cost := nodeBatchBytes(node)
			if len(putNodes) > 0 && (used+cost+1 > maxBytes || len(putNodes) >= maxOps) {
				if err := flush(truss.Batch{PutNodes: putNodes}); err != nil {
					return err
				}
				putNodes = putNodes[:0]
				used = batchEnvelopeMargin
			}
			if len(putNodes) > 0 {
				used++
			}
			putNodes = append(putNodes, encodeNode(node))
			used += cost
		}
	}
	if len(putNodes) > 0 {
		if err := flush(truss.Batch{PutNodes: putNodes}); err != nil {
			return err
		}
	}
	putNodes = nil
	diff.nodeDigests = nil

	// Phase 2: PutLinks.
	var putLinks []truss.Link
	used = batchEnvelopeMargin
	for _, project := range projects {
		for _, link := range project.Links {
			if err := ctx.Err(); err != nil {
				return err
			}
			lk := link.Key[0] + "/" + link.Key[1]
			if diff.ready {
				if existing, ok := diff.linkDigests[lk]; ok {
					delete(diff.linkDigests, lk)
					if existing.source == link.Source.Key && existing.target == link.Target.Key && existing.payload == digestRawPayload(link.Fields) {
						continue
					}
				}
			}
			cost := linkBatchBytes(link, lk)
			if len(putLinks) > 0 && (used+cost+1 > maxBytes || len(putLinks) >= maxOps) {
				if err := flush(truss.Batch{PutLinks: putLinks}); err != nil {
					return err
				}
				putLinks = putLinks[:0]
				used = batchEnvelopeMargin
			}
			if len(putLinks) > 0 {
				used++
			}
			putLinks = append(putLinks, encodeLink(link, lk))
			used += cost
		}
	}
	if len(putLinks) > 0 {
		if err := flush(truss.Batch{PutLinks: putLinks}); err != nil {
			return err
		}
	}
	putLinks = nil
	for lk := range diff.linkDigests {
		diff.deleteLinks = append(diff.deleteLinks, lk)
	}
	diff.linkDigests = nil

	// Phase 3: DeleteLinks (before deleting nodes so has_edges never triggers).
	if len(diff.deleteLinks) > 0 {
		slices.Sort(diff.deleteLinks)
		var delLinks []truss.LinkRef
		used = batchEnvelopeMargin
		for _, lk := range diff.deleteLinks {
			if err := ctx.Err(); err != nil {
				return err
			}
			cost := deleteLinkBatchBytes(lk)
			if len(delLinks) > 0 && (used+cost+1 > maxBytes || len(delLinks) >= maxOps) {
				if err := flush(truss.Batch{DeleteLinks: delLinks}); err != nil {
					return err
				}
				delLinks = delLinks[:0]
				used = batchEnvelopeMargin
			}
			if len(delLinks) > 0 {
				used++
			}
			delLinks = append(delLinks, truss.LinkRef{Type: linkType, Key: truss.String(lk)})
			used += cost
		}
		if len(delLinks) > 0 {
			if err := flush(truss.Batch{DeleteLinks: delLinks}); err != nil {
				return err
			}
		}
	}
	diff.deleteLinks = nil

	// Phase 4: DeleteNodes.
	if len(diff.deleteNodes) > 0 {
		slices.SortFunc(diff.deleteNodes, func(a, b [2]string) int {
			if c := strings.Compare(a[0], b[0]); c != 0 {
				return c
			}
			return strings.Compare(a[1], b[1])
		})
		var delNodes []truss.Ref
		used = batchEnvelopeMargin
		for _, key := range diff.deleteNodes {
			if err := ctx.Err(); err != nil {
				return err
			}
			cost := deleteNodeBatchBytes(key)
			if len(delNodes) > 0 && (used+cost+1 > maxBytes || len(delNodes) >= maxOps) {
				if err := flush(truss.Batch{DeleteNodes: delNodes}); err != nil {
					return err
				}
				delNodes = delNodes[:0]
				used = batchEnvelopeMargin
			}
			if len(delNodes) > 0 {
				used++
			}
			delNodes = append(delNodes, truss.Ref{Type: nodeType, Key: []truss.Value{truss.String(key[0]), truss.String(key[1])}})
			used += cost
		}
		if len(delNodes) > 0 {
			if err := flush(truss.Batch{DeleteNodes: delNodes}); err != nil {
				return err
			}
		}
	}
	diff.deleteNodes = nil

	// An empty fresh store still needs one accepted ApplyBatch call so
	// last_replace_xid becomes non-null and Graph.Changes answers with a valid
	// position and zero items. Deleting an absent key creates no tombstone.
	if !diff.ready && batchesWritten == 0 {
		noOp := truss.Batch{
			DeleteNodes: []truss.Ref{{Type: nodeType, Key: []truss.Value{truss.String(""), truss.String("")}}},
		}
		if err := flush(noOp); err != nil {
			return err
		}
	}

	s.generation++
	return nil
}

func (s *trussStore) readLiveDiff(ctx context.Context, projects []Project, retain []string) (liveDiff, error) {
	var diff liveDiff
	var listedProjects map[string]bool
	var retainedProjects map[string]bool
	var wantNodes map[[2]string]struct{}
	var retainedNodes map[[2]string]struct{}
	var retainedLinks []retainedLink
	initialized := false

	initMaps := func() {
		if initialized {
			return
		}
		initialized = true
		listedProjects = make(map[string]bool, len(projects))
		totalNodes := 0
		for _, project := range projects {
			listedProjects[project.Name] = true
			totalNodes += len(project.Nodes)
		}
		retainedProjects = make(map[string]bool, len(retain))
		for _, name := range retain {
			if !listedProjects[name] {
				retainedProjects[name] = true
			}
		}
		wantNodes = make(map[[2]string]struct{}, totalNodes)
		for _, project := range projects {
			for _, node := range project.Nodes {
				wantNodes[node.Key] = struct{}{}
			}
		}
		diff.nodeDigests = make(map[[2]string]payloadDigest)
		diff.linkDigests = make(map[string]linkDigest)
		if len(retainedProjects) > 0 {
			retainedNodes = make(map[[2]string]struct{})
		}
	}

	keyPair := func(key []truss.Value) ([2]string, bool) {
		if len(key) != 2 || key[0].Kind() != "string" || key[1].Kind() != "string" {
			return [2]string{}, false
		}
		return [2]string{key[0].Text(), key[1].Text()}, true
	}

	err := s.local.Read(ctx, func(tx pgx.Tx) error {
		_, err := s.local.Graph().Changes(ctx, tx, "", func(change truss.Change) error {
			initMaps()
			switch {
			case change.Node != nil:
				key, ok := keyPair(change.Node.Key)
				if !ok {
					return nil
				}
				proj := key[0]
				if retainedProjects[proj] {
					retainedNodes[key] = struct{}{}
				} else if !listedProjects[proj] {
					diff.deleteNodes = append(diff.deleteNodes, key)
				} else if _, wanted := wantNodes[key]; !wanted {
					diff.deleteNodes = append(diff.deleteNodes, key)
				} else {
					diff.nodeDigests[key] = digestTrussPayload(change.Node.Fields)
				}
			case change.Link != nil:
				lk := change.Link.Key.Text()
				proj, _, ok := strings.Cut(lk, "/")
				if !ok {
					return nil
				}
				src, sok := keyPair(change.Link.Source.Key)
				dst, dok := keyPair(change.Link.Target.Key)
				if !sok || !dok {
					return nil
				}
				if retainedProjects[proj] {
					retainedLinks = append(retainedLinks, retainedLink{key: lk, source: src, target: dst})
				} else if !listedProjects[proj] {
					diff.deleteLinks = append(diff.deleteLinks, lk)
				} else {
					diff.linkDigests[lk] = linkDigest{
						source:  src,
						target:  dst,
						payload: digestTrussPayload(change.Link.Fields),
					}
				}
			}
			return nil
		})
		return err
	})
	if errors.Is(err, truss.ErrNotReady) {
		return liveDiff{}, nil
	}
	if err != nil {
		return liveDiff{}, err
	}
	diff.ready = true

	if len(retainedLinks) > 0 {
		hasNode := func(key [2]string) bool {
			if _, ok := wantNodes[key]; ok {
				return true
			}
			_, ok := retainedNodes[key]
			return ok
		}
		for _, rl := range retainedLinks {
			if !hasNode(rl.source) || !hasNode(rl.target) {
				diff.deleteLinks = append(diff.deleteLinks, rl.key)
			}
		}
	}
	return diff, nil
}

func (s *trussStore) applyBatch(ctx context.Context, batch truss.Batch) error {
	err := s.local.Write(ctx, func(tx pgx.Tx) error {
		_, err := s.local.Graph().ApplyBatch(ctx, tx, batch)
		return err
	})
	var batchErr *truss.BatchError
	if errors.As(err, &batchErr) && (batchErr.Reason == "too_large" || batchErr.Reason == "work_limit") {
		left, right, ok := splitBatch(batch)
		if ok {
			if err := s.applyBatch(ctx, left); err != nil {
				return err
			}
			return s.applyBatch(ctx, right)
		}
		if batchErr.Reason == "too_large" {
			return fmt.Errorf("Truss refused a single graph item as too large for ApplyBatch: %w", err)
		}
	}
	return err
}

func splitBatch(batch truss.Batch) (left, right truss.Batch, ok bool) {
	switch {
	case len(batch.PutNodes) > 1:
		mid := len(batch.PutNodes) / 2
		return truss.Batch{PutNodes: batch.PutNodes[:mid]}, truss.Batch{PutNodes: batch.PutNodes[mid:]}, true
	case len(batch.PutLinks) > 1:
		mid := len(batch.PutLinks) / 2
		return truss.Batch{PutLinks: batch.PutLinks[:mid]}, truss.Batch{PutLinks: batch.PutLinks[mid:]}, true
	case len(batch.DeleteLinks) > 1:
		mid := len(batch.DeleteLinks) / 2
		return truss.Batch{DeleteLinks: batch.DeleteLinks[:mid]}, truss.Batch{DeleteLinks: batch.DeleteLinks[mid:]}, true
	case len(batch.DeleteNodes) > 1:
		mid := len(batch.DeleteNodes) / 2
		return truss.Batch{DeleteNodes: batch.DeleteNodes[:mid]}, truss.Batch{DeleteNodes: batch.DeleteNodes[mid:]}, true
	default:
		return truss.Batch{}, truss.Batch{}, false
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

func validTrussText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func validateTrussProjects(ctx context.Context, projects []Project) error {
	for _, project := range projects {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !validTrussText(project.Name) {
			return fmt.Errorf("invalid Truss project name %q: must be valid UTF-8 without NUL", project.Name)
		}
		for _, node := range project.Nodes {
			if err := ctx.Err(); err != nil {
				return err
			}
			if node.Type != "document" {
				return fmt.Errorf("unsupported Truss node type %q", node.Type)
			}
			if !validTrussText(node.Key[0]) || !validTrussText(node.Key[1]) {
				return fmt.Errorf("invalid Truss node key %v: must be valid UTF-8 without NUL", node.Key)
			}
			if node.Fields != nil && !validTrussText(string(node.Fields)) {
				return fmt.Errorf("invalid Truss node payload for %v: must be valid UTF-8 without NUL", node.Ref)
			}
			if batchEnvelopeMargin+nodeBatchBytes(node) > truss.BatchMaxBytes {
				return fmt.Errorf("node %v exceeds the %d-byte Truss ApplyBatch limit", node.Ref, truss.BatchMaxBytes)
			}
			if renderedNodeItemBytes(node) > maxRenderedItemBytes {
				return fmt.Errorf("node %v exceeds the %d-byte Truss rendered item limit", node.Ref, maxRenderedItemBytes)
			}
		}
		for _, link := range project.Links {
			if err := ctx.Err(); err != nil {
				return err
			}
			if link.Type != "depends_on" || link.Source.Type != "document" || link.Target.Type != "document" {
				return errors.New("unsupported Truss link type")
			}
			if strings.Contains(link.Key[0], "/") {
				return fmt.Errorf("invalid Truss project name %q", link.Key[0])
			}
			if !validTrussText(link.Key[0]) || !validTrussText(link.Key[1]) ||
				!validTrussText(link.Source.Key[0]) || !validTrussText(link.Source.Key[1]) ||
				!validTrussText(link.Target.Key[0]) || !validTrussText(link.Target.Key[1]) {
				return fmt.Errorf("invalid Truss link key or endpoint for %v: must be valid UTF-8 without NUL", link.Ref)
			}
			lkLen := len(link.Key[0]) + 1 + len(link.Key[1])
			if lkLen < 1 || lkLen > maxTrussLinkKeyBytes {
				return fmt.Errorf("link key %v length %d is outside Truss bounds (1..%d bytes)", link.Ref, lkLen, maxTrussLinkKeyBytes)
			}
			if link.Fields != nil && !validTrussText(string(link.Fields)) {
				return fmt.Errorf("invalid Truss link payload for %v: must be valid UTF-8 without NUL", link.Ref)
			}
			lk := link.Key[0] + "/" + link.Key[1]
			if batchEnvelopeMargin+linkBatchBytes(link, lk) > truss.BatchMaxBytes {
				return fmt.Errorf("link %v exceeds the %d-byte Truss ApplyBatch limit", link.Ref, truss.BatchMaxBytes)
			}
			if renderedLinkItemBytes(link, lk) > maxRenderedItemBytes {
				return fmt.Errorf("link %v exceeds the %d-byte Truss rendered item limit", link.Ref, maxRenderedItemBytes)
			}
		}
	}
	return nil
}

func encodeTrussRef(r Ref) truss.Ref {
	return truss.Ref{Type: nodeType, Key: []truss.Value{truss.String(r.Key[0]), truss.String(r.Key[1])}}
}

func encodeTrussFields(raw json.RawMessage) []truss.Field {
	if raw == nil {
		return nil
	}
	return []truss.Field{{Name: "payload", Value: truss.String(string(raw))}}
}

func encodeNode(node Node) truss.Node {
	return truss.Node{Ref: encodeTrussRef(node.Ref), Fields: encodeTrussFields(node.Fields)}
}

func encodeLink(link Link, linkKey string) truss.Link {
	return truss.Link{
		LinkRef: truss.LinkRef{Type: linkType, Key: truss.String(linkKey)},
		Source:  encodeTrussRef(link.Source),
		Target:  encodeTrussRef(link.Target),
		Fields:  encodeTrussFields(link.Fields),
	}
}

// wireStringLen matches Weft's JSON string byte length (U+2028 and U+2029 stay
// literal UTF-8; standard escapes double; other control bytes expand to \u00XX).
func wireStringLen(s string) int {
	n := len(s)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\\' || c == '\n' || c == '\r' || c == '\t' || c == '\b' || c == '\f':
			n++
		case c < 0x20:
			n += 5
		}
	}
	return n
}

func quotedWireLen(s string) int { return wireStringLen(s) + 2 }

func stringCellWireLen(s string) int {
	// {"kind":"string","text":"..."}
	return 25 + quotedWireLen(s)
}

func nodeKeyCellsWireLen(key [2]string) int {
	return stringCellWireLen(key[0]) + 1 + stringCellWireLen(key[1])
}

func nodeRefWireLen(key [2]string) int {
	// {"type":[...],"key":[...]}
	return 22 + nodeTypeTupleCost + nodeKeyCellsWireLen(key)
}

func valuesWireLen(raw json.RawMessage) int {
	if raw == nil {
		return 0
	}
	return payloadKeyCost + stringCellWireLen(string(raw))
}

func nodeBatchBytes(node Node) int {
	// {"type":[...],"key":[...],"values":{...}}
	return 34 + nodeTypeTupleCost + nodeKeyCellsWireLen(node.Key) + valuesWireLen(node.Fields)
}

func linkBatchBytes(link Link, linkKey string) int {
	// {"type":[...],"key":[...],"source":{...},"target":{...},"values":{...}}
	return 54 + linkTypeTupleCost + stringCellWireLen(linkKey) +
		nodeRefWireLen(link.Source.Key) + nodeRefWireLen(link.Target.Key) +
		valuesWireLen(link.Fields)
}

func deleteNodeBatchBytes(key [2]string) int {
	return nodeRefWireLen(key)
}

func deleteLinkBatchBytes(linkKey string) int {
	// {"type":[...],"key":[...]}
	return 22 + linkTypeTupleCost + stringCellWireLen(linkKey)
}

// renderedNodeItemBytes estimates PostgreSQL jsonb::text byte length for a live
// node copy item, including spaces after ':' and ',' and a generous version field.
func renderedNodeItemBytes(node Node) int {
	// {"node": {"key": [...], "type": [...], "values": {...}, "version": "..."}}
	return 128 + nodeTypeTupleCost + nodeKeyCellsWireLen(node.Key) + valuesWireLen(node.Fields)
}

func renderedLinkItemBytes(link Link, linkKey string) int {
	// {"link": {"key": [...], "source": {...}, "target": {...}, "type": [...], "values": {...}, "version": "..."}}
	return 192 + linkTypeTupleCost + stringCellWireLen(linkKey) +
		nodeRefWireLen(link.Source.Key) + nodeRefWireLen(link.Target.Key) +
		valuesWireLen(link.Fields)
}

var _ ManagedStore = (*trussStore)(nil)
