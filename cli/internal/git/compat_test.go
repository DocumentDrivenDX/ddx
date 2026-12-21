package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// userConfig replaces the user's global git config for the test.
func userConfig(t *testing.T, content string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(
		"[user]\n\tname = t\n\temail = t@t.test\n[commit]\n\tgpgsign = false\n"+content), 0o600))
}

func plainGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, CleanEnv()
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v:\n%s", args, out)
}

// commitFile writes content to name in dir and commits it.
func commitFile(t *testing.T, dir, name, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	plainGit(t, dir, "add", name)
	plainGit(t, dir, "commit", "-q", "-m", "c")
}

func porcelain(t *testing.T, dir string) string {
	t.Helper()
	out, err := Command(context.Background(), dir, "status", "--porcelain").Output()
	require.NoError(t, err)
	return string(out)
}

// effective returns the value of key as a hardened status in dir sees it.
func effective(t *testing.T, dir, key string) string {
	t.Helper()
	cmd := exec.Command("git", "config", "--get", key)
	cmd.Dir, cmd.Env = dir, Command(context.Background(), dir, "status").Env
	out, err := cmd.Output()
	require.NoError(t, err)
	return string(out)
}

// A filter from the user's config, here behind a conditional include, keeps
// working when the checkout redefines it, and only in the repository it
// applies to.
func TestCommandKeepsUserFilters(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	included := filepath.Join(root, "filters")
	require.NoError(t, os.WriteFile(included,
		[]byte("[filter \"g\"]\n\tclean = tr a b\n\trequired\n"), 0o600))
	matching := filepath.Join(root, "matching")
	userConfig(t, "[includeIf \"gitdir:"+matching+"/\"]\n\tpath = "+included+"\n")

	for _, repo := range []string{matching, filepath.Join(root, "other")} {
		plainGit(t, root, "init", "-q", repo)
		require.NoError(t, os.WriteFile(filepath.Join(repo, ".git", "info", "attributes"), []byte("*.txt filter=g\n"), 0o600))
		commitFile(t, repo, "f.txt", "aaa\n")
		plainGit(t, repo, "config", "filter.g.clean", "false")
		plainGit(t, repo, "config", "filter.g.required", "false")
		require.NoError(t, os.WriteFile(filepath.Join(repo, "f.txt"), []byte("aaa\n"), 0o600))
	}
	require.Empty(t, porcelain(t, matching), "the user's filter still applies")
	// Staged as "bbb"; without the filter the same file reads as changed.
	other := filepath.Join(root, "other")
	require.Equal(t, "true\n", effective(t, matching, "filter.g.required"))
	require.Equal(t, "\n", effective(t, other, "filter.g.clean"), "the include does not apply here")
}

// Documented difference: a filter only the checkout defines is not applied.
func TestCommandSkipsCheckoutOnlyFilter(t *testing.T) {
	userConfig(t, "")
	repo := t.TempDir()
	plainGit(t, repo, "init", "-q")
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".git", "info", "attributes"), []byte("*.txt filter=own\n"), 0o600))
	plainGit(t, repo, "config", "filter.own.clean", "tr a b")
	commitFile(t, repo, "f.txt", "aaa\n")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "f.txt"), []byte("aaa\n"), 0o600))
	require.Equal(t, " M f.txt\n", porcelain(t, repo))
}

func TestSubmodulesDirty(t *testing.T) {
	userConfig(t, "[protocol \"file\"]\n\tallow = always\n")
	root := t.TempDir()
	inner, middle, outer := filepath.Join(root, "inner"), filepath.Join(root, "middle"), filepath.Join(root, "outer")
	for _, repo := range []string{inner, middle, outer} {
		plainGit(t, root, "init", "-q", repo)
		commitFile(t, repo, "f.txt", "x\n")
	}
	plainGit(t, middle, "submodule", "add", "-q", inner, "inner")
	plainGit(t, middle, "commit", "-q", "-m", "s")
	plainGit(t, outer, "submodule", "add", "-q", middle, "docs/middle")
	plainGit(t, outer, "commit", "-q", "-m", "s")
	plainGit(t, outer, "submodule", "update", "-q", "--init", "--recursive")

	dirty, err := SubmodulesDirty(context.Background(), outer)
	require.NoError(t, err)
	require.False(t, dirty)

	require.NoError(t, os.WriteFile(filepath.Join(outer, "docs", "middle", "inner", "f.txt"), []byte("changed\n"), 0o600))
	for spec, want := range map[string]bool{"docs": true, "f.txt": false} {
		dirty, err = SubmodulesDirty(context.Background(), outer, spec)
		require.NoError(t, err)
		require.Equal(t, want, dirty, spec)
	}
}

func TestExplainMissingObject(t *testing.T) {
	userConfig(t, "[protocol \"file\"]\n\tallow = always\n")
	root := t.TempDir()
	source, clone := filepath.Join(root, "source"), filepath.Join(root, "clone")
	plainGit(t, root, "init", "-q", source)
	commitFile(t, source, "f.txt", "one\n")
	commitFile(t, source, "f.txt", "two\n")
	plainGit(t, source, "config", "uploadpack.allowFilter", "true")
	plainGit(t, root, "clone", "-q", "--filter=blob:none", "file://"+source, clone)

	_, err := Command(context.Background(), clone, "diff", "HEAD~1", "HEAD").Output()
	require.Error(t, err)
	require.ErrorContains(t, Explain(err), "make a full clone from a remote you trust")

	// An ordinary mistake is not reported as a missing object.
	_, err = Command(context.Background(), source, "diff", strings.Repeat("1", 40)).Output()
	require.Error(t, err)
	require.Equal(t, err, Explain(err))
}

// With git-lfs extensions configured by the checkout, the user's diff helpers
// are off too: one of them may run git-lfs.
func TestCommandSkipsDiffHelpersForLFSExtensions(t *testing.T) {
	outside := t.TempDir()
	marker, helper := filepath.Join(outside, "ran"), filepath.Join(outside, "helper.sh")
	require.NoError(t, os.WriteFile(helper, []byte("#!/bin/sh\necho ran >> '"+marker+"'\n"), 0o755))
	for _, config := range []string{"[diff]\n\texternal = " + helper, "[diff \"u\"]\n\ttextconv = " + helper} {
		userConfig(t, config+"\n")
		repo := t.TempDir()
		plainGit(t, repo, "init", "-q")
		require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git", "info"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(repo, ".git", "info", "attributes"), []byte("*.txt diff=u\n"), 0o600))
		commitFile(t, repo, "f.txt", "one\n")
		require.NoError(t, os.WriteFile(filepath.Join(repo, "f.txt"), []byte("two\n"), 0o600))
		diff := func() {
			_, err := Command(context.Background(), repo, "diff").Output()
			require.NoError(t, err)
		}

		diff()
		require.FileExists(t, marker, "the user's helper applies to an ordinary checkout")
		require.NoError(t, os.Remove(marker))
		plainGit(t, repo, "config", "lfs.extension.x.clean", "x")
		diff()
		require.NoFileExists(t, marker)
	}
}

// Settings with fixed names are overridden even when they appear after the
// config has been read.
func TestCommandCoversFixedNamesSetAfterDiscovery(t *testing.T) {
	userConfig(t, "")
	outside := t.TempDir()
	marker, program := filepath.Join(outside, "ran"), filepath.Join(outside, "program.sh")
	require.NoError(t, os.WriteFile(program, []byte("#!/bin/sh\necho ran >> '"+marker+"'\nexit 1\n"), 0o755))
	repo := t.TempDir()
	plainGit(t, repo, "init", "-q")
	commitFile(t, repo, "f.txt", "one\n")

	cmd := Command(context.Background(), repo, "status", "--porcelain")
	plainGit(t, repo, "config", "core.fsmonitor", program)
	_, err := cmd.Output()
	require.NoError(t, err)
	require.NoFileExists(t, marker)

	plainGit(t, repo, "status", "--porcelain")
	require.FileExists(t, marker, "fixture does not trigger the program")
}

// fakeGit puts a shell script named git first on PATH.
func fakeGit(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\n"+script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestCommandRefusesOldGit(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	fakeGit(t, "case \"$1\" in version) echo 'git version 2.35.1';; status) touch '"+ran+"';; esac\n")

	err := Command(context.Background(), t.TempDir(), "status").Run()
	require.ErrorIs(t, err, ErrUnsupportedGit)
	require.NoFileExists(t, ran)
}

func TestCommandRefusesUnreadableConfig(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	fakeGit(t, "case \"$1\" in version) echo 'git version 2.56.1';; config) echo broken >&2; exit 128;; status) touch '"+ran+"';; esac\n")

	err := Command(context.Background(), t.TempDir(), "status").Run()
	require.ErrorContains(t, err, "reading git config")
	require.NoFileExists(t, ran)
}

// With git-lfs extensions configured by the checkout, no filter command
// survives, including one restored because the checkout redefines it.
func TestOverridesRemoveFiltersForLFSExtensions(t *testing.T) {
	listing := "global\x00filter.lfs.clean\ngit-lfs clean\x00" +
		"local\x00filter.lfs.clean\ncat\x00" +
		"local\x00lfs.extension.x.clean\nprogram\x00"
	for range 50 { // map order must not matter
		entries, _ := overridesFor(listing)
		require.Contains(t, entries, configEntry{"filter.lfs.clean", ""})
		require.NotContains(t, entries, configEntry{"filter.lfs.clean", "git-lfs clean"})
	}
}
