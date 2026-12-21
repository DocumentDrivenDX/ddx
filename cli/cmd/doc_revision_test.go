package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// initRevisionRepo creates a temporary git repository containing a single
// committed artifact (docs/guide.md with ddx id "guide") and returns its
// path. Commits are made with explicit -c identity flags so the test does
// not depend on host git configuration.
func initRevisionRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeTestFile(t, dir, "docs/guide.md", "---\nddx:\n  id: guide\n---\n# Guide\n")

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q")
	writeTestFile(t, dir, "docs/guide.md", "---\nddx:\n  id: guide\n---\n# Guide v1\n")
	runGit("add", "docs/guide.md")
	runGit("-c", "user.name=test", "-c", "user.email=test@example.com",
		"commit", "-qm", "init")
	writeTestFile(t, dir, "docs/guide.md", "---\nddx:\n  id: guide\n---\n# Guide v2\n")
	runGit("add", "docs/guide.md")
	runGit("-c", "user.name=test", "-c", "user.email=test@example.com",
		"commit", "-qm", "update guide")
	return dir
}

func runDocCmd(t *testing.T, dir string, args ...string) (string, string, error) {
	t.Helper()
	root := NewCommandFactory(dir).NewRootCommand()
	root.SetArgs(args)
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(errOut)
	err := root.Execute()
	return out.String(), errOut.String(), err
}

// assertNoInjectionFiles fails if any file named inj-* appeared in dir,
// which would mean git wrote option-injected output to a chosen path.
func assertNoInjectionFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading injection sink dir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "inj-") {
			t.Errorf("git option injection succeeded: wrote %s", filepath.Join(dir, e.Name()))
		}
	}
}

// TestDocChangedCommand_RejectsOptionValuedSince verifies that a --since
// value beginning with "-" cannot be passed through to git as an option.
func TestDocChangedCommand_RejectsOptionValuedSince(t *testing.T) {
	dir := initRevisionRepo(t)
	sink := t.TempDir()
	inj := filepath.Join(sink, "inj-changed.txt")

	// doc changed runs git relative to the process working directory.
	t.Chdir(dir)

	_, _, err := runDocCmd(t, dir, "doc", "changed", "--since=--output="+inj)
	if err == nil {
		t.Fatal("doc changed must reject a --since value that looks like a git option")
	}
	assertNoInjectionFiles(t, sink)
}

// TestDocHistoryCommand_RejectsOptionValuedSince verifies that a --since
// value beginning with "-" cannot smuggle options into git log.
func TestDocHistoryCommand_RejectsOptionValuedSince(t *testing.T) {
	dir := initRevisionRepo(t)
	sink := t.TempDir()
	inj := filepath.Join(sink, "inj-hist.txt")

	_, _, err := runDocCmd(t, dir, "doc", "history", "guide", "--since=--output="+inj)
	if err == nil {
		t.Fatal("doc history must reject a --since value that looks like a git option")
	}
	assertNoInjectionFiles(t, sink)
}

// TestDocDiffCommand_RejectsOptionValuedRefs verifies that positional refs
// beginning with "-" cannot smuggle options into git diff.
func TestDocDiffCommand_RejectsOptionValuedRefs(t *testing.T) {
	dir := initRevisionRepo(t)
	sink := t.TempDir()

	t.Run("after double dash", func(t *testing.T) {
		inj := filepath.Join(sink, "inj-diff.txt")
		_, _, err := runDocCmd(t, dir, "doc", "diff", "guide", "HEAD", "--", "--output="+inj)
		if err == nil {
			t.Fatal("doc diff must reject a ref that looks like a git option")
		}
		assertNoInjectionFiles(t, sink)
	})

	t.Run("ext-diff ref", func(t *testing.T) {
		_, _, err := runDocCmd(t, dir, "doc", "diff", "guide", "--", "--ext-diff")
		if err == nil {
			t.Fatal("doc diff must reject a ref that looks like a git option")
		}
		assertNoInjectionFiles(t, sink)
	})
}

// TestDocRevisionCommands_LegitimateRefsStillWork guards the happy path:
// normal revisions and refs must keep working unchanged.
func TestDocRevisionCommands_LegitimateRefsStillWork(t *testing.T) {
	dir := initRevisionRepo(t)

	t.Run("history default", func(t *testing.T) {
		out, _, err := runDocCmd(t, dir, "doc", "history", "guide")
		if err != nil {
			t.Fatalf("doc history failed: %v", err)
		}
		if !strings.Contains(out, "update guide") || !strings.Contains(out, "init") {
			t.Errorf("expected both commits in history, got %q", out)
		}
	})

	t.Run("history since ref", func(t *testing.T) {
		out, _, err := runDocCmd(t, dir, "doc", "history", "guide", "--since", "HEAD~1")
		if err != nil {
			t.Fatalf("doc history --since failed: %v", err)
		}
		if !strings.Contains(out, "update guide") || strings.Contains(out, " init") {
			t.Errorf("expected only HEAD in history, got %q", out)
		}
	})

	t.Run("diff against ref", func(t *testing.T) {
		out, _, err := runDocCmd(t, dir, "doc", "diff", "guide", "HEAD~1")
		if err != nil {
			t.Fatalf("doc diff failed: %v", err)
		}
		if !strings.Contains(out, "Guide v2") {
			t.Errorf("expected diff content, got %q", out)
		}
	})

	t.Run("changed since ref", func(t *testing.T) {
		t.Chdir(dir)
		out, _, err := runDocCmd(t, dir, "doc", "changed", "--since", "HEAD~1")
		if err != nil {
			t.Fatalf("doc changed failed: %v", err)
		}
		if !strings.Contains(out, "guide") {
			t.Errorf("expected changed artifact listed, got %q", out)
		}
	})
}
