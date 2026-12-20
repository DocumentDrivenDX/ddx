package cmd

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io/fs"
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
	"github.com/DocumentDrivenDX/ddx/internal/safewrite"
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
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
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
	parent := filepath.Dir(path)
	dir, err := filepath.EvalSymlinks(parent)
	for os.IsNotExist(err) && filepath.Dir(parent) != parent {
		parent = filepath.Dir(parent)
		dir, err = filepath.EvalSymlinks(parent)
	}
	require.NoError(t, err)
	rel, err := filepath.Rel(parent, filepath.Dir(path))
	require.NoError(t, err)
	dir = filepath.Join(dir, rel)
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
		assert.Contains(t, output, "Old files are backed up in "+ddxroot.DataDir("backups"))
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
	tests := []struct {
		name, link string
		file       string // below the linked folder; empty when the link is to a file
		content    string
		args       []string
		skipTree   bool
	}{
		{"init .gitignore", ".gitignore", "", "mine\n", []string{"init", "--force"}, false},
		{"stamp", "docs/prd.md", "", doc, []string{"doc", "stamp", "docs/prd.md"}, false},
		{"update skills", ".agents", "skills/ddx-stale/SKILL.md", "mine\n", []string{"update"}, true},
		{"update plugin", ".ddx/plugins/helix", "guide.md", "mine\n", []string{"update", "helix"}, false},
		{"old skill link", ".agents/skills/ddx", "SKILL.md", "mine\n", []string{"update", "--force"}, true},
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
			if tt.skipTree {
				require.NoError(t, err, output)
				assert.Contains(t, output, "its skill tree is linked.")
			} else {
				require.Error(t, err, output)
				assert.Contains(t, output, "link")
			}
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

// TestLinkedGuidanceFilesAreSkipped covers links to a file and to nothing.
func TestLinkedGuidanceFilesAreSkipped(t *testing.T) {
	block := "# Mine\n\n" + agentsMarkerStart + "\nold\n" + agentsMarkerEnd + "\n"
	for _, dangling := range []bool{false, true} {
		for _, args := range [][]string{{"update", "--check"}, {"update"}, {"init", "--force"}} {
			name := strings.Join(args, " ")
			if dangling {
				name += " dangling"
			}
			t.Run(name, func(t *testing.T) {
				isolateHome(t)
				te := NewTestEnvironment(t)
				writeString(t, filepath.Join(te.Dir, ddxroot.DirName, "config.yaml"), "version: \"1.0\"\nlibrary:\n  path: lib\n  repository: {url: https://example.com/l, branch: main}\nsystem:\n  meta_prompt: p.md\n")
				writeString(t, filepath.Join(te.Dir, "lib", "prompts", "p.md"), "prompt\n")
				skipped := []string{"AGENTS.md"}
				if args[0] == "init" {
					skipped = append(skipped, "CLAUDE.md")
				}
				for _, file := range skipped {
					target := filepath.Join(t.TempDir(), "outside.md")
					if !dangling {
						writeString(t, target, block)
					}
					require.NoError(t, os.Symlink(target, filepath.Join(te.Dir, file)))
					defer func() {
						if dangling {
							assert.NoFileExists(t, target)
						} else {
							assert.Equal(t, block, readString(t, target))
						}
						got, err := os.Readlink(filepath.Join(te.Dir, file))
						require.NoError(t, err)
						assert.Equal(t, target, got)
					}()
				}
				output, err := te.RunCommand(args...)
				require.NoError(t, err, output)
				for _, file := range skipped {
					assert.Contains(t, output, "Skipped "+filepath.Join(te.Dir, file)+": it is a link.")
				}
				if len(args) == 1 {
					assert.FileExists(t, filepath.Join(te.Dir, shippedSkill), "the rest goes on")
				}
			})
		}
	}
}

// TestUpdate_WhileAnotherRunFinishes lets a second update finish, and the user
// edit its result, while the first one downloads. A download blocks nobody.
func TestUpdate_WhileAnotherRunFinishes(t *testing.T) {
	for _, versions := range [][2]string{{"9.9.9", ""}, {"10.0.0", "another ddx command installed helix 10.0.0"}} {
		t.Run(versions[0], func(t *testing.T) {
			isolateHome(t)
			te := NewTestEnvironment(t)
			writeRegistryInstalled(t, []registry.InstalledEntry{{Name: "helix", Version: "0.1.0"}})
			guide := filepath.Join(te.Dir, ddxroot.DirName, "plugins", "helix", "guide.md")
			factory := servedFactory(t, te.Dir, map[string]string{"guide.md": "first run\n"})
			fetch := factory.updatePreparePackage
			factory.updatePreparePackage = func(pkg *registry.Package, root string) (*registry.Prepared, error) {
				second := servedFactory(t, te.Dir, map[string]string{"guide.md": "second run\n", "extra.md": "x\n"})
				second.updateFetchLatestReleaseForRepo = func(string) (*updatepkg.GitHubRelease, error) {
					return &updatepkg.GitHubRelease{TagName: "v" + versions[0]}, nil
				}
				output, err := executeCommand(second.NewRootCommand(), "update")
				require.NoError(t, err, output)
				writeString(t, guide, "edit\n")
				return fetch(pkg, root)
			}
			output, err := executeCommand(factory.NewRootCommand(), "update")
			if versions[1] != "" {
				require.ErrorContains(t, err, versions[1])
				assert.Equal(t, "edit\n", readString(t, guide))
				return
			}
			require.NoError(t, err, output)
			assert.Equal(t, "first run\n", readString(t, guide))
			assert.Equal(t, []string{"edit\n"}, backupsOf(t, guide))
			assert.NoFileExists(t, filepath.Join(filepath.Dir(guide), "extra.md"), "the second run's record must be used")
		})
	}
}

// TestInstallAndConfigSetGlobalAtOnce installs a package whose manifest writes
// ~/.ddx/config.yaml while settings in that file are changed.
func TestInstallAndConfigSetGlobalAtOnce(t *testing.T) {
	home := isolateHome(t)
	te := NewTestEnvironment(t)
	path := ddxroot.JoinHome(home, "config.yaml")
	shipped := "version: \"1.0\"\nlibrary: {path: p, repository: {url: https://example.com/l, branch: main}}\n"
	for i := range 10 {
		content := shipped + fmt.Sprintf("# release %d\n", i)
		value, done := fmt.Sprintf("v%d", i), make(chan error, 2)
		go func() {
			p := &registry.Prepared{
				Entry: registry.InstalledEntry{Name: "demo", Version: value, Files: []string{path}},
				Files: []safewrite.File{{Path: path, Data: []byte(content)}},
				Roots: []string{filepath.Dir(path)},
			}
			done <- NewCommandFactory(te.Dir).installPackages([]*registry.Prepared{p}, nil, false, nil, nil)
		}()
		go func() { done <- NewCommandFactory(te.Dir).configSet("library.path", value, true) }()
		require.NoError(t, <-done)
		require.NoError(t, <-done)
		// Whichever ran last, the value is live or in the backup the install made.
		live := readString(t, path)
		if !strings.Contains(live, value) {
			assert.Equal(t, content, live)
			assert.Contains(t, strings.Join(backupsOf(t, path), "\n"), "path: "+value)
		} else {
			assert.Contains(t, live, fmt.Sprintf("# release %d", i))
		}
	}
}

func TestProfileDelete_BacksUpAndRefusesAFolder(t *testing.T) {
	isolateHome(t)
	te := NewTestEnvironment(t)
	t.Chdir(te.Dir)
	profile, folder := filepath.Join(te.Dir, ".ddx.old.yml"), filepath.Join(te.Dir, ".ddx.folder.yml")
	writeString(t, profile, "mine\n")
	require.NoError(t, os.Mkdir(folder, 0o755))
	output, err := te.RunCommand("config", "profile", "delete", "old")
	require.NoError(t, err, output)
	assert.NoFileExists(t, profile)
	assert.Equal(t, []string{"mine\n"}, backupsOf(t, profile))
	_, err = te.RunCommand("config", "profile", "delete", "folder")
	require.ErrorContains(t, err, "a folder stands there")
	assert.DirExists(t, folder)
}

func TestConfigSet_TwoAtOnceKeepBoth(t *testing.T) {
	isolateHome(t)
	te := NewTestEnvironment(t)
	for i := range 10 {
		value := fmt.Sprintf("v%d", i)
		done := make(chan error, 2)
		for _, key := range []string{"library.path", "library.repository.branch"} {
			go func() { done <- NewCommandFactory(te.Dir).configSet(key, value, false) }()
		}
		require.NoError(t, <-done)
		require.NoError(t, <-done)
		cfg, err := config.LoadWithWorkingDir(te.Dir)
		require.NoError(t, err)
		assert.Equal(t, value, cfg.Library.Path)
		assert.Equal(t, value, cfg.Library.Repository.Branch)
	}
}

func TestPersonaBind_TwoAtOnceKeepBothAndBackUp(t *testing.T) {
	isolateHome(t)
	te := NewTestEnvironment(t)
	writeString(t, filepath.Join(te.Dir, ".ddx", "personas", "mine.md"), "---\nname: mine\n---\n")
	path := filepath.Join(te.Dir, ".ddx", "config.yaml")
	const old = "version: \"1.0\"\nlibrary:\n  path: lib\n  repository: {url: https://example.com/l, branch: main}\n"
	writeString(t, path, old)
	done := make(chan error, 10)
	for i := range cap(done) {
		go func() { done <- personaBind(te.Dir, fmt.Sprintf("role-%d", i), "mine") }()
	}
	for range cap(done) {
		require.NoError(t, <-done)
	}
	cfg, err := config.LoadWithWorkingDir(te.Dir)
	require.NoError(t, err)
	assert.Len(t, cfg.PersonaBindings, cap(done))
	saved := backupsOf(t, path)
	assert.Len(t, saved, cap(done))
	assert.Contains(t, saved, old)
}

func TestPersonaCommands_BackUpWhatTheyReplace(t *testing.T) {
	const old = "---\nname: mine\nroles: [reviewer]\ndescription: d\n---\nold text\n"
	for _, tt := range []struct {
		file, want string
		args       []string
	}{
		{".ddx/personas/mine.md", "new text", []string{"persona", "edit", "mine", "--body", "body.md"}},
		{".ddx/personas/mine.md", "", []string{"persona", "delete", "mine"}},
		{"CLAUDE.md", "### Reviewer: mine", []string{"persona", "load", "mine"}},
	} {
		t.Run(tt.args[1], func(t *testing.T) {
			isolateHome(t)
			te := NewTestEnvironment(t)
			t.Chdir(te.Dir)
			te.CreateDefaultConfig()
			writeString(t, "body.md", strings.Replace(old, "old", "new", 1))
			writeString(t, ".ddx/personas/mine.md", old)
			writeString(t, "CLAUDE.md", "# Guide\n")
			path := filepath.Join(te.Dir, tt.file)
			before := readString(t, path)
			output, err := te.RunCommand(tt.args...)
			require.NoError(t, err, output)
			if tt.want == "" {
				assert.NoFileExists(t, path)
			} else {
				assert.Contains(t, readString(t, path), tt.want)
			}
			assert.Equal(t, []string{before}, backupsOf(t, path), "one write, one backup")
		})
	}
}

func TestPersonaEdit_EditorWorksOnACopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the editor is a shell script")
	}
	const old = "---\nname: mine\nroles: [a]\ndescription: d\n---\nold text\n"
	for name, tt := range map[string]struct{ script, wantErr, wantFile string }{
		"valid":             {`sed s/old/new/ "$1" > x && cat x > "$1"`, "", strings.Replace(old, "old", "new", 1)},
		"editor fails":      {`echo half > "$1"; exit 3`, "editor exited with error", old},
		"not valid":         {`echo "--- broken" > "$1"`, "persona", old},
		"too large":         {`head -c 1100000 /dev/zero | tr '\0' x >> "$1"`, "exceeds maximum size", old},
		"changed meanwhile": {`echo edited >> "$1"; echo theirs > .ddx/personas/mine.md`, "changed by someone else", "theirs\n"},
	} {
		t.Run(name, func(t *testing.T) {
			isolateHome(t)
			te := NewTestEnvironment(t)
			te.CreateDefaultConfig()
			t.Chdir(te.Dir)
			t.Setenv("TMPDIR", t.TempDir())
			path := filepath.Join(te.Dir, ".ddx", "personas", "mine.md")
			writeString(t, path, old)
			editor := filepath.Join(t.TempDir(), "editor")
			require.NoError(t, os.WriteFile(editor, []byte("#!/bin/sh\n"+tt.script+"\n"), 0o755))
			t.Setenv("EDITOR", editor)

			output, err := te.RunCommand("persona", "edit", "mine")
			assert.Equal(t, tt.wantFile, readString(t, path))
			copies, globErr := filepath.Glob(filepath.Join(os.TempDir(), "ddx-persona-*.md"))
			require.NoError(t, globErr)
			if tt.wantErr == "" {
				require.NoError(t, err, output)
				assert.Equal(t, []string{old}, backupsOf(t, path))
				assert.Empty(t, copies)
				return
			}
			require.ErrorContains(t, err, tt.wantErr)
			assert.Empty(t, backupsOf(t, path), "nothing may have been written")
			require.Len(t, copies, 1, "the edit must not be lost")
			assert.ErrorContains(t, err, copies[0])
		})
	}
}

func TestPersonaEdit_NeverOpensAFileOutside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the editor is a shell script")
	}
	for name, tt := range map[string]struct{ persona, link string }{
		"path as name":   {"../../outside", ""},
		"link to a file": {"mine", ".ddx/personas/mine.md"},
		"linked folder":  {"outside", ".ddx/personas"},
	} {
		t.Run(name, func(t *testing.T) {
			isolateHome(t)
			te := NewTestEnvironment(t)
			te.CreateDefaultConfig()
			t.Chdir(te.Dir)
			outside := filepath.Join(te.Dir, "outside.md")
			writeString(t, outside, "---\nname: outside\nroles: [a]\ndescription: d\n---\nsecret\n")
			require.NoError(t, os.MkdirAll(".ddx/personas", 0o755))
			if tt.link != "" {
				require.NoError(t, os.RemoveAll(tt.link))
				target := outside
				if tt.link == ".ddx/personas" {
					target = te.Dir
				}
				require.NoError(t, os.Symlink(target, tt.link))
			}
			seen := filepath.Join(t.TempDir(), "seen")
			editor := filepath.Join(t.TempDir(), "editor")
			require.NoError(t, os.WriteFile(editor, []byte("#!/bin/sh\ncp \"$1\" "+seen+"\n"), 0o755))
			t.Setenv("EDITOR", editor)
			_, err := te.RunCommand("persona", "edit", tt.persona)
			require.Error(t, err)
			assert.NoFileExists(t, seen, "the editor must not start")
		})
	}
}

// TestPersonaBind_InALinkedWorktree: bind, bindings and load use the settings of
// the primary worktree, as ddx config does.
func TestPersonaBind_InALinkedWorktree(t *testing.T) {
	isolateHome(t)
	primary, linked := t.TempDir(), filepath.Join(t.TempDir(), "linked")
	const settings = "version: \"1.0\"\nlibrary:\n  path: lib\n  repository: {url: https://example.com/l, branch: main}\n"
	writeString(t, filepath.Join(primary, ".ddx", "config.yaml"), settings)
	writeString(t, filepath.Join(primary, "lib", "personas", "mine.md"), "---\nname: mine\nroles: [a]\ndescription: d\n---\ntext\n")
	gitIn(t, primary, "init", "-b", "main")
	gitIn(t, primary, "add", "-A")
	gitIn(t, primary, "-c", "user.name=Test", "-c", "user.email=test@test.com", "commit", "-m", "start")
	gitIn(t, primary, "worktree", "add", linked)
	t.Chdir(linked)

	run := func(args ...string) string {
		output, err := executeCommand(NewCommandFactory(linked).NewRootCommand(), args...)
		require.NoError(t, err, output)
		return output
	}
	run("persona", "bind", "reviewer", "mine")
	assert.Contains(t, run("persona", "bindings"), "mine")
	run("persona", "load")
	assert.Contains(t, readString(t, filepath.Join(linked, "CLAUDE.md")), "### Reviewer: mine")
	assert.Contains(t, run("config", "export"), "reviewer: mine")
	assert.Equal(t, settings, readString(t, filepath.Join(linked, ".ddx", "config.yaml")))
}

// TestPersonaNewAndFork_SameNameAtOnce: one run makes the file, the others
// must see it and stop.
func TestPersonaNewAndFork_SameNameAtOnce(t *testing.T) {
	for name, create := range map[string]func(dir string) error{
		"new":  func(dir string) error { _, err := personaNew(dir, "twin", ""); return err },
		"fork": func(dir string) error { _, err := personaFork(dir, "shared", "twin"); return err },
	} {
		t.Run(name, func(t *testing.T) {
			isolateHome(t)
			te := NewTestEnvironment(t)
			te.CreateDefaultConfig()
			cfg, err := config.LoadWithWorkingDir(te.Dir)
			require.NoError(t, err)
			writeString(t, filepath.Join(te.Dir, cfg.Library.Path, "personas", "shared.md"), "---\nname: shared\nroles: [a]\ndescription: d\n---\ntext\n")
			done := make(chan error, 10)
			for range cap(done) {
				go func() { done <- create(te.Dir) }()
			}
			made := 0
			for range cap(done) {
				if err := <-done; err == nil {
					made++
				} else {
					assert.ErrorContains(t, err, "already exists")
				}
			}
			assert.Equal(t, 1, made)
			assert.Empty(t, backupsOf(t, filepath.Join(te.Dir, ".ddx", "personas", "twin.md")))
		})
	}
}

func TestDoctorPermissionCheck_LeavesUserFilesAlone(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeString(t, "ddx-test-permissions", "mine")
	assert.True(t, checkPermissions())
	assert.Equal(t, "mine", readString(t, "ddx-test-permissions"))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "the check must clean up after itself")
}

// TestConfigSet_WritesNothingInGit saves settings of a project whose state
// folder is outside the checkout and does not exist yet.
func TestConfigSet_WritesNothingInGit(t *testing.T) {
	for _, args := range [][]string{{"config", "set", "library.path", "custom"}, {"config", "--reset"}, {"config", "get", "library.path"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			home := isolateHome(t)
			dir := t.TempDir()
			gitIn(t, dir, "init", "-b", "main")
			gitIn(t, dir, "remote", "add", "origin", "https://example.com/a/b.git")
			trace := filepath.Join(t.TempDir(), "trace")
			t.Setenv("GIT_TRACE", trace)
			output, err := executeCommand(NewCommandFactory(dir).NewRootCommand(), args...)
			require.NoError(t, err, output)
			log := readString(t, trace)
			assert.Contains(t, log, "remote get-url origin", "the trace must show what ddx runs")
			assert.NotRegexp(t, `git (init|add|commit|config|update-ref|maintenance|gc)\b`, log)
			require.NoError(t, filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
				assert.NotEqual(t, ".git", d.Name(), path)
				return err
			}))
			if args[1] == "set" {
				cfg, err := config.LoadWithWorkingDir(dir)
				require.NoError(t, err)
				assert.Equal(t, "custom", cfg.Library.Path)
				assert.NoDirExists(t, filepath.Join(dir, ddxroot.DirName))
			}
		})
	}
}

func TestInitGlobal_RefusesSkillsFolderInGitMetadata(t *testing.T) {
	home := isolateHome(t)
	other := t.TempDir()
	gitIn(t, other, "init")
	root := filepath.Join(other, ".git", "skills")
	require.NoError(t, os.Mkdir(root, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".claude"), 0o755))
	require.NoError(t, os.Symlink(root, filepath.Join(home, ".claude", "skills")))
	_, err := executeCommand(NewCommandFactory(t.TempDir()).NewRootCommand(), "init", "--global")
	require.ErrorContains(t, err, "belongs to git")
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	assert.Empty(t, entries)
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
	assert.Contains(t, output, "Old files are backed up in ")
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
	assert.Contains(t, output, "Old files are backed up in ")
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

// TestDocumentCommands_UnderAFileSizeLimit runs the real program with a limit that
// the new file exceeds. The original must stay whole.
func TestDocumentCommands_UnderAFileSizeLimit(t *testing.T) {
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
		{"migrate", "docs/prd.md", fmt.Sprintf("%-2048s", "---\ndun:\n id: helix.prd\n---\n"+big), "doc migrate"}, // the new indent adds a byte
		{"check-out", "docs/deck.md", fmt.Sprintf("%.2048s", "---\nddx:\n  id: deck\n  authoring:\n    home: external-tool\n    state: checked-in\n---\n"+big+big), "artifact check-out deck"},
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
			// 1 KiB stops the backup. 2 KiB lets the backup through and
			// stops the new file. macOS sh reports limits in 1 KiB blocks,
			// while Linux sh uses 512-byte blocks.
			blocksPerKiB := 2
			if runtime.GOOS == "darwin" {
				blocksPerKiB = 1
			}
			for _, limitKiB := range []int{1, 2} {
				out, err := run(fmt.Sprintf("ulimit -f %d && ", limitKiB*blocksPerKiB))
				require.Error(t, err, out)
				assert.True(t, readString(t, path) == tt.content, "the original must stay whole")
				left, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".ddx-new-*"))
				require.NoError(t, err)
				assert.Empty(t, left)
				if saved := backupsOf(t, path); limitKiB == 1 {
					assert.Empty(t, saved, "a partial copy must not look like a backup")
				} else {
					assert.Len(t, saved, 1)
				}
			}
			out, err := run("")
			require.NoError(t, err, out)
			assert.False(t, readString(t, path) == tt.content)
			for _, saved := range backupsOf(t, path) {
				assert.True(t, saved == tt.content, "every backup must be whole")
			}
		})
	}
}

// TestRetiredSettings_SurviveEverySave saves a file whose `agent` and `git`
// settings the schema no longer knows, through each command that saves settings.
func TestRetiredSettings_SurviveEverySave(t *testing.T) {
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
