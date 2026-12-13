package main

import (
	"os"
	"os/exec"
	"testing"
)

// BenchmarkCLIStartup measures cold-start time for `ddx version`.
// This is the baseline: how fast does the binary start and exit?
func BenchmarkCLIStartup(b *testing.B) {
	binary := buildBinary(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cmd := exec.Command(binary, "version", "--no-check")
		cmd.Env = append(os.Environ(), "DDX_DISABLE_UPDATE_CHECK=1")
		if err := cmd.Run(); err != nil {
			b.Fatalf("ddx version failed: %v", err)
		}
	}
}

// BenchmarkCLIList measures time to list all resources.
func BenchmarkCLIList(b *testing.B) {
	binary := buildBinary(b)
	dir := setupTestProject(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cmd := exec.Command(binary, "list")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "DDX_DISABLE_UPDATE_CHECK=1")
		if err := cmd.Run(); err != nil {
			// list may fail if no library — that's ok for timing
		}
	}
}

// buildBinary compiles the ddx binary once per benchmark suite.
func buildBinary(b *testing.B) string {
	b.Helper()
	binary := b.TempDir() + "/ddx"
	cmd := exec.Command("go", "build", "-o", binary, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		b.Fatalf("build failed: %v\n%s", err, out)
	}
	return binary
}

// setupTestProject creates a minimal DDx project directory.
func setupTestProject(b *testing.B) string {
	b.Helper()
	dir := b.TempDir()

	// Create minimal .ddx/config.yaml
	os.MkdirAll(dir+"/.ddx/plugins/ddx/prompts", 0o755)
	os.MkdirAll(dir+"/.ddx/plugins/ddx/personas", 0o755)
	os.WriteFile(dir+"/.ddx/config.yaml", []byte(`version: "1.0"
library:
  path: .ddx/plugins/ddx
  repository:
    url: https://github.com/DocumentDrivenDX/ddx-library
    branch: main
`), 0o644)

	// Add a few test documents
	for i := 0; i < 10; i++ {
		os.WriteFile(dir+"/.ddx/plugins/ddx/prompts/prompt-"+string(rune('a'+i))+".md",
			[]byte("# Prompt\nContent"), 0o644)
	}
	return dir
}
