package cmd

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gitState captures everything the commands below must leave alone.
func gitState(t *testing.T, dir string) map[string]string {
	t.Helper()
	state := map[string]string{}
	for _, args := range [][]string{
		{"rev-parse", "HEAD"}, {"symbolic-ref", "HEAD"}, {"for-each-ref"}, {"ls-files", "--stage", "-v"},
	} {
		out, err := gitpkg.Command(t.Context(), dir, args...).CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, out)
		state[args[0]] = string(out)
	}
	for _, name := range []string{"config", filepath.Join("info", "exclude")} {
		data, err := os.ReadFile(filepath.Join(dir, ".git", name))
		if !os.IsNotExist(err) {
			require.NoError(t, err)
		}
		state[name] = string(data)
	}
	return state
}

// TestKeptCommandsMakeNoGitWrites runs each command in a throwaway repository,
// with state in the checkout and in the external folder.
func TestKeptCommandsMakeNoGitWrites(t *testing.T) {
	plugin := t.TempDir()
	makeLocalPlugin(t, plugin, "myplugin")
	const doc = "---\nddx:\n  id: helix.prd\n---\n# PRD\n"
	const config = "version: \"1.0\"\nlibrary:\n  path: .ddx/plugins/ddx\n  repository:\n    url: https://example.com/library\n    branch: main\ngit:\n  auto_commit: always\n"

	tests := []struct {
		name    string
		args    []string
		changed string // a file the output must name
	}{
		{"init", []string{"init"}, ".ddx/config.yaml"},
		{"install", []string{"plugin", "install", "helix"}, ".agents/skills/helix/SKILL.md"},
		{"local install", []string{"plugin", "install", "myplugin", "--local", plugin}, ".agents/skills/myplugin-skill"},
		{"stamp", []string{"doc", "stamp", "docs/prd.md"}, "docs/prd.md"},
	}
	for _, tt := range tests {
		for _, inTree := range []bool{true, false} {
			name := tt.name + "/external state"
			if inTree {
				name = tt.name + "/state in checkout"
			}
			t.Run(name, func(t *testing.T) {
				if inTree && tt.name == "init" {
					t.Skip("init starts without state")
				}
				home := isolateHome(t)
				dir := t.TempDir()
				write := func(rel, content string) {
					path := filepath.Join(dir, rel)
					require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
					require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
				}
				write("docs/prd.md", doc)
				write(".gitignore", "tmp/\n")
				if inTree {
					write(filepath.Join(ddxroot.DirName, "config.yaml"), config)
				}
				gitIn(t, dir, "init", "-b", "main")
				gitIn(t, dir, "config", "user.email", "test@test.com")
				gitIn(t, dir, "config", "user.name", "Test")
				gitIn(t, dir, "add", "-A")
				gitIn(t, dir, "commit", "-m", "start")

				before := gitState(t, dir)
				factory := servedFactory(t, dir, map[string]string{
					"guide.md":                      "guide\n",
					".agents/skills/helix/SKILL.md": "---\nname: helix\ndescription: Test skill\n---\n\nBody.\n",
				})
				factory.Version = "9.9.9" // released builds also read the project version
				output, err := executeCommand(factory.NewRootCommand(), tt.args...)
				require.NoError(t, err, output)
				assert.Equal(t, before, gitState(t, dir))
				assert.Contains(t, output, tt.changed)

				// State kept outside the checkout must not become a repository.
				require.NoError(t, filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
					assert.NotEqual(t, ".git", d.Name(), path)
					return err
				}))
			})
		}
	}
}
