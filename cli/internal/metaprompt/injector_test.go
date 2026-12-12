package metaprompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
)

// TestRender tests meta-prompt rendering
func TestRender(t *testing.T) {
	tests := []struct {
		name          string
		existingFile  string
		promptPath    string
		promptContent string
		expectError   bool
		expectContent string
	}{
		{
			name:          "inject into new file",
			existingFile:  "",
			promptPath:    "claude/system-prompts/test.md",
			promptContent: "# Test Prompt\nContent here",
			expectError:   false,
			expectContent: "<!-- DDX-META-PROMPT:START -->",
		},
		{
			name:          "inject into existing file",
			existingFile:  "# CLAUDE.md\n\nExisting content",
			promptPath:    "claude/system-prompts/test.md",
			promptContent: "# Test Prompt",
			expectError:   false,
			expectContent: "Existing content",
		},
		{
			name:          "replace existing meta-prompt",
			existingFile:  "Content\n<!-- DDX-META-PROMPT:START -->\nOld\n<!-- DDX-META-PROMPT:END -->",
			promptPath:    "claude/system-prompts/new.md",
			promptContent: "New prompt",
			expectError:   false,
			expectContent: "New prompt",
		},
		{
			name:         "prompt file not found",
			existingFile: "",
			promptPath:   "nonexistent/prompt.md",
			expectError:  true,
		},
		{
			name:          "prompt too large",
			existingFile:  "",
			promptPath:    "claude/system-prompts/huge.md",
			promptContent: strings.Repeat("x", MaxMetaPromptSize+1),
			expectError:   true,
		},
		{
			name:         "empty prompt path",
			existingFile: "",
			promptPath:   "",
			expectError:  true,
		},
		{
			name:          "preserves content outside markers",
			existingFile:  "Before\n<!-- DDX-META-PROMPT:START -->\nOld\n<!-- DDX-META-PROMPT:END -->\nAfter",
			promptPath:    "claude/system-prompts/test.md",
			promptContent: "New",
			expectError:   false,
			expectContent: "Before",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Setup test directory
			testDir := t.TempDir()
			claudePath := filepath.Join(testDir, "CLAUDE.md")
			libraryPath := filepath.Join(testDir, ddxroot.DirName, "plugins", "ddx")

			// Create library directory structure
			promptDir := filepath.Join(libraryPath, "prompts", filepath.Dir(tt.promptPath))
			if err := os.MkdirAll(promptDir, 0755); err != nil {
				t.Fatalf("Failed to create prompt dir: %v", err)
			}

			// Create prompt file if content provided
			if tt.promptContent != "" {
				promptFile := filepath.Join(libraryPath, "prompts", tt.promptPath)
				if err := os.WriteFile(promptFile, []byte(tt.promptContent), 0644); err != nil {
					t.Fatalf("Failed to create prompt file: %v", err)
				}
			}

			// Create existing CLAUDE.md if provided
			if tt.existingFile != "" {
				if err := os.WriteFile(claudePath, []byte(tt.existingFile), 0644); err != nil {
					t.Fatalf("Failed to create CLAUDE.md: %v", err)
				}
			}

			content, err := Render("CLAUDE.md", filepath.Join(ddxroot.DirName, "plugins", "ddx"), testDir, tt.promptPath)

			// Check error expectation
			if tt.expectError && err == nil {
				t.Errorf("Expected error but got none")
			}
			if !tt.expectError && err != nil {
				t.Errorf("Unexpected error: %v", err)
			}

			// Verify content if no error expected
			if !tt.expectError && tt.expectContent != "" {
				if !strings.Contains(content, tt.expectContent) {
					t.Errorf("Expected content to contain %q, got:\n%s", tt.expectContent, content)
				}
			}

			// Verify markers are present when successful
			if !tt.expectError {
				if !strings.Contains(content, MetaPromptStartMarker) {
					t.Errorf("Missing start marker in CLAUDE.md")
				}
				if !strings.Contains(content, MetaPromptEndMarker) {
					t.Errorf("Missing end marker in CLAUDE.md")
				}
			}
		})
	}
}

// TestIsInSync tests sync detection
func TestIsInSync(t *testing.T) {
	t.Run("in sync after injection", func(t *testing.T) {
		// Setup test directory
		testDir := t.TempDir()
		libraryPath := filepath.Join(testDir, ddxroot.DirName, "plugins", "ddx")
		promptPath := "claude/system-prompts/test.md"
		promptContent := "Test prompt content"

		// Create library prompt
		promptDir := filepath.Join(libraryPath, "prompts", "claude", "system-prompts")
		if err := os.MkdirAll(promptDir, 0755); err != nil {
			t.Fatalf("Failed to create prompt dir: %v", err)
		}
		promptFile := filepath.Join(libraryPath, "prompts", promptPath)
		if err := os.WriteFile(promptFile, []byte(promptContent), 0644); err != nil {
			t.Fatalf("Failed to create prompt file: %v", err)
		}

		// Create injector and inject
		injector := NewMetaPromptInjectorWithPaths("CLAUDE.md", filepath.Join(ddxroot.DirName, "plugins", "ddx"), testDir)
		if err := writeRendered(testDir, promptPath); err != nil {
			t.Fatalf("Failed to inject: %v", err)
		}

		// Check sync - should be in sync
		inSync, err := injector.IsInSync()
		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
		if !inSync {
			t.Errorf("Expected in sync after injection")
		}
	})

	t.Run("out of sync after library change", func(t *testing.T) {
		// Setup test directory
		testDir := t.TempDir()
		libraryPath := filepath.Join(testDir, ddxroot.DirName, "plugins", "ddx")
		promptPath := "claude/system-prompts/test.md"

		// Create library prompt
		promptDir := filepath.Join(libraryPath, "prompts", "claude", "system-prompts")
		if err := os.MkdirAll(promptDir, 0755); err != nil {
			t.Fatalf("Failed to create prompt dir: %v", err)
		}
		promptFile := filepath.Join(libraryPath, "prompts", promptPath)
		if err := os.WriteFile(promptFile, []byte("Old content"), 0644); err != nil {
			t.Fatalf("Failed to create prompt file: %v", err)
		}

		// Inject old content
		injector := NewMetaPromptInjectorWithPaths("CLAUDE.md", filepath.Join(ddxroot.DirName, "plugins", "ddx"), testDir)
		if err := writeRendered(testDir, promptPath); err != nil {
			t.Fatalf("Failed to inject: %v", err)
		}

		// Update library prompt
		if err := os.WriteFile(promptFile, []byte("New content"), 0644); err != nil {
			t.Fatalf("Failed to update prompt file: %v", err)
		}

		// Check sync - should be out of sync
		inSync, err := injector.IsInSync()
		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
		if inSync {
			t.Errorf("Expected out of sync after library change")
		}
	})

	t.Run("no meta-prompt section", func(t *testing.T) {
		testDir := t.TempDir()
		claudePath := filepath.Join(testDir, "CLAUDE.md")

		// Create CLAUDE.md without meta-prompt
		if err := os.WriteFile(claudePath, []byte("# CLAUDE.md\n\nNo meta-prompt"), 0644); err != nil {
			t.Fatalf("Failed to create CLAUDE.md: %v", err)
		}

		injector := NewMetaPromptInjectorWithPaths("CLAUDE.md", filepath.Join(ddxroot.DirName, "plugins", "ddx"), testDir)
		_, err := injector.IsInSync()

		if err == nil {
			t.Errorf("Expected error for missing meta-prompt section")
		}
	})

	t.Run("whitespace differences ignored", func(t *testing.T) {
		// Setup test directory
		testDir := t.TempDir()
		libraryPath := filepath.Join(testDir, ddxroot.DirName, "plugins", "ddx")
		promptPath := "claude/system-prompts/test.md"

		// Create library prompt with specific whitespace
		promptDir := filepath.Join(libraryPath, "prompts", "claude", "system-prompts")
		if err := os.MkdirAll(promptDir, 0755); err != nil {
			t.Fatalf("Failed to create prompt dir: %v", err)
		}
		promptFile := filepath.Join(libraryPath, "prompts", promptPath)
		if err := os.WriteFile(promptFile, []byte("Test   prompt"), 0644); err != nil {
			t.Fatalf("Failed to create prompt file: %v", err)
		}

		// Inject
		injector := NewMetaPromptInjectorWithPaths("CLAUDE.md", filepath.Join(ddxroot.DirName, "plugins", "ddx"), testDir)
		if err := writeRendered(testDir, promptPath); err != nil {
			t.Fatalf("Failed to inject: %v", err)
		}

		// Update library with different whitespace
		if err := os.WriteFile(promptFile, []byte("Test prompt"), 0644); err != nil {
			t.Fatalf("Failed to update prompt file: %v", err)
		}

		// Should still be in sync due to normalization
		inSync, err := injector.IsInSync()
		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
		if !inSync {
			t.Errorf("Expected in sync (whitespace should be ignored)")
		}
	})

	t.Run("library file missing", func(t *testing.T) {
		testDir := t.TempDir()
		claudePath := filepath.Join(testDir, "CLAUDE.md")

		// Create CLAUDE.md with meta-prompt referencing missing file
		claudeContent := buildCLAUDEWithPrompt("Test", "claude/system-prompts/missing.md")
		if err := os.WriteFile(claudePath, []byte(claudeContent), 0644); err != nil {
			t.Fatalf("Failed to create CLAUDE.md: %v", err)
		}

		injector := NewMetaPromptInjectorWithPaths("CLAUDE.md", filepath.Join(ddxroot.DirName, "plugins", "ddx"), testDir)
		inSync, err := injector.IsInSync()

		if err != nil {
			t.Errorf("Unexpected error (should return false, not error): %v", err)
		}
		if inSync {
			t.Errorf("Expected out of sync when library file missing")
		}
	})
}

// TestRemoveMetaPromptSection tests meta-prompt removal
func TestRemoveMetaPromptSection(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		expectContent string
	}{
		{
			name:          "remove existing section",
			input:         "Before\n<!-- DDX-META-PROMPT:START -->\nPrompt\n<!-- DDX-META-PROMPT:END -->\nAfter",
			expectContent: "Before\n\nAfter",
		},
		{
			name:          "no section to remove",
			input:         "# CLAUDE.md\n\nNo meta-prompt here",
			expectContent: "# CLAUDE.md\n\nNo meta-prompt here",
		},
		{
			name:          "malformed section (no end marker)",
			input:         "Content\n<!-- DDX-META-PROMPT:START -->\nNo end marker",
			expectContent: "Content",
		},
		{
			name:          "section at start",
			input:         "<!-- DDX-META-PROMPT:START -->\nPrompt\n<!-- DDX-META-PROMPT:END -->\nAfter",
			expectContent: "After",
		},
		{
			name:          "section at end",
			input:         "Before\n<!-- DDX-META-PROMPT:START -->\nPrompt\n<!-- DDX-META-PROMPT:END -->",
			expectContent: "Before",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := (&MetaPromptInjectorImpl{}).removeMetaPromptSection(tt.input)
			if got != tt.expectContent {
				t.Errorf("Expected content:\n%s\n\nGot:\n%s", tt.expectContent, got)
			}
		})
	}
}

// writeRendered saves what ddx init would write to CLAUDE.md.
func writeRendered(dir, promptPath string) error {
	content, err := Render("CLAUDE.md", filepath.Join(ddxroot.DirName, "plugins", "ddx"), dir, promptPath)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(content), 0o644)
}

// Helper function to build CLAUDE.md with meta-prompt section
func buildCLAUDEWithPrompt(promptContent, sourcePath string) string {
	return strings.Join([]string{
		"# CLAUDE.md",
		"",
		"Project content here",
		"",
		MetaPromptStartMarker,
		"<!-- Source: " + sourcePath + " -->",
		promptContent,
		MetaPromptEndMarker,
		"",
		"More content",
	}, "\n")
}
