package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestServerHealthProbeResumesOnHealthOKWithoutAgentSmoke(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/health" {
			t.Errorf("unexpected health probe request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	healthy, err := probeWorkerServerHealth(t.Context(), server.URL)
	if err != nil || !healthy {
		t.Fatalf("probeWorkerServerHealth() = %v, %v; want true, nil", healthy, err)
	}
}
