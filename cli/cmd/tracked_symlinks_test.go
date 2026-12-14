package cmd

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/stretchr/testify/require"
)

// TestRepoTracksNoDanglingSymlinks guards the release-tarball install path:
// `ddx plugin install ddx` extracts the repository archive for the binary's
// own release tag and fails validation on any tracked symlink whose target is
// absolute or does not resolve inside the repository, because such links exist
// only on the machine that created them. Install artifacts of this kind once
// broke every released install; this test fails when one comes back.
func TestRepoTracksNoDanglingSymlinks(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	gitOutput := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoRoot
		cmd.Env = gitpkg.CleanEnv()
		out, err := cmd.Output()
		require.NoError(t, err, "git %s", strings.Join(args, " "))
		return string(out)
	}

	tracked := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(gitOutput("ls-files")), "\n") {
		if line != "" {
			tracked[line] = true
		}
	}

	var dangling []string
	for _, line := range strings.Split(strings.TrimSpace(gitOutput("ls-files", "-s")), "\n") {
		if line == "" {
			continue
		}
		// Entry format: "<mode> <object> <stage>\t<path>".
		tab := strings.IndexByte(line, '\t')
		require.Greater(t, tab, 0, "malformed ls-files entry: %q", line)
		fields := strings.Fields(line[:tab])
		require.Len(t, fields, 3, "malformed ls-files entry: %q", line)
		if fields[0] != "120000" {
			continue
		}
		path := line[tab+1:]
		// A symlink blob stores its target verbatim, without trailing newline.
		target := gitOutput("cat-file", "blob", fields[1])
		if reason, bad := symlinkTargetIssue(repoRoot, path, target, tracked); bad {
			dangling = append(dangling, path+": "+reason)
		}
	}

	require.Empty(t, dangling,
		"tracked symlinks must have relative targets that resolve inside the repository; remove or fix these so release tarballs stay installable:\n%s",
		strings.Join(dangling, "\n"))
}

// symlinkTargetIssue reports why a tracked symlink cannot ship in a release
// tarball. It never echoes the target itself, which may name a machine-local
// path; the reason is enough to locate the link with git ls-files.
func symlinkTargetIssue(repoRoot, path, target string, tracked map[string]bool) (string, bool) {
	if filepath.IsAbs(target) {
		return "absolute target; exists on only one machine", true
	}
	resolved := filepath.Clean(filepath.Join(repoRoot, filepath.Dir(path), target))
	rel, err := filepath.Rel(repoRoot, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "target escapes the repository", true
	}
	if !trackedPathExists(tracked, rel) {
		return "target does not resolve inside the repository", true
	}
	return "", false
}

// trackedPathExists reports whether rel names a tracked file or a directory
// that contains tracked files.
func trackedPathExists(tracked map[string]bool, rel string) bool {
	if rel == "." || tracked[rel] {
		return true
	}
	prefix := rel + "/"
	for candidate := range tracked {
		if strings.HasPrefix(candidate, prefix) {
			return true
		}
	}
	return false
}
