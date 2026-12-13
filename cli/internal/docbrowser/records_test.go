package docbrowser

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
	"github.com/stretchr/testify/require"
)

func TestScanRecordsEscapesNULInDiagnostics(t *testing.T) {
	set := &scan.Set{
		Projects: []scan.Project{{
			Name: "healthy",
			Issues: []scan.Issue{{
				Kind: "invalid_root", Path: "do\x00cs", Message: "invalid value a\x00b",
			}},
		}},
		Failures: []scan.ProjectFailure{{
			Name: "broken", Err: errors.New("invalid root do\x00cs"),
		}},
	}
	_, records, err := scanRecords(set)
	require.NoError(t, err)
	require.Equal(t, []issueRecord{
		{Project: "healthy", Kind: "invalid_root", Path: `do\0cs`, Message: `invalid value a\0b`},
		{Project: "broken", Kind: "project_scan_error", Path: ".", Message: `invalid root do\0cs`},
	}, records.Issues)
	require.Equal(t, []failedProjectRecord{{Name: "broken", Reason: `invalid root do\0cs`}}, records.FailedProjects)
}

// TestPublishFingerprintPerField pins that every field the fingerprint hashes
// actually moves it: a change in any published piece must look different to
// the unchanged-refresh gate, or the gate would skip a real update. ScannedAt
// is wall-clock noise and must not move it.
func TestPublishFingerprintPerField(t *testing.T) {
	base := func() ([]graphstore.Project, []string, localRecords) {
		doc := graphstore.Node{Ref: graphstore.Ref{Type: "document", Key: [2]string{"p", "doc"}}, Fields: json.RawMessage(`{"path":"doc.md","title":"Doc"}`)}
		other := graphstore.Node{Ref: graphstore.Ref{Type: "document", Key: [2]string{"p", "two"}}, Fields: json.RawMessage(`{"path":"two.md","title":"Two"}`)}
		link := graphstore.Link{Ref: graphstore.Ref{Type: "depends_on", Key: [2]string{"p", "a/b"}}, Source: doc.Ref, Target: other.Ref, Fields: json.RawMessage(`{"origin":"scan"}`)}
		projects := []graphstore.Project{{Name: "p", Nodes: []graphstore.Node{doc, other}, Links: []graphstore.Link{link}}}
		retain := []string{"q"}
		local := localRecords{
			Projects:       []projectRecord{{Name: "p", Revision: "rev1", Dirty: false, ScannedAt: time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)}},
			FailedProjects: []failedProjectRecord{{Name: "q", Reason: "missing root"}},
			Content:        []contentRecord{{Key: [2]string{"p", "doc"}, Frontmatter: "---\n---\n", Body: "# Doc"}},
			Issues:         []issueRecord{{Project: "p", Path: "doc.md", Kind: "invalid_root", Message: "bad"}},
			Assets:         []assetRecord{{Project: "p", Path: "img.png", Data: []byte("png"), Documents: []string{"doc"}}},
		}
		return projects, retain, local
	}
	stableProjects, stableRetain, stableLocal := base()
	stable := publishFingerprint(stableProjects, stableRetain, stableLocal)
	require.NotEmpty(t, stable)

	cases := []struct {
		name   string
		mutate func([]graphstore.Project, []string, *localRecords)
	}{
		{"project name", func(p []graphstore.Project, _ []string, _ *localRecords) { p[0].Name = "r" }},
		{"node key", func(p []graphstore.Project, _ []string, _ *localRecords) {
			p[0].Nodes[0].Ref.Key = [2]string{"p", "docs"}
		}},
		{"node fields", func(p []graphstore.Project, _ []string, _ *localRecords) {
			p[0].Nodes[0].Fields = json.RawMessage(`{"path":"doc.md","title":"Renamed"}`)
		}},
		{"link key", func(p []graphstore.Project, _ []string, _ *localRecords) {
			p[0].Links[0].Ref.Key = [2]string{"p", "a/c"}
		}},
		{"retain list", func(_ []graphstore.Project, r []string, _ *localRecords) { r[0] = "z" }},
		{"revision", func(_ []graphstore.Project, _ []string, l *localRecords) { l.Projects[0].Revision = "rev2" }},
		{"dirty flag", func(_ []graphstore.Project, _ []string, l *localRecords) { l.Projects[0].Dirty = true }},
		{"failed project reason", func(_ []graphstore.Project, _ []string, l *localRecords) { l.FailedProjects[0].Reason = "denied" }},
		{"content frontmatter", func(_ []graphstore.Project, _ []string, l *localRecords) {
			l.Content[0].Frontmatter = "---\nx: 1\n---\n"
		}},
		{"content body", func(_ []graphstore.Project, _ []string, l *localRecords) { l.Content[0].Body = "# Changed" }},
		{"issue message", func(_ []graphstore.Project, _ []string, l *localRecords) { l.Issues[0].Message = "worse" }},
		{"asset data", func(_ []graphstore.Project, _ []string, l *localRecords) { l.Assets[0].Data = []byte("jpeg") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projects, retain, local := base()
			tc.mutate(projects, retain, &local)
			require.NotEqual(t, stable, publishFingerprint(projects, retain, local))
		})
	}

	t.Run("scanned_at does not move it", func(t *testing.T) {
		projects, retain, local := base()
		local.Projects[0].ScannedAt = local.Projects[0].ScannedAt.Add(time.Hour)
		require.Equal(t, stable, publishFingerprint(projects, retain, local))
	})

	t.Run("an unmarshalable publication always publishes", func(t *testing.T) {
		projects, retain, local := base()
		// A truncated RawMessage cannot marshal; the fingerprint returns "" so
		// the gate never mistakes an erroring publication for unchanged.
		projects[0].Nodes[0].Fields = json.RawMessage(`{"path":`)
		require.Empty(t, publishFingerprint(projects, retain, local))
	})
}
