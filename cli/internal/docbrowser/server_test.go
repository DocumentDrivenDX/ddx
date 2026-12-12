package docbrowser

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func browserForTest(t *testing.T, app fs.FS) (*Server, *url.URL, string) {
	t.Helper()
	s, err := Listen(Options{App: app})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.listener.Close() })
	link, err := url.Parse(s.LaunchURL())
	if err != nil {
		t.Fatal(err)
	}
	if link.Scheme != "http" || link.Hostname() != "127.0.0.1" || link.Port() == "" {
		t.Fatalf("unexpected launch URL origin: %s://%s", link.Scheme, link.Host)
	}
	launch, ok := strings.CutPrefix(link.Fragment, "t=")
	if !ok {
		t.Fatal("launch token missing")
	}
	assertToken(t, launch)
	link.Fragment = ""
	link.Path = ""
	return s, link, launch
}

func assertToken(t *testing.T, token string) {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 32 {
		t.Fatal("expected a 32-byte URL-safe token")
	}
}

func request(t *testing.T, s *Server, method, target, host, origin, authorization string, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, nil)
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: got status %d, want %d", method, target, w.Code, status)
	}

	const wantCSP = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; worker-src 'self'; manifest-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"
	for key, want := range map[string]string{
		"Content-Security-Policy": wantCSP,
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "same-origin",
	} {
		if got := w.Header().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	for key := range w.Header() {
		if strings.EqualFold(key, "Set-Cookie") || strings.HasPrefix(strings.ToLower(key), "access-control-") {
			t.Errorf("unexpected response header %q", key)
		}
	}
	return w
}

func signIn(t *testing.T, s *Server, link *url.URL, launch string) string {
	t.Helper()
	w := request(t, s, "POST", "/session", link.Host, link.String(), "Bearer "+launch, 200)
	var session struct{ Token string }
	if err := json.Unmarshal(w.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	assertToken(t, session.Token)
	if session.Token == launch {
		t.Fatal("session token reused the launch token")
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("session response must not be cached")
	}
	return session.Token
}

func TestSecRoutes(t *testing.T) {
	s, link, launch := browserForTest(t, nil)
	session := signIn(t, s, link, launch)
	for _, route := range []string{
		"PUT /api/documents/x", "PUT /api/docs/x",
		"POST /api/exec/run/x", "POST /api/agent/run",
		"POST /graphql", "POST /mcp", "GET /api/csrf-token",
	} {
		t.Run(route, func(t *testing.T) {
			method, path, _ := strings.Cut(route, " ")
			request(t, s, method, path, link.Host, link.String(), "Bearer "+session, 404)
		})
	}
}

func TestSecEdge(t *testing.T) {
	s, link, launch := browserForTest(t, fstest.MapFS{"index.html": {Data: []byte("app")}})
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	s.HandleAPI("POST /api/test", ok)
	s.HandleAPI("GET /api/test", ok)
	unknownToken := base64.RawURLEncoding.EncodeToString(make([]byte, 32))

	t.Run("loopback and port", func(t *testing.T) {
		if got := s.listener.Addr().String(); got != link.Host {
			t.Fatalf("listener = %q, launch host = %q", got, link.Host)
		}
		if DefaultPort != 47100 {
			t.Errorf("default port = %d", DefaultPort)
		}
		port, _ := strconv.Atoi(link.Port())
		if other, err := Listen(Options{Port: port}); err == nil {
			other.listener.Close()
			t.Error("started a second listener on a taken port")
		}
		addr, err := net.ResolveTCPAddr("tcp4", link.Host)
		if err != nil || !addr.IP.Equal(net.IPv4(127, 0, 0, 1)) {
			t.Errorf("listener address = %v, error = %v", addr, err)
		}
	})
	for _, tc := range []struct {
		name, method, path, host, origin, auth string
		code                                   int
	}{
		{"wrong host", "GET", "/", "localhost:" + link.Port(), "", "", 403},
		{"wrong port", "GET", "/", "127.0.0.1:0", "", "", 403},
		{"wrong session host", "POST", "/session", "localhost:" + link.Port(), link.String(), "Bearer " + launch, 403},
		{"missing session origin", "POST", "/session", link.Host, "", "Bearer " + launch, 403},
		{"foreign session origin", "POST", "/session", link.Host, "http://localhost:" + link.Port(), "Bearer " + launch, 403},
		{"missing launch header", "POST", "/session", link.Host, link.String(), "", 401},
		{"wrong launch token", "POST", "/session", link.Host, link.String(), "Bearer " + unknownToken, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request(t, s, tc.method, tc.path, tc.host, tc.origin, tc.auth, tc.code)
		})
	}

	session := signIn(t, s, link, launch)
	t.Run("wrong API host", func(t *testing.T) {
		request(t, s, "POST", "/api/test", "localhost:"+link.Port(), link.String(), "Bearer "+session, 403)
	})
	t.Run("launch is one use", func(t *testing.T) {
		request(t, s, "POST", "/session", link.Host, link.String(), "Bearer "+launch, 401)
		fresh, _ := url.Parse(s.LaunchURL())
		signIn(t, s, link, strings.TrimPrefix(fresh.Fragment, "t="))
	})

	for _, tc := range []struct {
		name, method, origin, auth string
		code                       int
	}{
		{"missing API origin", "POST", "", "Bearer " + session, 403},
		{"foreign API origin", "POST", "http://127.0.0.1:0", "Bearer " + session, 403},
		{"null API origin", "POST", "null", "Bearer " + session, 403},
		{"missing API token", "POST", link.String(), "", 401},
		{"wrong API token", "POST", link.String(), "Bearer " + unknownToken, 401},
		{"launch token is not an API token", "POST", link.String(), "Bearer " + launch, 401},
		{"API token needs Bearer scheme", "POST", link.String(), session, 401},
		{"valid POST", "POST", link.String(), "Bearer " + session, 204},
		{"GET needs a token", "GET", "", "", 401},
		{"valid GET", "GET", "", "Bearer " + session, 204},
		{"no preflight", "OPTIONS", link.String(), "", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(t, s, tc.method, "/api/test", link.Host, tc.origin, tc.auth, tc.code)
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Error("API response must not be cached")
			}
		})
	}
}

func TestRequestBodyLimitAndIdleTimeout(t *testing.T) {
	const limit = 64 * 1024
	s, link, launch := browserForTest(t, nil)
	if got := s.http.IdleTimeout; got != 15*time.Second {
		t.Fatalf("idle timeout = %v, want 15s", got)
	}

	const oversized = limit + 1
	bodyRequest := func(path, token string, size int, chunked bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(make([]byte, size)))
		r.Host = link.Host
		r.Header.Set("Origin", link.String())
		r.Header.Set("Authorization", "Bearer "+token)
		if chunked {
			r.ContentLength = -1
			r.TransferEncoding = []string{"chunked"}
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	if got := bodyRequest("/session", launch, oversized, false).Code; got != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized sign-in returned %d", got)
	}
	session := signIn(t, s, link, launch)
	calls := 0
	s.HandleAPI("POST /api/input", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, err := io.Copy(io.Discard, r.Body)
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		case err != nil:
			t.Errorf("reading request body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	if got := bodyRequest("/api/input", session, oversized, false).Code; got != http.StatusRequestEntityTooLarge || calls != 0 {
		t.Fatalf("oversized Content-Length returned %d with %d handler calls", got, calls)
	}
	if got := bodyRequest("/api/input", session, oversized, true).Code; got != http.StatusRequestEntityTooLarge || calls != 1 {
		t.Fatalf("oversized chunked request returned %d with %d handler calls", got, calls)
	}
	if got := bodyRequest("/api/input", session, limit, false).Code; got != http.StatusNoContent {
		t.Errorf("body at the limit returned %d", got)
	}
}

func TestServeStopsOnCancellation(t *testing.T) {
	s, link, _ := browserForTest(t, fstest.MapFS{"index.html": {Data: []byte("app")}})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(link.String())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("listener returned status %d", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("listener did not stop")
	}
}

func TestServeStopsNormallyWithAnActiveConnection(t *testing.T) {
	s, link, launch := browserForTest(t, nil)
	session := signIn(t, s, link, launch)
	active := make(chan struct{})
	s.HandleAPI("POST /api/hold", http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(active)
		<-r.Context().Done()
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()

	conn, err := net.DialTimeout("tcp", link.Host, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := fmt.Fprintf(conn, "POST /api/hold HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nAuthorization: Bearer %s\r\nContent-Length: 0\r\n\r\n", link.Host, link.String(), session); err != nil {
		t.Fatal(err)
	}
	select {
	case <-active:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not reach the handler")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cancellation with an active connection returned %v", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("listener did not stop")
	}
}

func TestStatic(t *testing.T) {
	var compressed bytes.Buffer
	zip := gzip.NewWriter(&compressed)
	if _, err := zip.Write([]byte("wasm fixture")); err != nil {
		t.Fatal(err)
	}
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}
	app := fstest.MapFS{
		"index.html":         {Data: []byte("browser app")},
		"assets/app.wasm.gz": {Data: compressed.Bytes()},
		"assets/plain.js":    {Data: []byte("raw"), Mode: 0444},
		"assets/plain.js.gz": {Data: compressed.Bytes()},
	}
	s, link, _ := browserForTest(t, app)
	for _, path := range []string{"/../index.html", "/%2e%2e/index.html", "/assets/../index.html", "/assets//plain.js", "/assets/app.wasm.gz", "/assets", "/unknown"} {
		t.Run(path, func(t *testing.T) {
			request(t, s, "GET", path, link.Host, "", "", 404)
		})
	}
	for _, tc := range []struct {
		method, path, contentType, encoding, body string
	}{
		{"GET", "/", "text/html; charset=utf-8", "", "browser app"},
		{"GET", "/assets/app.wasm", "application/wasm", "gzip", compressed.String()},
		{"HEAD", "/assets/app.wasm", "application/wasm", "gzip", ""},
		{"GET", "/assets/plain.js", "text/javascript", "", "raw"},
	} {
		w := request(t, s, tc.method, tc.path, link.Host, "", "", 200)
		if w.Header().Get("Content-Type") != tc.contentType || w.Header().Get("Content-Encoding") != tc.encoding ||
			w.Header().Get("Cache-Control") != "no-cache" || w.Body.String() != tc.body {
			t.Errorf("%s %s: incorrect headers or body: %v", tc.method, tc.path, w.Header())
		}
	}

	for _, app := range []fs.FS{nil, fstest.MapFS{}} {
		missing, link, _ := browserForTest(t, app)
		w := request(t, missing, "GET", "/", link.Host, "", "", 503)
		if strings.TrimSpace(w.Body.String()) != "browser app not built" {
			t.Errorf("unexpected missing bundle message: %q", w.Body)
		}
	}
}
