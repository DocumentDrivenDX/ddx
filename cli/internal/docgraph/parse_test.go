package docgraph

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	internalgit "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/stretchr/testify/require"
)

func TestParseContent(t *testing.T) {
	frontmatter := strings.ReplaceAll(`ddx:
  id: sample
  depends_on: [b, a, b, ""]
  inputs: ['node:b', 'refs:b', 'refs:c:x', 'paths:x', 'code_refs:y', q]
  links:
    - id: b
      kind: informs
    - id: b
      kind: informs
    - id: b
    - id: 42
    - invalid
    - id: c:x
      kind: [not, a, string]
`, "\n", "\r\n")
	body := "# Title\r\n\r\n[[A Doc]] [[a]] [[A Doc]]\r\n"
	raw := []byte("---\r\n" + frontmatter + "---\r\n" + body)
	path := filepath.Join(t.TempDir(), "doc.md")
	require.NoError(t, os.WriteFile(path, raw, 0o644))
	parsed, err := ParseContent(path, raw)
	require.NoError(t, err)
	require.Equal(t, frontmatter, parsed.Frontmatter)
	require.Equal(t, body, parsed.Body)
	require.Equal(t, []Ref{
		{Origin: "depends_on", Raw: "b", Target: "b"},
		{Origin: "depends_on", Raw: "a", Target: "a"},
		{Origin: "inputs", Raw: "node:b", Target: "b"},
		{Origin: "inputs", Raw: "refs:c:x", Target: "c:x"},
		{Origin: "inputs", Raw: "q", Target: "q"},
		{Origin: "links", Kind: "informs", Raw: "b", Target: "b"},
		{Origin: "links", Raw: "b", Target: "b"},
		{Origin: "links", Raw: "c:x", Target: "c:x"},
		{Origin: "body", Raw: "A Doc", Target: "A Doc"},
		{Origin: "body", Raw: "a", Target: "a"},
	}, parsed.Refs)
	doc, err := ParseDocument(filepath.Dir(path), path)
	require.NoError(t, err)
	require.Equal(t, parsed.Document, doc)
	require.Equal(t, []string{"a", "b"}, doc.DependsOn)
	require.Equal(t, "Title", doc.Title)
	_, err = ParseContent(path, []byte("plain"))
	require.ErrorIs(t, err, ErrNotDocGraphDocument)

	exact := func(id string) bool { return id == "A Doc" || id == "a-doc" }
	slug := func(id string) bool { return id == "a-doc" }
	require.Equal(t, "A Doc", ResolveWikilink("A Doc", exact))
	require.Equal(t, "a-doc", ResolveWikilink("A Doc", slug))
	require.Empty(t, ResolveWikilink("Missing", slug))
}

func TestSplitReference(t *testing.T) {
	for _, tc := range []struct{ raw, project, id string }{
		{"helix:FEAT-006", "helix", "FEAT-006"},
		{"2-team:x", "2-team", "x"},
		{"FEAT-1", "", "FEAT-1"},
		{"Upper:x", "", "Upper:x"},
		{"a:b:c", "", "a:b:c"},
		{"a:", "", "a:"},
		{"a:has space", "", "a:has space"},
		{"-a:x", "", "-a:x"},
		{"node:x", "", "node:x"},
		{"refs:x", "", "refs:x"},
		{"code_refs:x", "", "code_refs:x"},
		{"paths:x", "", "paths:x"},
		{"https://example.com/x", "", "https://example.com/x"},
	} {
		project, id := SplitReference(tc.raw)
		require.Equal(t, tc.project, project, tc.raw)
		require.Equal(t, tc.id, id, tc.raw)
	}
}

func TestProjectName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Local_Name")
	require.NoError(t, os.Mkdir(dir, 0o755))
	name, err := ProjectName(dir)
	require.NoError(t, err)
	require.Equal(t, "local-name", name)

	run := func(args ...string) {
		t.Helper()
		out, err := internalgit.Command(t.Context(), dir, args...).CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	run("init", "-q")
	run("remote", "add", "origin", "git@example.com:owner/Remote_Name.git")
	name, err = ProjectName(dir)
	require.NoError(t, err)
	require.Equal(t, "remote-name", name)
	run("remote", "set-url", "origin", "https://example.com/repo/Other.git?ignored=1")
	name, err = ProjectName(dir)
	require.NoError(t, err)
	require.Equal(t, "other", name)
	run("remote", "set-url", "origin", "https://example.com/repo/refs.git")
	_, err = ProjectName(dir)
	require.ErrorContains(t, err, "invalid project name")
}
