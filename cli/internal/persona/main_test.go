package persona

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain keeps the write lock and the backups out of the user's home folder.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "ddx-persona-*")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("HOME", home)
	_ = os.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
