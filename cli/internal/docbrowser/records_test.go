package docbrowser

import (
	"errors"
	"testing"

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
