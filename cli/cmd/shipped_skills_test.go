package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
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
				filepath.Join(base, ".agents", "skills", "ddx"),
				filepath.Join(base, ".claude", "skills", "ddx"),
			}
			if mode == "init --global" {
				roots = append(roots, filepath.Join(ddxroot.GlobalDir(), "plugins", "ddx", "skills", "ddx"))
			}

			for _, root := range roots {
				for _, retired := range retiredSkillPaths {
					writeString(t, filepath.Join(root, filepath.FromSlash(retired)), "local edits to "+retired+"\n")
				}
				writeString(t, filepath.Join(root, "bead-lifecycle", "my-notes.md"), "private notes\n")
				writeString(t, filepath.Join(root, "SKILL.md"), "old shipped skill\n")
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
				assert.Equal(t, "private notes\n", readString(t, filepath.Join(root, "bead-lifecycle", "my-notes.md")))
				assert.Contains(t, readString(t, filepath.Join(root, "SKILL.md")), "# DDx")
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
