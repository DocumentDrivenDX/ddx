package graphstore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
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

	// singleBatchMaxOps allows modest warm edits (129..256 ops, up to the full
	// 2 MiB Truss ApplyBatch envelope) to commit atomically in place on the
	// active slot without triggering a full-corpus slot rebuild.
	singleBatchMaxOps = 256

	// maxTrussLinkKeyBytes mirrors the UTF-8 byte cap enforced in
	// release/_catalog_runtime/graph-apply-batch.sql.
	maxTrussLinkKeyBytes = 2688

	// maxRenderedItemBytes mirrors the UTF-8 byte cap enforced on the stored
	// JSON text of each copy item (including PostgreSQL jsonb::text spacing).
	maxRenderedItemBytes = 1 << 20

	slotA          = "slot-a"
	slotB          = "slot-b"
	activeSlotFile = "active"
	slotsLockFile  = "slots.lock"
)

var (
	nodeType = truss.NodeType{DocumentID: catalogDocument, ModuleID: "docs", RecordID: "Document"}
	linkType = truss.LinkType{DocumentID: catalogDocument, ModuleID: "docs", RelationshipID: "links"}

	nodeTypeTupleCost = quotedWireLen(catalogDocument) + quotedWireLen("docs") + quotedWireLen("Document") + 2
	linkTypeTupleCost = quotedWireLen(catalogDocument) + quotedWireLen("docs") + quotedWireLen("links") + 2
	payloadKeyCost    = quotedWireLen("payload") + 1
)

// TrussBatchControl configures per-batch limits and fault-injection hooks
// on a real Truss store for deterministic tests.
type TrussBatchControl struct {
	MaxOps       int
	OnBatch      func(call int, batch truss.Batch) error
	SyncDir      func(dir string) error
	RenameActive func(oldPath, newPath string) error
	RemoveActive func(path string) error
}

// SetTrussBatchControl attaches test batch controls to a Truss ManagedStore.
func SetTrussBatchControl(store ManagedStore, ctrl TrussBatchControl) {
	ts, ok := store.(*trussStore)
	if !ok {
		panic("SetTrussBatchControl: store is not a Truss store")
	}
	_ = ts.writeMu.Lock(context.Background())
	defer ts.writeMu.Unlock()
	ts.batchMaxOps = ctrl.MaxOps
	ts.customBatchOps = ctrl.MaxOps > 0
	ts.onBatch = ctrl.OnBatch
	ts.syncDirFn = ctrl.SyncDir
	ts.renameActiveFn = ctrl.RenameActive
	ts.removeActiveFn = ctrl.RemoveActive
}

type trussStore struct {
	dir              string
	cache            string
	catalog          *truss.Catalog
	run              string
	lock             *slotLock
	writeMu          rwLock
	mu               rwLock
	active           *local.Store
	activeSlot       string
	staging          *local.Store
	stagingSlot      string
	pointerUncertain bool
	closed           bool
	generation       uint64
	batchMaxBytes    int
	batchMaxOps      int
	customBatchOps   bool
	onBatch          func(call int, batch truss.Batch) error
	syncDirFn        func(string) error
	renameActiveFn   func(oldPath, newPath string) error
	removeActiveFn   func(path string) error
}

type pointerOps struct {
	sync   func(dir string) error
	rename func(oldPath, newPath string) error
	remove func(path string) error
}

func (p pointerOps) normalized() pointerOps {
	if p.sync == nil {
		p.sync = syncDir
	}
	if p.rename == nil {
		p.rename = os.Rename
	}
	if p.remove == nil {
		p.remove = os.Remove
	}
	return p
}

type activeSwitchState uint8

const (
	activeSwitchUnchanged activeSwitchState = iota
	activeSwitchCommitted
	activeSwitchUncertain
)

func otherSlot(slot string) string {
	if slot == slotA {
		return slotB
	}
	return slotA
}

func readActiveSlot(dir string) (string, error) {
	path := filepath.Join(dir, activeSlotFile)
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("invalid active slot pointer %s: expected regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	slot := strings.TrimSpace(string(data))
	if slot != slotA && slot != slotB {
		return "", fmt.Errorf("invalid active slot pointer %s: unexpected value %q", path, slot)
	}
	return slot, nil
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	return errors.Join(syncErr, closeErr)
}

func removeSlotIfInactive(dir, slot string) {
	if slot != slotA && slot != slotB {
		return
	}
	cur, err := readActiveSlot(dir)
	if err != nil || cur == slot {
		return
	}
	_ = os.RemoveAll(filepath.Join(dir, slot))
}

// renameActivePointer writes slot to a synced temp file and renames it onto
// active. It returns renameAttempted=true once ops.rename has been invoked so
// callers know whether the directory entry might already have changed.
func renameActivePointer(dir, slot string, ops pointerOps) (bool, error) {
	ops = ops.normalized()
	tmp, err := os.CreateTemp(dir, ".active-*.tmp")
	if err != nil {
		return false, err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if _, err := tmp.WriteString(slot + "\n"); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	if err := ops.rename(tmpName, filepath.Join(dir, activeSlotFile)); err != nil {
		return true, err
	}
	cleanup = false
	return true, nil
}

func confirmActivePointer(dir, wantSlot string, ops pointerOps) error {
	ops = ops.normalized()
	if err := ops.sync(dir); err != nil {
		return err
	}
	cur, err := readActiveSlot(dir)
	if err != nil {
		return err
	}
	if cur != wantSlot {
		return fmt.Errorf("active slot pointer %q does not match expected %q", cur, wantSlot)
	}
	return nil
}

// writeActiveSlot atomically updates the active slot pointer and fsyncs dir.
// Whenever the on-disk pointer cannot be durably confirmed at either targetSlot
// or prevSlot, it returns activeSwitchUncertain so callers fail closed without
// deleting or mutating either slot.
func writeActiveSlot(dir, targetSlot, prevSlot string, ops pointerOps) (activeSwitchState, error) {
	ops = ops.normalized()
	if targetSlot != slotA && targetSlot != slotB {
		return activeSwitchUnchanged, fmt.Errorf("invalid Truss slot %q", targetSlot)
	}
	attempted, err := renameActivePointer(dir, targetSlot, ops)
	if err != nil {
		if !attempted {
			return activeSwitchUnchanged, err
		}
		if confirmErr := confirmActivePointer(dir, prevSlot, ops); confirmErr != nil {
			return activeSwitchUncertain, errors.Join(err, confirmErr)
		}
		return activeSwitchUnchanged, err
	}
	syncErr := ops.sync(dir)
	if syncErr == nil {
		cur, readErr := readActiveSlot(dir)
		if readErr != nil {
			return activeSwitchUncertain, readErr
		}
		if cur != targetSlot {
			return activeSwitchUncertain, fmt.Errorf("active slot pointer %q does not match committed %q", cur, targetSlot)
		}
		return activeSwitchCommitted, nil
	}
	var revertErr error
	if prevSlot == "" {
		err := ops.remove(filepath.Join(dir, activeSlotFile))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			revertErr = err
		}
	} else {
		_, revertErr = renameActivePointer(dir, prevSlot, ops)
	}
	if revertErr != nil {
		return activeSwitchUncertain, errors.Join(syncErr, revertErr)
	}
	if confirmErr := confirmActivePointer(dir, prevSlot, ops); confirmErr != nil {
		return activeSwitchUncertain, errors.Join(syncErr, confirmErr)
	}
	return activeSwitchUnchanged, syncErr
}

// reconcileUncertainPointer durably confirms or restores the on-disk active
// pointer to activeSlot before any slot may be deleted or mutated. Callers
// must hold s.writeMu.
func (s *trussStore) reconcileUncertainPointer(ctx context.Context, activeSlot string, ops pointerOps) error {
	ops = ops.normalized()
	if err := ops.sync(s.dir); err != nil {
		return fmt.Errorf("confirm Truss active pointer: %w", err)
	}
	diskSlot, err := readActiveSlot(s.dir)
	if err != nil {
		return fmt.Errorf("read Truss active pointer: %w", err)
	}
	if diskSlot != activeSlot {
		if activeSlot == "" {
			if err := ops.remove(filepath.Join(s.dir, activeSlotFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("remove uncertain Truss active pointer: %w", err)
			}
		} else {
			st, err := os.Stat(filepath.Join(s.dir, activeSlot))
			if err != nil || !st.IsDir() {
				return fmt.Errorf("restore Truss active pointer to missing slot %s", activeSlot)
			}
			if _, err := renameActivePointer(s.dir, activeSlot, ops); err != nil {
				return fmt.Errorf("restore Truss active pointer to %s: %w", activeSlot, err)
			}
		}
		if err := confirmActivePointer(s.dir, activeSlot, ops); err != nil {
			return fmt.Errorf("confirm restored Truss active pointer: %w", err)
		}
	}
	if err := s.mu.Lock(ctx); err != nil {
		return err
	}
	if s.closed {
		s.mu.Unlock()
		return errors.New("truss store closed")
	}
	s.pointerUncertain = false
	s.mu.Unlock()
	return nil
}

func cleanupTempActiveFiles(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".active-") && strings.HasSuffix(name, ".tmp") && entry.Type().IsRegular() {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func openLocalSlot(ctx context.Context, slotPath, cache string, catalog *truss.Catalog) (*local.Store, error) {
	db, err := local.Open(ctx, local.Options{Dir: slotPath, Cache: cache, Catalog: catalog})
	if err != nil {
		var refused *local.RefusedError
		if errors.As(err, &refused) && (refused.Reason == "platform" || refused.Reason == "root") {
			return nil, fmt.Errorf("%w: ddx doc browse does not run here; the Truss store needs Linux (amd64 or arm64) or an Apple Silicon Mac running as a non-root user, so Intel Macs, Windows and root sessions are unsupported", err)
		}
		return nil, err
	}
	return db, nil
}

var (
	testOpenLocalSlot func(ctx context.Context, slotPath, cache string, catalog *truss.Catalog) (*local.Store, error)
	testOpenSyncDir   func(dir string) error
)

func cleanupAbandonedSlot(ctx context.Context, dir, slotName, cache string, catalog *truss.Catalog) {
	slotPath := filepath.Join(dir, slotName)
	st, err := os.Lstat(slotPath)
	if err != nil || !st.IsDir() || ctx.Err() != nil {
		return
	}
	openFn := openLocalSlot
	if testOpenLocalSlot != nil {
		openFn = testOpenLocalSlot
	}
	stopCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	db, openErr := openFn(stopCtx, slotPath, cache, catalog)
	cancel()
	if openErr != nil {
		return
	}
	if err := db.Close(); err != nil {
		return
	}
	removeSlotIfInactive(dir, slotName)
}

func OpenTruss(ctx context.Context, dir, cache string) (ManagedStore, error) {
	if dir == "" {
		return nil, errors.New("truss store directory is required")
	}
	if st, err := os.Lstat(dir); err == nil {
		if !st.IsDir() {
			return nil, fmt.Errorf("open Truss store directory %s: path is not a directory", dir)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	lock, err := acquireSlotLock(ctx, filepath.Join(dir, slotsLockFile))
	if err != nil {
		return nil, err
	}
	releaseLock := true
	defer func() {
		if releaseLock {
			_ = lock.Close()
		}
	}()
	catalog, err := truss.OpenCatalog(trussCatalog, truss.CatalogOptions{})
	if err != nil {
		return nil, err
	}
	syncOpenFn := syncDir
	if testOpenSyncDir != nil {
		syncOpenFn = testOpenSyncDir
	}
	if err := syncOpenFn(dir); err != nil {
		return nil, fmt.Errorf("confirm Truss store directory: %w", err)
	}
	activeSlot, err := readActiveSlot(dir)
	if err != nil {
		return nil, err
	}
	cleanupTempActiveFiles(dir)
	openFn := openLocalSlot
	if testOpenLocalSlot != nil {
		openFn = testOpenLocalSlot
	}
	if activeSlot != "" {
		activeDB, err := openFn(ctx, filepath.Join(dir, activeSlot), cache, catalog)
		if err != nil {
			return nil, err
		}
		cleanupAbandonedSlot(ctx, dir, otherSlot(activeSlot), cache, catalog)
		releaseLock = false
		return &trussStore{
			dir:           dir,
			cache:         cache,
			catalog:       catalog,
			run:           rand.Text(),
			lock:          lock,
			active:        activeDB,
			activeSlot:    activeSlot,
			batchMaxBytes: truss.BatchDefaultBytes,
			batchMaxOps:   defaultBatchOps,
		}, nil
	}
	cleanupAbandonedSlot(ctx, dir, slotA, cache, catalog)
	cleanupAbandonedSlot(ctx, dir, slotB, cache, catalog)
	stagingDB, err := openFn(ctx, filepath.Join(dir, slotA), cache, catalog)
	if err != nil {
		return nil, err
	}
	releaseLock = false
	return &trussStore{
		dir:           dir,
		cache:         cache,
		catalog:       catalog,
		run:           rand.Text(),
		lock:          lock,
		staging:       stagingDB,
		stagingSlot:   slotA,
		batchMaxBytes: truss.BatchDefaultBytes,
		batchMaxOps:   defaultBatchOps,
	}, nil
}

func (s *trussStore) Close() error {
	_ = s.writeMu.Lock(context.Background())
	defer s.writeMu.Unlock()
	_ = s.mu.Lock(context.Background())
	defer s.mu.Unlock()
	s.closed = true
	var errs []error
	if s.active != nil {
		errs = append(errs, s.active.Close())
		s.active = nil
	}
	if s.staging != nil {
		errs = append(errs, s.staging.Close())
		s.staging = nil
	}
	if s.lock != nil {
		errs = append(errs, s.lock.Close())
		s.lock = nil
	}
	return errors.Join(errs...)
}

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
	ready         bool
	liveItems     int
	retainedItems int
	nodeDigests   map[[2]string]payloadDigest
	linkDigests   map[string]linkDigest
	deleteNodes   [][2]string
	deleteLinks   []string
}

type writeBudget struct {
	ctx      context.Context
	cancel   context.CancelCauseFunc
	budgetFn func(itemCount int) time.Duration
	start    time.Time
	mu       sync.Mutex
	maxItems int
	timer    *time.Timer
	stopped  bool
}

func newWriteBudget(parent context.Context, initialItems int, budgetFn func(itemCount int) time.Duration) *writeBudget {
	if budgetFn == nil {
		return &writeBudget{ctx: parent}
	}
	ctx, cancel := context.WithCancelCause(parent)
	b := &writeBudget{
		ctx:      ctx,
		cancel:   cancel,
		budgetFn: budgetFn,
		start:    time.Now(),
		maxItems: initialItems,
	}
	b.mu.Lock()
	b.timer = time.AfterFunc(budgetFn(initialItems), func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.stopped {
			return
		}
		if elapsed := time.Since(b.start); elapsed < b.budgetFn(b.maxItems) {
			b.timer.Reset(b.budgetFn(b.maxItems) - elapsed)
			return
		}
		b.cancel(context.DeadlineExceeded)
	})
	b.mu.Unlock()
	return b
}

func (b *writeBudget) Ctx() context.Context { return b.ctx }

func (b *writeBudget) NoteItems(items int) {
	if b.budgetFn == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped || items <= b.maxItems {
		return
	}
	oldBudget := b.budgetFn(b.maxItems)
	newBudget := b.budgetFn(items)
	b.maxItems = items
	if newBudget <= oldBudget {
		return
	}
	rem := newBudget - time.Since(b.start)
	if rem <= 0 {
		b.timer.Stop()
		b.cancel(context.DeadlineExceeded)
		return
	}
	b.timer.Reset(rem)
}

func (b *writeBudget) Close() {
	if b.budgetFn == nil {
		return
	}
	b.mu.Lock()
	b.stopped = true
	b.timer.Stop()
	b.cancel(nil)
	b.mu.Unlock()
}

func (b *writeBudget) Err(err error) error {
	if err == nil || b.budgetFn == nil {
		return err
	}
	if b.ctx.Err() != nil {
		return context.Cause(b.ctx)
	}
	return err
}

func countProjectItems(projects []Project) int {
	total := 0
	for _, p := range projects {
		total += len(p.Nodes) + len(p.Links)
	}
	return total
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

type trussPreparedReplace struct {
	store     *trussStore
	done      bool
	kind      string // "noop", "single", "cold", "warm"
	itemCount int
	single    truss.Batch
	singleOps int
	stageDB   *local.Store
	stageSlot string
	execBatch func(context.Context, *local.Store, truss.Batch) error
	ptrOps    pointerOps
	oldActive *local.Store
	oldSlot   string
	keepStage bool
}

func (p *trussPreparedReplace) ItemCount() int { return p.itemCount }

func (p *trussPreparedReplace) Commit(ctx context.Context) error {
	s := p.store
	switch p.kind {
	case "noop":
		if err := s.mu.Lock(ctx); err != nil {
			return err
		}
		if s.closed {
			s.mu.Unlock()
			return errors.New("truss store closed")
		}
		s.generation++
		s.mu.Unlock()
		return nil

	case "single":
		if err := s.mu.Lock(ctx); err != nil {
			return err
		}
		if s.closed {
			s.mu.Unlock()
			return errors.New("truss store closed")
		}
		err := p.execBatch(ctx, s.active, p.single)
		if err == nil {
			s.generation++
			s.mu.Unlock()
			return nil
		}
		s.mu.Unlock()
		var batchErr *truss.BatchError
		if errors.As(err, &batchErr) && (batchErr.Reason == "too_large" || batchErr.Reason == "work_limit") {
			if p.singleOps == 1 {
				return wrapSingletonBatchError(batchErr, err)
			}
			return ErrRetryStaged
		}
		return err

	case "cold":
		if err := s.mu.Lock(ctx); err != nil {
			return err
		}
		if s.closed {
			s.mu.Unlock()
			return errors.New("truss store closed")
		}
		state, err := writeActiveSlot(s.dir, p.stageSlot, "", p.ptrOps)
		switch state {
		case activeSwitchCommitted:
			s.active = s.staging
			s.activeSlot = s.stagingSlot
			s.staging = nil
			s.stagingSlot = ""
			s.generation++
			p.stageDB = nil
			s.mu.Unlock()
			return nil
		case activeSwitchUncertain:
			p.keepStage = true
			s.pointerUncertain = true
			s.mu.Unlock()
			return err
		default:
			p.keepStage = false
			s.mu.Unlock()
			return err
		}

	case "warm":
		if err := s.mu.Lock(ctx); err != nil {
			return err
		}
		if s.closed {
			s.mu.Unlock()
			return errors.New("truss store closed")
		}
		state, err := writeActiveSlot(s.dir, p.stageSlot, s.activeSlot, p.ptrOps)
		switch state {
		case activeSwitchCommitted:
			p.oldActive, p.oldSlot = s.active, s.activeSlot
			s.active = p.stageDB
			s.activeSlot = p.stageSlot
			s.generation++
			p.stageDB = nil
			s.mu.Unlock()
			return nil
		case activeSwitchUncertain:
			p.keepStage = true
			s.pointerUncertain = true
			s.mu.Unlock()
			return err
		default:
			p.keepStage = false
			s.mu.Unlock()
			return err
		}

	default:
		return fmt.Errorf("unknown prepared replace kind %q", p.kind)
	}
}

func (p *trussPreparedReplace) Discard() {
	if p.done {
		return
	}
	p.done = true
	s := p.store
	if p.stageDB != nil {
		closeErr := p.stageDB.Close()
		if p.kind == "cold" {
			s.staging = nil
			s.stagingSlot = ""
		}
		if !p.keepStage && closeErr == nil {
			removeSlotIfInactive(s.dir, p.stageSlot)
		}
		p.stageDB = nil
	}
	if p.oldActive != nil {
		closeErr := p.oldActive.Close()
		if closeErr == nil {
			removeSlotIfInactive(s.dir, p.oldSlot)
		}
		p.oldActive = nil
	}
	s.writeMu.Unlock()
}

func (s *trussStore) Replace(ctx context.Context, projects []Project, retain []string) error {
	for attempt := 0; attempt < 2; attempt++ {
		prepared, err := s.PrepareReplace(ctx, projects, retain, PrepareOptions{ForceStage: attempt > 0})
		if err != nil {
			return err
		}
		commitErr := prepared.Commit(ctx)
		prepared.Discard()
		if errors.Is(commitErr, ErrRetryStaged) && attempt == 0 {
			continue
		}
		return commitErr
	}
	return ErrRetryStaged
}

func (s *trussStore) PrepareReplace(ctx context.Context, projects []Project, retain []string, opts PrepareOptions) (PreparedReplace, error) {
	if err := validateProjects(ctx, projects); err != nil {
		return nil, err
	}
	if err := validateTrussProjects(ctx, projects); err != nil {
		return nil, err
	}
	desiredItems := countProjectItems(projects)
	budget := newWriteBudget(ctx, max(desiredItems, opts.MinItems), opts.WriteBudget)
	defer budget.Close()
	wctx := budget.Ctx()

	if err := s.writeMu.Lock(wctx); err != nil {
		return nil, budget.Err(err)
	}
	unlockWrite := true
	defer func() {
		if unlockWrite {
			s.writeMu.Unlock()
		}
	}()

	if err := s.mu.RLock(wctx); err != nil {
		return nil, budget.Err(err)
	}
	closed := s.closed
	active := s.active
	activeSlot := s.activeSlot
	pointerUncertain := s.pointerUncertain
	s.mu.RUnlock()
	if closed {
		return nil, errors.New("truss store closed")
	}

	ptrOps := pointerOps{
		sync:   s.syncDirFn,
		rename: s.renameActiveFn,
		remove: s.removeActiveFn,
	}
	// Fail closed before deleting or mutating either slot whenever a prior
	// switch or open left the on-disk active pointer unconfirmed.
	if pointerUncertain {
		if err := s.reconcileUncertainPointer(wctx, activeSlot, ptrOps); err != nil {
			return nil, budget.Err(err)
		}
	}

	maxBytes := s.batchMaxBytes
	if maxBytes <= 0 {
		maxBytes = truss.BatchDefaultBytes
	}
	maxOps := s.batchMaxOps
	if maxOps <= 0 {
		maxOps = defaultBatchOps
	}
	singleMaxBytes := maxBytes
	singleMaxOps := maxOps
	if !s.customBatchOps {
		singleMaxBytes = truss.BatchMaxBytes
		singleMaxOps = singleBatchMaxOps
	}
	onBatch := s.onBatch
	batchCall := 0
	execBatch := func(execCtx context.Context, db *local.Store, batch truss.Batch) error {
		batchCall++
		var err error
		if onBatch != nil {
			err = onBatch(batchCall, batch)
		}
		if err == nil {
			err = db.Write(execCtx, func(tx pgx.Tx) error {
				_, err := db.Graph().ApplyBatch(execCtx, tx, batch)
				return err
			})
		}
		return err
	}

	// Cold start: populate staging slot-a directly with no second PostgreSQL
	// process and publish active only after every batch succeeds.
	if active == nil {
		if s.staging == nil {
			cleanupAbandonedSlot(wctx, s.dir, slotA, s.cache, s.catalog)
			stagingDB, err := openLocalSlot(wctx, filepath.Join(s.dir, slotA), s.cache, s.catalog)
			if err != nil {
				return nil, budget.Err(err)
			}
			s.staging = stagingDB
			s.stagingSlot = slotA
		}
		dropStaging := func() {
			if s.staging == nil {
				return
			}
			closeErr := s.staging.Close()
			slot := s.stagingSlot
			s.staging = nil
			s.stagingSlot = ""
			if closeErr == nil {
				removeSlotIfInactive(s.dir, slot)
			}
		}
		diff, err := s.readLiveDiff(wctx, s.staging, projects, nil, nil)
		if err != nil {
			dropStaging()
			return nil, budget.Err(err)
		}
		if _, err := s.applyFullDiff(wctx, s.staging, projects, diff, maxBytes, maxOps, execBatch); err != nil {
			dropStaging()
			return nil, budget.Err(err)
		}
		unlockWrite = false
		return &trussPreparedReplace{
			store:     s,
			kind:      "cold",
			itemCount: desiredItems,
			stageDB:   s.staging,
			stageSlot: s.stagingSlot,
			ptrOps:    ptrOps,
		}, nil
	}

	// Warm update: try an atomic in-place single ApplyBatch on the active slot
	// first so small edits never swap slots or Truss epochs.
	if !opts.ForceStage {
		diff, err := s.readLiveDiff(wctx, active, projects, retain, func(seen int) {
			budget.NoteItems(max(desiredItems, seen))
		})
		if err != nil {
			return nil, budget.Err(err)
		}
		budget.NoteItems(max(desiredItems+diff.retainedItems, diff.liveItems))
		single, totalOps, fits := buildSingleBatch(projects, diff, singleMaxBytes, singleMaxOps)
		if fits {
			unlockWrite = false
			if totalOps == 0 {
				return &trussPreparedReplace{
					store:     s,
					kind:      "noop",
					itemCount: desiredItems + diff.retainedItems,
				}, nil
			}
			return &trussPreparedReplace{
				store:     s,
				kind:      "single",
				itemCount: desiredItems + diff.retainedItems,
				single:    single,
				singleOps: totalOps,
				execBatch: execBatch,
			}, nil
		}
		// Release live diff digests and partial single batch before opening a
		// second PostgreSQL process for the inactive slot.
		diff = liveDiff{}
		single = truss.Batch{}
	}

	// Multi-batch warm refresh: stage the complete desired set (including
	// retained failed scopes minus dangling links) in the inactive slot so
	// readers keep serving active until Commit swaps pointers atomically.
	if err := wctx.Err(); err != nil {
		return nil, budget.Err(err)
	}
	retained, err := s.readRetainedProjects(wctx, active, projects, retain, func(seen int) {
		budget.NoteItems(desiredItems + seen)
	})
	if err != nil {
		return nil, budget.Err(err)
	}
	stageProjects := make([]Project, 0, len(projects)+len(retained))
	stageProjects = append(stageProjects, projects...)
	stageProjects = append(stageProjects, retained...)
	stageItems := countProjectItems(stageProjects)
	budget.NoteItems(stageItems)

	nextSlot := otherSlot(activeSlot)
	nextPath := filepath.Join(s.dir, nextSlot)
	cleanupAbandonedSlot(wctx, s.dir, nextSlot, s.cache, s.catalog)
	stageDB, err := openLocalSlot(wctx, nextPath, s.cache, s.catalog)
	if err != nil {
		return nil, budget.Err(err)
	}
	keepStageDB := false
	defer func() {
		if !keepStageDB {
			if closeErr := stageDB.Close(); closeErr == nil {
				removeSlotIfInactive(s.dir, nextSlot)
			}
		}
	}()

	diffStage, err := s.readLiveDiff(wctx, stageDB, stageProjects, nil, nil)
	if err != nil {
		return nil, budget.Err(err)
	}
	if _, err := s.applyFullDiff(wctx, stageDB, stageProjects, diffStage, maxBytes, maxOps, execBatch); err != nil {
		return nil, budget.Err(err)
	}
	diffStage = liveDiff{}
	stageProjects = nil
	retained = nil

	keepStageDB = true
	unlockWrite = false
	return &trussPreparedReplace{
		store:     s,
		kind:      "warm",
		itemCount: stageItems,
		stageDB:   stageDB,
		stageSlot: nextSlot,
		ptrOps:    ptrOps,
	}, nil
}

func buildSingleBatch(projects []Project, diff liveDiff, maxBytes, maxOps int) (truss.Batch, int, bool) {
	limitBytes := min(maxBytes, truss.BatchMaxBytes)
	limitOps := min(maxOps, truss.BatchMaxOperations)
	if limitBytes <= batchEnvelopeMargin || limitOps <= 0 {
		return truss.Batch{}, 0, false
	}
	var batch truss.Batch
	used := batchEnvelopeMargin
	totalOps := 0
	var firstIn [4]bool
	firstIn = [4]bool{true, true, true, true}
	addCost := func(array, cost int) bool {
		if totalOps >= limitOps {
			return false
		}
		if firstIn[array] {
			firstIn[array] = false
		} else {
			cost++
		}
		if used+cost > limitBytes {
			return false
		}
		used += cost
		totalOps++
		return true
	}

	for _, project := range projects {
		for _, node := range project.Nodes {
			if diff.ready {
				if existing, ok := diff.nodeDigests[node.Key]; ok && existing == digestRawPayload(node.Fields) {
					continue
				}
			}
			if !addCost(0, nodeBatchBytes(node)) {
				return truss.Batch{}, 0, false
			}
			batch.PutNodes = append(batch.PutNodes, encodeNode(node))
		}
	}
	for _, project := range projects {
		for _, link := range project.Links {
			lk := link.Key[0] + "/" + link.Key[1]
			if diff.ready {
				if existing, ok := diff.linkDigests[lk]; ok {
					delete(diff.linkDigests, lk)
					if existing.source == link.Source.Key && existing.target == link.Target.Key && existing.payload == digestRawPayload(link.Fields) {
						continue
					}
				}
			}
			if !addCost(1, linkBatchBytes(link, lk)) {
				return truss.Batch{}, 0, false
			}
			batch.PutLinks = append(batch.PutLinks, encodeLink(link, lk))
		}
	}
	for lk := range diff.linkDigests {
		diff.deleteLinks = append(diff.deleteLinks, lk)
	}
	if len(diff.deleteLinks) > 0 {
		slices.Sort(diff.deleteLinks)
		for _, lk := range diff.deleteLinks {
			if !addCost(3, deleteLinkBatchBytes(lk)) {
				return truss.Batch{}, 0, false
			}
			batch.DeleteLinks = append(batch.DeleteLinks, truss.LinkRef{Type: linkType, Key: truss.String(lk)})
		}
	}
	if len(diff.deleteNodes) > 0 {
		slices.SortFunc(diff.deleteNodes, func(a, b [2]string) int {
			if c := strings.Compare(a[0], b[0]); c != 0 {
				return c
			}
			return strings.Compare(a[1], b[1])
		})
		for _, key := range diff.deleteNodes {
			if !addCost(2, deleteNodeBatchBytes(key)) {
				return truss.Batch{}, 0, false
			}
			batch.DeleteNodes = append(batch.DeleteNodes, truss.Ref{Type: nodeType, Key: []truss.Value{truss.String(key[0]), truss.String(key[1])}})
		}
	}
	return batch, totalOps, true
}

func (s *trussStore) applyFullDiff(
	ctx context.Context,
	db *local.Store,
	projects []Project,
	diff liveDiff,
	maxBytes, maxOps int,
	execBatch func(context.Context, *local.Store, truss.Batch) error,
) (int, error) {
	batchesWritten := 0
	flush := func(batch truss.Batch) error {
		n, err := s.applyBatchAdaptive(ctx, db, batch, execBatch)
		batchesWritten += n
		return err
	}

	// Phase 1: PutNodes.
	var putNodes []truss.Node
	used := batchEnvelopeMargin
	for _, project := range projects {
		for _, node := range project.Nodes {
			if err := ctx.Err(); err != nil {
				return batchesWritten, err
			}
			if diff.ready {
				if existing, ok := diff.nodeDigests[node.Key]; ok && existing == digestRawPayload(node.Fields) {
					continue
				}
			}
			cost := nodeBatchBytes(node)
			if len(putNodes) > 0 && (used+cost+1 > maxBytes || len(putNodes) >= maxOps) {
				if err := flush(truss.Batch{PutNodes: putNodes}); err != nil {
					return batchesWritten, err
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
			return batchesWritten, err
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
				return batchesWritten, err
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
					return batchesWritten, err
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
			return batchesWritten, err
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
				return batchesWritten, err
			}
			cost := deleteLinkBatchBytes(lk)
			if len(delLinks) > 0 && (used+cost+1 > maxBytes || len(delLinks) >= maxOps) {
				if err := flush(truss.Batch{DeleteLinks: delLinks}); err != nil {
					return batchesWritten, err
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
				return batchesWritten, err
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
				return batchesWritten, err
			}
			cost := deleteNodeBatchBytes(key)
			if len(delNodes) > 0 && (used+cost+1 > maxBytes || len(delNodes) >= maxOps) {
				if err := flush(truss.Batch{DeleteNodes: delNodes}); err != nil {
					return batchesWritten, err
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
				return batchesWritten, err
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
			return batchesWritten, err
		}
	}
	return batchesWritten, nil
}

func rawTrussPayload(fields []truss.Field) json.RawMessage {
	for _, f := range fields {
		if f.Name == "payload" && f.Value.Kind() == "string" {
			return json.RawMessage(f.Value.Text())
		}
	}
	return nil
}

func (s *trussStore) readRetainedProjects(ctx context.Context, db *local.Store, projects []Project, retain []string, onProgress func(seen int)) ([]Project, error) {
	if len(retain) == 0 {
		return nil, nil
	}
	listed := make(map[string]bool, len(projects))
	wantNodes := make(map[[2]string]struct{})
	for _, p := range projects {
		listed[p.Name] = true
		for _, n := range p.Nodes {
			wantNodes[n.Key] = struct{}{}
		}
	}
	retainedSet := make(map[string]bool, len(retain))
	for _, name := range retain {
		if !listed[name] {
			retainedSet[name] = true
		}
	}
	if len(retainedSet) == 0 {
		return nil, nil
	}
	keyPair := func(key []truss.Value) ([2]string, bool) {
		if len(key) != 2 || key[0].Kind() != "string" || key[1].Kind() != "string" {
			return [2]string{}, false
		}
		return [2]string{key[0].Text(), key[1].Text()}, true
	}
	retainedNodes := make(map[[2]string]struct{})
	nodesByProject := make(map[string][]Node, len(retainedSet))
	linksByProject := make(map[string][]Link, len(retainedSet))
	seen := 0

	err := db.Read(ctx, func(tx pgx.Tx) error {
		_, err := db.Graph().Changes(ctx, tx, "", func(change truss.Change) error {
			switch {
			case change.Node != nil:
				key, ok := keyPair(change.Node.Key)
				if !ok || !retainedSet[key[0]] {
					return nil
				}
				retainedNodes[key] = struct{}{}
				nodesByProject[key[0]] = append(nodesByProject[key[0]], Node{
					Ref:    Ref{Type: "document", Key: key},
					Fields: rawTrussPayload(change.Node.Fields),
				})
				seen++
				if onProgress != nil && seen%64 == 0 {
					onProgress(seen)
				}
			case change.Link != nil:
				lk := change.Link.Key.Text()
				proj, id, ok := strings.Cut(lk, "/")
				if !ok || !retainedSet[proj] {
					return nil
				}
				src, sok := keyPair(change.Link.Source.Key)
				dst, dok := keyPair(change.Link.Target.Key)
				if !sok || !dok {
					return nil
				}
				linksByProject[proj] = append(linksByProject[proj], Link{
					Ref:    Ref{Type: "depends_on", Key: [2]string{proj, id}},
					Source: Ref{Type: "document", Key: src},
					Target: Ref{Type: "document", Key: dst},
					Fields: rawTrussPayload(change.Link.Fields),
				})
				seen++
				if onProgress != nil && seen%64 == 0 {
					onProgress(seen)
				}
			}
			return nil
		})
		return err
	})
	if onProgress != nil {
		onProgress(seen)
	}
	if errors.Is(err, truss.ErrNotReady) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	hasNode := func(key [2]string) bool {
		if _, ok := wantNodes[key]; ok {
			return true
		}
		_, ok := retainedNodes[key]
		return ok
	}
	names := make([]string, 0, len(retainedSet))
	for name := range retainedSet {
		if len(nodesByProject[name]) > 0 || len(linksByProject[name]) > 0 {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	out := make([]Project, 0, len(names))
	for _, name := range names {
		nodes := nodesByProject[name]
		slices.SortFunc(nodes, func(a, b Node) int {
			return strings.Compare(a.Key[1], b.Key[1])
		})
		var links []Link
		for _, l := range linksByProject[name] {
			if hasNode(l.Source.Key) && hasNode(l.Target.Key) {
				links = append(links, l)
			}
		}
		slices.SortFunc(links, func(a, b Link) int {
			return strings.Compare(a.Key[1], b.Key[1])
		})
		out = append(out, Project{Name: name, Nodes: nodes, Links: links})
	}
	return out, nil
}

func (s *trussStore) readLiveDiff(ctx context.Context, db *local.Store, projects []Project, retain []string, onProgress func(seen int)) (liveDiff, error) {
	var diff liveDiff
	var listedProjects map[string]bool
	var retainedProjects map[string]bool
	var wantNodes map[[2]string]struct{}
	var retainedNodes map[[2]string]struct{}
	var retainedLinks []retainedLink
	initialized := false
	seen := 0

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

	err := db.Read(ctx, func(tx pgx.Tx) error {
		_, err := db.Graph().Changes(ctx, tx, "", func(change truss.Change) error {
			initMaps()
			switch {
			case change.Node != nil:
				seen++
				if onProgress != nil && seen%64 == 0 {
					onProgress(seen)
				}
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
				seen++
				if onProgress != nil && seen%64 == 0 {
					onProgress(seen)
				}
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
	if onProgress != nil {
		onProgress(seen)
	}
	if errors.Is(err, truss.ErrNotReady) {
		return liveDiff{}, nil
	}
	if err != nil {
		return liveDiff{}, err
	}
	diff.ready = true
	diff.liveItems = seen

	keptRetainedLinks := 0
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
			} else {
				keptRetainedLinks++
			}
		}
	}
	diff.retainedItems = len(retainedNodes) + keptRetainedLinks
	return diff, nil
}

func wrapSingletonBatchError(batchErr *truss.BatchError, err error) error {
	switch batchErr.Reason {
	case "too_large":
		return fmt.Errorf("Truss refused a single graph item as too large for ApplyBatch: %w", err)
	case "work_limit":
		return fmt.Errorf("Truss refused a single graph item for exceeding ApplyBatch work limit: %w", err)
	default:
		return err
	}
}

func (s *trussStore) applyBatchAdaptive(
	ctx context.Context,
	db *local.Store,
	batch truss.Batch,
	execBatch func(context.Context, *local.Store, truss.Batch) error,
) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	err := execBatch(ctx, db, batch)
	if err == nil {
		return 1, nil
	}
	var batchErr *truss.BatchError
	if errors.As(err, &batchErr) && (batchErr.Reason == "too_large" || batchErr.Reason == "work_limit") {
		left, right, ok := splitBatch(batch)
		if ok {
			n1, err := s.applyBatchAdaptive(ctx, db, left, execBatch)
			if err != nil {
				return n1, err
			}
			n2, err := s.applyBatchAdaptive(ctx, db, right, execBatch)
			return n1 + n2, err
		}
		return 0, wrapSingletonBatchError(batchErr, err)
	}
	return 0, err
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
	if err := s.mu.RLock(ctx); err != nil {
		return "", err
	}
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s.closed {
		return "", errors.New("truss store closed")
	}
	if s.generation == 0 || s.active == nil {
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
	err := s.active.Read(ctx, func(tx pgx.Tx) error {
		var err error
		next, err = s.active.Graph().Changes(ctx, tx, cursor, each)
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
var _ StagedStore = (*trussStore)(nil)
