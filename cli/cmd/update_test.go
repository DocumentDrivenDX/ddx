package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/DocumentDrivenDX/ddx/internal/registry"
	"github.com/DocumentDrivenDX/ddx/internal/safewrite"
	updatepkg "github.com/DocumentDrivenDX/ddx/internal/update"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeRegistryInstalled writes a fake installed.yaml under ~HOME/.ddx/ so that
// performUpdate sees the listed files as registry-installed update targets.
func writeRegistryInstalled(t *testing.T, entries []registry.InstalledEntry) {
	t.Helper()
	state := &registry.InstalledState{Installed: entries}
	require.NoError(t, registry.SaveState(state))
}

type updateInstallCall struct {
	installRoot  string
	rootTarget   string
	skillTargets []string
}

// saveGlobalInstalled writes the machine-wide install record.
func saveGlobalInstalled(t *testing.T, state *registry.InstalledState) {
	t.Helper()
	f, err := state.File(true)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(f.Path), 0o755))
	require.NoError(t, os.WriteFile(f.Path, f.Data, 0o644))
}

// makeUpdateInstaller stands in for the download.
func makeUpdateInstaller(t *testing.T, call *updateInstallCall) func(*registry.Package, string) (*registry.Prepared, error) {
	t.Helper()
	return func(pkg *registry.Package, installRoot string) (*registry.Prepared, error) {
		call.installRoot, call.rootTarget, call.skillTargets = installRoot, pkg.Install.Root.Target, nil
		p := &registry.Prepared{Entry: registry.InstalledEntry{Name: pkg.Name, Version: pkg.Version, Type: pkg.Type, Source: pkg.Source}}
		add := func(recorded, path string) {
			p.Files = append(p.Files, safewrite.File{Path: path, Data: []byte(pkg.Name + " " + pkg.Version)})
			p.Entry.Files = append(p.Entry.Files, recorded)
		}
		root := filepath.Join(pkg.Install.Root.Target, "root-sentinel.txt")
		add(root, filepath.Join(installRoot, root))
		for _, mapping := range pkg.Install.Skills {
			call.skillTargets = append(call.skillTargets, mapping.Target)
			skill := filepath.Join(mapping.Target, pkg.Name+"-skill", "SKILL.md")
			add(skill, skill)
		}
		return p, nil
	}
}

func setGitOrigin(t *testing.T, dir, remote string) {
	t.Helper()
	cleanEnv := gitpkg.CleanEnv()
	cmd := exec.Command("git", "remote", "add", "origin", remote)
	cmd.Dir = dir
	cmd.Env = cleanEnv
	require.NoError(t, cmd.Run(), "git remote add origin")
}

func TestUpdate_DoesNotAttemptBinaryUpgrade(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)

	te := NewTestEnvironment(t, WithGitInit(false))

	output, err := te.RunCommand("update")
	require.NoError(t, err)

	assert.NotContains(t, output, "Checking for DDx updates")
	assert.NotContains(t, output, "Upgrading DDx")
	assert.Contains(t, output, "Shipped skills refreshed")
}

// TestUpdateGlobal_UpdatesGlobalNotProject verifies AC1:
// ddx update --global mutates only the global plugin tree and leaves the
// project plugin tree and project skill links untouched.
func TestUpdateGlobal_UpdatesGlobalNotProject(t *testing.T) {
	homeDir := t.TempDir()
	xdgDataHome := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_DATA_HOME", xdgDataHome)

	env := NewTestEnvironment(t, WithGitInit(false))
	workDir := env.Dir

	// Seed project-local sentinels that must not change during a global update.
	projectPluginDir := filepath.Join(workDir, ddxroot.DirName, "plugins", "helix")
	require.NoError(t, os.MkdirAll(projectPluginDir, 0o755))
	projectSentinel := filepath.Join(projectPluginDir, "root-sentinel.txt")
	require.NoError(t, os.WriteFile(projectSentinel, []byte("project-side"), 0o644))
	env.CreateFile(filepath.Join(".agents", "skills", "helix-skill", "SKILL.md"), "project-agent-side\n")
	env.CreateFile(filepath.Join(".claude", "skills", "helix-skill", "SKILL.md"), "project-claude-side\n")

	// Seed a sentinel in the global plugin tree.
	globalPluginDir := filepath.Join(ddxroot.GlobalDir(), "plugins", "helix")
	require.NoError(t, os.MkdirAll(globalPluginDir, 0o755))
	globalSentinel := filepath.Join(globalPluginDir, "root-sentinel.txt")
	require.NoError(t, os.WriteFile(globalSentinel, []byte("global-side"), 0o644))

	saveGlobalInstalled(t, &registry.InstalledState{
		Installed: []registry.InstalledEntry{{
			Name:    "helix",
			Version: "0.1.0",
			Type:    registry.PackageTypeWorkflow,
		}},
	})

	call := &updateInstallCall{}
	factory := NewCommandFactory(workDir)
	factory.updateFetchLatestReleaseForRepo = func(string) (*updatepkg.GitHubRelease, error) {
		return &updatepkg.GitHubRelease{TagName: "v9.9.9"}, nil
	}
	factory.updatePreparePackage = makeUpdateInstaller(t, call)

	output, err := executeCommand(factory.NewRootCommand(), "update", "--global")
	require.NoError(t, err, output)

	assert.Equal(t, ddxroot.GlobalDir(), call.installRoot, "global update must install into the global plugin tree")
	assert.Equal(t, filepath.Join("plugins", "helix"), call.rootTarget, "global root target must stay under plugins/<name>")
	assert.Equal(t, []string{
		filepath.Join(homeDir, ".agents", "skills") + string(os.PathSeparator),
		filepath.Join(homeDir, ".claude", "skills") + string(os.PathSeparator),
	}, call.skillTargets, "global skill targets must be refreshed in the home tier")

	// Project plugin tree must be byte-identical after global update.
	projectData, readErr := os.ReadFile(projectSentinel)
	require.NoError(t, readErr, "project sentinel must exist after global update")
	assert.Equal(t, "project-side", string(projectData), "project sentinel must be byte-identical")

	projectAgentSkill := filepath.Join(workDir, ".agents", "skills", "helix-skill", "SKILL.md")
	projectClaudeSkill := filepath.Join(workDir, ".claude", "skills", "helix-skill", "SKILL.md")
	projectAgentData, readErr := os.ReadFile(projectAgentSkill)
	require.NoError(t, readErr, "project agent skill must exist after global update")
	assert.Equal(t, "project-agent-side\n", string(projectAgentData))
	projectClaudeData, readErr := os.ReadFile(projectClaudeSkill)
	require.NoError(t, readErr, "project claude skill must exist after global update")
	assert.Equal(t, "project-claude-side\n", string(projectClaudeData))

	// Global update must not trigger project-level skill refresh.
	assert.NotContains(t, output, "Shipped skills refreshed")

	globalData, readErr := os.ReadFile(globalSentinel)
	require.NoError(t, readErr, "global sentinel must exist after global update")
	assert.Equal(t, "helix 9.9.9", string(globalData), "global tree should be refreshed")
}

// TestUpdate_RespectsConventionVsInTreeMode verifies AC2:
// ddx update (no --global) updates the project install in the active mode and
// never touches the global plugin tree.
func TestUpdate_RespectsConventionVsInTreeMode(t *testing.T) {
	t.Run("in-tree", func(t *testing.T) {
		homeDir := t.TempDir()
		xdgDataHome := t.TempDir()
		t.Setenv("HOME", homeDir)
		t.Setenv("XDG_DATA_HOME", xdgDataHome)

		env := NewTestEnvironment(t, WithGitInit(false))
		workDir := env.Dir

		// Seed sentinels in both the project tree and the global tree.
		projectPluginDir := filepath.Join(workDir, ddxroot.DirName, "plugins", "helix")
		require.NoError(t, os.MkdirAll(projectPluginDir, 0o755))
		projectSentinel := filepath.Join(projectPluginDir, "root-sentinel.txt")
		require.NoError(t, os.WriteFile(projectSentinel, []byte("project-side"), 0o644))
		env.CreateFile(filepath.Join(".agents", "skills", "helix-skill", "SKILL.md"), "project-agent-side\n")
		env.CreateFile(filepath.Join(".claude", "skills", "helix-skill", "SKILL.md"), "project-claude-side\n")

		globalPluginDir := filepath.Join(ddxroot.GlobalDir(), "plugins", "helix")
		require.NoError(t, os.MkdirAll(globalPluginDir, 0o755))
		globalSentinel := filepath.Join(globalPluginDir, "root-sentinel.txt")
		require.NoError(t, os.WriteFile(globalSentinel, []byte("global-side"), 0o644))

		require.NoError(t, registry.SaveState(&registry.InstalledState{
			Installed: []registry.InstalledEntry{{
				Name:    "helix",
				Version: "0.1.0",
				Type:    registry.PackageTypeWorkflow,
			}},
		}))

		call := &updateInstallCall{}
		factory := NewCommandFactory(workDir)
		factory.updateFetchLatestReleaseForRepo = func(string) (*updatepkg.GitHubRelease, error) {
			return &updatepkg.GitHubRelease{TagName: "v9.9.9"}, nil
		}
		factory.updatePreparePackage = makeUpdateInstaller(t, call)

		output, err := executeCommand(factory.NewRootCommand(), "update")
		require.NoError(t, err, output)

		// Project installs must resolve to the in-tree .ddx directory.
		assert.Equal(t, filepath.Join(workDir, ddxroot.DirName), call.installRoot)
		assert.Equal(t, filepath.Join("plugins", "helix"), call.rootTarget)
		assert.Equal(t, []string{
			filepath.Join(workDir, ".agents", "skills") + string(os.PathSeparator),
			filepath.Join(workDir, ".claude", "skills") + string(os.PathSeparator),
		}, call.skillTargets)

		projectData, readErr := os.ReadFile(projectSentinel)
		require.NoError(t, readErr, "project sentinel must exist after in-tree update")
		assert.Equal(t, "helix 9.9.9", string(projectData), "project tree must be refreshed")

		projectAgentSkill := filepath.Join(workDir, ".agents", "skills", "helix-skill", "SKILL.md")
		projectClaudeSkill := filepath.Join(workDir, ".claude", "skills", "helix-skill", "SKILL.md")
		projectAgentData, readErr := os.ReadFile(projectAgentSkill)
		require.NoError(t, readErr, "project agent skill must exist after in-tree update")
		assert.Equal(t, "helix 9.9.9", string(projectAgentData))
		projectClaudeData, readErr := os.ReadFile(projectClaudeSkill)
		require.NoError(t, readErr, "project claude skill must exist after in-tree update")
		assert.Equal(t, "helix 9.9.9", string(projectClaudeData))

		// Global tree must be byte-identical after project update.
		globalData, readErr := os.ReadFile(globalSentinel)
		require.NoError(t, readErr, "global sentinel must exist after in-tree project update")
		assert.Equal(t, "global-side", string(globalData), "global sentinel must be byte-identical")
	})

	t.Run("convention", func(t *testing.T) {
		homeDir := t.TempDir()
		xdgDataHome := t.TempDir()
		t.Setenv("HOME", homeDir)
		t.Setenv("XDG_DATA_HOME", xdgDataHome)

		env := NewTestEnvironment(t)
		workDir := env.Dir
		require.NoError(t, os.RemoveAll(filepath.Join(workDir, ddxroot.DirName)))
		setGitOrigin(t, workDir, "https://github.com/acme/widgets.git")

		projectRoot := filepath.Join(xdgDataHome, "ddx", "projects", "github.com", "acme", "widgets")
		projectPluginDir := filepath.Join(projectRoot, "plugins", "helix")
		require.NoError(t, os.MkdirAll(projectPluginDir, 0o755))
		projectSentinel := filepath.Join(projectPluginDir, "root-sentinel.txt")
		require.NoError(t, os.WriteFile(projectSentinel, []byte("project-side"), 0o644))
		env.CreateFile(filepath.Join(".agents", "skills", "helix-skill", "SKILL.md"), "project-agent-side\n")
		env.CreateFile(filepath.Join(".claude", "skills", "helix-skill", "SKILL.md"), "project-claude-side\n")

		globalPluginDir := filepath.Join(ddxroot.GlobalDir(), "plugins", "helix")
		require.NoError(t, os.MkdirAll(globalPluginDir, 0o755))
		globalSentinel := filepath.Join(globalPluginDir, "root-sentinel.txt")
		require.NoError(t, os.WriteFile(globalSentinel, []byte("global-side"), 0o644))

		require.NoError(t, registry.SaveState(&registry.InstalledState{
			Installed: []registry.InstalledEntry{{
				Name:    "helix",
				Version: "0.1.0",
				Type:    registry.PackageTypeWorkflow,
			}},
		}))

		call := &updateInstallCall{}
		factory := NewCommandFactory(workDir)
		factory.updateFetchLatestReleaseForRepo = func(string) (*updatepkg.GitHubRelease, error) {
			return &updatepkg.GitHubRelease{TagName: "v9.9.9"}, nil
		}
		factory.updatePreparePackage = makeUpdateInstaller(t, call)

		output, err := executeCommand(factory.NewRootCommand(), "update")
		require.NoError(t, err, output)

		assert.Equal(t, projectRoot, call.installRoot, "convention mode must install under the XDG project root")
		assert.Equal(t, filepath.Join("plugins", "helix"), call.rootTarget)
		assert.Equal(t, []string{
			filepath.Join(workDir, ".agents", "skills") + string(os.PathSeparator),
			filepath.Join(workDir, ".claude", "skills") + string(os.PathSeparator),
		}, call.skillTargets)

		projectData, readErr := os.ReadFile(projectSentinel)
		require.NoError(t, readErr, "project sentinel must exist after convention update")
		assert.Equal(t, "helix 9.9.9", string(projectData), "convention project tree must be refreshed")

		projectAgentSkill := filepath.Join(workDir, ".agents", "skills", "helix-skill", "SKILL.md")
		projectClaudeSkill := filepath.Join(workDir, ".claude", "skills", "helix-skill", "SKILL.md")
		projectAgentData, readErr := os.ReadFile(projectAgentSkill)
		require.NoError(t, readErr, "project agent skill must exist after convention update")
		assert.Equal(t, "helix 9.9.9", string(projectAgentData))
		projectClaudeData, readErr := os.ReadFile(projectClaudeSkill)
		require.NoError(t, readErr, "project claude skill must exist after convention update")
		assert.Equal(t, "helix 9.9.9", string(projectClaudeData))

		globalData, readErr := os.ReadFile(globalSentinel)
		require.NoError(t, readErr, "global sentinel must exist after convention project update")
		assert.Equal(t, "global-side", string(globalData), "global sentinel must be byte-identical")
	})
}

// TestUpdateGlobal_RefreshesAgentTierLinks verifies AC3:
// global update refreshes ~/.agents/skills/<name> and ~/.claude/skills/<name>
// from the global plugin tree.
func TestUpdateGlobal_RefreshesAgentTierLinks(t *testing.T) {
	homeDir := t.TempDir()
	xdgDataHome := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_DATA_HOME", xdgDataHome)

	env := NewTestEnvironment(t, WithGitInit(false))
	workDir := env.Dir

	saveGlobalInstalled(t, &registry.InstalledState{
		Installed: []registry.InstalledEntry{{
			Name:    "helix",
			Version: "0.1.0",
			Type:    registry.PackageTypeWorkflow,
		}},
	})

	call := &updateInstallCall{}
	factory := NewCommandFactory(workDir)
	factory.updateFetchLatestReleaseForRepo = func(string) (*updatepkg.GitHubRelease, error) {
		return &updatepkg.GitHubRelease{TagName: "v9.9.9"}, nil
	}
	factory.updatePreparePackage = makeUpdateInstaller(t, call)

	output, err := executeCommand(factory.NewRootCommand(), "update", "--global")
	require.NoError(t, err, output)

	expectedGlobalSkillDir := filepath.Join(homeDir, ".agents", "skills", "helix-skill")
	agentSkillFile := filepath.Join(expectedGlobalSkillDir, "SKILL.md")
	claudeSkillFile := filepath.Join(homeDir, ".claude", "skills", "helix-skill", "SKILL.md")

	assert.Equal(t, ddxroot.GlobalDir(), call.installRoot, "global update must install into the global plugin tree")
	assert.Equal(t, filepath.Join("plugins", "helix"), call.rootTarget)

	agentSkillData, readErr := os.ReadFile(agentSkillFile)
	require.NoError(t, readErr, "global update must refresh ~/.agents/skills/helix-skill")
	assert.Equal(t, "helix 9.9.9", string(agentSkillData))
	claudeSkillData, readErr := os.ReadFile(claudeSkillFile)
	require.NoError(t, readErr, "global update must refresh ~/.claude/skills/helix-skill")
	assert.Equal(t, "helix 9.9.9", string(claudeSkillData))

	assert.Equal(t, []string{
		filepath.Join(homeDir, ".agents", "skills") + string(os.PathSeparator),
		filepath.Join(homeDir, ".claude", "skills") + string(os.PathSeparator),
	}, call.skillTargets)
	assert.NotContains(t, output, "Shipped skills refreshed")
}
