package safewrite

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const killVar, dirVar = "SAFEWRITE_KILL_AT", "SAFEWRITE_DIR"

// TestMain also serves as the program that the kill test runs and kills.
func TestMain(m *testing.M) {
	if at := os.Getenv(killVar); at != "" {
		atStep = func(step string) {
			if step == at {
				p, _ := os.FindProcess(os.Getpid())
				_ = p.Kill()
				select {}
			}
		}
		dir := os.Getenv(dirVar)
		w, err := New(dir)
		if err == nil {
			err = w.Lock()
		}
		if err == nil {
			err = w.Write([]File{{Path: filepath.Join(dir, "a.md"), Data: []byte("new")}})
		}
		if err != nil {
			panic(err)
		}
		os.Exit(0)
	}
	home, err := os.MkdirTemp("", "ddx-safewrite-*")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("XDG_DATA_HOME", home)
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

func put(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func write(t *testing.T, dir string, files ...File) (notice string, err error) {
	t.Helper()
	w, err := New(dir)
	require.NoError(t, err)
	var buf bytes.Buffer
	w.Notice = &buf
	require.NoError(t, w.Lock())
	defer w.Close()
	err = w.Write(files)
	return buf.String(), err
}

// backups returns the content of every backup of a file below dir.
func backups(t *testing.T, path string) []string {
	t.Helper()
	real, err := resolve(path)
	require.NoError(t, err)
	found, err := filepath.Glob(filepath.Join(ddxroot.DataDir("backups"), "*", real+"*"))
	require.NoError(t, err)
	var contents []string
	for _, p := range found {
		contents = append(contents, read(t, p))
	}
	return contents
}

func noAsides(t *testing.T, dir string) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(dir, asidePrefix+"*"))
	require.NoError(t, err)
	assert.Empty(t, left)
}

func TestWrite_ReplacesAndBacksUp(t *testing.T) {
	dir := t.TempDir()
	a, b, gone := filepath.Join(dir, "a.md"), filepath.Join(dir, "sub", "b.md"), filepath.Join(dir, "gone.md")
	put(t, a, "mine")
	put(t, gone, "old")
	notice, err := write(t, dir, File{Path: a, Data: []byte("new")}, File{Path: b, Data: []byte("b")}, File{Path: gone, Remove: true})
	require.NoError(t, err)
	assert.Equal(t, "new", read(t, a))
	assert.Equal(t, "b", read(t, b))
	assert.NoFileExists(t, gone)
	assert.Equal(t, []string{"mine"}, backups(t, a))
	assert.Equal(t, []string{"old"}, backups(t, gone))
	assert.Contains(t, notice, "Backed up 2 file(s) to "+ddxroot.DataDir("backups"))
	noAsides(t, dir)

	folder := strings.TrimSpace(strings.SplitN(notice, " to ", 2)[1])
	info, err := os.Stat(folder)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		assert.Equal(t, fs.FileMode(0o700), info.Mode().Perm(), "backups are private")
	}

	put(t, a, "second")
	again, err := write(t, dir, File{Path: a, Data: []byte("new")})
	require.NoError(t, err)
	assert.NotEqual(t, notice, again, "every run gets its own folder")
	assert.ElementsMatch(t, []string{"mine", "second"}, backups(t, a))
}

func TestWrite_SameContentAndMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.md")
	put(t, path, "same")
	before, err := os.Stat(path)
	require.NoError(t, err)
	notice, err := write(t, dir, File{Path: path, Data: []byte("same"), Mode: 0o644})
	require.NoError(t, err)
	after, err := os.Stat(path)
	require.NoError(t, err)
	assert.True(t, os.SameFile(before, after))
	assert.Empty(t, notice)

	if runtime.GOOS == "windows" {
		return
	}
	require.NoError(t, os.Chmod(path, 0o700))
	notice, err = write(t, dir, File{Path: path, Data: []byte("same"), Mode: 0o644})
	require.NoError(t, err)
	assert.Contains(t, notice, "Backed up 1 file")
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm(), "a private file stays private")
}

func TestWrite_Refuses(t *testing.T) {
	outside := t.TempDir()
	put(t, filepath.Join(outside, "a.md"), "outside")
	tests := map[string]struct {
		setup func(t *testing.T, dir string)
		path  string
	}{
		"a link to a file": {func(t *testing.T, dir string) {
			require.NoError(t, os.Symlink(filepath.Join(outside, "a.md"), filepath.Join(dir, "a.md")))
		}, "a.md"},
		"a broken link": {func(t *testing.T, dir string) {
			require.NoError(t, os.Symlink(filepath.Join(outside, "none"), filepath.Join(dir, "a.md")))
		}, "a.md"},
		"a path through a link": {func(t *testing.T, dir string) {
			require.NoError(t, os.Symlink(outside, filepath.Join(dir, "sub")))
		}, "sub/a.md"},
		"a folder for a file": {func(t *testing.T, dir string) { put(t, filepath.Join(dir, "a.md", "child"), "mine") }, "a.md"},
		"a file for a folder": {func(t *testing.T, dir string) { put(t, filepath.Join(dir, "a.md"), "mine") }, "a.md/child"},
		"another repository":  {func(t *testing.T, dir string) { put(t, filepath.Join(dir, "sub", ".git"), "gitdir: x") }, "sub/a.md"},
		"git's own files":     {func(t *testing.T, dir string) { put(t, filepath.Join(dir, ".git", "config"), "mine") }, ".GIT/config"},
		"outside the root":    {func(*testing.T, string) {}, "../a.md"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			tt.setup(t, dir)
			first := filepath.Join(dir, "0.md")
			_, err := write(t, dir, File{Path: first, Data: []byte("new")}, File{Path: filepath.Join(dir, tt.path), Data: []byte("new")})
			require.ErrorContains(t, err, "nothing was changed")
			assert.NoFileExists(t, first, "a refusal comes before any change")
			assert.Equal(t, "outside", read(t, filepath.Join(outside, "a.md")))
		})
	}
}

func TestWrite_RootMayBeALink(t *testing.T) {
	real, parent := t.TempDir(), t.TempDir()
	link := filepath.Join(parent, "project")
	require.NoError(t, os.Symlink(real, link))
	_, err := write(t, link, File{Path: filepath.Join(link, "a.md"), Data: []byte("new")})
	require.NoError(t, err)
	assert.Equal(t, "new", read(t, filepath.Join(real, "a.md")))
}

func TestWrite_LinksReplaceOnlyLinksAndFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink("old-target", path))
	for range 2 {
		_, err := write(t, dir, File{Path: path, Link: "new-target"})
		require.NoError(t, err)
	}
	got, err := os.Readlink(path)
	require.NoError(t, err)
	assert.Equal(t, "new-target", got)
	real, err := resolve(dir)
	require.NoError(t, err)
	saved, err := filepath.Glob(filepath.Join(ddxroot.DataDir("backups"), "*", real, "link"))
	require.NoError(t, err)
	require.Len(t, saved, 1)
	got, err = os.Readlink(saved[0])
	require.NoError(t, err)
	assert.Equal(t, "old-target", got)
}

func TestWrite_CaseOnlyRename(t *testing.T) {
	for _, content := range []string{"old", "new"} {
		dir := t.TempDir()
		old, renamed := filepath.Join(dir, "guide.md"), filepath.Join(dir, "Guide.md")
		put(t, old, content)
		_, err := write(t, dir, File{Path: renamed, Data: []byte("new")}, File{Path: old, Remove: true})
		require.NoError(t, err)
		assert.Equal(t, "new", read(t, renamed))
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Len(t, entries, 1)
		if content == "old" {
			assert.Equal(t, []string{"old"}, append(backups(t, old), backups(t, renamed)...))
		}
	}
}

func TestWrite_KillBetweenSteps(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a kill that leaves no chance to clean up")
	}
	for _, step := range []string{
		"start", "new file written", "old file set aside", "new file in place", "backup checked", "old file deleted",
	} {
		t.Run(step, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "a.md")
			put(t, path, "mine")
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), killVar+"="+step, dirVar+"="+dir)
			var exit *exec.ExitError
			require.ErrorAs(t, cmd.Run(), &exit)
			require.Equal(t, -1, exit.ExitCode(), "the program must have been killed")

			aside, err := filepath.Glob(filepath.Join(dir, asidePrefix+"*", "old-a.md"))
			require.NoError(t, err)
			if _, statErr := os.Stat(path); errors.Is(statErr, fs.ErrNotExist) {
				require.Len(t, aside, 1)
				assert.Equal(t, "mine", read(t, aside[0]))
			} else {
				assert.Contains(t, []string{"mine", "new"}, read(t, path), "never a partial file")
			}

			_, err = write(t, dir, File{Path: path, Data: []byte("new")})
			require.NoError(t, err, "the next run must not be blocked by a lock or leftovers")
			assert.Equal(t, "new", read(t, path))
			assert.Contains(t, backups(t, path), "mine")
			noAsides(t, dir)
		})
	}
}

func TestWrite_EditInTheLastMoment(t *testing.T) {
	t.Cleanup(func() { atStep = func(string) {} })
	run := func(t *testing.T, at string, edit func(path string)) (string, error) {
		dir := t.TempDir()
		path := filepath.Join(dir, "a.md")
		put(t, path, "mine")
		atStep = func(step string) {
			if step == at {
				edit(path)
			}
		}
		_, err := write(t, dir, File{Path: path, Data: []byte("new")})
		atStep = func(string) {}
		return path, err
	}
	t.Run("before the rename it reaches the backup", func(t *testing.T) {
		path, err := run(t, "new file written", func(path string) { put(t, path, "edit") })
		require.NoError(t, err)
		assert.Equal(t, "new", read(t, path))
		assert.Equal(t, []string{"edit"}, backups(t, path))
	})
	t.Run("a file created after the rename is not replaced", func(t *testing.T) {
		path, err := run(t, "old file set aside", func(path string) { put(t, path, "edit") })
		require.ErrorContains(t, err, "the original is in")
		assert.Equal(t, "edit", read(t, path))
		_, err = write(t, filepath.Dir(path), File{Path: path, Data: []byte("new")})
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"mine", "edit"}, backups(t, path))
	})
	t.Run("when the backup fails the original returns and the edit is kept", func(t *testing.T) {
		path, err := run(t, "new file in place", func(path string) {
			put(t, path, "edit")
			old, globErr := filepath.Glob(filepath.Join(filepath.Dir(path), asidePrefix+"*", "old-a.md"))
			require.NoError(t, globErr)
			require.Len(t, old, 1)
			require.NoError(t, os.Remove(old[0])) // stands in for a file that cannot be copied
			require.NoError(t, os.Mkdir(old[0], 0o755))
		})
		require.ErrorContains(t, err, "the backup failed")
		assert.DirExists(t, path)
		kept, err := filepath.Glob(filepath.Join(filepath.Dir(path), asidePrefix+"*", "new-a.md"))
		require.NoError(t, err)
		require.Len(t, kept, 1)
		assert.Equal(t, "edit", read(t, kept[0]))
	})
}

func TestWrite_BackupFolderUnavailable(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	put(t, filepath.Join(data, "ddx", "backups"), "a file in the way")
	dir := t.TempDir()
	path := filepath.Join(dir, "a.md")
	put(t, path, "mine")
	_, err := write(t, dir, File{Path: path, Data: []byte("new")})
	require.ErrorContains(t, err, "nothing was changed")
	assert.Equal(t, "mine", read(t, path))
}

func TestLock_OneRunAtATime(t *testing.T) {
	saved := lockWait
	lockWait = 100 * time.Millisecond
	t.Cleanup(func() { lockWait = saved })
	dir, other := t.TempDir(), t.TempDir()
	open := func(folders ...string) (*Writer, error) {
		w, err := New(folders...)
		require.NoError(t, err)
		return w, w.Lock()
	}
	first, err := open(dir, dir)
	require.NoError(t, err)
	_, err = open(other, dir)
	require.ErrorContains(t, err, "another ddx command")
	free, err := open(other)
	require.NoError(t, err, "a failed Lock must let go of what it had")
	free.Close()
	first.Close()
	again, err := open(other, dir)
	require.NoError(t, err)
	again.Close()

	unlocked, err := New(dir)
	require.NoError(t, err)
	require.Error(t, unlocked.Write([]File{{Path: filepath.Join(dir, "a.md")}}))
}
