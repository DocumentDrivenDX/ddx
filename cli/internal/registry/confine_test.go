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
	err := ValidatePackageDestinations(pkg, t.TempDir())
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
	require.NoError(t, ValidatePackageDestinations(pkg, t.TempDir()))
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
	err := ValidatePackageDestinations(pkg, t.TempDir())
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
