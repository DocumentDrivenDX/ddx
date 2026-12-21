package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Each case configures a checkout to run a marker program, shows that plain
// git runs it, then asserts that Command does not.
func TestCommandIgnoresCheckoutPrograms(t *testing.T) {
	git := func(t *testing.T, dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{
			"-c", "user.email=t@t.test", "-c", "user.name=t",
			"-c", "commit.gpgsign=false", "-c", "protocol.file.allow=always",
		}, args...)...)
		cmd.Dir, cmd.Env = dir, CleanEnv()
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v:\n%s", args, out)
	}
	write := func(t *testing.T, path, content string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o755))
	}
	newRepo := func(t *testing.T, dir string) string {
		t.Helper()
		git(t, "", "init", "-q", dir)
		write(t, filepath.Join(dir, "a.txt"), "one\n")
		git(t, dir, "add", "a.txt")
		git(t, dir, "commit", "-q", "-m", "a")
		return dir
	}
	// touch makes git re-read the file contents on the next status.
	touch := func(t *testing.T, path string) {
		t.Helper()
		later := time.Now().Add(time.Hour)
		require.NoError(t, os.Chtimes(path, later, later))
	}
	filter := func(key string) func(*testing.T, string, string) string {
		return func(t *testing.T, repo, program string) string {
			write(t, filepath.Join(repo, ".git", "info", "attributes"), "*.txt filter=x.y=z\n")
			git(t, repo, "config", "filter.x.y=z."+key, program)
			git(t, repo, "config", "filter.x.y=z.required", "true")
			touch(t, filepath.Join(repo, "a.txt"))
			return repo
		}
	}
	status := []string{"status", "--porcelain"}
	// addSubmodule gives repo a committed submodule "sub" and returns its path.
	addSubmodule := func(t *testing.T, repo string) string {
		t.Helper()
		source := newRepo(t, filepath.Join(t.TempDir(), "source"))
		git(t, repo, "submodule", "add", "-q", source, "sub")
		git(t, repo, "commit", "-q", "-m", "sub")
		return filepath.Join(repo, "sub")
	}
	// lfs sets up git-lfs as a global filter under the given driver name, and
	// a checkout that configures an extension command for it.
	lfs := func(driver string) func(*testing.T, string, string) string {
		return func(t *testing.T, repo, program string) string {
			if _, err := exec.LookPath("git-lfs"); err != nil {
				t.Skip("git-lfs is not installed")
			}
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", home)
			write(t, filepath.Join(home, ".gitconfig"), "[filter \""+driver+"\"]\n\tclean = git-lfs clean -- %f\n")
			write(t, filepath.Join(repo, ".git", "info", "attributes"), "*.txt filter="+driver+"\n")
			git(t, repo, "config", "lfs.extension.x.clean", program)
			git(t, repo, "config", "lfs.extension.x.smudge", program)
			git(t, repo, "config", "lfs.extension.x.priority", "0")
			touch(t, filepath.Join(repo, "a.txt"))
			return repo
		}
	}

	cases := []struct {
		name  string
		args  []string
		setup func(t *testing.T, repo, program string) string // returns the checkout
	}{
		{"fsmonitor", status, func(t *testing.T, repo, program string) string {
			git(t, repo, "config", "core.fsmonitor", program)
			return repo
		}},
		{"hooks directory", status, func(t *testing.T, repo, program string) string {
			hook, err := os.ReadFile(program)
			require.NoError(t, err)
			require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git", "hooks"), 0o755))
			write(t, filepath.Join(repo, ".git", "hooks", "post-index-change"), string(hook))
			touch(t, filepath.Join(repo, "a.txt"))
			return repo
		}},
		{"configured hook", status, func(t *testing.T, repo, program string) string {
			out, err := exec.Command("git", "version").Output()
			require.NoError(t, err)
			var major, minor int
			_, err = fmt.Sscanf(string(out), "git version %d.%d", &major, &minor)
			require.NoError(t, err)
			if major < 2 || major == 2 && minor < 54 {
				t.Skip("hooks defined in config need git 2.54")
			}
			git(t, repo, "config", "hook.p.command", program)
			git(t, repo, "config", "hook.p.event", "post-index-change")
			touch(t, filepath.Join(repo, "a.txt"))
			return repo
		}},
		{"clean filter", status, filter("clean")},
		{"process filter", status, filter("process")},
		{"submodule filter", status, func(t *testing.T, repo, program string) string {
			sub := addSubmodule(t, repo)
			write(t, filepath.Join(repo, ".git", "modules", "sub", "info", "attributes"), "*.txt filter=s\n")
			git(t, sub, "config", "filter.s.clean", program)
			touch(t, filepath.Join(sub, "a.txt"))
			return repo
		}},
		{"submodule inline diff", []string{"diff"}, func(t *testing.T, repo, program string) string {
			sub := addSubmodule(t, repo)
			write(t, filepath.Join(repo, ".git", "modules", "sub", "info", "attributes"), "*.txt diff=s\n")
			git(t, sub, "config", "diff.s.textconv", program)
			write(t, filepath.Join(sub, "a.txt"), "two\n")
			git(t, sub, "commit", "-q", "-am", "two")
			git(t, repo, "config", "diff.submodule", "diff")
			return repo
		}},
		{"lfs extension", status, lfs("lfs")},
		{"lfs extension under another filter name", status, lfs("big")},
		{"partial clone fetch", []string{"diff", "HEAD~1", "HEAD"}, func(t *testing.T, repo, program string) string {
			write(t, filepath.Join(repo, "a.txt"), "two\n")
			git(t, repo, "commit", "-q", "-am", "b")
			git(t, repo, "config", "uploadpack.allowFilter", "true")
			clone := filepath.Join(t.TempDir(), "clone")
			git(t, "", "clone", "-q", "--filter=blob:none", "file://"+repo, clone)
			git(t, clone, "config", "remote.origin.url", "ssh://example.invalid/repo")
			git(t, clone, "config", "core.sshCommand", program)
			return clone
		}},
		{"external diff", []string{"diff"}, func(t *testing.T, repo, program string) string {
			git(t, repo, "config", "diff.external", program)
			write(t, filepath.Join(repo, "a.txt"), "two\n")
			return repo
		}},
		{"textconv", []string{"diff"}, func(t *testing.T, repo, program string) string {
			write(t, filepath.Join(repo, ".git", "info", "attributes"), "*.txt diff=x\n")
			git(t, repo, "config", "diff.x.textconv", program)
			write(t, filepath.Join(repo, "a.txt"), "two\n")
			return repo
		}},
		{"signature program", []string{"log", "--format=%H"}, func(t *testing.T, repo, program string) string {
			// A commit carrying a signature header makes log call the verifier.
			head, err := Command(context.Background(), repo, "cat-file", "commit", "HEAD").Output()
			require.NoError(t, err)
			header, message, _ := bytes.Cut(head, []byte("\n\n"))
			signed := filepath.Join(t.TempDir(), "commit")
			write(t, signed, string(header)+"\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n x\n -----END PGP SIGNATURE-----\n\n"+string(message))
			out, err := Command(context.Background(), repo, "hash-object", "-t", "commit", "-w", signed).Output()
			require.NoError(t, err)
			git(t, repo, "update-ref", "HEAD", strings.TrimSpace(string(out)))
			git(t, repo, "config", "log.showSignature", "true")
			git(t, repo, "config", "gpg.program", program)
			return repo
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outside := t.TempDir()
			marker := filepath.Join(outside, "ran")
			program := filepath.Join(outside, "program.sh")
			write(t, program, "#!/bin/sh\necho ran >> '"+marker+"'\nexit 1\n")
			repo := tc.setup(t, newRepo(t, filepath.Join(t.TempDir(), "repo")), program)

			// Hardened first: plain git may refresh the index.
			_ = runIn(Command(context.Background(), repo, tc.args...))
			_, _ = SubmodulesDirty(context.Background(), repo)
			require.NoFileExists(t, marker)

			touch(t, filepath.Join(repo, "a.txt"))
			if tc.name == "submodule filter" {
				touch(t, filepath.Join(repo, "sub", "a.txt"))
			}
			plain := exec.Command("git", tc.args...)
			plain.Dir, plain.Env = repo, CleanEnv()
			_ = runIn(plain)
			require.FileExists(t, marker, "fixture does not trigger the program")
		})
	}
}

func runIn(cmd *exec.Cmd) error {
	_, err := cmd.CombinedOutput()
	return err
}
