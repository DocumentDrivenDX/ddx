package cmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/docgraph"
	"github.com/stretchr/testify/require"
)

func TestDocUnresolvedReportsDefaultDocsOnStderr(t *testing.T) {
	env := NewTestEnvironment(t)
	env.CreateDefaultConfig()
	env.CreateFile("docs/guide.md", "---\nddx: {id: GUIDE}\n---\n")
	env.CreateFile("specs/spec.md", "---\nddx: {id: SPEC, depends_on: [MISSING]}\n---\n")

	command := NewCommandFactory(env.Dir).NewRootCommand()
	command.SetArgs([]string{"doc", "unresolved", "--project", "example=" + env.Dir})
	var stdout, stderr bytes.Buffer
	command.SetOut(&stdout)
	command.SetErr(&stderr)
	require.NoError(t, command.Execute())
	require.Equal(t, "No unresolved references.\n", stdout.String())
	require.Equal(t, "Using the docs/ folder for example because no document roots are configured.\n", stderr.String())
}

func TestDocUnresolved(t *testing.T) {
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")
	env := NewTestEnvironment(t)
	env.CreateDefaultConfig()
	env.CreateFile(".helix.yml", "flows: [{root: docs}]\n")
	env.CreateFile("docs/doc.md", "---\nddx: {id: DOC, depends_on: [OTHER, 'missing:X']}\n---\n")
	env.CreateFile("docs/review.md", "---\nddx: {id: REVIEW, depends_on: [\"bad\\nname\\x1b[31m\", 'https://example.com/x']}\n---\n")
	env.CreateFile("docs/invalid.md", "---\nddx: [\n---\n")
	other := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(other, "docs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(other, ".helix.yml"), []byte("flows: [{root: docs}]\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(other, "docs", "other.md"), []byte("---\nddx: {id: OTHER}\n---\n# Other document\n"), 0o644))

	output, err := env.RunCommand("doc", "unresolved", "--project", "a="+env.Dir, "--project", "b="+other)
	require.ErrorContains(t, err, "incomplete reference scan")
	require.Contains(t, output, "documents scanned: 3, projects scanned: 2")
	require.NotContains(t, output, "No unresolved references.")
	require.Contains(t, output, "a: docs/doc.md: OTHER: not found; did you mean b:OTHER (\"Other document\")?\n"+
		"a: docs/doc.md: missing:X: project \"missing\" is not loaded\n")
	require.Contains(t, output, `a: docs/review.md: "bad\nname\x1b[31m": not found`)
	require.Contains(t, output, "a: docs/review.md: https://example.com/x: not found")
	require.NotContains(t, output, "\x1b[31m")
	require.Contains(t, output, "a: docs/invalid.md: parse_error:")

	output, err = env.RunCommand("doc", "unresolved", "--project", "b="+other)
	require.NoError(t, err)
	require.Contains(t, output, "No unresolved references.")

	name, err := docgraph.ProjectName(env.Dir)
	require.NoError(t, err)
	output, err = env.RunCommand("doc", "unresolved")
	require.ErrorContains(t, err, "incomplete reference scan")
	require.Contains(t, output, name+": docs/doc.md: OTHER: not found")

	env.CreateFile("bad-only/unclosed.md", "---\nddx: {id: UNCLOSED}\n")
	env.CreateFile(".helix.yml", "flows: [{root: bad-only}]\n")
	output, err = env.RunCommand("doc", "unresolved")
	require.ErrorContains(t, err, "incomplete reference scan")
	require.Contains(t, output, "documents scanned: 0, projects scanned: 1")
	require.Contains(t, output, "bad-only/unclosed.md: parse_error: frontmatter has no closing --- line")
	require.NotContains(t, output, "No unresolved references.")

	env.CreateFile(".helix.yml", "flows: [{root: dcos}]\n")
	output, err = env.RunCommand("doc", "unresolved")
	require.ErrorContains(t, err, "dcos")
	require.NotContains(t, output, "No unresolved references.")
	output, err = env.RunCommand("doc", "unresolved", "--project", "a="+env.Dir, "--project", "b="+other)
	require.ErrorContains(t, err, "incomplete reference scan")
	require.Contains(t, output, "documents scanned: 1, projects scanned: 1")
	require.NotContains(t, output, "No unresolved references.")
	require.Contains(t, output, `scan project "a": no readable document root: "dcos"`)
}

func TestDocDepsExternal(t *testing.T) {
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")
	env := NewTestEnvironment(t)
	env.CreateDefaultConfig()
	name, err := docgraph.ProjectName(env.Dir)
	require.NoError(t, err)
	env.CreateFile("docs/up.md", "---\nddx: {id: UP}\n---\n# Upstream\n")
	hash, err := docgraph.HashDocumentFile(env.Dir, filepath.Join(env.Dir, "docs", "up.md"))
	require.NoError(t, err)
	env.CreateFile("docs/down.md", fmt.Sprintf(`---
ddx:
  id: DOWN
  depends_on: ['%s:UP', 'outside:OTHER']
  inputs: ['node:outside:OTHER']
  review:
    deps:
      '%s:UP': %s
      'outside:OTHER': preserved
---
# Downstream
`, name, name, hash))

	out, err := env.RunCommand("doc", "deps", "DOWN")
	require.NoError(t, err)
	require.Contains(t, out, "UP  docs")
	require.Contains(t, out, "outside:OTHER  (external)")
	out, err = env.RunCommand("doc", "stale")
	require.NoError(t, err)
	require.Contains(t, out, "All documents are up to date.")
	graph, err := docgraph.BuildGraph(env.Dir)
	require.NoError(t, err)
	require.Empty(t, graph.Issues)
	require.Equal(t, []string{"UP", "outside:OTHER"}, graph.Documents["DOWN"].DependsOn)
	require.Equal(t, []string{"node:outside:OTHER"}, graph.Documents["DOWN"].Inputs)
	require.Equal(t, map[string]string{"UP": hash, "outside:OTHER": "preserved"}, graph.Documents["DOWN"].Review.Deps)
}
