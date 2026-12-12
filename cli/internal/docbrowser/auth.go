package docbrowser

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
)

type token [32]byte

func newToken() token {
	var value token
	rand.Read(value[:])
	return value
}

func (t token) encode() string {
	return base64.RawURLEncoding.EncodeToString(t[:])
}

func bearer(r *http.Request) (token, bool) {
	var value token
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return value, false
	}
	scheme, encoded, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || len(encoded) != base64.RawURLEncoding.EncodedLen(len(value)) {
		return value, false
	}
	n, err := base64.RawURLEncoding.Strict().Decode(value[:], []byte(encoded))
	return value, err == nil && n == len(value)
}

type tokens struct {
	mu       sync.Mutex
	launches []token
	sessions []token
}

func (t *tokens) launch() string {
	value := newToken()
	t.mu.Lock()
	t.launches = append(t.launches, value)
	t.mu.Unlock()
	return value.encode()
}

func (t *tokens) exchange(w http.ResponseWriter, r *http.Request) {
	launch, ok := bearer(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	session, ok := t.redeem(launch)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Token string `json:"token"`
	}{Token: session.encode()})
}

func (t *tokens) redeem(launch token) (token, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, value := range t.launches {
		if subtle.ConstantTimeCompare(value[:], launch[:]) == 1 {
			t.launches = slices.Delete(t.launches, i, i+1)
			session := newToken()
			t.sessions = append(t.sessions, session)
			return session, true
		}
	}
	return token{}, false
}

func (t *tokens) authorize(r *http.Request) bool {
	value, ok := bearer(r)
	if !ok {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, session := range t.sessions {
		if subtle.ConstantTimeCompare(session[:], value[:]) == 1 {
			return true
		}
	}
	return false
}
