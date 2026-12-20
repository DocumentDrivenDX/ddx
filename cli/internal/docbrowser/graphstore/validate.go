package graphstore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

const maxRecordBytes = 1 << 20

// validateProjects checks the ddx invariants every replacement must hold
// before the records reach the graph store. An empty project list is valid:
// it empties the library while local records keep the catalog metadata.
func validateProjects(ctx context.Context, projects []Project) error {
	names := make(map[string]bool, len(projects))
	totalNodes := 0
	for _, project := range projects {
		totalNodes += len(project.Nodes)
	}
	nodes := make(map[Ref]bool, totalNodes)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)

	for _, project := range projects {
		if err := ctx.Err(); err != nil {
			return err
		}
		if project.Name == "" || names[project.Name] {
			return fmt.Errorf("empty or duplicate project name %q", project.Name)
		}
		names[project.Name] = true
		for _, node := range project.Nodes {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := validateRecord(nodes, project.Name, node.Ref, node, &buf, enc); err != nil {
				return err
			}
			nodes[node.Ref] = true
		}
	}
	for _, project := range projects {
		seenLinks := make(map[Ref]bool, len(project.Links))
		for _, link := range project.Links {
			if err := ctx.Err(); err != nil {
				return err
			}
			if link.Source.Key[0] != project.Name || !nodes[link.Source] || !nodes[link.Target] {
				return fmt.Errorf("link %v has a missing end or belongs to another source project", link.Ref)
			}
			if nodes[link.Ref] {
				return fmt.Errorf("duplicate record %v", link.Ref)
			}
			if err := validateRecord(seenLinks, project.Name, link.Ref, link, &buf, enc); err != nil {
				return err
			}
			seenLinks[link.Ref] = true
		}
	}
	return nil
}

func validateRecord(seen map[Ref]bool, project string, ref Ref, record any, buf *bytes.Buffer, enc *json.Encoder) error {
	if ref.Type == "" || ref.Key[0] != project || ref.Key[1] == "" {
		return fmt.Errorf("invalid record %v in project %q", ref, project)
	}
	if seen[ref] {
		return fmt.Errorf("duplicate record %v", ref)
	}
	buf.Reset()
	if err := enc.Encode(record); err != nil {
		return fmt.Errorf("encode record %v: %w", ref, err)
	}
	if buf.Len()-1 > maxRecordBytes {
		return fmt.Errorf("record %v exceeds 1 MiB", ref)
	}
	return nil
}
