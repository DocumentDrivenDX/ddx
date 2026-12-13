package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	"github.com/DocumentDrivenDX/ddx/internal/registry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRefreshRemovesOnlyRetiredShippedSkillFiles(t *testing.T) {
	for _, mode := range []string{"update", "init --force", "init --global"} {
		t.Run(mode, func(t *testing.T) {
			home := isolateHome(t)
			project := t.TempDir()
			gitIn(t, project, "init", "-b", "main")
			base := project
			args := []string{"update"}
			switch mode {
			case "init --force":
				args = []string{"init", "--force"}
			case "init --global":
				base = home
				args = []string{"init", "--global"}
			}
			roots := []string{
				filepath.Join(base, ".agents", "skills"),
				filepath.Join(base, ".claude", "skills"),
			}
			if mode == "init --global" {
				roots = append(roots, filepath.Join(ddxroot.GlobalDir(), "plugins", "ddx", "skills"))
			}

			for _, root := range roots {
				for _, retired := range retiredSkillPaths {
					writeString(t, filepath.Join(root, filepath.FromSlash(retired)), "local edits to "+retired+"\n")
				}
				writeString(t, filepath.Join(root, "ddx", "bead-lifecycle", "my-notes.md"), "private notes\n")
				writeString(t, filepath.Join(root, "ddx", "SKILL.md"), "old shipped skill\n")
				writeString(t, filepath.Join(root, "ddx-agent", "my-notes.md"), "private notes\n")
				require.NoError(t, os.Mkdir(filepath.Join(root, "already-empty"), 0o755))
			}

			f := NewCommandFactory(project)
			if mode == "update" {
				out, err := executeCommand(f.NewRootCommand(), "update", "--check")
				require.NoError(t, err, out)
				for _, root := range roots {
					for _, retired := range retiredSkillPaths {
						assert.Contains(t, out, filepath.FromSlash(retired))
						path := filepath.Join(root, filepath.FromSlash(retired))
						assert.Equal(t, "local edits to "+retired+"\n", readString(t, path))
						assert.Empty(t, backupsOf(t, path))
					}
				}
			}

			out, err := executeCommand(f.NewRootCommand(), args...)
			require.NoError(t, err, out)
			for _, root := range roots {
				for _, retired := range retiredSkillPaths {
					path := filepath.Join(root, filepath.FromSlash(retired))
					assert.Contains(t, out, filepath.FromSlash(retired))
					assert.NoFileExists(t, path)
					assert.Equal(t, []string{"local edits to " + retired + "\n"}, backupsOf(t, path))
				}
				assert.Equal(t, "private notes\n", readString(t, filepath.Join(root, "ddx", "bead-lifecycle", "my-notes.md")))
				assert.Contains(t, readString(t, filepath.Join(root, "ddx", "SKILL.md")), "# DDx")
				assert.Equal(t, "private notes\n", readString(t, filepath.Join(root, "ddx-agent", "my-notes.md")))
				for _, empty := range []string{"ddx-doctor", "ddx/bead-breakdown", "ddx/bead-lifecycle/examples", "ddx/benchmark-suite", "ddx/replay-bead"} {
					assert.NoDirExists(t, filepath.Join(root, empty))
				}
				assert.DirExists(t, filepath.Join(root, "already-empty"))
			}
		})
	}
}

func TestRefreshDoesNotFollowLinksInRetiredSkillPaths(t *testing.T) {
	isolateHome(t)
	project := t.TempDir()
	outside := t.TempDir()
	root := filepath.Join(project, ".agents", "skills", "ddx")
	writeString(t, filepath.Join(outside, "SKILL.md"), "outside\n")
	writeString(t, filepath.Join(root, "SKILL.md"), "old shipped skill\n")
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "bead-lifecycle")))
	out, err := executeCommand(NewCommandFactory(project).NewRootCommand(), "update")
	require.NoError(t, err, out)
	assert.Equal(t, "outside\n", readString(t, filepath.Join(outside, "SKILL.md")))
}

func TestProjectRefreshSkipsLinkedSkillTree(t *testing.T) {
	for _, args := range [][]string{{"init", "--force"}, {"update"}, {"update", "--check"}} {
		for _, linked := range []string{".agents", ".agents/skills", ".agents/skills/ddx"} {
			t.Run(strings.Join(args, " ")+"/"+linked, func(t *testing.T) {
				isolateHome(t)
				env := NewTestEnvironment(t)
				outside := t.TempDir()
				marker := filepath.Join(outside, "my-notes.md")
				writeString(t, marker, "my notes\n")
				link := filepath.Join(env.Dir, linked)
				require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
				require.NoError(t, os.Symlink(outside, link))
				other := filepath.Join(env.Dir, ".claude", "skills", "ddx", "SKILL.md")
				writeString(t, other, "old skill\n")
				out, err := env.RunCommand(args...)
				require.NoError(t, err, out)
				assert.Equal(t, 1, strings.Count(out, "its skill tree is linked."), out)
				assert.Equal(t, "my notes\n", readString(t, marker))
				entries, err := os.ReadDir(outside)
				require.NoError(t, err)
				assert.Len(t, entries, 1)
				target, err := os.Readlink(link)
				require.NoError(t, err)
				assert.Equal(t, outside, target)
				if len(args) == 2 && args[1] == "--check" {
					assert.Equal(t, "old skill\n", readString(t, other))
				} else {
					assert.Contains(t, readString(t, other), "# DDx")
				}
			})
		}
	}
}

func TestUpdateKeepsPinnedPackageWithLinkedSkill(t *testing.T) {
	isolateHome(t)
	env := NewTestEnvironment(t)
	writeRegistryInstalled(t, []registry.InstalledEntry{{Name: "ddx", Version: "0.1.0"}})
	outside := t.TempDir()
	link := filepath.Join(env.Dir, ".agents", "skills", "ddx")
	require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
	require.NoError(t, os.Symlink(outside, link))
	// No download should be needed for this package.
	f := servedFactory(t, env.Dir, nil)
	out, err := executeCommand(f.NewRootCommand(), "update", "--force")
	require.NoError(t, err, out)
	assert.Contains(t, out, "Skipped updating ddx")
	state, err := registry.LoadState()
	require.NoError(t, err)
	require.NotNil(t, state.FindInstalled("ddx"))
	assert.Equal(t, "0.1.0", state.FindInstalled("ddx").Version)
}

func TestInitGlobalAcceptsLinkedParents(t *testing.T) {
	for _, parent := range []string{".agents", ".agents/skills", ".claude", ".claude/skills"} {
		t.Run(parent, func(t *testing.T) {
			home := isolateHome(t)
			target := t.TempDir()
			gitIn(t, target, "init")
			link := filepath.Join(home, parent)
			require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
			require.NoError(t, os.Symlink(target, link))
			targetSkills := target
			if filepath.Base(parent) != "skills" {
				targetSkills = filepath.Join(target, "skills")
			}
			old := filepath.Join(targetSkills, "ddx-run", "SKILL.md")
			writeString(t, old, "old skill\n")

			f := NewCommandFactory(t.TempDir())
			out, err := executeCommand(f.NewRootCommand(), "init", "--global")
			require.NoError(t, err, out)
			assert.FileExists(t, filepath.Join(targetSkills, "ddx", "SKILL.md"))
			assert.NoDirExists(t, filepath.Dir(old))
			assert.Equal(t, []string{"old skill\n"}, backupsOf(t, old))
			out, err = executeCommand(f.NewRootCommand(), "init", "--global")
			require.NoError(t, err, out)
			assert.Contains(t, out, "No files to change.")
		})
	}
}

func TestInitGlobalRefusesLinkedFile(t *testing.T) {
	home := isolateHome(t)
	target := filepath.Join(t.TempDir(), "outside.md")
	writeString(t, target, "leave this alone\n")
	skill := filepath.Join(home, ".agents", "skills", "ddx")
	require.NoError(t, os.MkdirAll(skill, 0o755))
	require.NoError(t, os.Symlink(target, filepath.Join(skill, "SKILL.md")))
	_, err := executeCommand(NewCommandFactory(t.TempDir()).NewRootCommand(), "init", "--global")
	require.ErrorContains(t, err, "SKILL.md")
	assert.Equal(t, "leave this alone\n", readString(t, target))
	assert.NoDirExists(t, filepath.Join(ddxroot.GlobalDir(), "plugins"))
}

func TestInitGlobalRefusesFileInPlaceOfSkillsFolder(t *testing.T) {
	home := isolateHome(t)
	path := filepath.Join(home, ".claude", "skills")
	writeString(t, path, "keep this file\n")

	_, err := executeCommand(NewCommandFactory(t.TempDir()).NewRootCommand(), "init", "--global")
	require.ErrorContains(t, err, "refusing to refresh "+path+": a file stands in the way")
	assert.Equal(t, "keep this file\n", readString(t, path))
	assert.NoDirExists(t, filepath.Join(ddxroot.GlobalDir(), "plugins"))
}
