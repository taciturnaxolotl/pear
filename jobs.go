package main

import (
	"context"
	"errors"
	"log"
	"runtime/debug"
	"sync"
	"time"

	"tangled.org/dunkirk.sh/pear/internal/models"
)

const (
	// extractTimeout leaves room for FlareSolverr's own 60s after a slow direct fetch.
	extractTimeout = 90 * time.Second
	jobTTL         = 5 * time.Minute
)

var errExtractPanic = errors.New("something went wrong reading this page")

// job is one extraction. Its recipe is shared, so treat it as read-only.
type job struct {
	done   chan struct{} // closed once recipe and err are set
	recipe *models.Recipe
	err    error
}

func (j *job) finished() bool {
	select {
	case <-j.done:
		return true
	default:
		return false
	}
}

func (j *job) wait(ctx context.Context) (*models.Recipe, error) {
	select {
	case <-j.done:
		return j.recipe, j.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// jobs runs one extraction per page at a time and remembers each result for jobTTL.
type jobs struct {
	extract func(ctx context.Context, url string) (*models.Recipe, error)

	mu    sync.Mutex
	byURL map[string]*job
}

func newJobs(extract func(context.Context, string) (*models.Recipe, error)) *jobs {
	return &jobs{extract: extract, byURL: make(map[string]*job)}
}

// start returns the page's current job, beginning one if there is none.
func (js *jobs) start(url string) *job {
	js.mu.Lock()
	defer js.mu.Unlock()
	if j := js.byURL[url]; j != nil {
		return j
	}
	j := &job{done: make(chan struct{})}
	js.byURL[url] = j
	go js.run(url, j)
	return j
}

// get returns the page's current job, or nil.
func (js *jobs) get(url string) *job {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.byURL[url]
}

// forget drops a finished job. A running one stays, so refreshing can't pile up fetches.
func (js *jobs) forget(url string) {
	js.mu.Lock()
	defer js.mu.Unlock()
	if j := js.byURL[url]; j != nil && j.finished() {
		delete(js.byURL, url)
	}
}

func (js *jobs) run(url string, j *job) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("extracting %s: panic: %v\n%s", url, p, debug.Stack())
			j.err = errExtractPanic
		}
		close(j.done)
		time.AfterFunc(jobTTL, func() { js.expire(url, j) })
	}()

	ctx, cancel := context.WithTimeout(context.Background(), extractTimeout)
	defer cancel()
	j.recipe, j.err = js.extract(ctx, url)
}

// expire leaves alone any newer job that a refresh has started since.
func (js *jobs) expire(url string, j *job) {
	js.mu.Lock()
	defer js.mu.Unlock()
	if js.byURL[url] == j {
		delete(js.byURL, url)
	}
}
