package main

import (
	"bytes"
	"encoding/json"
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

func TestFmtDuration(t *testing.T) {
	for in, want := range map[string]string{
		"P0Y0M0DT1H15M0.000S": "1h 15m", // foodnetwork.com
		"PT1500S":             "25m",    // thekitchn.com
		"P0DT1H15M0S":         "1h 15m", // smittenkitchen.com
		"PT0S":                "",       // delish.com
		"PT0H45M":             "45m",    // leukerecepten.nl
		"PT210M":              "3h 30m", // onceuponachef.com
		"P1DT2H":              "1d 2h",
		"PT45S":               "45s",
		"20 min":              "20 min",
		"":                    "",
	} {
		if got := fmtDuration(in); got != want {
			t.Errorf("fmtDuration(%q) = %q, want %q", in, got, want)
		}
	}
}
