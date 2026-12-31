package main

import (
	"bytes"
	"encoding/json"
	"html/template"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })

	s := &Server{templates: template.Must(template.New("").Parse(
		`{{define "good"}}<p>{{.Name}}</p>{{end}}{{define "broken"}}<p>half a page{{.Missing}}</p>{{end}}`))}
	data := struct{ Name string }{"pear"}

	w := httptest.NewRecorder()
	s.render(w, http.StatusBadGateway, "good", data)
	if w.Code != http.StatusBadGateway || w.Body.String() != "<p>pear</p>" {
		t.Errorf("good page: got %d %q", w.Code, w.Body)
	}
	if got := w.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("good page: content type %q", got)
	}

	w = httptest.NewRecorder()
	s.render(w, http.StatusOK, "broken", data)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("broken page: got status %d, want 500", w.Code)
	}
	if strings.Contains(w.Body.String(), "half a page") {
		t.Errorf("broken page leaked partial output: %q", w.Body)
	}
	if !strings.Contains(logs.String(), "render broken") {
		t.Errorf("broken page was not logged: %q", logs.String())
	}
}

func TestWriteStatusEscapesErrors(t *testing.T) {
	const msg = `Get "https://example.com/pie": timeout`
	w := httptest.NewRecorder()
	writeStatus(w, false, msg)

	var got struct {
		Ready bool
		Error string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON %q: %v", w.Body, err)
	}
	if got.Ready || got.Error != msg {
		t.Errorf("got %+v, want error %q", got, msg)
	}

	w = httptest.NewRecorder()
	writeStatus(w, true, "")
	if got := strings.TrimSpace(w.Body.String()); got != `{"ready":true}` {
		t.Errorf("ready status = %s", got)
	}
}

func TestRedirectsStayOnPear(t *testing.T) {
	s := &Server{}
	redirect := func(h http.HandlerFunc, u *url.URL) string {
		w := httptest.NewRecorder()
		h(w, &http.Request{Method: "GET", URL: u})
		return w.Header().Get("Location")
	}
	for target, want := range map[string]string{
		"https://example.com/pie":       "/example.com/pie",
		"http://example.com/pie":        "/example.com/pie",
		"example.com/pie":               "/example.com/pie",
		"/evil.example/x":               "/evil.example/x",
		"//evil.example/x":              "/evil.example/x",
		`\evil.example`:                 "/evil.example",
		`https:///\/evil.example`:       "/evil.example",
		"/\t/evil.example":              "/evil.example",
		" \n//evil.example":             "/evil.example",
		"https://https://evil.example/": "/evil.example/",
		`./\evil.example`:               "/%5Cevil.example",
		`x/../\evil.example/a`:          "/%5Cevil.example/a",
		"x/../\t/evil.example":          "/%09/evil.example",
		"x/..//evil.example":            "/evil.example",
		"example.com/crème brûlée?a=b":  "/example.com/cr%c3%a8me%20br%c3%bbl%c3%a9e?a=b",
	} {
		u := &url.URL{Path: "/", RawQuery: url.Values{"url": {target}}.Encode()}
		for name, h := range map[string]http.HandlerFunc{"index": s.handleIndex, "recipe": s.handleRecipeQuery} {
			if got := redirect(h, u); got != want {
				t.Errorf("%s ?url=%q went to %q, want %q", name, target, got, want)
			}
		}
	}
	for path, want := range map[string]string{
		"/example.com/pie":     "/example.com/pie",
		"//evil.example/":      "/evil.example/",
		`/\evil.example/`:      "/evil.example/",
		"/\t/evil.example/":    "/evil.example/",
		`/x/../\evil.example/`: "/%5Cevil.example/",
	} {
		w := httptest.NewRecorder()
		redirectToPage(w, httptest.NewRequest("GET", "/", nil), path, http.StatusSeeOther)
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("path %q went to %q, want %q", path, got, want)
		}
	}
}
