// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/lib/pq"
)

func TestFeedRefreshLockIsExclusivePerFeed(t *testing.T) {
	db := openTestDatabase(t)
	store := NewStorage(db)
	ctx := context.Background()

	const feedID int64 = 91001

	first, err := store.TryAcquireFeedRefreshLock(ctx, feedID)
	if err != nil {
		t.Fatalf("First acquisition should succeed: %v", err)
	}

	// A second connection (simulating another instance) must not take the
	// same feed lock while the first one is held.
	if _, err := store.TryAcquireFeedRefreshLock(ctx, feedID); !errors.Is(err, ErrFeedAlreadyLocked) {
		t.Fatalf("Second acquisition should return ErrFeedAlreadyLocked, got %v", err)
	}

	// A different feed must remain lockable: this is what keeps thousands of
	// feeds from contending on a single global lock.
	other, err := store.TryAcquireFeedRefreshLock(ctx, feedID+1)
	if err != nil {
		t.Fatalf("Locking another feed should not block on the first feed lock: %v", err)
	}
	other.Release()

	first.Release()

	// After release the same feed can be locked again from another connection.
	again, err := store.TryAcquireFeedRefreshLock(ctx, feedID)
	if err != nil {
		t.Fatalf("Acquisition after release should succeed: %v", err)
	}
	again.Release()
}

func TestFeedRefreshLockReleaseIsIdempotent(t *testing.T) {
	db := openTestDatabase(t)
	store := NewStorage(db)

	lock, err := store.TryAcquireFeedRefreshLock(context.Background(), 91002)
	if err != nil {
		t.Fatalf("Acquisition should succeed: %v", err)
	}

	lock.Release()
	lock.Release()

	var nilLock *FeedRefreshLock
	nilLock.Release()
}

func TestIsConcurrentWriteConflictDetectsUniqueViolation(t *testing.T) {
	db := openTestDatabase(t)

	if _, err := db.Exec(`CREATE TEMP TABLE conflict_probe (id int primary key)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO conflict_probe (id) VALUES (1)`); err != nil {
		t.Fatal(err)
	}

	_, err := db.Exec(`INSERT INTO conflict_probe (id) VALUES (1)`)
	if err == nil {
		t.Fatal("A duplicate insert should fail with a unique violation")
	}
	if !IsConcurrentWriteConflict(err) {
		t.Fatalf("Expected the PostgreSQL unique violation to be classified as a concurrent write conflict, got %T: %v", err, err)
	}

	var pqErr *pq.Error
	if !errors.As(err, &pqErr) || pqErr.Code != pgUniqueViolation {
		t.Fatalf("Expected SQLSTATE 23505, got %v", err)
	}
}

func TestIsConcurrentWriteConflictIgnoresOtherErrors(t *testing.T) {
	if IsConcurrentWriteConflict(errors.New("some ordinary error")) {
		t.Fatal("Ordinary errors must not be classified as concurrent write conflicts")
	}
	if IsConcurrentWriteConflict(nil) {
		t.Fatal("nil must not be classified as a concurrent write conflict")
	}
}
