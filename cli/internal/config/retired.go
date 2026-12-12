package config

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// retirableKeys are top-level settings that leave the schema as their features
// are removed. While a key is still in the schema it is validated and used as
// before. Once it is gone, files that carry it still load: the key is skipped
// when reading, and its block stays in the file as it is. Keys that were never
// valid do not belong here.
var retirableKeys = []string{
	"agent", "cost", "evidence_caps", "executions", "git",
	"review_max_retries", "server", "triage", "workers",
}

// retired reports whether key is a setting that the schema no longer defines.
func retired(key string) bool {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if !slices.Contains(retirableKeys, key) || json.Unmarshal(schemaJSON, &schema) != nil {
		return false
	}
	_, defined := schema.Properties[key]
	return !defined
}

// SchemaForTest gives tests the schema that decides which settings are retired.
func SchemaForTest() *[]byte { return &schemaJSON }

// Setting is one change to a settings file. Key is a dotted path.
type Setting struct {
	Key   string
	Value any
}

// ParseSettings loads the text of a settings file. Use it on new text before
// replacing the old.
func ParseSettings(path string, data []byte) (*Config, error) {
	loader, err := NewConfigLoaderWithWorkingDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	return loader.parse(path, data)
}

// EditSettings changes settings in the text of a file and leaves the rest of
// it alone, including comments and retired blocks.
func EditSettings(data []byte, settings ...Setting) ([]byte, error) {
	if len(settings) == 0 {
		return data, nil
	}
	doc, err := parseSettingsTree(data)
	if err != nil {
		return nil, err
	}
	for _, s := range settings {
		node := doc.Content[0]
		for _, part := range strings.Split(s.Key, ".") {
			if node, err = child(node, part); err != nil {
				return nil, fmt.Errorf("setting %s: %w", s.Key, err)
			}
		}
		head, line, foot := node.HeadComment, node.LineComment, node.FootComment
		if err := node.Encode(s.Value); err != nil {
			return nil, fmt.Errorf("setting %s: %w", s.Key, err)
		}
		node.HeadComment, node.LineComment, node.FootComment = head, line, foot
	}
	return yaml.Marshal(doc)
}

// ResetSettings returns the default settings plus the retired blocks of data.
// Text that is not valid YAML contributes nothing.
func ResetSettings(data []byte) ([]byte, error) {
	defaults, err := yaml.Marshal(DefaultConfig)
	if err != nil {
		return nil, err
	}
	old, err := parseSettingsTree(data)
	if err != nil {
		return defaults, nil
	}
	doc, err := parseSettingsTree(defaults)
	if err != nil {
		return nil, err
	}
	for i := 0; i+1 < len(old.Content[0].Content); i += 2 {
		if pair := old.Content[0].Content[i : i+2]; retired(pair[0].Value) {
			doc.Content[0].Content = append(doc.Content[0].Content, pair...)
		}
	}
	return yaml.Marshal(doc)
}

// withoutRetired drops the retired blocks, so that nothing decodes or checks
// them. Text without any is returned as it is.
func withoutRetired(data []byte) []byte {
	doc, err := parseSettingsTree(data)
	if err != nil {
		return data // the caller reports syntax errors
	}
	root, dropped := doc.Content[0], false
	for i := 0; i+1 < len(root.Content); {
		if retired(root.Content[i].Value) {
			root.Content, dropped = slices.Delete(root.Content, i, i+2), true
			continue
		}
		i += 2
	}
	if !dropped {
		return data
	}
	active, err := yaml.Marshal(doc)
	if err != nil {
		return data
	}
	return active
}

// parseSettingsTree parses a settings file into a mapping in which every alias
// is replaced by what it stands for, so blocks can be moved independently.
func parseSettingsTree(data []byte) (*yaml.Node, error) {
	var decoded map[string]any // rejects cyclic and exploding aliases
	if err := yaml.Unmarshal(data, &decoded); err != nil {
		return nil, fmt.Errorf("failed to parse config YAML: %w", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse config YAML: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}, nil
	}
	doc.Content[0] = resolveAliases(doc.Content[0])
	return &doc, nil
}

func resolveAliases(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		return resolveAliases(node.Alias)
	}
	resolved := *node
	resolved.Anchor, resolved.Content = "", nil
	var merged []*yaml.Node
	for i, c := range node.Content {
		if node.Kind == yaml.MappingNode && node.Content[i&^1].Tag == "!!merge" {
			if i%2 == 1 {
				merged = append(merged, resolveAliases(c))
			}
			continue
		}
		resolved.Content = append(resolved.Content, resolveAliases(c))
	}
	// A merged key counts only where the mapping does not set it itself.
	for _, m := range merged {
		sources := []*yaml.Node{m}
		if m.Kind == yaml.SequenceNode {
			sources = m.Content
		}
		for _, source := range sources {
			for i := 0; i+1 < len(source.Content); i += 2 {
				if find(&resolved, source.Content[i].Value) == nil {
					resolved.Content = append(resolved.Content, source.Content[i], source.Content[i+1])
				}
			}
		}
	}
	return &resolved
}

func find(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

// child returns the value of key, and adds an empty one if it is missing.
func child(mapping *yaml.Node, key string) (*yaml.Node, error) {
	if mapping.Kind == 0 || mapping.Tag == "!!null" {
		*mapping = yaml.Node{Kind: yaml.MappingNode}
	}
	if mapping.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%q is not below a mapping", key)
	}
	if value := find(mapping, key); value != nil {
		return value, nil
	}
	value := &yaml.Node{}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, value)
	return value, nil
}
