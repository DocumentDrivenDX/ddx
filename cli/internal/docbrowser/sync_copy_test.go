package docbrowser

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
	"github.com/stretchr/testify/require"
)

func TestWireCopySync(t *testing.T) {
	skipUnlessTrussHost(t)
	client := newSyncClient(t)
	root := t.TempDir()
	store, err := graphstore.OpenTruss(t.Context(), filepath.Join(root, "store"), filepath.Join(root, "cache"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	s := newSync(client.server, store, []scan.Config{{Name: "p"}}, func(context.Context, []scan.Config) (*scan.Set, error) {
		return &scan.Set{Projects: []scan.Project{{Name: "p", Documents: []scan.Document{{
			ID: "one", Key: `["p","one"]`, Path: "docs/one.md", Title: "One", Body: "# One",
		}}}}}, nil
	}, nil)
	require.NoError(t, s.Refresh(t.Context()))
	read := func(position string) [][]byte {
		got := client.post("/api/sync", jsonBytes(t, syncRequest{Format: copySyncFormat, Position: position}), true)
		require.Equal(t, http.StatusOK, got.Code)
		require.Equal(t, "application/x-ndjson", got.Header().Get("Content-Type"))
		require.True(t, bytes.HasSuffix(got.Body.Bytes(), []byte("\n")))
		return bytes.Split(bytes.TrimSuffix(got.Body.Bytes(), []byte("\n")), []byte("\n"))
	}
	lines := read("")
	require.Len(t, lines, 3)
	require.Contains(t, string(lines[0]), `"reset":true`)
	require.Contains(t, string(lines[0]), `"source":"truss 0.2.0"`)
	require.Contains(t, string(lines[0]), `"body":"# One"`)
	require.JSONEq(t, `{"node":{"type":["ddx-doc-browser","docs","Document"],"key":[{"kind":"string","text":"p"},{"kind":"string","text":"one"}],"values":{"payload":{"kind":"string","text":"{\"path\":\"docs/one.md\",\"title\":\"One\"}"}},"version":"1"}}`, string(lines[1]))
	var end struct {
		Position string
		Items    int
	}
	require.NoError(t, json.Unmarshal(lines[2], &end))
	require.Equal(t, 1, end.Items)
	require.NotEmpty(t, end.Position)
	unchanged := read(end.Position)
	require.Len(t, unchanged, 1)
	require.JSONEq(t, string(jsonBytes(t, map[string]any{"position": end.Position, "items": 0})), string(unchanged[0]))
}

// TestSyncRejectsLegacyFormat pins the contract for stale clients: the server
// publishes one format and answers anything else with a machine-readable
// conflict instead of degrading to another store or encoding.
func TestSyncRejectsLegacyFormat(t *testing.T) {
	skipUnlessTrussHost(t)
	client := newSyncClient(t)
	root := t.TempDir()
	store, err := graphstore.OpenTruss(t.Context(), filepath.Join(root, "store"), filepath.Join(root, "cache"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	s := newSync(client.server, store, []scan.Config{{Name: "p"}}, func(context.Context, []scan.Config) (*scan.Set, error) {
		return sampleScan("p", "# Body"), nil
	}, nil)
	require.NoError(t, s.Refresh(t.Context()))
	for _, format := range []int{0, 1, 3} {
		r := client.post("/api/sync", jsonBytes(t, syncRequest{Format: format}), true)
		require.Equal(t, http.StatusConflict, r.Code)
		require.JSONEq(t, string(jsonBytes(t, map[string]any{"error": "format", "format": copySyncFormat})), r.Body.String())
	}
}

func TestRefreshTimeoutMessage(t *testing.T) {
	s := &Sync{
		load: func(context.Context, []scan.Config) (*scan.Set, error) {
			return nil, context.DeadlineExceeded
		},
	}
	reply := httptest.NewRecorder()
	s.handleRefresh(reply, httptest.NewRequest(http.MethodPost, "/api/refresh", nil))
	require.Equal(t, http.StatusGatewayTimeout, reply.Code)
	require.Contains(t, reply.Body.String(), "ddx took too long to refresh the library. Try Refresh.")
}
