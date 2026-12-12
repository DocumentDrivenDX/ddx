package testutils

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// AssertIsolatedGoCache checks the environment of Go subprocesses after
// TestMain has set up the package's temporary HOME.
func AssertIsolatedGoCache(t testing.TB) {
	t.Helper()
	out, err := exec.Command("go", "env", "GOPATH", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"GOPATH", "GOMODCACHE"} {
		value := os.Getenv(key)
		if value == "" || !slices.Contains(strings.Split(strings.TrimSpace(string(out)), "\n"), value) {
			t.Errorf("%s=%q missing from subprocess Go environment %q", key, value, out)
		}
	}
	privateCache := filepath.Join(os.Getenv("HOME"), "go", "pkg", "mod")
	if _, err := os.Stat(privateCache); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("unexpected cache under isolated HOME: %s (stat: %v)", privateCache, err)
	}
}
