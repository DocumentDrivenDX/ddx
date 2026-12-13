package testutils

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
