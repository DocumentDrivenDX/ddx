// Package graphstore defines the document browser's graph storage contract.
package graphstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Ref identifies one record by its type and [project, id] key.
type Ref struct {
	Type string    `json:"type"`
	Key  [2]string `json:"key"`
}

type Node struct {
	Ref
	Fields json.RawMessage `json:"fields"`
}

type Link struct {
	Ref
	Source Ref             `json:"source"`
	Target Ref             `json:"target"`
	Fields json.RawMessage `json:"fields"`
}

type Project struct {
	Name  string
	Nodes []Node
	Links []Link // Links that start in this project.
}

type Position string

var (
	ErrNotReady    = errors.New("no generation yet")
	ErrStartOver   = errors.New("ask again with no position")
	ErrRetryStaged = errors.New("retry replace with staged slot swap")
)

type Store interface {
	// Replace publishes the complete project set atomatically. Projects
	// omitted from the set are removed unless retain names them as configured
	// projects whose scan failed this run; a retained project keeps its stored
	// scope untouched. All link ends must exist in the set, and a project
	// without documents contributes catalog metadata only. An empty set empties
	// the library.
	Replace(ctx context.Context, projects []Project, retain []string) error

	// CopyChanges emits native Weft copy items. The empty position asks for a
	// full graph, and the current position emits nothing. If a read fails,
	// including ErrStartOver, discard the position and any items delivered.
	CopyChanges(ctx context.Context, after Position, each func(json.RawMessage) error) (Position, error)
}

// PrepareOptions configures staged replacement and dynamic write budgeting.
type PrepareOptions struct {
	ForceStage  bool
	MinItems    int
	WriteBudget func(itemCount int) time.Duration
}

// PreparedReplace represents a validated refresh waiting to commit under the
// caller's short publication lock. Callers must call Discard after Commit (or
// if Commit is skipped) to close superseded slots and release write ownership.
type PreparedReplace interface {
	Commit(ctx context.Context) error
	Discard()
	ItemCount() int
}

// StagedStore stages multi-batch refreshes outside reader locks so readers
// continue serving the prior generation until Commit swaps pointers.
type StagedStore interface {
	// PrepareReplace validates projects and prepares either an in-place
	// single-batch update (unless opts.ForceStage is true) or a staged slot
	// swap. If an in-place single-batch Commit returns ErrRetryStaged, the
	// caller must Discard it, release its publication lock, and retry with
	// opts.ForceStage true.
	PrepareReplace(ctx context.Context, projects []Project, retain []string, opts PrepareOptions) (PreparedReplace, error)
}

// ManagedStore owns a backend that the browser closes on shutdown.
type ManagedStore interface {
	Store
	Close() error
}
