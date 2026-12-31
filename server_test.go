package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"tangled.org/dunkirk.sh/pear/internal/cache"
	"tangled.org/dunkirk.sh/pear/internal/extract"
	"tangled.org/dunkirk.sh/pear/internal/models"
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
	s := &Server{cache: c, templates: tmpl}
	s.jobs = newJobs(s.extract)
	return s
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

// A failed save must not send the loading page round in circles.
func TestRecipePageWhenSavingFails(t *testing.T) {
	s := newTestServer(t)
	s.cache.Close()
	release := make(chan struct{})
	runs := 0
	s.pipeline = func(context.Context, string) *extract.Result {
		runs++
		<-release
		return &extract.Result{Recipe: &models.Recipe{Name: "Unsaved Pie"}}
	}
	const page, status = "/example.com/pie", "/status?url=https%3A%2F%2Fexample.com%2Fpie"

	if got := get(s, status).Body.String(); !strings.Contains(got, "not started") {
		t.Errorf("status before the page: %s", got)
	}
	if w := get(s, page); !strings.Contains(w.Body.String(), "loading-spinner") {
		t.Errorf("first visit did not show the loading page: %d", w.Code)
	}
	if got := strings.TrimSpace(get(s, status).Body.String()); got != `{"ready":false}` {
		t.Errorf("status while running: %s", got)
	}
	close(release)
	<-s.jobs.get(pie).done
	if got := strings.TrimSpace(get(s, status).Body.String()); got != `{"ready":true}` {
		t.Errorf("status when done: %s", got)
	}
	if w := get(s, page); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Unsaved Pie") {
		t.Errorf("finished page: got %d without the recipe", w.Code)
	}
	if runs != 1 {
		t.Errorf("extracted %d times, want 1", runs)
	}
}

func TestFailedExtractionIsRemembered(t *testing.T) {
	s := newTestServer(t)
	runs := 0
	s.pipeline = func(context.Context, string) *extract.Result {
		runs++
		return &extract.Result{Error: errors.New("no recipe here")}
	}
	for _, target := range []string{"/cook?url=example.com/pie", "/export.cook?url=" + pie, "/example.com/pie"} {
		if w := get(s, target); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "no recipe here") {
			t.Errorf("%s: got %d", target, w.Code)
		}
	}
	if runs != 1 {
		t.Errorf("extracted %d times, want 1", runs)
	}
	if w := get(s, "/example.com/pie?refresh"); w.Code != http.StatusSeeOther {
		t.Errorf("refresh: got %d", w.Code)
	}
	if s.jobs.get(pie) != nil {
		t.Error("refresh kept the failure")
	}
}

func TestCookSavesTheRecipe(t *testing.T) {
	s := newTestServer(t)
	s.pipeline = func(context.Context, string) *extract.Result {
		return &extract.Result{Recipe: &models.Recipe{Name: "Pie"}}
	}
	if w := get(s, "/export.cook?url="+pie); w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "Pie.cook") {
		t.Fatalf("got %d %v", w.Code, w.Header())
	}
	if r := s.cached(pie); r == nil || r.Name != "Pie" {
		t.Errorf("saved %v", r)
	}
}
