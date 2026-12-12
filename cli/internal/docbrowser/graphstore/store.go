// Package graphstore defines the document browser's graph storage contract.
package graphstore

import (
	"context"
	"encoding/json"
	"errors"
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

type Change struct {
	Node        *Node
	Link        *Link
	DeletedNode *Ref
	DeletedLink *Ref
}

var (
	ErrNotReady  = errors.New("no generation yet")
	ErrStartOver = errors.New("ask again with no position")
)

type Store interface {
	// Replace publishes the complete, nonempty project set atomically. Projects
	// omitted from the set are removed, and all link ends must exist in the set.
	Replace(ctx context.Context, projects []Project) error

	// CopyChanges emits native Weft copy items. The empty position asks for a
	// full graph, and the current position emits nothing. If a read fails,
	// including ErrStartOver, discard the position and any items delivered.
	CopyChanges(ctx context.Context, after Position, each func(json.RawMessage) error) (Position, error)
}

// LegacyStore serves the format-1 page from Memory.
type LegacyStore interface {
	Store
	// Changes calls each once per changed type and key, in no set order. The
	// empty position asks for everything, and a current position gives nothing.
	// Invalidated positions return ErrStartOver. Discard the position and any
	// changes already delivered if the call returns an error.
	Changes(ctx context.Context, after Position, each func(Change) error) (Position, error)
}

// ManagedStore owns a backend that the browser closes on shutdown or fallback.
type ManagedStore interface {
	Store
	Close() error
}
