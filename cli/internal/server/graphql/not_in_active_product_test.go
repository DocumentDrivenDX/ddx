package graphql_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
	if w.Code != http.StatusOK && w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected GraphQL response, got %d: %s", w.Code, w.Body.String())
	}
	return w.Body.String()
}

func TestUnsupportedGraphQLFieldsAreAbsent(t *testing.T) {
	workDir, store := setupIntegrationDir(t)
	h := newGQLHandler(newTestStateProvider(workDir, store), workDir, nil)

	for _, tc := range []struct{ field, operation string }{
		{"beadDepTree", `{ beadDepTree(beadID: "x") }`},
		{"health", `{ health { __typename } }`},
		{"ready", `{ ready { __typename } }`},
		{"metricsSummary", `{ metricsSummary { __typename } }`},
		{"metricsCost", `{ metricsCost { __typename } }`},
		{"metricsCycleTime", `{ metricsCycleTime { __typename } }`},
		{"metricsRework", `{ metricsRework { __typename } }`},
		{"comparisonDispatch", `mutation { comparisonDispatch(arms: []) { id } }`},
		{"artifactRegenerate", `mutation { artifactRegenerate(artifactId: "x") { runId } }`},
	} {
		body := graphqlRaw(t, h, tc.operation)
		var response struct {
			Errors []struct {
				Message    string
				Extensions struct{ Code string }
			}
		}
		if err := json.Unmarshal([]byte(body), &response); err != nil {
			t.Fatalf("decode GraphQL response for %s: %v", tc.field, err)
		}
		if len(response.Errors) != 1 ||
			response.Errors[0].Extensions.Code != "GRAPHQL_VALIDATION_FAILED" ||
			!strings.HasPrefix(response.Errors[0].Message, `Cannot query field "`+tc.field+`"`) {
			t.Errorf("expected schema validation error for %s: %s", tc.field, body)
		}
	}
}

func TestAdvertisedMutationsDoNotQueue(t *testing.T) {
	workDir, store := setupIntegrationDir(t)
	h := newGQLHandler(newTestStateProvider(workDir, store), workDir, nil)
	for _, query := range []string{
		`mutation { workerDispatch(kind: "realign-specs", projectId: "p") { id } }`,
		`mutation { workerDispatch(kind: "run-checks", projectId: "p") { id } }`,
	} {
		body := graphqlRaw(t, h, query)
		if !strings.Contains(body, "unsupported worker kind") {
			t.Fatalf("query %s body %s", query, body)
		}
	}
	for _, action := range []string{"realign-specs", "run-checks"} {
		body := graphqlRaw(t, h, `{ paletteSearch(query: "`+action+`") { actions { id } } }`)
		if !strings.Contains(body, `"actions":[]`) {
			t.Fatalf("palette search advertised disabled action %s: %s", action, body)
		}
	}
}
