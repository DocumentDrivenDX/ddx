package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/registry"
	"github.com/stretchr/testify/require"
)

func isolateDoctorHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
}

func writeProjectDDxPackageYAML(t *testing.T, workDir, doctorSection string) {
	t.Helper()
	pluginDir := filepath.Join(workDir, ".ddx", "plugins", "ddx")
	require.NoError(t, os.MkdirAll(pluginDir, 0o755))
	manifest := `name: ddx
version: 1.0.0
description: Test fixture package config for marketplace skill checks
type: plugin
source: https://example.com/ddx
api_version: 1
` + doctorSection
	require.NoError(t, os.WriteFile(filepath.Join(pluginDir, "package.yaml"), []byte(manifest), 0o644))
}

func assertNoLegacyTopology(t *testing.T, output string) {
	t.Helper()
	require.NotContains(t, output, "Checking Skill Install Topology")
	require.NotContains(t, output, "Global Install (")
	require.NotContains(t, output, "Project Install (")
}

// TestDoctor_ChecksMarketplaceSkillsFromLibraryConfig proves doctor reports
// required plugins from package.yaml instead of a hardcoded normal list.
// Availability comes from configured skill directories and plugin metadata
// paths (not from DDx package-layer presence).
func TestDoctor_ChecksMarketplaceSkillsFromLibraryConfig(t *testing.T) {
	isolateDoctorHome(t)
	workDir := t.TempDir()

	writeProjectDDxPackageYAML(t, workDir, `
doctor:
  required_marketplace_plugins:
    - marketplace: test.example/library
      plugin: ddx
      install: UNIQUE-INSTALL-DDX-FROM-CONFIG
      skills:
        - .agents/skills/ddx
    - marketplace: test.example/library
      plugin: helix
      install: UNIQUE-INSTALL-HELIX-FROM-CONFIG
      skills:
        - .claude/skills/helix
    - marketplace: test.example/library
      plugin: easel-skills
      install: UNIQUE-INSTALL-EASEL-FROM-CONFIG
      paths:
        - .claude/plugins/easel-skills/.claude-plugin/plugin.json
    - marketplace: test.example/library
      plugin: fixture-only-plugin
      install: UNIQUE-INSTALL-FIXTURE-ONLY
      skills:
        - .agents/skills/fixture-only-plugin
`)

	require.NoError(t, os.MkdirAll(filepath.Join(workDir, ".agents", "skills", "ddx"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(workDir, ".claude", "skills", "helix"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(workDir, ".claude", "plugins", "easel-skills", ".claude-plugin"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(workDir, ".claude", "plugins", "easel-skills", ".claude-plugin", "plugin.json"), []byte(`{}`), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(workDir, ".agents", "skills", "fixture-only-plugin"), 0o755))
	for _, skill := range []string{".agents/skills/ddx", ".claude/skills/helix", ".agents/skills/fixture-only-plugin"} {
		require.NoError(t, os.WriteFile(filepath.Join(workDir, skill, "SKILL.md"), []byte("# Fixture skill"), 0o644))
	}

	output, err := executeWithStdoutCapture(t, NewCommandFactory(workDir).NewRootCommand(), "doctor")
	require.NoError(t, err)
	require.Contains(t, output, "Plugin Marketplace Skills")
	assertNoLegacyTopology(t, output)
	require.NotContains(t, output, "fallback", "readable package config must not use the baked-in fallback list")

	for _, name := range []string{"ddx", "helix", "easel-skills", "fixture-only-plugin"} {
		require.Contains(t, output, name+" — available", "doctor must report configured plugin %s from package config", name)
	}
	require.NotContains(t, output, "UNIQUE-INSTALL-FIXTURE-ONLY", "available plugins must not print install commands")
}

// TestDoctor_SuggestsMarketplaceInstallCommandsForMissingSkills proves missing
// configured plugins print their configured install commands and doctor exits 0.
func TestDoctor_SuggestsMarketplaceInstallCommandsForMissingSkills(t *testing.T) {
	isolateDoctorHome(t)
	workDir := t.TempDir()

	writeProjectDDxPackageYAML(t, workDir, `
doctor:
  required_marketplace_plugins:
    - marketplace: test.example/library
      plugin: ddx
      install: UNIQUE-MISSING-INSTALL-DDX
      skills:
        - .agents/skills/ddx
    - marketplace: test.example/library
      plugin: helix
      install: UNIQUE-MISSING-INSTALL-HELIX
      skills:
        - .agents/skills/helix
    - marketplace: test.example/library
      plugin: easel-skills
      install: UNIQUE-MISSING-INSTALL-EASEL
      paths:
        - .claude/plugins/easel-skills/.claude-plugin/plugin.json
`)

	output, err := executeWithStdoutCapture(t, NewCommandFactory(workDir).NewRootCommand(), "doctor")
	require.NoError(t, err, "missing marketplace skills must be warning-level and exit 0")
	require.Contains(t, output, "Plugin Marketplace Skills")
	require.Contains(t, output, "UNIQUE-MISSING-INSTALL-DDX")
	require.Contains(t, output, "UNIQUE-MISSING-INSTALL-HELIX")
	require.Contains(t, output, "UNIQUE-MISSING-INSTALL-EASEL")
	require.Contains(t, output, "ddx — missing")
	require.Contains(t, output, "helix — missing")
	require.Contains(t, output, "easel-skills — missing")
}

func TestDoctor_UsesVisibleFallbackWhenMarketplaceConfigMissing(t *testing.T) {
	isolateDoctorHome(t)
	workDir := t.TempDir()
	var output bytes.Buffer
	config := loadMarketplaceRequirements(&output, workDir, func() (*registry.Package, error) {
		return nil, os.ErrNotExist
	})

	issues := checkPluginMarketplaceSkills(&output, workDir, config)
	require.Contains(t, output.String(), "Plugin Marketplace Skills")
	require.Contains(t, output.String(), "could not read a DDx package manifest; checking the default plugin list")
	require.Len(t, issues, 3)
	for _, plugin := range []string{"ddx", "helix", "easel-skills"} {
		require.Contains(t, output.String(), plugin+" — missing")
	}
}

func TestDoctor_SkipsMarketplaceSkillsWithoutRequirements(t *testing.T) {
	isolateDoctorHome(t)
	workDir := t.TempDir()
	writeProjectDDxPackageYAML(t, workDir, "")
	writeGlobalMarketplaceFixture(t)

	output, err := executeWithStdoutCapture(t, NewCommandFactory(workDir).NewRootCommand(), "doctor")
	require.NoError(t, err)
	require.NotContains(t, output, "Plugin Marketplace Skills")
	require.NotContains(t, output, "default plugin list")
	assertNoLegacyTopology(t, output)
}

func writeGlobalMarketplaceFixture(t *testing.T) {
	t.Helper()
	global := registry.GlobalPluginDir("ddx")
	require.NoError(t, os.MkdirAll(global, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(global, "package.yaml"), []byte(`name: ddx
version: 1.0.0
description: Lower-priority requirements
type: plugin
source: https://example.com/ddx
api_version: 1
doctor:
  required_marketplace_plugins:
    - marketplace: test.example/library
      plugin: global-fixture
`), 0o644))
}

func TestDoctor_WarnsOnceForMalformedProjectMarketplaceManifest(t *testing.T) {
	const warning = "Could not parse the project DDx package.yaml"
	for _, tc := range []struct {
		name      string
		malformed bool
		warnings  int
	}{
		{name: "malformed project manifest", malformed: true, warnings: 1},
		{name: "absent project manifest"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateDoctorHome(t)
			workDir := t.TempDir()
			writeGlobalMarketplaceFixture(t)
			if tc.malformed {
				writeProjectDDxPackageYAML(t, workDir, "doctor: [\n")
			}

			output, err := executeWithStdoutCapture(t, NewCommandFactory(workDir).NewRootCommand(), "doctor")
			require.NoError(t, err)
			require.Equal(t, tc.warnings, strings.Count(output, warning), output)
			require.Contains(t, output, "global-fixture — missing")
			require.NotContains(t, output, "default plugin list")
		})
	}
}
