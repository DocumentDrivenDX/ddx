package cmd

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// interactiveStewardRepoRoot returns the repo root derived from this file's
// location (cli/cmd/ → up two levels).
func interactiveStewardRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok, "runtime.Caller failed")
	// file = <repo>/cli/cmd/skill_interactive_steward_test.go
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

type routeFixture struct {
	Phrase             string   `json:"phrase"`
	Mode               string   `json:"mode"`
	References         []string `json:"references"`
	Commands           []string `json:"commands"`
	DocEditsAllowed    bool     `json:"doc_edits_allowed"`
	CodeEditsAllowed   bool     `json:"code_edits_allowed"`
	ExpectedNextAction string   `json:"expected_next_action"`
}

func loadRouteFixtures(t *testing.T, root string) []routeFixture {
	t.Helper()
	path := filepath.Join(root, "library", "skills", "ddx", "evals", "routing.jsonl")
	f, err := os.Open(path)
	require.NoError(t, err, "open routing.jsonl")
	defer f.Close()

	var fixtures []routeFixture
	scanner := bufio.NewScanner(f)
	lineNum := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		lineNum++
		if line == "" {
			continue
		}
		var fix routeFixture
		require.NoError(t, json.Unmarshal([]byte(line), &fix), "invalid JSON at line %d: %s", lineNum, line)
		fixtures = append(fixtures, fix)
	}
	require.NoError(t, scanner.Err())
	return fixtures
}

// TestDDxInteractiveStewardRouteFixtures verifies routes, references, and edit permissions.
func TestDDxInteractiveStewardRouteFixtures(t *testing.T) {
	root := interactiveStewardRepoRoot(t)
	fixtures := loadRouteFixtures(t, root)
	assert.GreaterOrEqual(t, len(fixtures), 15)

	skillDir := filepath.Join(root, "library", "skills", "ddx")
	byPhrase := make(map[string]routeFixture, len(fixtures))
	for _, fix := range fixtures {
		assert.NotEmpty(t, fix.Phrase)
		assert.NotEmpty(t, fix.Mode, "%q", fix.Phrase)
		assert.NotEmpty(t, fix.References, "%q", fix.Phrase)
		assert.NotNil(t, fix.Commands, "%q", fix.Phrase)
		assert.NotEmpty(t, fix.ExpectedNextAction, "%q", fix.Phrase)
		assert.NotContains(t, byPhrase, fix.Phrase)
		byPhrase[fix.Phrase] = fix
		for _, ref := range fix.References {
			assert.FileExists(t, filepath.Join(skillDir, ref))
		}
		for _, command := range fix.Commands {
			assert.Regexp(t, `^ddx (doc|artifact|persona|plugin|doctor|version)( |$)`, command)
		}
		if fix.Mode == "interactive-steward" {
			assert.False(t, fix.CodeEditsAllowed, "%q", fix.Phrase)
			assert.Contains(t, fix.References, "reference/interactive.md")
		}
	}

	for phrase, want := range map[string]struct {
		mode, action        string
		docEdits, codeEdits bool
	}{
		"what should I work on next":             {"interactive-steward", "plan", false, false},
		"what's blocking us now":                 {"interactive-steward", "orient", false, false},
		"review with fresh eyes":                 {"interactive-steward", "fresh-eyes_review", false, false},
		"fold in this guidance and review again": {"interactive-steward", "fold_guidance", false, false},
		"break this down into specs and tasks":   {"interactive-steward", "breakdown", true, false},
		"make this testable":                     {"interactive-steward", "breakdown", true, false},
		"implement the first task in the plan":   {"direct_user_implementation", "implement", true, true},
		"validate the docs":                      {"documents", "report", false, false},
		"review this":                            {"review", "review", false, false},
	} {
		fix, ok := byPhrase[phrase]
		require.True(t, ok, "missing fixture for %q", phrase)
		assert.Equal(t, want.mode, fix.Mode, "%q", phrase)
		assert.Equal(t, want.action, fix.ExpectedNextAction, "%q", phrase)
		assert.Equal(t, want.docEdits, fix.DocEditsAllowed, "%q", phrase)
		assert.Equal(t, want.codeEdits, fix.CodeEditsAllowed, "%q", phrase)
	}
}

// TestDDxSkillCopiedTreesMatchSource compares the touched ddx skill files
// across all shipped skill paths so a stale project copy cannot pass.
func TestDDxSkillCopiedTreesMatchSource(t *testing.T) {
	root := interactiveStewardRepoRoot(t)
	srcDir := filepath.Join(root, "library", "skills", "ddx")

	copyDirs := []string{
		filepath.Join(root, ".agents", "skills", "ddx"),
		filepath.Join(root, ".claude", "skills", "ddx"),
		filepath.Join(root, "cli", "internal", "skills", "ddx"),
		filepath.Join(root, "cli", "internal", "registry", "defaultplugin", "library", "skills", "ddx"),
	}

	collect := func(dir string) map[string]string {
		files := make(map[string]string)
		err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files[rel] = string(body)
			return nil
		})
		require.NoError(t, err)
		return files
	}

	source := collect(srcDir)
	for _, dir := range copyDirs {
		assert.Equal(t, source, collect(dir), "stale skill tree at %s", dir)
	}
}
