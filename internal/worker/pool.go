// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package worker // import "miniflux.app/v2/internal/worker"

import (
	"sync"
	"time"

	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/push"
	"miniflux.app/v2/internal/storage"
)

// Pool manages a set of background workers that process feed refresh jobs.
type Pool struct {
	queue        chan model.Job
	shutdown     chan struct{}
	shutdownOnce sync.Once
	wg           sync.WaitGroup
	pushTracker  *push.Tracker
}

// Push sends a list of jobs to the queue.
// Jobs pushed after Shutdown are discarded.
func (p *Pool) Push(jobs model.JobList) {
	for _, job := range jobs {
		select {
		case p.queue <- job:
		case <-p.shutdown:
			return
		}
	}
}

// PushTracker returns the tracker backing asynchronous third-party push tasks
// (webhooks, notifications, bookmarking services) triggered by refreshes and
// save/star actions.
func (p *Pool) PushTracker() *push.Tracker {
	return p.pushTracker
}

// Shutdown stops accepting new jobs, waits for all workers to finish their
// current jobs, then waits up to pushShutdownTimeout for push tasks already in
// flight to reach a conclusion. A zero or negative timeout waits without a
// deadline.
func (p *Pool) Shutdown(pushShutdownTimeout time.Duration) {
	p.shutdownOnce.Do(func() {
		close(p.shutdown)
	})
	p.wg.Wait()
	p.pushTracker.Shutdown(pushShutdownTimeout)
}

// NewPool creates a pool of background workers.
func NewPool(store *storage.Storage, nbWorkers int) *Pool {
	workerPool := &Pool{
		queue:       make(chan model.Job),
		shutdown:    make(chan struct{}),
		pushTracker: push.NewTracker(),
	}

	for i := range nbWorkers {
		workerPool.wg.Add(1)
		worker := &worker{id: i, store: store, pushTracker: workerPool.pushTracker}
		go worker.Run(workerPool.queue, workerPool.shutdown, &workerPool.wg)
	}

	return workerPool
}
