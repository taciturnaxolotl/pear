package extract

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const smallRecipe = `<h1>Pie</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><p>Bake.</p>`

func pad(page string, size int) string {
	return page + strings.Repeat(" ", size-len(page))
}

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestPageSizeLimit(t *testing.T) {
	var solverCalls atomic.Int32
	solver := serve(t, func(w http.ResponseWriter, r *http.Request) { solverCalls.Add(1) })
	p := &Pipeline{client: http.DefaultClient, flareSolverURL: solver, checkHost: anyHost}

	atLimit := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(pad(smallRecipe, maxPageBytes)))
	})
	if res := p.Extract(t.Context(), atLimit); res.Error != nil {
		t.Errorf("page at the limit: %v", res.Error)
	}

	over := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(pad(smallRecipe, maxPageBytes+1)))
	})
	if res := p.Extract(t.Context(), over); !errors.Is(res.Error, errPageTooLarge) {
		t.Errorf("page over the limit: got %v", res.Error)
	}

	// A few KB on the wire can unpack to far more.
	zipped := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		gz.Write([]byte(pad(smallRecipe, 4*maxPageBytes)))
		gz.Close()
	})
	if res := p.Extract(t.Context(), zipped); !errors.Is(res.Error, errPageTooLarge) {
		t.Errorf("compressed page over the limit: got %v", res.Error)
	}

	if n := solverCalls.Load(); n != 0 {
		t.Errorf("flaresolverr was asked for an oversized page %d times", n)
	}
}

func TestPageSizeLimitThroughFlareSolver(t *testing.T) {
	blocked := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	for size, wantErr := range map[int]error{maxPageBytes: nil, maxPageBytes + 1: errPageTooLarge, 4 * maxPageBytes: errPageTooLarge} {
		solver := serve(t, func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{
				"status":   "ok",
				"solution": map[string]any{"response": pad(smallRecipe, size)},
			})
		})
		p := &Pipeline{client: http.DefaultClient, flareSolverURL: solver, checkHost: anyHost}
		if res := p.Extract(t.Context(), blocked); !errors.Is(res.Error, wantErr) {
			t.Errorf("%d bytes: got %v, want %v", size, res.Error, wantErr)
		}
	}
}

func TestEndlessFlareSolverReplyIsCutOff(t *testing.T) {
	blocked := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	solver := serve(t, func(w http.ResponseWriter, r *http.Request) {
		chunk := []byte(strings.Repeat(" ", 1<<20))
		for range 1000 {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	p := &Pipeline{client: http.DefaultClient, flareSolverURL: solver, checkHost: anyHost}
	if res := p.Extract(t.Context(), blocked); !errors.Is(res.Error, errPageTooLarge) {
		t.Errorf("got %v", res.Error)
	}
}

func TestDeadlineCoversFlareSolver(t *testing.T) {
	blocked := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	asked := make(chan struct{})
	release := make(chan struct{})
	solver := serve(t, func(w http.ResponseWriter, r *http.Request) {
		close(asked)
		<-release
	})
	t.Cleanup(func() { close(release) })
	p := &Pipeline{client: http.DefaultClient, flareSolverURL: solver, checkHost: anyHost}

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if res := p.Extract(ctx, blocked); !errors.Is(res.Error, context.DeadlineExceeded) {
		t.Errorf("got %v, want the deadline", res.Error)
	}
	select {
	case <-asked:
	default:
		t.Error("the deadline passed before flaresolverr was asked")
	}
}

func anyHost(context.Context, string) error { return nil }
