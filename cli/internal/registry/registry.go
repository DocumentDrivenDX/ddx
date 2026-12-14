package registry

import (
	"fmt"
	"strings"
)

// PackageType represents the type of a registry package.
type PackageType string

const (
	PackageTypeWorkflow     PackageType = "workflow"
	PackageTypePlugin       PackageType = "plugin"
	PackageTypePersonaPack  PackageType = "persona-pack"
	PackageTypeTemplatePack PackageType = "template-pack"
	PackageTypeResource     PackageType = "resource"
)

// InstallMapping describes a source→target copy during installation.
type InstallMapping struct {
	Source string `yaml:"source"`
	Target string `yaml:"target"`
}

// PackageInstall describes what to copy during installation.
type PackageInstall struct {
	Root       *InstallMapping  `yaml:"root,omitempty"`       // plugin root (e.g., .ddx/plugins/helix)
	Skills     []InstallMapping `yaml:"skills,omitempty"`     // skills directories (copied to each target)
	Scripts    *InstallMapping  `yaml:"scripts,omitempty"`    // scripts/binaries
	Symlinks   []SymlinkMapping `yaml:"symlinks,omitempty"`   // post-install symlinks
	Executable []string         `yaml:"executable,omitempty"` // paths (relative to root) that must be executable
}

// SymlinkMapping describes a symlink to create during installation.
type SymlinkMapping struct {
	Source string `yaml:"source"` // the source path (relative to install root)
	Target string `yaml:"target"` // the target path (where symlink points)
}

// PackageDoctorConfig is the optional `doctor` section of package.yaml.
// `ddx doctor` loads required marketplace plugins from this section rather
// than hardcoding the normal requirement list.
type PackageDoctorConfig struct {
	RequiredMarketplacePlugins []MarketplacePluginRequirement `yaml:"required_marketplace_plugins,omitempty"`
}

// MarketplacePluginRequirement is one marketplace plugin that doctor should
// check. Availability is determined only from Skills and/or Paths hints —
// never from DDx package-layer presence (project/global/baked-in).
//
// Availability sources (deterministic; doctor never shells out to npx):
//   - Skills: a skill directory is available if it exists as a directory
//     (relative paths resolve against the project root; ~ is expanded).
//   - Paths: a plugin metadata path is available if the file or directory
//     exists (same path resolution).
//
// A plugin is available if any configured hint exists.
type MarketplacePluginRequirement struct {
	Marketplace string   `yaml:"marketplace"`
	Plugin      string   `yaml:"plugin"`
	Install     string   `yaml:"install"`
	Skills      []string `yaml:"skills,omitempty"`
	Paths       []string `yaml:"paths,omitempty"`
}

// Package describes a single installable package.
type Package struct {
	Name        string              `yaml:"name"`
	Version     string              `yaml:"version"`
	Description string              `yaml:"description"`
	Type        PackageType         `yaml:"type"`
	Source      string              `yaml:"source"`
	APIVersion  string              `yaml:"api_version,omitempty"`
	Install     PackageInstall      `yaml:"install"`
	Keywords    []string            `yaml:"keywords,omitempty"`
	Doctor      PackageDoctorConfig `yaml:"doctor,omitempty"`
	// Extra captures top-level keys not recognized by this DDx version so
	// newer manifests can keep their unknown fields in memory without
	// silently dropping them. See SD-018 "Manifest Versioning". Not
	// marshaled via `yaml:"-"` so callers must preserve it explicitly.
	Extra map[string]any `yaml:"-"`
}

// Registry holds the list of known packages.
type Registry struct {
	Packages []Package
}

// BuiltinRegistry returns the built-in registry of known packages.
func BuiltinRegistry() *Registry {
	return &Registry{
		Packages: []Package{
			{
				// Version is intentionally empty: released binaries install and
				// update the default plugin from their own release tag, and dev
				// builds look up the latest GitHub release (see
				// cmd.resolvePluginVersion). A hardcoded pin here once named
				// 0.4.7, a tag that was never published, so offline installs of
				// the fallback version 404'd.
				Name:        "ddx",
				Description: "DDx default library: prompts, personas, MCP configs, environments, skills",
				Type:        PackageTypePlugin,
				Source:      "https://github.com/DocumentDrivenDX/ddx",
				Install: PackageInstall{
					Root: &InstallMapping{
						Source: "library",
						Target: ".ddx/plugins/ddx",
					},
					Skills: []InstallMapping{
						{Source: ".agents/skills/", Target: ".agents/skills/"},
						{Source: ".agents/skills/", Target: ".claude/skills/"},
					},
				},
				Keywords: []string{"library", "prompts", "personas", "mcp", "default", "skills"},
			},
			{
				Name:        "helix",
				Version:     "0.3.2",
				Description: "Supervisory autopilot for AI-assisted software delivery",
				Type:        PackageTypeWorkflow,
				Source:      "https://github.com/DocumentDrivenDX/helix",
				Install: PackageInstall{
					// Plugin installs are project-local (FEAT-015): the tree
					// lives under .ddx/plugins/<name>/, never in $HOME.
					Root: &InstallMapping{
						Source: ".",
						Target: ".ddx/plugins/helix",
					},
					// Skills installed to project-local skill directories.
					// skills.Install copies real files into both .agents/skills/
					// and .claude/skills/ regardless of mapping target.
					Skills: []InstallMapping{
						{Source: ".agents/skills/", Target: ".agents/skills/"},
						{Source: ".agents/skills/", Target: ".claude/skills/"},
					},
				},
				Keywords: []string{"workflow", "methodology", "ai", "development"},
			},
		},
	}
}

// Find returns the package with the given name, or an error if not found.
func (r *Registry) Find(name string) (*Package, error) {
	for i := range r.Packages {
		if r.Packages[i].Name == name {
			return &r.Packages[i], nil
		}
	}
	return nil, fmt.Errorf("package %q not found in registry", name)
}

// Search returns all packages whose name, description, or keywords contain the query.
func (r *Registry) Search(query string) []Package {
	q := strings.ToLower(query)
	var results []Package
	for _, pkg := range r.Packages {
		if matchesQuery(pkg, q) {
			results = append(results, pkg)
		}
	}
	return results
}

func matchesQuery(pkg Package, query string) bool {
	if strings.Contains(strings.ToLower(pkg.Name), query) {
		return true
	}
	if strings.Contains(strings.ToLower(pkg.Description), query) {
		return true
	}
	if strings.Contains(strings.ToLower(string(pkg.Type)), query) {
		return true
	}
	for _, kw := range pkg.Keywords {
		if strings.Contains(strings.ToLower(kw), query) {
			return true
		}
	}
	return false
}

// IsResourcePath returns true if name looks like a resource path (e.g. "persona/foo").
func IsResourcePath(name string) bool {
	return strings.Contains(name, "/")
}
