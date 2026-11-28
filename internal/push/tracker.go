// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package push tracks asynchronous third-party push tasks (webhooks,
// notifications, bookmarking services) so that the shutdown path can wait for
// pushes that are already in flight without making the request that triggered
// them wait on the remote services.
package push

import (
	"log/slog"
	"sync"
	"time"
)

// Tracker keeps track of push tasks running in background goroutines.
//
// Callers hand a task to Go instead of starting a raw goroutine. The task runs
// asynchronously, so the triggering request stays fast, while Shutdown can
// wait for every task that was accepted before shutdown to reach a conclusion,
// bounded by a deadline.
type Tracker struct {
	shutdown     chan struct{}
	shutdownOnce sync.Once
	wg           sync.WaitGroup
}

// NewTracker creates an empty push tracker.
func NewTracker() *Tracker {
	return &Tracker{
		shutdown: make(chan struct{}),
	}
}

// Go runs task in a background goroutine and registers it as in flight.
//
// After Shutdown has been called, new tasks are rejected and never started, so
// no untracked goroutine can outlive the shutdown sequence.
func (t *Tracker) Go(task func()) bool {
	// The wait group must be incremented before the shutdown channel is
	// observed to avoid racing with Shutdown's Wait.
	t.wg.Add(1)

	select {
	case <-t.shutdown:
		t.wg.Done()
		return false
	default:
	}

	go func() {
		defer t.wg.Done()
		task()
	}()

	return true
}

// Shutdown stops accepting new tasks and waits up to maxWait for every task
// already in flight to finish. It returns true when every task completed and
// false if the deadline elapsed first. Shutdown is idempotent.
func (t *Tracker) Shutdown(maxWait time.Duration) (completed bool) {
	t.shutdownOnce.Do(func() {
		close(t.shutdown)
	})

	done := make(chan struct{})
	go func() {
		t.wg.Wait()
		close(done)
	}()

	if maxWait <= 0 {
		<-done
		return true
	}

	timer := time.NewTimer(maxWait)
	defer timer.Stop()

	select {
	case <-done:
		return true
	case <-timer.C:
		slog.Warn("Push tracker shutdown timed out; some in-flight push tasks may not have completed",
			slog.Duration("max_wait", maxWait),
		)
		return false
	}
}
