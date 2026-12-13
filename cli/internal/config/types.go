package config

import "strings"

const (
	// BeadQualityModeWarnOnly is the default bead-quality policy: report
	// findings but continue execution.
	BeadQualityModeWarnOnly = "warn-only"
	// BeadQualityModeBlock is the blocking bead-quality policy: valid
	// low-quality findings may park the bead.
	BeadQualityModeBlock = "block"
)

// NewConfig represents the simplified DDx configuration structure
// This aligns with the schema defined in ADR-005 and SD-003
type NewConfig struct {
	Version         string                     `yaml:"version" json:"version"`
	Library         *LibraryConfig             `yaml:"library" json:"library"`
	KnownRepos      map[string]KnownRepoConfig `yaml:"known_repos,omitempty" json:"known_repos,omitempty"`
	Bead            *BeadConfig                `yaml:"bead,omitempty" json:"bead,omitempty"`
	BeadQuality     *BeadQualityConfig         `yaml:"bead-quality,omitempty" json:"bead-quality,omitempty"`
	System          *SystemConfig              `yaml:"system,omitempty" json:"system,omitempty"`
	PersonaBindings map[string]string          `yaml:"persona_bindings,omitempty" json:"persona_bindings,omitempty"`
	UpdateCheck     *UpdateCheckConfig         `yaml:"update_check,omitempty" json:"update_check,omitempty"`
	Git             *GitConfig                 `yaml:"git,omitempty" json:"git,omitempty"`
	Prose           *ProseConfig               `yaml:"prose,omitempty" json:"prose,omitempty"`
	// Intake configures pre-claim intake gates, including the AC quality
	// verifiability check that runs before any execution attempt.
	Intake *IntakeConfig `yaml:"intake,omitempty" json:"intake,omitempty"`
}

// IntakeConfig controls pre-claim intake gates.
type IntakeConfig struct {
	ACQuality *IntakeACQualityConfig `yaml:"ac_quality,omitempty" json:"ac_quality,omitempty"`
}

// IntakeACQualityConfig sets the verifiability threshold for the pre-claim AC
// quality gate. MinScore is the minimum fraction of mechanically classifiable
// (non-prose) ACs required before a bead is eligible for execution. Values
// outside [0, 1] are treated as unset (default 0.5).
type IntakeACQualityConfig struct {
	MinScore *float64 `yaml:"min_score,omitempty" json:"min_score,omitempty"`
}

// BeadQualityConfig controls bead quality gates that run before dispatch.
type BeadQualityConfig struct {
	// Mode selects the bead-quality policy. Empty or unknown values resolve to
	// warn-only.
	Mode string                 `yaml:"mode,omitempty" json:"mode,omitempty"`
	Lint *BeadQualityLintConfig `yaml:"lint,omitempty" json:"lint,omitempty"`
}

// BeadQualityLintConfig controls the pre-dispatch lint threshold behavior.
type BeadQualityLintConfig struct {
	// BlockThresholdScore, when positive, blocks dispatch for valid lint
	// results whose score falls below the threshold. Zero or unset keeps the
	// default warn-only behavior and lets ddx work skip advisory model-backed
	// lint so queue execution is not delayed by non-gating checks.
	BlockThresholdScore *int `yaml:"block_threshold_score,omitempty" json:"block_threshold_score,omitempty"`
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

// defaultACQualityMinScore is the fraction of ACs that must be mechanically
// classifiable (non-prose) for the pre-claim quality gate to pass.
const defaultACQualityMinScore = 0.5

// ResolveACQualityMinScore returns the effective AC quality minimum score.
// Defaults to 0.5 when unset or out of range [0, 1].
func (c *NewConfig) ResolveACQualityMinScore() float64 {
	if c == nil || c.Intake == nil || c.Intake.ACQuality == nil || c.Intake.ACQuality.MinScore == nil {
		return defaultACQualityMinScore
	}
	s := *c.Intake.ACQuality.MinScore
	if s < 0 || s > 1 {
		return defaultACQualityMinScore
	}
	return s
}

// ResolveBeadQualityLintBlockThresholdScore returns the effective lint block
// threshold. Defaults to 0, which means warn-only.
func (c *NewConfig) ResolveBeadQualityLintBlockThresholdScore() int {
	if c == nil || c.BeadQuality == nil || c.BeadQuality.Lint == nil || c.BeadQuality.Lint.BlockThresholdScore == nil {
		return 0
	}
	if *c.BeadQuality.Lint.BlockThresholdScore <= 0 {
		return 0
	}
	return *c.BeadQuality.Lint.BlockThresholdScore
}

// ResolveBeadQualityMode returns the effective bead-quality policy.
// Empty, unknown, or legacy values default to WARN-ONLY.
func (c *NewConfig) ResolveBeadQualityMode() string {
	if c == nil || c.BeadQuality == nil {
		return BeadQualityModeWarnOnly
	}
	switch strings.ToLower(strings.TrimSpace(c.BeadQuality.Mode)) {
	case "", BeadQualityModeWarnOnly:
		return BeadQualityModeWarnOnly
	case BeadQualityModeBlock, "factory":
		return BeadQualityModeBlock
	default:
		return BeadQualityModeWarnOnly
	}
}

// GitConfig represents git integration configuration settings.
type GitConfig struct {
	AutoCommit       string   `yaml:"auto_commit,omitempty" json:"auto_commit,omitempty"`
	CommitPrefix     string   `yaml:"commit_prefix,omitempty" json:"commit_prefix,omitempty"`
	CheckpointPrefix string   `yaml:"checkpoint_prefix,omitempty" json:"checkpoint_prefix,omitempty"`
	PostLandCommand  []string `yaml:"post_land_command,omitempty" json:"post_land_command,omitempty"`
	// LargeDeletionLineThreshold controls Land()'s per-file deletion safety
	// gate. Zero or unset uses the binary default.
	LargeDeletionLineThreshold int `yaml:"large_deletion_line_threshold,omitempty" json:"large_deletion_line_threshold,omitempty"`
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

// BeadConfig represents bead tracker configuration settings.
type BeadConfig struct {
	IDPrefix string `yaml:"id_prefix,omitempty" json:"id_prefix,omitempty"`
	// Backend selects the storage backend ("jsonl", "bd", "br", or "axon").
	// Default is "jsonl". Overridden by the DDX_BEAD_BACKEND environment
	// variable when set. The config value is honored directly by the store
	// factory, so backend: axon selects Axon without an extra opt-in flag.
	Backend string `yaml:"backend,omitempty" json:"backend,omitempty"`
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
	if c.Bead == nil {
		c.Bead = &BeadConfig{}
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
