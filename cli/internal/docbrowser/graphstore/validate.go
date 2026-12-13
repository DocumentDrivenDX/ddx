package graphstore

import (
	"context"
	"encoding/json"
	"fmt"
)

const maxRecordBytes = 1 << 20

// validateProjects checks the ddx invariants every replacement must hold
// before the records reach the graph store. An empty project list is valid:
// it empties the library while local records keep the catalog metadata.
func validateProjects(ctx context.Context, projects []Project) error {
	names := make(map[string]bool)
	records := make(map[Ref]bool)
	nodes := make(map[Ref]bool)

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
			if err := addRecord(records, project.Name, node.Ref, node); err != nil {
				return err
			}
			nodes[node.Ref] = true
		}
	}
	for _, project := range projects {
		for _, link := range project.Links {
			if err := ctx.Err(); err != nil {
				return err
			}
			if link.Source.Key[0] != project.Name || !nodes[link.Source] || !nodes[link.Target] {
				return fmt.Errorf("link %v has a missing end or belongs to another source project", link.Ref)
			}
			if err := addRecord(records, project.Name, link.Ref, link); err != nil {
				return err
			}
		}
	}
	return nil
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
