package docgraph

import (
	"bytes"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// Ref retains an authored reference and the context in which it appears.
type Ref struct {
	Origin, Kind, Raw, Target string
}

type Parsed struct {
	Document    *Document
	Frontmatter string
	Body        string
	Refs        []Ref
}

// ParseContent parses a graph document and keeps its source text and references.
func ParseContent(path string, content []byte) (*Parsed, error) {
	fm, body, err := ParseFrontmatter(content)
	if err != nil {
		return nil, err
	}
	if !fm.HasFrontmatter {
		firstLine, _, _ := bytes.Cut(content, []byte("\n"))
		if bytes.Equal(bytes.TrimRight(firstLine, "\r"), []byte("---")) {
			return nil, fmt.Errorf("frontmatter has no closing --- line")
		}
	}
	if !fm.HasFrontmatter || fm.Doc.ID == "" {
		return nil, fmt.Errorf("%w in %s", ErrNotDocGraphDocument, path)
	}
	if observed := len(fm.Doc.Prompt); observed > docgraphPromptCapBytes {
		return nil, fmt.Errorf(
			"%w: document %q at %s prompt metadata is %d bytes, cap %d bytes (configurable via .ddx/config.yaml:evidence_caps.max_prompt_bytes)",
			ErrPromptMetadataOversize, fm.Doc.ID, path, observed, docgraphPromptCapBytes)
	}

	review := ReviewMetadata{
		SelfHash:   fm.Doc.Review.SelfHash,
		ReviewedAt: fm.Doc.Review.ReviewedAt,
		Deps:       fm.Doc.Review.Deps,
	}
	if review.Deps == nil {
		review.Deps = map[string]string{}
	}
	hash, err := HashDocument(fm.Raw, body)
	if err != nil {
		return nil, err
	}
	doc := &Document{
		ID:            fm.Doc.ID,
		Title:         extractTitle([]byte(body)),
		Status:        fm.Doc.Status,
		DependsOn:     dedupeSortedStrings(fm.Doc.DependsOn),
		Inputs:        dedupeSortedStrings(fm.Doc.Inputs),
		Review:        review,
		ParkingLot:    fm.Doc.ParkingLot,
		Prompt:        fm.Doc.Prompt,
		ExecDef:       fm.Doc.Exec,
		body:          body,
		bodyLinkTexts: extractBodyLinks(body),
		frontmatter:   fm.Raw,
		contentHash:   hash,
	}
	source, _, _ := splitFrontmatter(content)
	return &Parsed{
		Document: doc, Frontmatter: source, Body: body, Refs: extractRefs(fm, doc.bodyLinkTexts),
	}, nil
}

func extractRefs(fm Frontmatter, wikilinks []string) []Ref {
	var refs []Ref
	seen := make(map[[3]string]bool)
	add := func(origin, kind, raw, target string) {
		target = strings.TrimSpace(target)
		key := [3]string{origin, kind, target}
		if target == "" || seen[key] {
			return
		}
		seen[key] = true
		refs = append(refs, Ref{Origin: origin, Kind: kind, Raw: raw, Target: target})
	}

	for _, input := range fm.Doc.DependsOn {
		add("depends_on", "", input, input)
	}
	for _, input := range fm.Doc.Inputs {
		target := strings.TrimSpace(input)
		selector, value, qualified := strings.Cut(target, ":")
		if qualified {
			switch selector {
			case "node", "refs":
				target = value
			case "code_refs", "paths":
				continue
			}
		}
		add("inputs", "", input, target)
	}
	if ddx := findMappingValue(fm.Raw, "ddx"); ddx != nil {
		if links := findMappingValue(ddx, "links"); links != nil && links.Kind == yaml.SequenceNode {
			for _, entry := range links.Content {
				id := yamlString(findMappingValue(entry, "id"))
				add("links", yamlString(findMappingValue(entry, "kind")), id, id)
			}
		}
	}
	for _, text := range wikilinks {
		add("body", "", text, text)
	}
	return refs
}

func yamlString(node *yaml.Node) string {
	if node != nil && node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
		return node.Value
	}
	return ""
}
