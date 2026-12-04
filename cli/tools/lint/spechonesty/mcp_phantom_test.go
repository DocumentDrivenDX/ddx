package spechonesty

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestMCPPhantomDocsRemoved fails when operator-facing docs still advertise
// a ddx mcp list or ddx mcp install command. Those commands are not registered.
func TestMCPPhantomDocsRemoved(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", ".."))
	files := []string{
		"CLAUDE.md",
		"cli/cmd/list.go",
		"website/content/docs/cli/_index.md",
		"library/mcp-servers/README.md",
		"docs/helix/02-design/read-coverage-audit-2026-04-29.md",
	}
	phrases := []string{"ddx mcp list", "ddx mcp install"}
	for _, rel := range files {
		body, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		text := string(body)
		for _, phrase := range phrases {
			if strings.Contains(text, phrase) {
				t.Errorf("%s still advertises %q", rel, phrase)
			}
		}
	}
}
