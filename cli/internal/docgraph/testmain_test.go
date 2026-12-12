package docgraph

import (
	"os"
	"testing"
)

// TestMain keeps backups and locks out of the real home folder.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "ddx-docgraph-test-home-*")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("HOME", home)
	_ = os.Setenv("XDG_DATA_HOME", "")
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
