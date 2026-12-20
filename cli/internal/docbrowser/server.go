// Package docbrowser serves the local-first document browser on loopback.
package docbrowser

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const DefaultPort = 47100
const maxRequestBodyBytes = 64 * 1024

const contentSecurityPolicy = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; worker-src 'self'; manifest-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

type Options struct {
	Port int // Zero selects a free port.
	App  fs.FS
}

type Server struct {
	listener net.Listener
	http     *http.Server
	api      *http.ServeMux
	app      fs.FS
	host     string
	origin   string
	tokens   tokens
}

// Listen reserves the requested loopback port. Serve starts accepting requests.
func Listen(o Options) (*Server, error) {
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(o.Port)))
	if err != nil {
		return nil, err
	}
	s := &Server{
		listener: listener,
		api:      http.NewServeMux(),
		app:      o.App,
		host:     listener.Addr().String(),
	}
	s.origin = "http://" + s.host
	// Keep unmatched methods and paths inside the API namespace as 404s.
	s.api.HandleFunc("/", http.NotFound)
	s.http = &http.Server{
		Handler:                      s.Handler(),
		ReadHeaderTimeout:            5 * time.Second,
		IdleTimeout:                  15 * time.Second,
		DisableGeneralOptionsHandler: true,
	}
	return s, nil
}

// Close releases a listener that was reserved before Serve.
func (s *Server) Close() error { return s.listener.Close() }

// HandleAPI registers a handler under /api/. The listener enforces session
// authentication before calling it.
func (s *Server) HandleAPI(pattern string, h http.Handler) {
	fields := strings.Fields(pattern)
	if len(fields) == 0 || len(fields) > 2 || !strings.HasPrefix(fields[len(fields)-1], "/api/") {
		panic("docbrowser: API pattern must be under /api/")
	}
	s.api.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.tokens.authorize(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if limitRequestBody(w, r) {
			h.ServeHTTP(w, r)
		}
	}))
}

func (s *Server) LaunchURL() string {
	return s.origin + "/#t=" + s.tokens.launch()
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(s.serveHTTP)
}

// Serve stops accepting requests and shuts down the listener on cancellation.
func (s *Server) Serve(ctx context.Context) error {
	baseCtx, cancelBase := context.WithCancel(context.Background())
	defer cancelBase()
	s.http.BaseContext = func(net.Listener) context.Context { return baseCtx }
	done := make(chan error, 1)
	go func() { done <- s.http.Serve(s.listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.http.Shutdown(shutdown); err != nil {
			cancelBase()
			closeErr := s.http.Close()
			if !errors.Is(err, context.DeadlineExceeded) {
				return errors.Join(err, closeErr)
			}
			if closeErr != nil {
				return closeErr
			}
		}
		err := <-done
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")

	path := r.URL.Path
	session := path == "/session"
	api := path == "/api" || strings.HasPrefix(path, "/api/")
	if session || api {
		w.Header().Set("Cache-Control", "no-store")
	}
	if r.Host != s.host {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodPost && (session || api) {
		origins := r.Header.Values("Origin")
		if len(origins) != 1 || origins[0] != s.origin {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
	}
	if path != "/" && (!strings.HasPrefix(path, "/") || !fs.ValidPath(path[1:])) {
		http.NotFound(w, r)
		return
	}

	switch {
	case session && r.Method == http.MethodPost:
		if limitRequestBody(w, r) {
			s.tokens.exchange(w, r)
		}
	case session:
		http.NotFound(w, r)
	case api:
		s.api.ServeHTTP(w, r)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		s.serveStatic(w, r)
	default:
		http.NotFound(w, r)
	}
}

func limitRequestBody(w http.ResponseWriter, r *http.Request) bool {
	if r.ContentLength > maxRequestBodyBytes {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return false
	}
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	}
	return true
}
