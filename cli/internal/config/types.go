package config

// NewConfig represents the simplified DDx configuration structure
// This aligns with the schema defined in ADR-005 and SD-003
type NewConfig struct {
	Version         string                     `yaml:"version" json:"version"`
	Library         *LibraryConfig             `yaml:"library" json:"library"`
	KnownRepos      map[string]KnownRepoConfig `yaml:"known_repos,omitempty" json:"known_repos,omitempty"`
	System          *SystemConfig              `yaml:"system,omitempty" json:"system,omitempty"`
	PersonaBindings map[string]string          `yaml:"persona_bindings,omitempty" json:"persona_bindings,omitempty"`
	UpdateCheck     *UpdateCheckConfig         `yaml:"update_check,omitempty" json:"update_check,omitempty"`
	Prose           *ProseConfig               `yaml:"prose,omitempty" json:"prose,omitempty"`
}

// ProseConfig controls the deterministic prose-quality workflow.
type ProseConfig struct {
	Mode       string                 `yaml:"mode,omitempty" json:"mode,omitempty"`
	Severity   string                 `yaml:"severity,omitempty" json:"severity,omitempty"`
	Policy     string                 `yaml:"policy,omitempty" json:"policy,omitempty"`
	Runner     string                 `yaml:"runner,omitempty" json:"runner,omitempty"`
	Includes   []string               `yaml:"includes,omitempty" json:"includes,omitempty"`
	Excludes   []string               `yaml:"excludes,omitempty" json:"excludes,omitempty"`
	Vocabulary *ProseVocabularyConfig `yaml:"vocabulary,omitempty" json:"vocabulary,omitempty"`
}

// ProseVocabularyConfig configures project terms to preserve or reject.
type ProseVocabularyConfig struct {
	Accept []string `yaml:"accept,omitempty" json:"accept,omitempty"`
	Reject []string `yaml:"reject,omitempty" json:"reject,omitempty"`
}

// SystemConfig represents system-level configuration settings
type SystemConfig struct {
	MetaPrompt *string `yaml:"meta_prompt,omitempty" json:"meta_prompt,omitempty"`
}

// LibraryConfig represents library configuration settings
type LibraryConfig struct {
	Path       string            `yaml:"path,omitempty" json:"path,omitempty"`
	Repository *RepositoryConfig `yaml:"repository" json:"repository"`
}

// RepositoryConfig represents repository settings for the new format
type RepositoryConfig struct {
	URL    string `yaml:"url" json:"url"`
	Branch string `yaml:"branch" json:"branch"`
}

// KnownRepoConfig names a repository alias DDx can resolve for cross-repo
// references. A repo entry must choose either a local path or a federation
// node/project pair, not both.
type KnownRepoConfig struct {
	Path      string `yaml:"path,omitempty" json:"path,omitempty"`
	NodeID    string `yaml:"node_id,omitempty" json:"node_id,omitempty"`
	ProjectID string `yaml:"project_id,omitempty" json:"project_id,omitempty"`
}

// UpdateCheckConfig represents update checking settings
type UpdateCheckConfig struct {
	Enabled   bool   `yaml:"enabled"`
	Frequency string `yaml:"frequency"` // Duration: "24h", "12h", etc.
}

// DefaultNewConfig returns a new config with default values applied
func DefaultNewConfig() *NewConfig {
	return &NewConfig{
		Version: "1.0",
		Library: &LibraryConfig{
			Path: ".ddx/plugins/ddx",
			Repository: &RepositoryConfig{
				URL:    "https://github.com/DocumentDrivenDX/ddx-library",
				Branch: "main",
			},
		},
		PersonaBindings: make(map[string]string),
		UpdateCheck: &UpdateCheckConfig{
			Enabled:   true,
			Frequency: "24h",
		},
	}
}

// DefaultConfig is an alias for DefaultNewConfig for compatibility
var DefaultConfig = DefaultNewConfig()

// GetMetaPrompt returns the meta-prompt path, defaulting to focused.md if unset
// Returns empty string if explicitly set to null/empty (disabled)
func (c *NewConfig) GetMetaPrompt() string {
	if c.System == nil || c.System.MetaPrompt == nil {
		// Unset: return default
		return "claude/system-prompts/focused.md"
	}
	// Explicitly set (could be empty string to disable)
	return *c.System.MetaPrompt
}

// ApplyDefaults ensures all required fields have default values
func (c *NewConfig) ApplyDefaults() {
	if c.Version == "" {
		c.Version = "1.0"
	}
	if c.Library == nil {
		c.Library = &LibraryConfig{
			Path: ".ddx/plugins/ddx",
			Repository: &RepositoryConfig{
				URL:    "https://github.com/DocumentDrivenDX/ddx-library",
				Branch: "main",
			},
		}
	} else {
		if c.Library.Path == "" {
			c.Library.Path = ".ddx/plugins/ddx"
		}
		if c.Library.Repository == nil {
			c.Library.Repository = &RepositoryConfig{
				URL:    "https://github.com/DocumentDrivenDX/ddx-library",
				Branch: "main",
			}
		} else {
			if c.Library.Repository.URL == "" {
				c.Library.Repository.URL = "https://github.com/DocumentDrivenDX/ddx-library"
			}
			if c.Library.Repository.Branch == "" {
				c.Library.Repository.Branch = "main"
			}
		}
	}
	if c.PersonaBindings == nil {
		c.PersonaBindings = make(map[string]string)
	}
	if c.UpdateCheck == nil {
		c.UpdateCheck = &UpdateCheckConfig{
			Enabled:   true,
			Frequency: "24h",
		}
	} else {
		if c.UpdateCheck.Frequency == "" {
			c.UpdateCheck.Frequency = "24h"
		}
	}
}
