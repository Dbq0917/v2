// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package push

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestGoRunsTaskAsynchronously(t *testing.T) {
	tracker := NewTracker()
	started := make(chan struct{})
	release := make(chan struct{})
	var done atomic.Bool

	if !tracker.Go(func() {
		close(started)
		<-release
		done.Store(true)
	}) {
		t.Fatal("Go rejected a task before shutdown")
	}

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("task did not start asynchronously")
	}

	if done.Load() {
		t.Fatal("task must still be running while the caller continues")
	}

	close(release)

	if !tracker.Shutdown(5 * time.Second) {
		t.Fatal("Shutdown returned false even though the task completed")
	}

	if !done.Load() {
		t.Fatal("Shutdown returned before the in-flight task finished")
	}
}

func TestShutdownWaitsForAllInFlightTasks(t *testing.T) {
	tracker := NewTracker()
	const nbTasks = 25
	var completed atomic.Int32

	barrier := make(chan struct{})
	for range nbTasks {
		tracker.Go(func() {
			<-barrier
			completed.Add(1)
		})
	}

	shutdownDone := make(chan bool)
	go func() {
		shutdownDone <- tracker.Shutdown(5 * time.Second)
	}()

	// Shutdown must block while tasks are still in flight.
	select {
	case result := <-shutdownDone:
		t.Fatalf("Shutdown returned %v before tasks were released", result)
	case <-time.After(20 * time.Millisecond):
	}

	close(barrier)

	select {
	case completedInTime := <-shutdownDone:
		if !completedInTime {
			t.Fatal("Shutdown timed out even though all tasks completed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown did not return after tasks completed")
	}

	if got := completed.Load(); got != nbTasks {
		t.Fatalf("Expected %d completed tasks, got %d", nbTasks, got)
	}
}

func TestGoRejectsTasksAfterShutdown(t *testing.T) {
	tracker := NewTracker()
	tracker.Shutdown(0)

	var ran atomic.Bool
	if tracker.Go(func() {
		ran.Store(true)
	}) {
		t.Fatal("Go accepted a task after shutdown")
	}

	if ran.Load() {
		t.Fatal("rejected task must never run")
	}
}

func TestShutdownTimesOutBounded(t *testing.T) {
	tracker := NewTracker()
	release := make(chan struct{})
	tracker.Go(func() {
		<-release
	})

	start := time.Now()
	if tracker.Shutdown(50 * time.Millisecond) {
		t.Fatal("Shutdown should return false when the deadline elapses")
	}

	if elapsed := time.Since(start); elapsed < 40*time.Millisecond {
		t.Fatalf("Shutdown returned too early after %v", elapsed)
	}

	close(release)

	// A second Shutdown still drains the remaining task and is idempotent.
	if !tracker.Shutdown(5 * time.Second) {
		t.Fatal("second Shutdown did not wait for the remaining task")
	}
}
