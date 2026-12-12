package graphstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
)

const maxRecordBytes = 1 << 20

// Memory retains only the current generation. Its zero value is ready to use.
type Memory struct {
	mu      sync.RWMutex
	run     string
	counter uint64
	current *generation
}

type generation struct {
	position Position
	nodes    []Node
	links    []Link
}

func (m *Memory) Replace(ctx context.Context, projects []Project) error {
	next, err := buildGeneration(ctx, projects)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.run == "" {
		m.run = rand.Text()
	}
	m.counter++
	next.position = Position(m.run + "-" + strconv.FormatUint(m.counter, 10))
	m.current = next
	return nil
}

func buildGeneration(ctx context.Context, projects []Project) (*generation, error) {
	if len(projects) == 0 {
		return nil, errors.New("replacement requires at least one project")
	}
	next := &generation{}
	names := make(map[string]bool)
	records := make(map[Ref]bool)
	nodes := make(map[Ref]bool)

	for _, project := range projects {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if project.Name == "" || names[project.Name] {
			return nil, fmt.Errorf("empty or duplicate project name %q", project.Name)
		}
		names[project.Name] = true
		for _, node := range project.Nodes {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := addRecord(records, project.Name, node.Ref, node); err != nil {
				return nil, err
			}
			node.Fields = bytes.Clone(node.Fields)
			next.nodes = append(next.nodes, node)
			nodes[node.Ref] = true
		}
	}
	for _, project := range projects {
		for _, link := range project.Links {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if link.Source.Key[0] != project.Name || !nodes[link.Source] || !nodes[link.Target] {
				return nil, fmt.Errorf("link %v has a missing end or belongs to another source project", link.Ref)
			}
			if err := addRecord(records, project.Name, link.Ref, link); err != nil {
				return nil, err
			}
			link.Fields = bytes.Clone(link.Fields)
			next.links = append(next.links, link)
		}
	}
	return next, nil
}

func addRecord(records map[Ref]bool, project string, ref Ref, record any) error {
	if ref.Type == "" || ref.Key[0] != project || ref.Key[1] == "" {
		return fmt.Errorf("invalid record %v in project %q", ref, project)
	}
	if records[ref] {
		return fmt.Errorf("duplicate record %v", ref)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode record %v: %w", ref, err)
	}
	if len(encoded) > maxRecordBytes {
		return fmt.Errorf("record %v exceeds 1 MiB", ref)
	}
	records[ref] = true
	return nil
}

func (m *Memory) Changes(ctx context.Context, after Position, each func(Change) error) (Position, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	m.mu.RLock()
	current := m.current
	m.mu.RUnlock()
	if current == nil {
		return "", ErrNotReady
	}
	if after == current.position {
		return current.position, nil
	}
	if after != "" {
		return "", ErrStartOver
	}

	// Captured generations are immutable, so callbacks can run outside the lock.
	for _, node := range current.nodes {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		node.Fields = bytes.Clone(node.Fields)
		if err := each(Change{Node: &node}); err != nil {
			return "", err
		}
	}
	for _, link := range current.links {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		link.Fields = bytes.Clone(link.Fields)
		if err := each(Change{Link: &link}); err != nil {
			return "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return current.position, nil
}

var _ Store = (*Memory)(nil)
