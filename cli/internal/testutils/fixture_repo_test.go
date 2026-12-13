package testutils

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/config"
	"github.com/DocumentDrivenDX/ddx/internal/git"
)

func TestNewFixtureRepoKeepsGitConfigInFixture(t *testing.T) {
	outer := t.TempDir()
	if out, err := git.Command(t.Context(), outer, "init", "--quiet", "--template=").CombinedOutput(); err != nil {
		t.Fatalf("init outer repo: %v\n%s", err, out)
	}
	outerGitDir := filepath.Join(outer, ".git")
	configPath := filepath.Join(outerGitDir, "config")
	before, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	// The minimal profile checks that DDX_BIN exists without running it.
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DDX_BIN", binary)
	t.Setenv("GIT_DIR", outerGitDir)
	t.Setenv("GIT_WORK_TREE", outer)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(outerGitDir, "index"))

	fixture := NewFixtureRepo(t, "minimal")
	out, err := git.Command(t.Context(), fixture, "config", "--local", "--get", "commit.gpgsign").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "false" {
		t.Fatalf("fixture commit.gpgsign: want false, got %q (%v)", out, err)
	}
	after, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("fixture setup changed the outer Git config")
	}
}

// TestFixtureBinaryScratchEscapesTestScopedRoots pins the invariant that
// replaced the old "uses configured execution root" contract. Binaries built
// behind a sync.Once outlive the test that happens to build them first, so the
// scratch dir must not sit under a caller's DDX_EXEC_WT_DIR — that env var is
// routinely pointed at a t.TempDir() which Go removes at that test's cleanup.
func TestFixtureBinaryScratchEscapesTestScopedRoots(t *testing.T) {
	testScopedRoot := filepath.Join(t.TempDir(), "scratch", "ddx-exec-wt")
	t.Setenv(config.ExecutionWorktreeRootEnv, testScopedRoot)

	patterns := []string{
		"ddx-fixture-bin-*",
		"ddx-fizeau-testseam-bin-*",
	}
	for _, pattern := range patterns {
		t.Run(strings.TrimSuffix(pattern, "-*"), func(t *testing.T) {
			dir, err := fixtureBinaryScratchDir(pattern)
			if err != nil {
				t.Fatalf("fixtureBinaryScratchDir(%q): %v", pattern, err)
			}
			if strings.HasPrefix(dir, filepath.Dir(testScopedRoot)) {
				t.Fatalf("scratch dir %q must not live under test-scoped root %q", dir, filepath.Dir(testScopedRoot))
			}
			if !strings.HasPrefix(filepath.Base(dir), strings.TrimSuffix(pattern, "*")) {
				t.Fatalf("scratch base = %q, want pattern %q", filepath.Base(dir), pattern)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
		})
	}
}
