package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// SubmodulesDirty reports whether a populated submodule matching pathspecs,
// at any depth, has uncommitted changes. Command stops git from looking inside
// submodules, so each one is read here under its own hardened config.
func SubmodulesDirty(ctx context.Context, dir string, pathspecs ...string) (bool, error) {
	args := append([]string{"--literal-pathspecs", "ls-files", "--stage", "-z", "--"}, pathspecs...)
	out, err := Command(ctx, dir, args...).Output()
	if err != nil {
		return false, err
	}
	for _, entry := range strings.Split(string(out), "\x00") {
		meta, path, found := strings.Cut(entry, "\t")
		if !found || !strings.HasPrefix(meta, "160000 ") {
			continue
		}
		sub := filepath.Join(dir, path)
		if info, err := os.Lstat(sub); err != nil || !info.IsDir() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(sub, ".git")); err != nil {
			continue
		}
		status, err := Command(ctx, sub, "--no-optional-locks", "status", "--porcelain").Output()
		if err != nil || len(status) > 0 {
			return err == nil, err
		}
		if dirty, err := SubmodulesDirty(ctx, sub); err != nil || dirty {
			return dirty, err
		}
	}
	return false, nil
}
