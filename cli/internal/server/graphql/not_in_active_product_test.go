package graphql_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
)

func graphqlRaw(t *testing.T, h http.Handler, query string) string {
	t.Helper()
	rawBody, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/graphql", bytes.NewReader(rawBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	return w.Body.String()
}

func TestUnimplementedQueryReturnsError(t *testing.T) {
	workDir, store := setupIntegrationDir(t)
	h := newGQLHandler(newTestStateProvider(workDir, store), workDir, nil)
	body := graphqlRaw(t, h, `{ beadDepTree(beadID: "x") }`)
	if !strings.Contains(body, "not in the active product") {
		t.Fatalf("body: %s", body)
	}
}

func TestAdvertisedMutationsDoNotQueue(t *testing.T) {
	workDir, store := setupIntegrationDir(t)
	h := newGQLHandler(newTestStateProvider(workDir, store), workDir, nil)
	for _, query := range []string{
		`mutation { workerDispatch(kind: "realign-specs", projectId: "p") { id } }`,
		`mutation { workerDispatch(kind: "run-checks", projectId: "p") { id } }`,
		`mutation { comparisonDispatch(arms: [{ model: "m", prompt: "p" }]) { id } }`,
	} {
		body := graphqlRaw(t, h, query)
		if !strings.Contains(body, "not in the active product") {
			t.Fatalf("query %s body %s", query, body)
		}
	}
	matches, err := filepath.Glob(filepath.Join(workDir, ddxroot.DirName, "comparisons", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("comparisonDispatch wrote %v", matches)
	}
}
