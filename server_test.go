package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"tangled.org/dunkirk.sh/pear/internal/cache"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	c, err := cache.New(filepath.Join(t.TempDir(), "pear.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	tmpl, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	return &Server{cache: c, templates: tmpl}
}

func get(s *Server, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.routes().ServeHTTP(w, httptest.NewRequest("GET", target, nil))
	return w
}

func TestHealth(t *testing.T) {
	s := newTestServer(t)
	if w := get(s, "/health"); w.Code != http.StatusOK || w.Body.String() != "ok\n" {
		t.Errorf("working database: got %d %q", w.Code, w.Body)
	}
	s.cache.Close()
	if w := get(s, "/health"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("broken database: got %d, want 503", w.Code)
	}
}
