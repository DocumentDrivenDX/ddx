package cmd

import (
	"context"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	"github.com/DocumentDrivenDX/ddx/internal/registry"
	"github.com/DocumentDrivenDX/ddx/internal/registry/defaultplugin"
)

// bakedInMarketplacePluginFallback provides default checks when no DDx
// package manifest can be read. A readable manifest controls the requirements.
var bakedInMarketplacePluginFallback = []registry.MarketplacePluginRequirement{
	{
		Marketplace: "DocumentDrivenDX/ddx-library",
		Plugin:      "ddx",
		Install:     "npx claude-plugins install @DocumentDrivenDX/ddx-library/ddx",
		Skills:      []string{".claude/skills/ddx", ".agents/skills/ddx"},
	},
	{
		Marketplace: "DocumentDrivenDX/helix",
		Plugin:      "helix",
		Install:     "npx claude-plugins install @DocumentDrivenDX/helix/helix",
		Skills:      []string{".claude/skills/helix", ".agents/skills/helix"},
	},
	{
		Marketplace: "DocumentDrivenDX/easel-skills",
		Plugin:      "easel-skills",
		Install:     "npx claude-plugins install @DocumentDrivenDX/easel-skills/easel-skills",
		Skills:      []string{".claude/skills/easel-skills", ".agents/skills/easel-skills"},
	},
}

type marketplaceRequirements struct {
	plugins      []registry.MarketplacePluginRequirement
	usedFallback bool
	source       string
}

type marketplacePluginStatus struct {
	req     registry.MarketplacePluginRequirement
	name    string
	ok      bool
	matched string
	install string
}

// checkPluginMarketplaceSkills reports whether configured marketplace plugins
// are available from declared skill directories and/or plugin metadata paths.
// Missing plugins are warning-level and never fail doctor. DDx package layers
// (project/global/baked-in) are used only to locate package.yaml, never as
// proof that marketplace skills are installed.
func checkPluginMarketplaceSkills(out io.Writer, projectRoot string, loaded marketplaceRequirements) []DiagnosticIssue {
	if len(loaded.plugins) == 0 {
		return nil
	}
	fmt.Fprint(out, "✓ Checking Plugin Marketplace Skills... ")
	statuses := inspectMarketplacePlugins(projectRoot, loaded.plugins)

	missing := 0
	for _, st := range statuses {
		if !st.ok {
			missing++
		}
	}

	switch {
	case loaded.usedFallback:
		fmt.Fprintln(out, "⚠️  could not read a DDx package manifest; checking the default plugin list")
	case missing == 0:
		fmt.Fprintln(out, "✅ all required plugins available")
	default:
		fmt.Fprintf(out, "⚠️  %d missing\n", missing)
	}

	var issues []DiagnosticIssue
	for _, st := range statuses {
		if st.ok {
			fmt.Fprintf(out, "   %s — available (%s)\n", st.name, st.matched)
			continue
		}
		fmt.Fprintf(out, "   %s — missing\n", st.name)
		if st.install != "" {
			fmt.Fprintf(out, "   💡 %s\n", st.install)
		}
		issue := DiagnosticIssue{
			Type:        "marketplace_skill_missing",
			Description: fmt.Sprintf("Marketplace plugin %q is not available", st.name),
			Remediation: []string{},
			SystemInfo: map[string]string{
				"plugin":      st.name,
				"marketplace": st.req.Marketplace,
				"source":      loaded.source,
			},
		}
		if st.install != "" {
			issue.Remediation = []string{st.install}
		}
		issues = append(issues, issue)
	}
	return issues
}

func inspectMarketplacePlugins(projectRoot string, reqs []registry.MarketplacePluginRequirement) []marketplacePluginStatus {
	var out []marketplacePluginStatus
	for _, req := range reqs {
		name := strings.TrimSpace(req.Plugin)
		if name == "" {
			continue
		}
		ok, matched := marketplacePluginAvailable(projectRoot, req)
		out = append(out, marketplacePluginStatus{
			req:     req,
			name:    name,
			ok:      ok,
			matched: matched,
			install: strings.TrimSpace(req.Install),
		})
	}
	return out
}

// loadMarketplaceRequirements walks project → global → baked-in DDx package
// layers for the first declared marketplace requirements. A readable manifest
// without requirements lets lower layers participate and suppresses the default
// list if those layers also have no requirements.
func loadMarketplaceRequirements(projectRoot string, loadBakedIn func() (*registry.Package, error)) marketplaceRequirements {
	type candidate struct {
		layer string
		load  func() (*registry.Package, error)
	}

	candidates := []candidate{
		{
			layer: "project",
			load: func() (*registry.Package, error) {
				existing, ok := ddxroot.ExistingPath(context.Background(), projectRoot)
				if !ok {
					return nil, os.ErrNotExist
				}
				return loadPackageManifestIfPresent(filepath.Join(existing, "plugins", "ddx"))
			},
		},
		{
			layer: "global",
			load: func() (*registry.Package, error) {
				return loadPackageManifestIfPresent(registry.GlobalPluginDir("ddx"))
			},
		},
		{
			layer: "baked-in",
			load:  loadBakedIn,
		},
	}

	readable := false
	for _, c := range candidates {
		pkg, err := c.load()
		if err != nil || pkg == nil {
			continue
		}
		readable = true
		reqs := usableMarketplaceRequirements(pkg.Doctor.RequiredMarketplacePlugins)
		if len(reqs) == 0 {
			continue
		}
		return marketplaceRequirements{
			plugins:      reqs,
			usedFallback: false,
			source:       c.layer,
		}
	}

	if readable {
		return marketplaceRequirements{}
	}
	return marketplaceRequirements{
		plugins:      bakedInMarketplacePluginFallback,
		usedFallback: true,
		source:       "fallback",
	}
}

func usableMarketplaceRequirements(reqs []registry.MarketplacePluginRequirement) []registry.MarketplacePluginRequirement {
	var out []registry.MarketplacePluginRequirement
	for _, req := range reqs {
		if strings.TrimSpace(req.Plugin) == "" {
			continue
		}
		out = append(out, req)
	}
	return out
}

func loadPackageManifestIfPresent(root string) (*registry.Package, error) {
	if strings.TrimSpace(root) == "" {
		return nil, os.ErrNotExist
	}
	pkg, _, err := registry.LoadPackageManifest(root)
	return pkg, err
}

func loadBakedInDDxPackageManifest() (*registry.Package, error) {
	data, err := iofs.ReadFile(defaultplugin.FS(), "package.yaml")
	if err != nil {
		return nil, err
	}
	pkg, _, err := registry.ParsePackageManifest("baked-in:package.yaml", data)
	return pkg, err
}

func marketplacePluginAvailable(projectRoot string, req registry.MarketplacePluginRequirement) (bool, string) {
	for _, hint := range req.Skills {
		path := resolveMarketplaceHint(projectRoot, hint)
		if path == "" {
			continue
		}
		info, err := os.Stat(filepath.Join(path, "SKILL.md"))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		return true, path
	}
	for _, hint := range req.Paths {
		path := resolveMarketplaceHint(projectRoot, hint)
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			return true, path
		}
	}
	return false, ""
}

func resolveMarketplaceHint(projectRoot, hint string) string {
	p := strings.TrimSpace(hint)
	if p == "" {
		return ""
	}
	p = registry.ExpandHome(p)
	if filepath.IsAbs(p) {
		return p
	}
	if projectRoot == "" {
		return p
	}
	return filepath.Join(projectRoot, p)
}
