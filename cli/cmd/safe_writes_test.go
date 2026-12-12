package cmd

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/config"
	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/DocumentDrivenDX/ddx/internal/registry"
	updatepkg "github.com/DocumentDrivenDX/ddx/internal/update"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// servedFactory returns a factory whose package downloads come from a local
// server holding files, so the real fetch and write code runs.
func servedFactory(t *testing.T, dir string, files map[string]string) *CommandFactory {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if files == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gz := gzip.NewWriter(w)
		tw := tar.NewWriter(gz)
		for name, content := range files {
			_ = tw.WriteHeader(&tar.Header{Name: "pkg/" + name, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg})
			_, _ = tw.Write([]byte(content))
		}
		_ = tw.Close()
		_ = gz.Close()
	}))
	t.Cleanup(srv.Close)

	factory := NewCommandFactory(dir)
	factory.updateFetchLatestReleaseForRepo = func(string) (*updatepkg.GitHubRelease, error) {
		return &updatepkg.GitHubRelease{TagName: "v9.9.9"}, nil
	}
	factory.updatePreparePackage = func(pkg *registry.Package, root string) (*registry.Prepared, error) {
		served := *pkg
		served.Source = srv.URL
		return registry.PreparePackage(&served, root)
	}
	return factory
}

func runServed(t *testing.T, dir string, files map[string]string, args ...string) (string, error) {
	t.Helper()
	return executeCommand(servedFactory(t, dir, files).NewRootCommand(), args...)
}

func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	return home
}

func readString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func writeString(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := gitpkg.Command(t.Context(), dir, args...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}

// backupsOf returns the content of every backup of path.
func backupsOf(t *testing.T, path string) []string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	require.NoError(t, err)
	found, err := filepath.Glob(filepath.Join(ddxroot.DataDir("backups"), "*", dir, filepath.Base(path)))
	require.NoError(t, err)
	var contents []string
	for _, p := range found {
		contents = append(contents, readString(t, p))
	}
	return contents
}

const shippedSkill = ".agents/skills/ddx/SKILL.md"

func TestUpdate_BacksUpWhatItReplacesWhateverGitSays(t *testing.T) {
	isolateHome(t)
	te := NewTestEnvironment(t)
	skill, notes := filepath.Join(te.Dir, shippedSkill), filepath.Join(te.Dir, ".agents/skills/ddx/my-notes.md")
	stale := filepath.Join(te.Dir, ".agents/skills/ddx-stale/SKILL.md")
	writeString(t, notes, "mine\n")
	writeString(t, stale, "mine too\n")
	var want []string
	for _, state := range []string{"untracked", "staged", "committed"} {
		writeString(t, skill, state)
		if state != "untracked" {
			gitIn(t, te.Dir, "add", "-f", "--", shippedSkill)
		}
		if state == "committed" {
			gitIn(t, te.Dir, "commit", "-m", "skill")
		}
		output, err := te.RunCommand("update")
		require.NoError(t, err, output)
		assert.Contains(t, output, "replace  "+filepath.FromSlash(shippedSkill))
		assert.Contains(t, output, "Backed up 1 file(s) to "+ddxroot.DataDir("backups"))
		want = append(want, state)
		assert.ElementsMatch(t, want, backupsOf(t, skill))
	}
	assert.Equal(t, "mine\n", readString(t, notes), "a file ddx does not ship is not touched")
	assert.Equal(t, "mine too\n", readString(t, stale), "a folder name alone is no reason to delete")

	output, err := te.RunCommand("update")
	require.NoError(t, err, output)
	assert.Contains(t, output, "No files to change.")
	status, err := gitpkg.Command(t.Context(), te.Dir, "status", "--porcelain", "--untracked-files=all", "--ignored").Output()
	require.NoError(t, err)
	assert.NotContains(t, string(status), "backup")
}

func TestUpdate_CheckWritesNothingAndRunsNoGit(t *testing.T) {
	home := isolateHome(t)
	te := NewTestEnvironment(t)
	skill := filepath.Join(te.Dir, shippedSkill)
	writeString(t, skill, "mine\n")
	factory := servedFactory(t, te.Dir, nil)
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "")
	if runtime.GOOS != "windows" {
		bin, log := t.TempDir(), filepath.Join(t.TempDir(), "git.log")
		require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho \"$@\" >> '"+log+"'\nexit 1\n"), 0o755))
		t.Setenv("PATH", bin)
		defer func() { assert.NoFileExists(t, log) }()
	}
	output, err := executeCommand(factory.NewRootCommand(), "update", "--check")
	require.NoError(t, err, output)
	assert.Contains(t, output, "replace  "+filepath.FromSlash(shippedSkill))
	assert.Equal(t, "mine\n", readString(t, skill))
	assert.NoDirExists(t, filepath.Join(te.Dir, ".claude"))
	assert.NoDirExists(t, filepath.Join(home, "data", "ddx"))
}

func TestUpdate_AgentsMDScope(t *testing.T) {
	stale := "# Mine\n\n" + agentsMarkerStart + "\nold block\n" + agentsMarkerEnd + "\n\nAlso mine\n"
	tests := []struct{ name, target, before, after string }{
		{"a named plugin leaves it alone", "helix", stale, stale},
		{"a full update refreshes only the block", "all", stale, "# Mine\n\n" + ddxAgentsBlock() + "\nAlso mine\n"},
		{"a file without a block is not changed", "all", "# Only mine\n", "# Only mine\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateHome(t)
			te := NewTestEnvironment(t)
			te.CreateFile("AGENTS.md", tt.before)
			writeRegistryInstalled(t, []registry.InstalledEntry{{Name: "helix", Version: "0.1.0"}})
			output, err := runServed(t, te.Dir, map[string]string{"README.md": "helix\n"}, "update", tt.target)
			require.NoError(t, err, output)
			assert.Equal(t, tt.after, readString(t, filepath.Join(te.Dir, "AGENTS.md")))
			assert.FileExists(t, filepath.Join(te.Dir, ddxroot.DirName, "plugins", "helix", "README.md"))
			_, statErr := os.Stat(filepath.Join(te.Dir, shippedSkill))
			assert.Equal(t, tt.target == "helix", os.IsNotExist(statErr))
		})
	}
}

func TestUpdate_FailedDownloadChangesNothing(t *testing.T) {
	isolateHome(t)
	te := NewTestEnvironment(t)
	writeRegistryInstalled(t, []registry.InstalledEntry{{Name: "helix", Version: "0.1.0"}})
	_, err := runServed(t, te.Dir, nil, "update")
	require.ErrorContains(t, err, "nothing was changed")
	assert.NoDirExists(t, filepath.Join(te.Dir, ".agents"))
}

// TestCommands_NeverFollowLinks puts a link in the way of each command. What it
// points to must stay as it was.
func TestCommands_NeverFollowLinks(t *testing.T) {
	const doc = "---\nddx:\n  id: helix.prd\n---\n# PRD\n"
	block := "# Mine\n\n" + agentsMarkerStart + "\nold\n" + agentsMarkerEnd + "\n"
	tests := []struct {
		name, link string
		file       string // below the linked folder; empty when the link is to a file
		content    string
		args       []string
	}{
		{"init .gitignore", ".gitignore", "", "mine\n", []string{"init", "--force"}},
		{"init AGENTS.md", "AGENTS.md", "", "# Mine\n", []string{"init", "--force"}},
		{"update AGENTS.md", "AGENTS.md", "", block, []string{"update"}},
		{"stamp", "docs/prd.md", "", doc, []string{"doc", "stamp", "docs/prd.md"}},
		{"update skills", ".agents", "skills/ddx-stale/SKILL.md", "mine\n", []string{"update"}},
		{"update plugin", ".ddx/plugins/helix", "guide.md", "mine\n", []string{"update", "helix"}},
		{"old skill link", ".agents/skills/ddx", "SKILL.md", "mine\n", []string{"update", "--force"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateHome(t)
			te := NewTestEnvironment(t)
			writeRegistryInstalled(t, []registry.InstalledEntry{{Name: "helix", Version: "0.1.0", Files: []string{"plugins/helix/guide.md"}}})
			to := filepath.Join(t.TempDir(), "outside")
			target := filepath.Join(to, tt.file)
			writeString(t, target, tt.content)
			link := filepath.Join(te.Dir, tt.link)
			require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
			require.NoError(t, os.RemoveAll(link))
			require.NoError(t, os.Symlink(to, link))

			output, err := runServed(t, te.Dir, map[string]string{"guide.md": "new release\n"}, tt.args...)
			require.Error(t, err, output)
			assert.Contains(t, output, "link")
			assert.Equal(t, tt.content, readString(t, target))
			_, linkErr := os.Readlink(link)
			require.NoError(t, linkErr)
		})
	}

	t.Run("state folder inside the skill folder", func(t *testing.T) {
		isolateHome(t)
		te := NewTestEnvironment(t)
		state := filepath.Join(te.Dir, ddxroot.DirName)
		moved := filepath.Join(te.Dir, ".agents", "skills", "ddx")
		require.NoError(t, os.MkdirAll(filepath.Dir(moved), 0o755))
		require.NoError(t, os.RemoveAll(state))
		writeString(t, filepath.Join(moved, "mine.yaml"), "mine\n")
		require.NoError(t, os.Symlink(moved, state))
		_, err := te.RunCommand("init", "--force")
		require.ErrorContains(t, err, "is a link")
		output, err := te.RunCommand("update")
		require.NoError(t, err, output)
		assert.Equal(t, "mine\n", readString(t, filepath.Join(moved, "mine.yaml")))
	})

	t.Run("old backup folder linked to git", func(t *testing.T) {
		isolateHome(t)
		te := NewTestEnvironment(t)
		gitConfig := filepath.Join(te.Dir, ".git", "config")
		before := readString(t, gitConfig)
		trap := filepath.Join(te.Dir, ddxroot.DirName, "update-backup", ".gitignore")
		require.NoError(t, os.MkdirAll(filepath.Dir(trap), 0o755))
		require.NoError(t, os.Symlink(gitConfig, trap))
		writeString(t, filepath.Join(te.Dir, shippedSkill), "mine\n")
		output, err := te.RunCommand("update")
		require.NoError(t, err, output)
		assert.Equal(t, before, readString(t, gitConfig))
	})
}

// TestUpdate_WhileAnotherRunFinishes pauses one update after its download. A
// second one finishes and the user edits its result.
func TestUpdate_WhileAnotherRunFinishes(t *testing.T) {
	isolateHome(t)
	te := NewTestEnvironment(t)
	writeRegistryInstalled(t, []registry.InstalledEntry{{Name: "helix", Version: "0.1.0"}})
	guide := filepath.Join(te.Dir, ddxroot.DirName, "plugins", "helix", "guide.md")
	factory := servedFactory(t, te.Dir, map[string]string{"guide.md": "first run\n"})
	fetch := factory.updatePreparePackage
	factory.updatePreparePackage = func(pkg *registry.Package, root string) (*registry.Prepared, error) {
		p, err := fetch(pkg, root)
		output, runErr := runServed(t, te.Dir, map[string]string{"guide.md": "second run\n", "extra.md": "x\n"}, "update")
		require.NoError(t, runErr, output)
		writeString(t, guide, "edit\n")
		return p, err
	}
	output, err := executeCommand(factory.NewRootCommand(), "update")
	require.NoError(t, err, output)
	assert.Equal(t, "first run\n", readString(t, guide))
	assert.Equal(t, []string{"edit\n"}, backupsOf(t, guide))
	assert.NoFileExists(t, filepath.Join(filepath.Dir(guide), "extra.md"), "the second run's record must be used")
}

func TestUpdate_FileAndFolderWithOneName(t *testing.T) {
	for _, names := range [][2]string{{"Guide.md", "Guide.md/child"}, {"Guide.md/child", "Guide.md"}} {
		t.Run(names[0], func(t *testing.T) {
			isolateHome(t)
			te := NewTestEnvironment(t)
			root := filepath.Join(te.Dir, ddxroot.DirName, "plugins", "helix")
			writeString(t, filepath.Join(root, names[0]), "old\n")
			writeRegistryInstalled(t, []registry.InstalledEntry{{Name: "helix", Version: "0.1.0", Files: []string{"plugins/helix/" + names[0]}}})
			_, err := runServed(t, te.Dir, map[string]string{names[1]: "new\n"}, "update", "helix")
			require.ErrorContains(t, err, "nothing was changed")
			assert.Equal(t, "old\n", readString(t, filepath.Join(root, names[0])))
		})
	}
}

// TestPackages_RemoveOnlyWhatTheRecordNames covers update and install.
func TestPackages_RemoveOnlyWhatTheRecordNames(t *testing.T) {
	for _, args := range [][]string{{"update", "helix"}, {"plugin", "install", "helix"}} {
		t.Run(args[0], func(t *testing.T) {
			isolateHome(t)
			te := NewTestEnvironment(t)
			root := filepath.Join(te.Dir, ddxroot.DirName, "plugins", "helix")
			dropped, mine, renamed := filepath.Join(root, "old", "gone.md"), filepath.Join(root, "old", "mine.md"), filepath.Join(root, "guide.md")
			writeString(t, dropped, "old release, edited\n")
			writeString(t, mine, "mine\n")
			writeString(t, renamed, "old guide\n")
			ownFile := filepath.Join(te.Dir, "plugins", "helix", "old", "gone.md")
			writeString(t, ownFile, "the project's own file\n")
			other := filepath.Join(t.TempDir(), ".agents", "skills", "helix", "SKILL.md") // another project's copy
			writeString(t, other, "other project\n")
			linked := t.TempDir()
			writeString(t, filepath.Join(linked, "a.md"), "outside\n")
			require.NoError(t, os.Symlink(linked, filepath.Join(root, "linked")))
			writeRegistryInstalled(t, []registry.InstalledEntry{{
				Name: "helix", Version: "0.1.0",
				Files: []string{"plugins/helix/guide.md", "plugins/helix/old/gone.md", "plugins/helix/linked/a.md", "plugins/helix/missing.md", other},
			}})

			output, err := runServed(t, te.Dir, map[string]string{"Guide.md": "new release\n"}, args...)
			require.NoError(t, err, output)
			assert.Contains(t, output, "remove   "+filepath.Join(ddxroot.DirName, "plugins", "helix", "old", "gone.md"))
			assert.NoFileExists(t, dropped)
			assert.Equal(t, []string{"old release, edited\n"}, backupsOf(t, dropped))
			assert.Equal(t, "mine\n", readString(t, mine))
			assert.Equal(t, "new release\n", readString(t, filepath.Join(root, "Guide.md")), "also where the disk ignores case")
			assert.FileExists(t, ownFile)
			assert.FileExists(t, other)
			assert.FileExists(t, filepath.Join(linked, "a.md"))

			state, err := registry.LoadState()
			require.NoError(t, err)
			assert.ElementsMatch(t, []string{"plugins/helix/Guide.md", "plugins/helix/linked/a.md", other},
				state.FindInstalled("helix").Files, "what could not be removed stays on record")
		})
	}
}

func TestPluginInstallLocal_LeavesExistingFolderAlone(t *testing.T) {
	isolateHome(t)
	te := NewTestEnvironment(t)
	plugin := t.TempDir()
	makeLocalPlugin(t, plugin, "myplugin")
	folder := filepath.Join(te.Dir, ddxroot.DirName, "plugins", "myplugin")
	writeString(t, filepath.Join(folder, "mine.md"), "mine\n")
	args := []string{"plugin", "install", "myplugin", "--local", plugin, "--force"}
	_, err := te.RunCommand(args...)
	require.ErrorContains(t, err, "move it away first")
	assert.FileExists(t, filepath.Join(folder, "mine.md"))

	require.NoError(t, os.Rename(folder, filepath.Join(t.TempDir(), "moved")))
	output, err := te.RunCommand(args...)
	require.NoError(t, err, output)
	output, err = te.RunCommand(args...)
	require.NoError(t, err, output)
	assert.Contains(t, output, "No files to change.")
}

func TestInitGlobal_KeepsPersonalFiles(t *testing.T) {
	home := isolateHome(t)
	bundled := filepath.Join(ddxroot.GlobalDir(), "plugins", "ddx", "skills", "ddx", "SKILL.md")
	replaced := []string{bundled}
	writeString(t, bundled, "edited\n")
	for _, surface := range []string{".agents", ".claude"} {
		skill := filepath.Join(home, surface, "skills", "ddx")
		writeString(t, filepath.Join(skill, "SKILL.md"), "edited\n")
		writeString(t, filepath.Join(skill, "personal.md"), "personal\n")
		replaced = append(replaced, filepath.Join(skill, "SKILL.md"))
	}
	output, err := executeCommand(NewCommandFactory(t.TempDir()).NewRootCommand(), "init", "--global")
	require.NoError(t, err, output)
	assert.Contains(t, output, "Backed up 3 file(s) to ")
	for _, path := range replaced {
		assert.Contains(t, readString(t, path), "name: ddx", path)
		assert.Equal(t, []string{"edited\n"}, backupsOf(t, path), path)
	}
	for _, surface := range []string{".agents", ".claude"} {
		assert.Equal(t, "personal\n", readString(t, filepath.Join(home, surface, "skills", "ddx", "personal.md")))
	}
}

func yamlOf(t *testing.T, text string) map[string]any {
	t.Helper()
	parsed := map[string]any{}
	require.NoError(t, yaml.Unmarshal([]byte(text), &parsed))
	return parsed
}

func TestInitForce_KeepsOtherSettings(t *testing.T) {
	isolateHome(t)
	te := NewTestEnvironment(t)
	path := filepath.Join(te.Dir, ddxroot.DirName, "config.yaml")
	old := "# mine\nversion: \"1.0\"\nlibrary:\n  path: p\n  repository:\n    url: https://example.com/l\n    branch: main\nexecutions:\n  temp_worktree_root: /tmp/x\n"
	writeString(t, path, old)
	output, err := te.RunCommand("init", "--force", "--branch", "next")
	require.NoError(t, err, output)
	assert.Contains(t, output, "Backed up")
	assert.Equal(t, yamlOf(t, strings.Replace(old, "branch: main", "branch: next", 1)), yamlOf(t, readString(t, path)))
	assert.Contains(t, readString(t, path), "# mine")
	assert.Equal(t, []string{old}, backupsOf(t, path))

	writeString(t, path, "not: [valid\n")
	output, err = te.RunCommand("init", "--force")
	require.NoError(t, err, output)
	assert.Contains(t, backupsOf(t, path), "not: [valid\n")
	_, err = config.LoadWithWorkingDir(te.Dir)
	require.NoError(t, err)
}

// TestInitAndStamp_UnderAFileSizeLimit runs the real program with a limit that
// the new file exceeds. The original must stay whole.
func TestInitAndStamp_UnderAFileSizeLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no file size limit")
	}
	bin := filepath.Join(t.TempDir(), "ddx")
	out, err := exec.Command("go", "build", "-o", bin, "..").CombinedOutput()
	require.NoError(t, err, string(out))
	big := strings.Repeat("line\n", 400)
	tests := []struct{ name, file, content, args string }{
		{"init", ".gitignore", big, "init"},
		{"stamp", "docs/prd.md", "---\nddx:\n  id: helix.prd\n---\n" + big, "doc stamp docs/prd.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateHome(t)
			dir := t.TempDir()
			gitIn(t, dir, "init", "-b", "main")
			path := filepath.Join(dir, tt.file)
			writeString(t, path, tt.content)
			run := func(limit string) (string, error) {
				cmd := exec.Command("sh", "-c", limit+"exec \"$0\" "+tt.args, bin)
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				return string(out), err
			}
			out, err := run("ulimit -f 2; ") // 512-byte blocks
			require.Error(t, err, out)
			assert.Equal(t, tt.content, readString(t, path))
			out, err = run("")
			require.NoError(t, err, out)
			assert.NotEqual(t, tt.content, readString(t, path))
			assert.Equal(t, []string{tt.content}, backupsOf(t, path))
		})
	}
}

// TestRetiredSettings_SurviveEverySave saves a file whose `agent` and `git`
// settings the schema no longer knows, through each command that saves settings.
func TestRetiredSettings_SurviveEverySave(t *testing.T) {
	schema := config.SchemaForTest()
	saved := *schema
	t.Cleanup(func() { *schema = saved })
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(saved, &parsed))
	delete(parsed["properties"].(map[string]any), "agent")
	delete(parsed["properties"].(map[string]any), "git")
	var err error
	*schema, err = json.Marshal(parsed)
	require.NoError(t, err)

	const text = `version: "1.0"
library: &old
  path: p
  repository: {url: https://example.com/l, branch: main}
git: *old
agent:
  model: removed-long-ago
  odd:
    nested: {unknown: [1, two]}
`
	tests := []struct {
		name    string
		args    []string
		global  bool
		profile bool // the command writes a new profile and leaves the settings
	}{
		{name: "config set", args: []string{"config", "set", "library.path", "q"}},
		{name: "config set global", args: []string{"config", "set", "library.path", "q", "--global"}, global: true},
		{name: "reset", args: []string{"config", "--reset"}},
		{name: "reset global", args: []string{"config", "--reset", "--global"}, global: true},
		{name: "wizard", args: []string{"config", "--wizard"}},
		{name: "init", args: []string{"init", "--force", "--branch", "next"}},
		{name: "profile create", args: []string{"config", "profile", "create", "next"}, profile: true},
		{name: "profile copy", args: []string{"config", "profile", "copy", "base", "next"}, profile: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := isolateHome(t)
			te := NewTestEnvironment(t)
			t.Chdir(te.Dir)
			path := filepath.Join(te.Dir, ddxroot.DirName, "config.yaml")
			if tt.global {
				path = ddxroot.JoinHome(home, "config.yaml")
			}
			writeString(t, path, text)
			te.CreateFile(".ddx.base.yml", text)
			output, err := te.RunCommand(tt.args...)
			require.NoError(t, err, output)
			if tt.profile {
				assert.Equal(t, text, readString(t, path))
				path = filepath.Join(te.Dir, ".ddx.next.yml")
			} else {
				assert.Equal(t, []string{text}, backupsOf(t, path))
			}
			after := yamlOf(t, readString(t, path))
			assert.Equal(t, yamlOf(t, text)["agent"], after["agent"])
			assert.Equal(t, yamlOf(t, text)["git"], after["git"])
		})
	}

	t.Run("a key that never existed still fails", func(t *testing.T) {
		isolateHome(t)
		te := NewTestEnvironment(t)
		path := filepath.Join(te.Dir, ddxroot.DirName, "config.yaml")
		writeString(t, path, text+"never_valid: 1\n")
		_, err := te.RunCommand("config", "set", "library.path", "q")
		require.ErrorContains(t, err, "nothing was changed")
		assert.Equal(t, text+"never_valid: 1\n", readString(t, path))
	})
}
