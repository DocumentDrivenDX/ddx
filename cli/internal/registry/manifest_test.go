package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadPackageManifest(t *testing.T) {
	dir := t.TempDir()
	manifest := `name: sample-plugin
version: 1.2.3
description: Sample plugin
type: plugin
source: https://example.com/sample-plugin
api_version: 1
install:
  root:
    source: .
    target: .ddx/plugins/sample-plugin
  skills:
    - source: skills/
      target: .agents/skills/
keywords:
  - sample
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.yaml"), []byte(manifest), 0o644))

	pkg, issues, err := LoadPackageManifest(dir)
	require.NoError(t, err)
	require.Empty(t, issues)
	require.NotNil(t, pkg)

	assert.Equal(t, "sample-plugin", pkg.Name)
	assert.Equal(t, "1.2.3", pkg.Version)
	assert.Equal(t, "Sample plugin", pkg.Description)
	assert.Equal(t, PackageTypePlugin, pkg.Type)
	assert.Equal(t, "https://example.com/sample-plugin", pkg.Source)
	assert.Equal(t, SupportedPackageAPIVersion, pkg.APIVersion)
	require.NotNil(t, pkg.Install.Root)
	assert.Equal(t, ".", pkg.Install.Root.Source)
	assert.Equal(t, ".ddx/plugins/sample-plugin", pkg.Install.Root.Target)
	require.Len(t, pkg.Install.Skills, 1)
	assert.Equal(t, "skills/", pkg.Install.Skills[0].Source)
	assert.Equal(t, ".agents/skills/", pkg.Install.Skills[0].Target)
}

func TestLoadPackageManifestReportsUnsupportedAPIVersion(t *testing.T) {
	dir := t.TempDir()
	manifest := `name: sample-plugin
version: 1.2.3
description: Sample plugin
type: plugin
source: https://example.com/sample-plugin
api_version: 2
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.yaml"), []byte(manifest), 0o644))

	pkg, issues, err := LoadPackageManifest(dir)
	require.NoError(t, err)
	require.NotNil(t, pkg)
	require.NotEmpty(t, issues)
	assert.True(t, strings.Contains(issues[0].Error(), "unsupported `api_version`"))
}

func TestLoadPackageManifestWithFallbackUsesFallbackWhenManifestMissing(t *testing.T) {
	dir := t.TempDir()
	fallback := &Package{
		Name:        "sample-plugin",
		Version:     "1.2.3",
		Description: "Sample plugin",
		Type:        PackageTypePlugin,
		Source:      "https://example.com/sample-plugin",
	}

	pkg, missing, issues, err := LoadPackageManifestWithFallback(dir, fallback)
	require.Error(t, err)
	assert.True(t, os.IsNotExist(err))
	assert.True(t, missing)
	require.Empty(t, issues)
	assert.Same(t, fallback, pkg)
}

func TestLoadPackageManifestPreservesUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	manifest := `name: future-plugin
version: 1.0.0
description: Manifest that uses keys introduced after this DDx build
type: plugin
source: https://example.com/future-plugin
api_version: 1
install:
  root:
    source: .
    target: .ddx/plugins/future-plugin
# Unknown top-level keys a future api_version might introduce.
hooks:
  pre-install: scripts/pre.sh
  post-install: scripts/post.sh
signatures:
  release:
    algo: ed25519
    key: AAA...ZZZ
future_flag: true
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.yaml"), []byte(manifest), 0o644))

	pkg, issues, err := LoadPackageManifest(dir)
	require.NoError(t, err)
	require.Empty(t, issues)
	require.NotNil(t, pkg)

	// Known keys parse as before.
	assert.Equal(t, "future-plugin", pkg.Name)
	assert.Equal(t, PackageTypePlugin, pkg.Type)

	// Unknown keys survive on Extra, keyed by their original YAML name.
	require.NotNil(t, pkg.Extra)
	assert.Contains(t, pkg.Extra, "hooks")
	assert.Contains(t, pkg.Extra, "signatures")
	assert.Contains(t, pkg.Extra, "future_flag")
	assert.Equal(t, true, pkg.Extra["future_flag"])
	if hooks, ok := pkg.Extra["hooks"].(map[string]any); ok {
		assert.Equal(t, "scripts/pre.sh", hooks["pre-install"])
		assert.Equal(t, "scripts/post.sh", hooks["post-install"])
	} else {
		t.Fatalf("expected hooks to be map[string]any, got %T", pkg.Extra["hooks"])
	}

}

func TestLoadPackageManifestDoctorMarketplaceRequirements(t *testing.T) {
	dir := t.TempDir()
	manifest := `name: ddx
version: 1.0.0
description: Default library with doctor marketplace requirements
type: plugin
source: https://example.com/ddx
api_version: 1
doctor:
  required_marketplace_plugins:
    - marketplace: DocumentDrivenDX/ddx-library
      plugin: ddx
      install: npx claude-plugins install @DocumentDrivenDX/ddx-library/ddx
      skills:
        - .claude/skills/ddx
        - .agents/skills/ddx
    - marketplace: DocumentDrivenDX/helix
      plugin: helix
      install: npx claude-plugins install @DocumentDrivenDX/helix/helix
      skills:
        - .claude/skills/helix
    - marketplace: DocumentDrivenDX/easel-skills
      plugin: easel-skills
      install: npx claude-plugins install @DocumentDrivenDX/easel-skills/easel-skills
      paths:
        - .claude/plugins/easel-skills/.claude-plugin/plugin.json
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.yaml"), []byte(manifest), 0o644))

	pkg, issues, err := LoadPackageManifest(dir)
	require.NoError(t, err)
	require.Empty(t, issues)
	require.NotNil(t, pkg)
	require.Len(t, pkg.Doctor.RequiredMarketplacePlugins, 3)

	ddx := pkg.Doctor.RequiredMarketplacePlugins[0]
	assert.Equal(t, "DocumentDrivenDX/ddx-library", ddx.Marketplace)
	assert.Equal(t, "ddx", ddx.Plugin)
	assert.Equal(t, "npx claude-plugins install @DocumentDrivenDX/ddx-library/ddx", ddx.Install)
	assert.Equal(t, []string{".claude/skills/ddx", ".agents/skills/ddx"}, ddx.Skills)

	helix := pkg.Doctor.RequiredMarketplacePlugins[1]
	assert.Equal(t, "helix", helix.Plugin)
	assert.Equal(t, []string{".claude/skills/helix"}, helix.Skills)

	easel := pkg.Doctor.RequiredMarketplacePlugins[2]
	assert.Equal(t, "easel-skills", easel.Plugin)
	assert.Equal(t, []string{".claude/plugins/easel-skills/.claude-plugin/plugin.json"}, easel.Paths)
}

func TestLoadPackageManifestNoUnknownKeysYieldsNilExtra(t *testing.T) {
	dir := t.TempDir()
	manifest := `name: plain-plugin
version: 1.0.0
description: No unknown top-level keys
type: plugin
source: https://example.com/plain
api_version: 1
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.yaml"), []byte(manifest), 0o644))
	pkg, issues, err := LoadPackageManifest(dir)
	require.NoError(t, err)
	require.Empty(t, issues)
	require.NotNil(t, pkg)
	assert.Nil(t, pkg.Extra, "no unknown keys should leave Extra nil")
}
