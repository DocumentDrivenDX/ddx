package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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

// TestKeptCommandsAskGitOnlyToRead runs every command that can write and that
// stays after the tracker, the server and the work loop are gone, in a checkout
// with an origin and no .ddx folder.
func TestKeptCommandsAskGitOnlyToRead(t *testing.T) {
	home := isolateHome(t)
	dir, plugin := t.TempDir(), t.TempDir()
	t.Chdir(dir)
	makeLocalPlugin(t, plugin, "myplugin")
	const persona = "---\nname: %s\nroles: [reviewer]\ndescription: d\n---\ntext\n"
	writeString(t, "lib/personas/shared.md", fmt.Sprintf(persona, "shared"))
	writeString(t, "body.md", fmt.Sprintf(persona, "mine")+"more\n")
	writeString(t, "docs/prd.md", "---\nddx:\n  id: helix.prd\n---\n# PRD\n")
	writeString(t, "docs/old.md", "---\ndun:\n  id: old\n---\n# Old\n")
	writeExternalToolArtifact(t, dir, "deck", "deck.pptx")
	writeFixtureDeck(t, filepath.Join(dir, "deck.pptx"))
	gitIn(t, dir, "init", "-b", "main")
	gitIn(t, dir, "remote", "add", "origin", "https://example.com/team/project.git")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "-c", "user.name=Test", "-c", "user.email=test@test.com", "commit", "-m", "start")
	before := gitState(t, dir)

	factory := servedFactory(t, dir, map[string]string{
		"guide.md":                      "guide\n",
		".agents/skills/helix/SKILL.md": "---\nname: helix\ndescription: Test skill\n---\n\nBody.\n",
	})
	t.Setenv("EDITOR", "true")
	trace := filepath.Join(t.TempDir(), "trace")
	gitCall := regexp.MustCompile(`trace: built-in: git (.*)`)
	for _, args := range [][]string{
		{"persona", "new", "mine"},
		{"persona", "edit", "mine", "--body", "body.md"},
		{"persona", "edit", "mine"},
		{"config", "set", "library.path", "lib"},
		{"config", "profile", "create", "next"},
		{"config", "profile", "copy", "next", "other"},
		{"config", "profile", "delete", "other"},
		{"persona", "fork", "shared", "--as", "ours"},
		{"persona", "bind", "reviewer", "mine"},
		{"persona", "load"},
		{"persona", "delete", "ours"},
		{"doc", "stamp", "docs/prd.md"},
		{"doc", "migrate", "docs"},
		{"artifact", "check-in", "deck"},
		{"artifact", "check-out", "deck"},
		{"plugin", "install", "helix"},
		{"plugin", "install", "myplugin", "--local", plugin},
		{"update"},
		{"skills", "check"},
		{"doctor"},
		{"init", "--global"},
		{"init", "--force"},
	} {
		if args[0] != "init" {
			assert.NoDirExists(t, filepath.Join(dir, ".ddx"), "the state must stay outside for %v", args)
		}
		name := strings.Join(args, " ")
		t.Setenv("GIT_TRACE", trace)
		output, err := executeCommand(factory.NewRootCommand(), args...)
		t.Setenv("GIT_TRACE", "0")
		require.NoError(t, err, "%s: %s", name, output)
		reads := []string{"rev-parse ", "remote get-url "}
		if name == "doctor" {
			reads = append(reads, "config --local --get ", "symbolic-ref ")
		}
		for _, call := range gitCall.FindAllStringSubmatch(readString(t, trace), -1) {
			assert.True(t, slices.ContainsFunc(reads, func(read string) bool {
				return strings.HasPrefix(call[1], read)
			}), "%s ran git %s", name, call[1])
		}
		require.NoError(t, os.Truncate(trace, 0))
		require.NoError(t, filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
			assert.NotEqual(t, ".git", d.Name(), "%s made %s", name, path)
			return err
		}))
	}
	assert.Equal(t, before, gitState(t, dir))
}

// TestRetiredTrackerDataSurvivesProjectCommands uses a project containing
// retired settings and a legacy data file with a byte-sensitive payload.
func TestRetiredTrackerDataSurvivesProjectCommands(t *testing.T) {
	isolateHome(t)
	dir, plugin := t.TempDir(), t.TempDir()
	t.Chdir(dir)
	gitIn(t, dir, "init", "-b", "main")
	f := NewCommandFactory(dir)
	out, err := executeCommand(f.NewRootCommand(), "init")
	require.NoError(t, err, out)

	legacy := filepath.Join(dir, ".ddx", "beads.jsonl")
	require.NoFileExists(t, legacy)
	const rows = "{\"id\":\"old-record\",\"unknown\":true}\n\n"
	writeString(t, legacy, rows)
	settings := filepath.Join(dir, ".ddx", "config.yaml")
	oldSettings := readString(t, settings) + "bead: {backend: old}\nbead-quality: {mode: old}\ngit: {auto_commit: always}\nintake: {ac_quality: {min_score: 0.7}}\n"
	writeString(t, settings, oldSettings)
	writeString(t, filepath.Join(dir, "docs", "feature.md"), "---\nddx:\n  id: FEAT-001\n---\n# Feature\n")
	makeLocalPlugin(t, plugin, "sample")

	for _, args := range [][]string{
		{"doctor"},
		{"doc", "validate"},
		{"plugin", "install", "sample", "--local", plugin},
	} {
		out, err = executeCommand(f.NewRootCommand(), args...)
		require.NoError(t, err, "%v: %s", args, out)
		assert.Equal(t, rows, readString(t, legacy), "%v changed legacy data", args)
		assert.Equal(t, oldSettings, readString(t, settings), "%v changed old settings", args)
	}
}
