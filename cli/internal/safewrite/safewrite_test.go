package safewrite

import (
	"bytes"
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
	_ = os.Setenv("HOME", home)
	_ = os.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

func put(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func text(t *testing.T, path string) string {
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
		contents = append(contents, text(t, p))
	}
	return contents
}

// leftovers returns the temporary files that are still in dir.
func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(dir, ".ddx-new-*"))
	require.NoError(t, err)
	return left
}

func TestWrite_ReplacesAndBacksUp(t *testing.T) {
	dir := t.TempDir()
	a, b, gone := filepath.Join(dir, "a.md"), filepath.Join(dir, "sub", "b.md"), filepath.Join(dir, "gone.md")
	put(t, a, "mine")
	put(t, gone, "old")
	notice, err := write(t, dir, File{Path: a, Data: []byte("new")}, File{Path: b, Data: []byte("b")}, File{Path: gone, Remove: true})
	require.NoError(t, err)
	assert.Equal(t, "new", text(t, a))
	assert.Equal(t, "b", text(t, b))
	assert.NoFileExists(t, gone)
	assert.Equal(t, []string{"mine"}, backups(t, a))
	assert.Equal(t, []string{"old"}, backups(t, gone))
	assert.Contains(t, notice, "Old files are backed up in "+ddxroot.DataDir("backups"))
	assert.Contains(t, notice, "until you delete them")
	assert.Empty(t, leftovers(t, dir))

	folder := strings.SplitN(strings.SplitN(notice, " in ", 2)[1], "\n", 2)[0]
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
	assert.Contains(t, notice, "Old files are backed up")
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
			assert.Equal(t, "outside", text(t, filepath.Join(outside, "a.md")))
		})
	}
}

func TestWrite_RootMayBeALink(t *testing.T) {
	real, parent := t.TempDir(), t.TempDir()
	link := filepath.Join(parent, "project")
	require.NoError(t, os.Symlink(real, link))
	_, err := write(t, link, File{Path: filepath.Join(link, "a.md"), Data: []byte("new")})
	require.NoError(t, err)
	assert.Equal(t, "new", text(t, filepath.Join(real, "a.md")))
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
		assert.Equal(t, "new", text(t, renamed))
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Len(t, entries, 1)
		if content == "old" {
			assert.Equal(t, []string{"old"}, append(backups(t, old), backups(t, renamed)...))
		}
	}
}

func TestWrite_RefusesRoots(t *testing.T) {
	base, err := resolve(t.TempDir())
	require.NoError(t, err)
	other := filepath.Join(base, "other")
	put(t, filepath.Join(other, ".git", "config"), "git's")
	put(t, filepath.Join(other, "skills", "config"), "theirs")
	put(t, filepath.Join(other, "config"), "top")
	plain := filepath.Join(base, "plain")
	require.NoError(t, os.Mkdir(plain, 0o755))
	tests := []struct {
		name, to string
		project  bool // given by the user, not derived by ddx
		want     string
	}{
		{"into .git", filepath.Join(other, ".git"), false, "belongs to git"},
		{"project into .git", filepath.Join(other, ".git"), true, "belongs to git"},
		{"into another checkout", filepath.Join(other, "skills"), false, "into another checkout"},
		{"to the top of a checkout", other, false, "into another checkout"},
		{"to a missing folder", filepath.Join(base, "none"), false, "no such file"},
		{"to a plain folder", plain, false, ""},
		{"project to the top of a checkout", other, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			link := filepath.Join(home, ".agents", "skills")
			require.NoError(t, os.Mkdir(filepath.Dir(link), 0o755))
			require.NoError(t, os.Symlink(tt.to, link))
			w, err := New("", link)
			if tt.project {
				w, err = New(link)
			}
			if err == nil {
				require.NoError(t, w.Lock())
				defer w.Close()
				err = w.Write([]File{{Path: filepath.Join(link, "config"), Data: []byte("new")}})
			}
			if tt.want == "" {
				require.NoError(t, err)
				assert.Equal(t, "new", text(t, filepath.Join(tt.to, "config")))
				return
			}
			require.ErrorContains(t, err, tt.want)
			assert.Equal(t, "git's", text(t, filepath.Join(other, ".git", "config")))
			assert.Equal(t, "theirs", text(t, filepath.Join(other, "skills", "config")))
			assert.Equal(t, "top", text(t, filepath.Join(other, "config")))
		})
	}
}

func TestLock_RefusesALink(t *testing.T) {
	for _, exists := range []bool{false, true} {
		t.Setenv("HOME", t.TempDir())
		path, err := LockFile()
		require.NoError(t, err)
		target := filepath.Join(t.TempDir(), ".git", "target")
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o755))
		if exists {
			put(t, target, "git's")
		}
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.Symlink(target, path))
		w, err := New(t.TempDir())
		require.NoError(t, err)
		require.ErrorContains(t, w.Lock(), "not a regular file")
		require.ErrorContains(t, w.Preview(nil), "not a regular file")
		if exists {
			assert.Equal(t, "git's", text(t, target))
		} else {
			assert.NoFileExists(t, target)
		}
	}
}

// TestResolve_PathAppearsMeanwhile lets another run create the path between the
// two looks at it.
func TestResolve_PathAppearsMeanwhile(t *testing.T) {
	t.Cleanup(func() { atStep = func(string) {} })
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	path := filepath.Join(dir, "lock")
	atStep = func(string) { put(t, path, "") }
	real, err := resolve(path)
	require.NoError(t, err)
	assert.Equal(t, path, real)

	link, looks := filepath.Join(dir, "link"), 0
	atStep = func(string) {
		looks++
		_ = os.Symlink(filepath.Join(dir, "nothing"), link)
	}
	_, err = resolve(link)
	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.Equal(t, 1, looks, "a link to nothing is refused at once")
}

func TestLock_RefusesItsFoldersInTheWrongPlace(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(project, "a.md")
	put(t, path, "mine")
	for _, place := range []string{filepath.Join(project, ".git"), filepath.Join(project, "data"), filepath.Join(t.TempDir(), ".git")} {
		for _, name := range []string{"XDG_DATA_HOME", "HOME"} {
			t.Run(name+" "+filepath.Base(place), func(t *testing.T) {
				t.Setenv(name, place)
				w, err := New(project)
				require.NoError(t, err)
				require.ErrorContains(t, w.Lock(), "refusing to use")
				require.Error(t, w.Write([]File{{Path: path, Data: []byte("new")}}))
				assert.Equal(t, "mine", text(t, path))
				assert.NoDirExists(t, place)
			})
		}
	}
}

func TestWrite_KillBetweenSteps(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a kill that leaves no chance to clean up")
	}
	for _, step := range []string{"backup written", "backup checked", "new file written", "new file in place"} {
		t.Run(step, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "a.md")
			put(t, path, "mine")
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), killVar+"="+step, dirVar+"="+dir)
			var exit *exec.ExitError
			require.ErrorAs(t, cmd.Run(), &exit)
			require.Equal(t, -1, exit.ExitCode(), "the program must have been killed")

			want, saved := "mine", []string{"mine"}
			if step == "new file in place" {
				want = "new"
			}
			if step == "backup written" {
				saved = nil
			}
			assert.Equal(t, want, text(t, path), "never missing, never partial")
			assert.Equal(t, saved, backups(t, path), "an unchecked copy has no final name")

			_, err := write(t, dir, File{Path: path, Data: []byte("new")})
			require.NoError(t, err, "the next run must not be blocked by a lock or leftovers")
			assert.Equal(t, "new", text(t, path))
			assert.Contains(t, backups(t, path), "mine")
		})
	}
}

func TestWrite_NeverTouchesFilesThatLookLikeItsOwn(t *testing.T) {
	dir := t.TempDir()
	path, lookalike := filepath.Join(dir, "a.md"), filepath.Join(dir, ".ddx-new-personal")
	put(t, path, "old")
	put(t, lookalike, "personal")
	_, err := write(t, dir, File{Path: path, Data: []byte("new")})
	require.NoError(t, err)
	assert.Equal(t, "personal", text(t, lookalike))
}

func TestWrite_ChangedTargetIsLeftAlone(t *testing.T) {
	t.Cleanup(func() { atStep = func(string) {} })
	tests := map[string]struct {
		at   string
		old  bool
		file File
	}{
		"replaced": {"new file written", true, File{Data: []byte("new")}},
		"removed":  {"backup checked", true, File{Remove: true}},
		"new":      {"new file written", false, File{Data: []byte("new")}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "a.md")
			if tt.old {
				put(t, path, "mine")
			}
			atStep = func(step string) {
				if step == tt.at {
					put(t, path, "edit")
				}
			}
			tt.file.Path = path
			notice, err := write(t, dir, tt.file)
			require.Error(t, err)
			assert.Equal(t, "edit", text(t, path))
			assert.Empty(t, leftovers(t, dir))
			if tt.old {
				require.ErrorContains(t, err, "it changed while ddx was working")
				assert.Equal(t, []string{"mine"}, backups(t, path))
				assert.Contains(t, notice, "Old files are backed up in", "also when the command fails")
			}
		})
	}
}

func TestWrite_FailedBackup(t *testing.T) {
	t.Cleanup(func() { atStep = func(string) {} })
	t.Run("no folder", func(t *testing.T) {
		data := t.TempDir()
		t.Setenv("XDG_DATA_HOME", data)
		put(t, filepath.Join(data, "ddx", "backups"), "a file in the way")
		dir := t.TempDir()
		path := filepath.Join(dir, "a.md")
		put(t, path, "mine")
		_, err := write(t, dir, File{Path: path, Data: []byte("new")})
		require.ErrorContains(t, err, "the file was left alone")
		assert.Equal(t, "mine", text(t, path))
	})
	t.Run("a bad copy gets no final name", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "a.md")
		put(t, path, "mine")
		real, err := resolve(dir)
		require.NoError(t, err)
		atStep = func(step string) {
			if step == "backup written" {
				copies, err := filepath.Glob(filepath.Join(ddxroot.DataDir("backups"), "*", real, "partial-*"))
				require.NoError(t, err)
				require.Len(t, copies, 1)
				require.NoError(t, os.Truncate(copies[0], 2))
			}
		}
		notice, err := write(t, dir, File{Path: path, Data: []byte("new")})
		require.ErrorContains(t, err, "the copy does not match")
		assert.Empty(t, notice)
		assert.Equal(t, "mine", text(t, path))
		left, err := filepath.Glob(filepath.Join(ddxroot.DataDir("backups"), "*", real, "*"))
		require.NoError(t, err)
		assert.Empty(t, left)
	})
}

func TestLock_OneRunAtATime(t *testing.T) {
	saved := lockWait
	lockWait = 100 * time.Millisecond
	t.Cleanup(func() { lockWait = saved })
	open := func(folder string) (*Writer, error) {
		w, err := New(folder)
		require.NoError(t, err)
		return w, w.Lock()
	}
	first, err := open(t.TempDir())
	require.NoError(t, err)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	_, err = open(t.TempDir())
	require.ErrorContains(t, err, "another ddx command", "one lock for every folder, whatever XDG_DATA_HOME says")
	first.Close()
	again, err := open(t.TempDir())
	require.NoError(t, err)
	again.Close()
	require.Error(t, again.Write(nil), "Write needs the lock")
}
