package ddxroot

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/stretchr/testify/require"
)

func TestGlobalDir_HonorsXDGDataHome(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)

	got := GlobalDir()
	want := filepath.Join(xdg, "ddx", "global")
	if got != want {
		t.Fatalf("GlobalDir() = %q, want %q", got, want)
	}
}

func TestDDxRoot_InitializedInTreeUsesProjectDDx(t *testing.T) {
	projectRoot := t.TempDir()
	inTree := filepath.Join(projectRoot, ".ddx")
	if err := os.MkdirAll(inTree, 0o755); err != nil {
		t.Fatalf("mkdir .ddx: %v", err)
	}
	if err := os.WriteFile(filepath.Join(inTree, "config.yaml"), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatalf("write .ddx/config.yaml: %v", err)
	}

	got := Location(context.Background(), projectRoot)
	if got != inTree {
		t.Fatalf("Location() = %q, want %q", got, inTree)
	}
}

func TestDDxRoot_BareInTreeUsesProjectDDx(t *testing.T) {
	projectRoot := filepath.Join(t.TempDir(), "demo-project")
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatalf("mkdir project root: %v", err)
	}
	inTree := filepath.Join(projectRoot, ".ddx")
	if err := os.MkdirAll(inTree, 0o755); err != nil {
		t.Fatalf("mkdir bare .ddx: %v", err)
	}
	initGitRepo(t, projectRoot)

	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)

	got := Location(context.Background(), projectRoot)
	if got != inTree {
		t.Fatalf("Location() = %q, want %q", got, inTree)
	}
}

// A git remote URL must never be able to steer state outside
// ${XDG_DATA_HOME}/ddx/projects. Remote paths containing traversal or
// non-segment-safe components fall back to the local identity, and even a
// hand-crafted identity cannot resolve outside the projects root.
func TestDDxRoot_RemoteCannotEscapeProjectsRoot(t *testing.T) {
	projectRoot := t.TempDir()
	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)
	projectsRoot := filepath.Join(xdg, "ddx", "projects")

	initGitRepo(t, projectRoot)
	runGit(t, projectRoot, "remote", "add", "origin",
		"https://example.com/../../../../escaped-outside-projects")

	got := Location(context.Background(), projectRoot)

	rel, err := filepath.Rel(projectsRoot, got)
	require.NoError(t, err)
	require.NotEqual(t, "..", rel)
	require.False(t, strings.HasPrefix(rel, ".."+string(filepath.Separator)),
		"Location() = %q escapes projects root %q", got, projectsRoot)
}

func TestDDxRoot_RemoteURLParsingRejectsUnsafeSegments(t *testing.T) {
	projectRoot := t.TempDir()

	unsafeRemotes := []string{
		"https://example.com/../../../escape",
		"https://example.com/team/../../escape",
		"git@example.com:../../../escape.git",
		"git@github.com:org/./repo.git",
		"https://example.com/",
		"https://./repo",
	}
	for _, remote := range unsafeRemotes {
		got := projectIdentityFromRemote(projectRoot, remote)
		require.Equal(t, expectedLocalIdentity(projectRoot), got,
			"remote %q must fall back to the local identity, got %q", remote, got)
		rel, err := filepath.Rel("local", got)
		require.NoError(t, err)
		require.NotEqual(t, "..", rel)
	}

	// Legitimate remotes keep their conventional identity.
	require.Equal(t, filepath.Join("github.com", "easel", "ddx"),
		projectIdentityFromRemote(projectRoot, "https://github.com/easel/ddx.git"))
	require.Equal(t, filepath.Join("github.com", "easel", "ddx"),
		projectIdentityFromRemote(projectRoot, "git@github.com:easel/ddx.git"))
}

func TestDDxRoot_ConventionModeDoesNotCreateState(t *testing.T) {
	projectRoot := t.TempDir()
	initGitRepo(t, projectRoot)
	runGit(t, projectRoot, "remote", "add", "origin", "git@github.com:easel/ddx.git")

	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)

	got := Location(context.Background(), projectRoot)
	want := filepath.Join(xdg, "ddx", "projects", "github.com", "easel", "ddx")
	if got != want {
		t.Fatalf("Location() = %q, want %q", got, want)
	}
	require.NoDirExists(t, want)
	_, exists := ExistingPath(context.Background(), projectRoot)
	require.False(t, exists)
}

func TestExistingPath_BareInTreeUsesProjectDDx(t *testing.T) {
	projectRoot := filepath.Join(t.TempDir(), "demo-project")
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatalf("mkdir project root: %v", err)
	}
	inTree := filepath.Join(projectRoot, ".ddx")
	if err := os.MkdirAll(inTree, 0o755); err != nil {
		t.Fatalf("mkdir bare .ddx: %v", err)
	}
	initGitRepo(t, projectRoot)

	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)

	conventionRoot := filepath.Join(xdg, "ddx", "projects", expectedLocalIdentity(projectRoot))
	if err := os.MkdirAll(conventionRoot, 0o755); err != nil {
		t.Fatalf("mkdir xdg root: %v", err)
	}

	got, ok := ExistingPath(context.Background(), projectRoot)
	if !ok {
		t.Fatal("ExistingPath() = false, want true")
	}
	if got != inTree {
		t.Fatalf("ExistingPath() = %q, want %q", got, inTree)
	}
}

func TestDDxRoot_ConventionMode_LocalFallback(t *testing.T) {
	projectRoot := filepath.Join(t.TempDir(), "demo-project")
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatalf("mkdir project root: %v", err)
	}
	initGitRepo(t, projectRoot)

	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)

	got := Location(context.Background(), projectRoot)
	want := filepath.Join(xdg, "ddx", "projects", expectedLocalIdentity(projectRoot))
	if got != want {
		t.Fatalf("Location() = %q, want %q", got, want)
	}
}

func TestDDxRoot_LocationFindsNewInTreeDirectory(t *testing.T) {
	projectRoot := filepath.Join(t.TempDir(), "demo-project")
	require.NoError(t, os.MkdirAll(projectRoot, 0o755))
	initGitRepo(t, projectRoot)

	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)

	conventionRoot := Location(context.Background(), projectRoot)
	require.True(t, strings.HasPrefix(conventionRoot, xdg))

	inTree := InTree(projectRoot)
	require.NoError(t, os.MkdirAll(inTree, 0o755))

	got := Location(context.Background(), projectRoot)
	require.Equal(t, inTree, got, "an in-tree .ddx/ created mid-process must take effect immediately")
}

func TestDDxRoot_URLParsing(t *testing.T) {
	projectRoot := filepath.Join(t.TempDir(), "demo-project")
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatalf("mkdir project root: %v", err)
	}

	tests := []struct {
		name      string
		remoteURL string
		want      string
	}{
		{
			name:      "https github",
			remoteURL: "https://github.com/easel/ddx.git",
			want:      filepath.Join("github.com", "easel", "ddx"),
		},
		{
			name:      "ssh github",
			remoteURL: "git@github.com:easel/ddx.git",
			want:      filepath.Join("github.com", "easel", "ddx"),
		},
		{
			name:      "custom host",
			remoteURL: "https://gitlab.example.com/team/repo",
			want:      filepath.Join("gitlab.example.com", "team", "repo"),
		},
		{
			name:      "missing remote",
			remoteURL: "",
			want:      expectedLocalIdentity(projectRoot),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := projectIdentityFromRemote(projectRoot, tt.remoteURL)
			if got != tt.want {
				t.Fatalf("projectIdentityFromRemote(%q) = %q, want %q", tt.remoteURL, got, tt.want)
			}
		})
	}
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	runGit(t, dir, "init")
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := gitpkg.Command(context.Background(), dir, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}

func expectedLocalIdentity(projectRoot string) string {
	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		absRoot = filepath.Clean(projectRoot)
	}
	// Mirror localProjectIdentity's own symlink resolution (added so its
	// hash converges with internal/workerstatus's canonicalPath) or this
	// helper's expectation silently drifts from what production computes.
	if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = resolved
	}
	sum := sha1.Sum([]byte(absRoot))
	return filepath.Join("local", filepath.Base(absRoot)+"-"+hex.EncodeToString(sum[:])[:8])
}
