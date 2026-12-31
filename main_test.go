package main

import (
	"bytes"
	"html/template"
	"log"
	"net/http"
	"net/http/httptest"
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
