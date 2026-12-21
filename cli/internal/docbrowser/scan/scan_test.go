package scan

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/internal/testgit"
	"github.com/DocumentDrivenDX/ddx/internal/docgraph"
	internalgit "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/russross/blackfriday/v2"
	"github.com/stretchr/testify/require"
)

func TestImageMarkdownEOF(t *testing.T) {
	candidates := make(map[imageCandidate]bool)
	require.NoError(t, collectImagePaths("docs/file.md", "![a](p.png)\n\n[guide]: <", candidates))
	require.True(t, candidates[imageCandidate{path: "docs/p.png", document: "docs/file.md"}])
	tree, err := parseImageMarkdown(func([]byte) *blackfriday.Node {
		panic("parser failure")
	}, "![a](p.png)")
	require.ErrorContains(t, err, "Markdown parser failed")
	require.Nil(t, tree)
}

func TestRoots(t *testing.T) {
	// A Git hook can export the calling repository's paths even when the
	// requested scan is for an unrelated directory.
	outer := testCorpora(t)[0].Path
	t.Setenv("GIT_DIR", filepath.Join(outer, ".git"))
	t.Setenv("GIT_WORK_TREE", outer)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(outer, ".git", "index"))

	for _, tc := range []struct {
		name  string
		helix string
		graph string
		want  []string
	}{
		{name: "graphs", graph: "roots: [one]\n", want: []string{"one"}},
		{name: "flows", helix: "flows: [{root: two/}]\n", want: []string{"two"}},
		{name: "legacy", helix: "methodologies: [{root: two}]\n", want: []string{"two"}},
		{name: "union", graph: "roots: [one, two]\n", helix: "flows: [{root: two}]\n", want: []string{"one", "two"}},
		{name: "default docs", want: []string{"docs"}},
		{name: "neither"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, root := range []string{"one", "two"} {
				writeFixture(t, dir, root+"/file.md", "---\nddx: {id: "+root+"}\n---\n")
			}
			if tc.want != nil {
				writeFixture(t, dir, "docs/file.md", "---\nddx: {id: docs}\n---\n")
			}
			if tc.helix != "" {
				writeFixture(t, dir, helixConfig, tc.helix)
			}
			if tc.graph != "" {
				writeFixture(t, dir, ddxroot.JoinRelative("graphs", "docs.yml"), tc.graph)
			}
			set, err := Load(t.Context(), []Config{{Name: "a", Path: dir}})
			if tc.want == nil {
				require.ErrorContains(t, err, "Create a docs/ folder")
				require.ErrorContains(t, err, "add roots: [path/to/documents] to .ddx/graphs/project.yml")
				return
			}
			require.NoError(t, err)
			var ids []string
			for _, doc := range set.Projects[0].Documents {
				ids = append(ids, doc.ID)
			}
			require.Equal(t, tc.want, ids)
			require.Equal(t, tc.name == "default docs", set.Projects[0].DefaultDocs)
			require.Empty(t, set.Projects[0].Commit)
			require.False(t, set.Projects[0].Dirty)
		})
	}

	t.Run("outside", func(t *testing.T) {
		base := t.TempDir()
		dir := filepath.Join(base, "repo")
		writeFixture(t, base, "outside/file.md", "---\nddx: {id: outside}\n---\n")
		writeFixture(t, dir, helixConfig, "flows: [{root: '../outside'}, {root: docs}]\n")
		require.NoError(t, os.Mkdir(filepath.Join(dir, "docs"), 0o755))
		set, err := Load(t.Context(), []Config{{Name: "a", Path: dir}})
		require.NoError(t, err)
		require.Empty(t, set.Projects[0].Documents)
		require.Equal(t, "outside_project", set.Projects[0].Issues[0].Kind)
	})
	t.Run("missing root differs from an empty root", func(t *testing.T) {
		dir := t.TempDir()
		writeFixture(t, dir, helixConfig, "flows: [{root: dcos}]\n")
		cfg := []Config{{Name: "a", Path: dir}}
		set, err := Load(t.Context(), cfg)
		require.ErrorContains(t, err, "no readable document root")
		require.ErrorContains(t, err, "dcos")
		require.Nil(t, set)
		require.NoError(t, os.Mkdir(filepath.Join(dir, "dcos"), 0o755))
		set, err = Load(t.Context(), cfg)
		require.NoError(t, err)
		require.Len(t, set.Projects, 1)
		require.Empty(t, set.Projects[0].Documents)
	})
	t.Run("case aliases", func(t *testing.T) {
		dir := t.TempDir()
		writeFixture(t, dir, helixConfig, "flows: [{root: docs}, {root: Docs}]\n")
		writeFixture(t, dir, "docs/one.md", "---\nddx: {id: one}\n---\n")
		if _, err := os.Stat(filepath.Join(dir, "Docs")); os.IsNotExist(err) {
			t.Skip("the fixture filesystem is case sensitive")
		} else {
			require.NoError(t, err)
		}
		set, err := Load(t.Context(), []Config{{Name: "a", Path: dir}})
		require.NoError(t, err)
		require.Len(t, set.Projects[0].Documents, 1)
		require.Empty(t, set.Projects[0].Issues)
	})

	dir := t.TempDir()
	_, err := Load(t.Context(), []Config{{Name: "node", Path: dir}})
	require.ErrorContains(t, err, "invalid project name")
	_, err = Load(t.Context(), []Config{{Name: "a", Path: dir}, {Name: "a", Path: dir}})
	require.ErrorContains(t, err, "duplicate project name")
}

func TestScan(t *testing.T) {
	configs := testCorpora(t)
	a := configs[0].Path
	writeFixture(t, a, "docs/large.md", "---\nddx: {id: large, depends_on: [a.prd]}\n---\n# Large\n"+strings.Repeat("a", maxCopyBytes))
	writeFixture(t, a, "docs/self.md", "---\nddx: {id: self, depends_on: [self, 'a:self']}\n---\n[[self]]\n")
	writeFixture(t, a, "docs/images.md", "---\nddx: {id: images, depends_on: [sd-1]}\n---\n![outside](img/outside.png) ![outside](../../outside.png) ![external](https://example.com/image.png)\n")
	writeFixture(t, a, "docs/.changes/private.md", "---\nddx: {id: hidden}\n---\n")
	writeFixture(t, a, "docs/worktrees/private.md", "---\nddx: {id: scratch}\n---\n")
	writeFixture(t, a, ddxroot.JoinRelative("private.md"), "---\nddx: {id: private}\n---\n")
	outside := t.TempDir()
	writeFixture(t, outside, "outside.png", "outside")
	linkFixture(t, filepath.Join(a, "notes", "out.md"), filepath.Join(a, "docs", "outside.md"))
	linkFixture(t, filepath.Join(a, "notes"), filepath.Join(a, "docs", "aliases"))
	linkFixture(t, filepath.Join(a, ddxroot.JoinRelative("private.md")), filepath.Join(a, "docs", "private.md"))
	linkFixture(t, filepath.Join(outside, "outside.png"), filepath.Join(a, "docs", "img", "outside.png"))

	set, err := Load(t.Context(), []Config{configs[1], configs[0]})
	require.NoError(t, err)
	require.Len(t, set.Projects, 2)
	projectA, projectB := set.Projects[0], set.Projects[1]
	require.Equal(t, "a", projectA.Name)
	require.Equal(t, "b", projectB.Name)
	require.Len(t, projectA.Commit, 40)
	require.True(t, projectA.Dirty)
	require.False(t, projectB.Dirty)

	byPath := func(project Project) map[string]Document {
		docs := make(map[string]Document)
		for _, doc := range project.Documents {
			docs[doc.Path] = doc
		}
		return docs
	}
	docs := byPath(projectA)
	require.Len(t, docs, 6)
	require.Empty(t, docs["docs/self.md"].Links)
	require.True(t, docs["docs/large.md"].Oversize)
	require.Empty(t, docs["docs/large.md"].Body)
	require.Empty(t, docs["docs/large.md"].Frontmatter)
	require.Equal(t, "resolved", docs["docs/large.md"].Links[0].State)
	require.Len(t, projectA.Images, 1)
	require.Equal(t, "docs/img/p.png", projectA.Images[0].Path)

	var kinds []string
	for _, issue := range projectA.Issues {
		kinds = append(kinds, issue.Kind)
	}
	require.ElementsMatch(t, []string{"parse_error", "outside_root", "outside_root", "oversize"}, kinds)

	registry := byPath(projectB)
	require.Len(t, registry, 4)
	require.Equal(t, `["b","DUP"]`, registry["docs/dup1.md"].Key)
	require.Regexp(t, `^\["b","DUP~[0-9a-f]{8}"\]$`, registry["docs/dup2.md"].Key)
	require.Len(t, projectB.Issues, 1)
	require.Equal(t, "duplicate_id", projectB.Issues[0].Kind)
	require.Contains(t, docs["docs/broken.md"].Links, Link{
		Origin: "depends_on", Raw: "b:DUP", Project: "b", ID: "DUP", Key: registry["docs/dup1.md"].Key, State: "ambiguous",
	})
	require.Contains(t, docs["docs/broken.md"].Links, Link{
		Origin: "depends_on", Raw: "a:a.prd", Project: "a", ID: "a.prd", Key: `["a","a.prd"]`, State: "resolved",
	})
	feature := docs["docs/feat.md"]
	require.Len(t, feature.Links, 7)
	require.Contains(t, feature.Links, Link{
		Origin: "inputs", Raw: "refs:b:FEAT-1", Project: "b", ID: "FEAT-1", Key: `["b","FEAT-1"]`, State: "resolved",
	})
	require.Contains(t, feature.Links, Link{
		Origin: "inputs", Raw: "node:a.prd", Project: "a", ID: "a.prd", Key: `["a","a.prd"]`, State: "resolved",
	})
	require.Contains(t, feature.Links, Link{
		Origin: "links", Kind: "informed_by", Raw: "b:SD-1", Project: "b", ID: "SD-1", Key: `["b","SD-1"]`, State: "resolved",
	})

	require.Equal(t, []Unresolved{
		{Project: "a", Path: "docs/broken.md", DocID: "BROKEN", Reference: "FEAT-9", Reason: "not found"},
		{Project: "a", Path: "docs/broken.md", DocID: "BROKEN", Reference: "SD-1", Reason: "not found", Suggestions: []Suggestion{{Ref: "b:SD-1", Title: "B Design"}}},
		{Project: "a", Path: "docs/broken.md", DocID: "BROKEN", Reference: "b:DUP", Reason: `defined more than once in "b"`},
		{Project: "a", Path: "docs/broken.md", DocID: "BROKEN", Reference: "b:NOPE", Reason: `not found in "b"`},
		{Project: "a", Path: "docs/broken.md", DocID: "BROKEN", Reference: "c:X", Reason: `project "c" is not loaded`},
		{Project: "a", Path: "docs/feat.md", DocID: "FEAT-1", Reference: "No Such Page", Reason: "not found"},
		{Project: "a", Path: "docs/images.md", DocID: "images", Reference: "sd-1", Reason: "not found", Suggestions: []Suggestion{{Ref: "b:SD-1", Title: "B Design"}}},
	}, set.Unresolved)
}

func TestScanRecheck(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*testing.T, string)
	}{
		{"added document", func(t *testing.T, dir string) {
			writeFixture(t, dir, "docs/new.md", "---\nddx: {id: added}\n---\n")
		}},
		{"removed document", func(t *testing.T, dir string) {
			require.NoError(t, os.Remove(filepath.Join(dir, "docs", "prd.md")))
		}},
		{"edited document", func(t *testing.T, dir string) {
			writeFixture(t, dir, "docs/prd.md", "---\nddx: {id: a.prd}\n---\n# Changed\n")
		}},
		{"changed config", func(t *testing.T, dir string) {
			writeFixture(t, dir, helixConfig, "flows: [{root: docs}] # changed\n")
		}},
		{"changed image", func(t *testing.T, dir string) {
			writeFixture(t, dir, "docs/img/p.png", "changed image bytes")
		}},
		{"removed image", func(t *testing.T, dir string) {
			require.NoError(t, os.Remove(filepath.Join(dir, "docs", "img", "p.png")))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configs := testCorpora(t)
			writeFixture(t, configs[0].Path, "docs/dirty.txt", "keep git dirty in both passes")
			var calls int
			set, err := load(t.Context(), configs, func() {
				calls++
				if calls == 1 {
					tc.change(t, configs[0].Path)
				}
			})
			require.NoError(t, err)
			require.NotNil(t, set)
			require.Equal(t, 2, calls)
		})
	}

	configs := testCorpora(t)
	var calls int
	result, err := load(context.Background(), configs, func() {
		calls++
		writeFixture(t, configs[0].Path, "docs/prd.md",
			"---\nddx: {id: a.prd}\n---\n"+strings.Repeat("changed", calls))
	})
	require.NoError(t, err)
	require.Len(t, result.Projects, 1)
	require.Equal(t, "b", result.Projects[0].Name)
	require.Len(t, result.Failures, 1)
	require.Equal(t, "a", result.Failures[0].Name)
	require.ErrorContains(t, result.Failures[0].Err, "checkout changed during scan")
	require.Equal(t, 2, calls)
}

func TestScanFileFailures(t *testing.T) {
	dir := t.TempDir()
	peer := t.TempDir()
	writeFixture(t, dir, helixConfig, "flows: [{root: docs}, {root: docs/ok.md/under-file}, {root: loop-root}]\n")
	writeFixture(t, peer, helixConfig, "flows: [{root: docs}]\n")
	writeFixture(t, peer, "docs/peer.md", "---\nddx: {id: peer}\n---\n")
	writeFixture(t, dir, "docs/ok.md", "---\nddx: {id: ok}\n---\n# Good\n")
	writeFixture(t, dir, "docs/images.md", "---\nddx: {id: images}\n---\n"+
		"![file](ok.md/pic.png) ![loop](loop.png) ![long]("+strings.Repeat("x", 300)+".png)\n")
	writeFixture(t, dir, "docs/openers.md", "---\nddx: {id: openers}\n---\n"+strings.Repeat("![", 100_000)+"]")
	writeFixture(t, dir, "docs/brackets.md", "---\nddx: {id: brackets}\n---\n![a](p.png)\n"+strings.Repeat("[", 200_000))
	writeFixture(t, dir, "docs/links.md", "---\nddx: {id: links}\n---\n![a](p.png)\n"+strings.Repeat("[a](", 100_000))
	writeFixture(t, dir, "docs/spaces.md", "---\nddx: {id: spaces}\n---\n![a](p.png)"+strings.Repeat(" ", 100_000)+"x")
	writeFixture(t, dir, "docs/escaped.md", "---\nddx: {id: escaped}\n---\n![a](p.png)\n"+strings.Repeat("[", 400)+strings.Repeat("\\", 8_000))
	writeFixture(t, dir, "docs/unclosed.md", "---\nddx: {id: unclosed}\n# Missing closing line\n")
	writeFixture(t, dir, "docs/title.md", "---\nddx: {id: title}\n---\n# "+strings.Repeat("📝", 270_000)+"\n")
	writeFixture(t, dir, "docs/huge.md", "---\nddx: {id: huge}\n---\n")
	require.NoError(t, os.Truncate(filepath.Join(dir, "docs", "huge.md"), maxScanBytes+1))
	for _, name := range []string{"loop-root", "docs/loop.md", "docs/loop.png", "docs/loop-dir"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		linkFixture(t, path, path)
	}
	linkFixture(t, filepath.Join(dir, "docs"), filepath.Join(dir, "docs", "directory.md"))

	writeFixture(t, dir, "docs/noaccess.md", "---\nddx: {id: noaccess}\n---\n")
	writeFixture(t, dir, "docs/closed/inside.md", "---\nddx: {id: closed}\n---\n")
	checkAccess := runtime.GOOS != "windows" && os.Geteuid() != 0
	if checkAccess {
		for _, path := range []string{filepath.Join(dir, "docs", "closed"), filepath.Join(dir, "docs", "noaccess.md")} {
			require.NoError(t, os.Chmod(path, 0))
			t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
		}
	}

	set, err := Load(t.Context(), []Config{{Name: "a", Path: dir}, {Name: "b", Path: peer}})
	require.NoError(t, err)
	require.Len(t, set.Projects, 2)
	require.Empty(t, set.Failures)
	a := set.Projects[0]
	require.Empty(t, a.Images)
	docs := make(map[string]Document)
	for _, doc := range a.Documents {
		docs[doc.ID] = doc
	}
	require.Equal(t, "Good", docs["ok"].Title)
	require.NotContains(t, docs, "huge")
	require.NotContains(t, docs, "loop")
	require.Len(t, docs["title"].Title, maxTitleBytes)
	require.True(t, utf8.ValidString(docs["title"].Title))
	issues := make(map[string][]string)
	for _, issue := range a.Issues {
		issues[issue.Path] = append(issues[issue.Path], issue.Kind)
	}
	require.ElementsMatch(t, []string{"image_error", "image_error", "image_error"}, issues["docs/images.md"])
	for _, file := range []string{"openers.md", "brackets.md", "links.md", "spaces.md", "escaped.md"} {
		require.Contains(t, issues["docs/"+file], "reference_budget")
	}
	require.Contains(t, issues["docs/unclosed.md"], "parse_error")
	require.Contains(t, issues["docs/loop.md"], "scan_error")
	require.Contains(t, issues["docs/loop-dir"], "scan_error")
	require.Contains(t, issues["docs/directory.md"], "scan_error")
	require.Contains(t, issues["docs/ok.md/under-file"], "invalid_root")
	require.Contains(t, issues["loop-root"], "invalid_root")
	require.Contains(t, issues["docs/huge.md"], "oversize")
	if checkAccess {
		require.Contains(t, issues["docs/noaccess.md"], "scan_error")
		require.Contains(t, issues["docs/closed"], "scan_error")
	}
}

func TestAuditSkipsScannerFixtures(t *testing.T) {
	graph, err := docgraph.BuildGraph("testdata")
	require.NoError(t, err)
	require.Empty(t, graph.Documents)
	require.Empty(t, graph.Issues)
}

func testCorpora(t *testing.T) []Config {
	t.Helper()
	dir := t.TempDir()
	var configs []Config
	for _, name := range []string{"a", "b"} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.CopyFS(path, os.DirFS("testdata/.corpora/corpus-"+name)))
		testgit.Init(t, path)
		testgit.Run(t, path, "add", ".")
		testgit.Run(t, path, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.com", "commit", "-qm", "fixture")
		configs = append(configs, Config{Name: name, Path: path})
	}
	return configs
}

func writeFixture(t *testing.T, dir, rel, contents string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))
}

func linkFixture(t *testing.T, source, target string) {
	t.Helper()
	err := os.Symlink(source, target)
	if err != nil && runtime.GOOS == "windows" {
		t.Skipf("creating symlinks on Windows: %v", err)
	}
	require.NoError(t, err)
}

// TestScanDoesNotExecuteUntrustedGitConfig hardens ddx doc browse against
// untrusted checkouts: a project repo whose core.fsmonitor (or hooks) is
// configured to run a command must not have that command executed by the
// git invocations the scanner makes. The marker script writes a file on
// every invocation; after Load, the marker must not exist while the scan
// itself still succeeds against the normal repo contents.
func TestScanDoesNotExecuteUntrustedGitConfig(t *testing.T) {
	repo := t.TempDir()
	gitRun := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		require.NoError(t, err, "git %v:\n%s", args, out)
	}
	gitRun("init", "-q")
	writeFixture(t, repo, "docs/u.md", "---\nddx: {id: u}\n---\n# U\n")
	gitRun("add", "docs/u.md")
	gitRun("-c", "user.email=t@t.test", "-c", "user.name=t", "commit", "-q", "-m", "u")

	marker := filepath.Join(repo, "..", "fsmon-marker.txt")
	script := filepath.Join(repo, "..", "fsmon.sh")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\necho executed >> "+marker+"\n"), 0o755))
	gitRun("config", "core.fsmonitor", script)

	set, err := Load(t.Context(), []Config{{Name: "untrusted", Path: repo}})
	require.NoError(t, err)
	require.Len(t, set.Projects, 1)
	project := set.Projects[0]
	require.Len(t, project.Commit, 40)
	require.False(t, project.Dirty)
	require.Contains(t, byProjectDocPaths(project), "docs/u.md")

	_, statErr := os.Stat(marker)
	require.ErrorIs(t, statErr, os.ErrNotExist,
		"scanner executed the checkout-configured core.fsmonitor helper")
}

func byProjectDocPaths(project Project) []string {
	paths := make([]string, 0, len(project.Documents))
	for _, doc := range project.Documents {
		paths = append(paths, doc.Path)
	}
	return paths
}

func TestScanReportsSubmoduleChanges(t *testing.T) {
	root := t.TempDir()
	gitRun := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{
			"-c", "user.email=t@t.test", "-c", "user.name=t",
			"-c", "commit.gpgsign=false", "-c", "protocol.file.allow=always",
		}, args...)...)
		cmd.Dir, cmd.Env = dir, internalgit.CleanEnv()
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v:\n%s", args, out)
	}
	source, repo := filepath.Join(root, "source"), filepath.Join(root, "repo")
	gitRun(root, "init", "-q", source)
	writeFixture(t, source, "s.md", "---\nddx: {id: s}\n---\n# S\n")
	gitRun(source, "add", "s.md")
	gitRun(source, "commit", "-q", "-m", "s")
	gitRun(root, "init", "-q", repo)
	gitRun(repo, "submodule", "add", "-q", source, "docs/sub")
	gitRun(repo, "commit", "-q", "-m", "sub")

	load := func() Project {
		t.Helper()
		set, err := Load(t.Context(), []Config{{Name: "p", Path: repo}})
		require.NoError(t, err)
		require.Len(t, set.Projects, 1)
		return set.Projects[0]
	}
	require.False(t, load().Dirty)
	writeFixture(t, repo, "docs/sub/s.md", "---\nddx: {id: s}\n---\n# Changed\n")
	require.True(t, load().Dirty)
}
