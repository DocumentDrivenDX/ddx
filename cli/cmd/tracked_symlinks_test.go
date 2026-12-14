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
// empty, absolute, or escapes the repository, or whose link does not resolve
// at all (missing target, self-link, or cycle), because such links exist only
// on the machine that created them. Install artifacts of this kind once broke
// every released install; this test fails when one comes back. Source trees
// without git metadata have nothing to enumerate, so the test skips.
func TestRepoTracksNoDanglingSymlinks(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	runGit := func(args ...string) ([]byte, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoRoot
		cmd.Env = gitpkg.CleanEnv()
		return cmd.Output()
	}

	listing, err := runGit("ls-files", "-s", "-z")
	if err != nil {
		t.Skip("source tree has no git metadata; nothing to inspect")
	}

	var bad []string
	// NUL-separated entries of "<mode> <object> <stage>\t<path>".
	for _, entry := range strings.Split(string(listing), "\x00") {
		tab := strings.IndexByte(entry, '\t')
		if tab < 0 {
			continue
		}
		fields := strings.Fields(entry[:tab])
		if len(fields) == 0 || fields[0] != "120000" {
			continue
		}
		path := entry[tab+1:]
		blob, err := runGit("cat-file", "blob", fields[1])
		require.NoError(t, err, "read symlink blob tracked at %s", path)
		// A symlink blob stores its target verbatim, without trailing newline.
		target := string(blob)

		var reason string
		switch {
		case target == "":
			reason = "empty target"
		case filepath.IsAbs(target):
			reason = "absolute target; exists on only one machine"
		default:
			resolved := filepath.Clean(filepath.Join(repoRoot, filepath.Dir(path), target))
			rel, relErr := filepath.Rel(repoRoot, resolved)
			if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				reason = "target escapes the repository"
			} else if _, evalErr := filepath.EvalSymlinks(filepath.Join(repoRoot, path)); evalErr != nil {
				reason = "link does not resolve (missing target, self-link, or cycle)"
			}
		}
		// The reason is enough to locate the link with git ls-files; never
		// echo the target itself, which may name a machine-local path.
		if reason != "" {
			bad = append(bad, path+": "+reason)
		}
	}

	require.Empty(t, bad,
		"tracked symlinks must have relative targets that stay inside the repository and resolve on a fresh checkout; remove or fix these so release tarballs stay installable:\n%s",
		strings.Join(bad, "\n"))
}
