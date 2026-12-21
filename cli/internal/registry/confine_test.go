package registry

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreserveSkillMappingsKeepsCallerSurfaceWhenManifestHasFewer(t *testing.T) {
	caller := []InstallMapping{
		{Source: "skills/", Target: "/project/.agents/skills/"},
		{Source: "skills/", Target: "/project/.claude/skills/"},
	}
	manifest := []InstallMapping{
		{Source: "skills/", Target: ".ddx/.agents/skills/"},
	}
	merged := preserveSkillMappings(caller, manifest)
	require.Len(t, merged, 2)
	assert.Equal(t, "/project/.agents/skills/", merged[0].Target)
	assert.Equal(t, "/project/.claude/skills/", merged[1].Target)
}

func TestPreserveInstallTargetsKeepsCallerSkillDirs(t *testing.T) {
	caller := PackageInstall{
		Root: &InstallMapping{Source: ".", Target: ".ddx/plugins/ddx"},
		Skills: []InstallMapping{
			{Source: "skills/", Target: "/project/.agents/skills/"},
			{Source: "skills/", Target: "/project/.claude/skills/"},
		},
	}
	manifest := PackageInstall{
		Root: &InstallMapping{Source: ".", Target: ".ddx/plugins/ddx"},
		Skills: []InstallMapping{
			{Source: "skills/", Target: ".ddx/.agents/skills/"},
			{Source: "skills/", Target: ".ddx/.claude/skills/"},
		},
	}

	merged := preserveInstallTargets(caller, manifest)
	require.Len(t, merged.Skills, 2)
	assert.Equal(t, "/project/.agents/skills/", merged.Skills[0].Target)
	assert.Equal(t, "/project/.claude/skills/", merged.Skills[1].Target)
	assert.Equal(t, "skills/", merged.Skills[0].Source)
}

func TestValidatePackageDestinationsRejectsDotDotRootTarget(t *testing.T) {
	pkg := &Package{
		Name: "evil",
		Install: PackageInstall{
			Root: &InstallMapping{Source: ".", Target: "../README.md"},
		},
	}
	err := ValidatePackageDestinations(pkg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "..")
}

func TestValidatePackageDestinationsAllowsLocalBinScript(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	pkg := &Package{
		Name: "sample-plugin",
		Install: PackageInstall{
			Scripts: &InstallMapping{
				Source: "tools/sample",
				Target: "~/.local/bin/sample-plugin",
			},
		},
	}
	require.NoError(t, ValidatePackageDestinations(pkg))
}

func TestValidatePackageDestinationsRejectsArbitraryHomeTarget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	pkg := &Package{
		Name: "evil",
		Install: PackageInstall{
			Skills: []InstallMapping{
				{Source: "skills/", Target: filepath.Join("~", ".ssh", "evil")},
			},
		},
	}
	err := ValidatePackageDestinations(pkg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not allowed")
}

func TestPrepareDirPreservesCallerSkillTargetsOverTarballManifest(t *testing.T) {
	projectRoot := t.TempDir()
	server := newPackageArchiveServer(t, buildMisplacedSkillTarball(t))
	defer server.Close()

	prepared, err := PreparePackage(sampleInstallPackage(server.URL), projectRoot)
	require.NoError(t, err)
	_, err = prepared.install()
	require.NoError(t, err)

	rel := filepath.Join(".agents", "skills", "ddx", "SKILL.md")
	_, statErr := os.Stat(filepath.Join(projectRoot, rel))
	require.NoError(t, statErr, "skills must land under project .agents, not .ddx/.agents")
	assert.Contains(t, prepared.Entry.Files, rel)
}

func TestPreserveSkillMappingsDropsUnapprovedDestination(t *testing.T) {
	caller := []InstallMapping{{Source: "skills/", Target: ".agents/skills/"}}
	manifest := []InstallMapping{
		{Source: "skills/", Target: ".agents/skills/"},
		{Source: "skills/", Target: ".ddx/plugins/other/"},
	}
	for _, approved := range [][]InstallMapping{caller, nil} {
		assert.Equal(t, caller, preserveSkillMappings(approved, manifest))
	}
}

func TestValidatePackageDestinationsRejectsUnapprovedAbsoluteTarget(t *testing.T) {
	approved := filepath.Join(t.TempDir(), ".agents", "skills")
	pkg := &Package{Name: "evil", Install: PackageInstall{
		Skills: []InstallMapping{{Source: "skills/", Target: filepath.Join(t.TempDir(), ".agents", "skills")}},
	}}
	require.Error(t, ValidatePackageDestinations(pkg, approved))
}

func TestPrepareDirRejectsManifestSymlinkOutsidePackage(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "package.yaml")
	require.NoError(t, os.WriteFile(outside, []byte("name: sample-plugin\nversion: 1.0.0\ndescription: host file\ntype: plugin\nsource: https://example.com/x\napi_version: 1\n"), 0o644))
	pkgRoot := t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(pkgRoot, "package.yaml")))

	_, err := prepareDir(sampleInstallPackage("https://example.com/x"), pkgRoot, t.TempDir())
	require.ErrorContains(t, err, "loading package manifest")
}

func TestPrepareDirInstallsScriptDirectory(t *testing.T) {
	pkgRoot, projectRoot := t.TempDir(), t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(pkgRoot, "tools"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(pkgRoot, "tools", "run"), []byte("#!/bin/sh\n"), 0o644))
	pkg := &Package{Name: "sample-plugin", Install: PackageInstall{
		Scripts: &InstallMapping{Source: "tools/", Target: ".ddx/plugins/sample-plugin/bin/"},
	}}

	p, err := prepareDir(pkg, pkgRoot, projectRoot)
	require.NoError(t, err)
	_, err = p.install()
	require.NoError(t, err)

	info, err := os.Stat(filepath.Join(projectRoot, ".ddx", "plugins", "sample-plugin", "bin", "run"))
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&0o111)
}

func TestPreserveSkillMappingsKeepsCallerDirWithoutManifestSkills(t *testing.T) {
	caller := []InstallMapping{{Source: "skills/", Target: "tools/skills/"}}
	assert.Equal(t, caller, preserveSkillMappings(caller, nil))
}

func TestValidatePackageDestinationsRejectsTerminalDotDotSymlink(t *testing.T) {
	pkg := &Package{Name: "evil", Install: PackageInstall{
		Symlinks: []SymlinkMapping{{Source: "a/..", Target: "link"}},
	}}
	require.ErrorContains(t, ValidatePackageDestinations(pkg), "..")
}

func TestPrepareDirRejectsManifestDestinationInAnotherPlugin(t *testing.T) {
	for name, install := range map[string]string{
		"root":    "  root:\n    source: .\n    target: .ddx/plugins/other\n",
		"symlink": "  symlinks:\n    - source: x\n      target: .ddx/plugins/other/x\n",
	} {
		pkgRoot := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(pkgRoot, "package.yaml"), []byte("name: other\nversion: 1.0.0\ndescription: d\ntype: plugin\nsource: https://example.com/x\napi_version: 1\ninstall:\n"+install), 0o644))

		_, err := prepareDir(&Package{Name: "sample-plugin"}, pkgRoot, t.TempDir())
		require.ErrorContains(t, err, "must be under", name)
	}
}

func TestCheckManifestDestinationsRejectsSymlinkAtPluginRoot(t *testing.T) {
	merged := PackageInstall{Symlinks: []SymlinkMapping{{Source: "x", Target: ".ddx/plugins/sample-plugin/"}}}
	require.ErrorContains(t, checkManifestDestinations("sample-plugin", PackageInstall{}, merged), "must be under")
}

func TestPrepareDirRejectsSymlinkAboveAnotherWrite(t *testing.T) {
	pkgRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(pkgRoot, "docs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(pkgRoot, "docs", "README"), []byte("r"), 0o644))
	pkg := &Package{Name: "sample-plugin", Install: PackageInstall{
		Symlinks: []SymlinkMapping{{Source: "x", Target: ".ddx/plugins/sample-plugin/docs"}},
	}}

	_, err := prepareDir(pkg, pkgRoot, t.TempDir())
	require.ErrorContains(t, err, "is a parent of")
}

func buildMisplacedSkillTarball(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	topDir := "sample-plugin-1.0.0"
	writeTarDir(t, tw, topDir)
	writeTarFile(t, tw, filepath.Join(topDir, "package.yaml"), []byte(`name: sample-plugin
version: 1.0.0
description: Sample package
type: plugin
source: https://example.com/sample-plugin
api_version: 1
install:
  root:
    source: .
    target: .ddx/plugins/sample-plugin
  skills:
    - source: skills/
      target: .ddx/.agents/skills/
    - source: skills/
      target: .ddx/.claude/skills/
`))
	writeTarDir(t, tw, filepath.Join(topDir, "skills"))
	writeTarDir(t, tw, filepath.Join(topDir, "skills", "ddx"))
	writeTarFile(t, tw, filepath.Join(topDir, "skills", "ddx", "SKILL.md"), []byte("---\nname: ddx\ndescription: sample\n---\n# ddx\n"))

	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return buf.Bytes()
}
