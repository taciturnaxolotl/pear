package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"tangled.org/dunkirk.sh/pear/internal/models"
)

const pie = "https://example.com/pie"

func TestJobsShareOneExtraction(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		runs := 0
		js := newJobs(func(context.Context, string) (*models.Recipe, error) {
			runs++
			time.Sleep(time.Second)
			return &models.Recipe{Name: "Pie"}, nil
		})
		first := js.start(pie)
		js.forget(pie)
		if js.start(pie) != first || first.finished() {
			t.Error("a running job was replaced")
		}
		if r, err := first.wait(t.Context()); err != nil || r.Name != "Pie" {
			t.Errorf("got %v, %v", r, err)
		}
		if js.start(pie) != first || runs != 1 {
			t.Errorf("a finished job was not reused, after %d runs", runs)
		}
		js.forget(pie)
		second := js.start(pie)
		if second == first {
			t.Error("forget kept a finished job")
		}
		<-second.done

		// The first job's timer fires before the second's, and must not remove it.
		time.Sleep(jobTTL - time.Millisecond)
		synctest.Wait()
		if js.get(pie) != second {
			t.Error("an old job's expiry removed the newer job")
		}
		time.Sleep(2 * time.Millisecond)
		synctest.Wait()
		if len(js.byURL) != 0 {
			t.Error("an expired job was kept")
		}
	})
}

func TestJobsStopAtTheDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		js := newJobs(func(ctx context.Context, _ string) (*models.Recipe, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
		began := time.Now()
		if _, err := js.start(pie).wait(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v", err)
		}
		if took := time.Since(began); took != extractTimeout {
			t.Errorf("stopped after %v, want %v", took, extractTimeout)
		}
		time.Sleep(jobTTL + time.Second)
	})
}

func TestJobsSurviveAPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		js := newJobs(func(context.Context, string) (*models.Recipe, error) { panic("bad page") })
		if _, err := js.start(pie).wait(t.Context()); !errors.Is(err, errExtractPanic) {
			t.Errorf("got %v", err)
		}
		time.Sleep(jobTTL + time.Second)
	})
}

func TestWaitStopsWhenTheVisitorLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		js := newJobs(func(context.Context, string) (*models.Recipe, error) {
			time.Sleep(time.Second)
			return &models.Recipe{}, nil
		})
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		j := js.start(pie)
		if _, err := j.wait(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("got %v", err)
		}
		if _, err := j.wait(t.Context()); err != nil {
			t.Errorf("the job stopped with the visitor: %v", err)
		}
		time.Sleep(jobTTL + time.Second)
	})
}
