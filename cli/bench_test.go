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
