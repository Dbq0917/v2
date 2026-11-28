// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package handler_test

import (
	"context"
	"testing"

	"miniflux.app/v2/internal/http/server/servertest"
	"miniflux.app/v2/internal/model"
	feedHandler "miniflux.app/v2/internal/reader/handler"
)

func TestMain(m *testing.M) {
	servertest.Main(m, nil)
}

func newLockedFeed(t *testing.T) (*servertest.Server, *model.User, *model.Feed) {
	t.Helper()

	server := servertest.Require(t)
	user := server.NewUser(t, "feed_lock_password")

	category, err := server.Store.CreateCategory(user.ID, &model.CategoryCreationRequest{Title: "Feed lock category"})
	if err != nil {
		t.Fatal(err)
	}

	fixture := servertest.NewFeedFixture(t)
	feed, localizedErr := feedHandler.CreateFeed(server.Store, user.ID, &model.FeedCreationRequest{
		FeedURL:    fixture.FeedURL,
		CategoryID: category.ID,
	})
	if localizedErr != nil {
		t.Fatal(localizedErr.Error())
	}

	return server, user, feed
}

func TestRefreshFeedSkipsWhenAnotherInstanceHoldsTheLock(t *testing.T) {
	server, user, feed := newLockedFeed(t)

	// Simulate another instance mid-refresh by taking the same per-feed lock.
	externalLock, err := server.Store.TryAcquireFeedRefreshLock(context.Background(), feed.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer externalLock.Release()

	before, err := server.Store.FeedByID(user.ID, feed.ID)
	if err != nil {
		t.Fatal(err)
	}

	// The blocked refresh must return without error and must not fetch the
	// feed or charge it a parsing error.
	if localizedErr := feedHandler.RefreshFeed(server.Store, user.ID, feed.ID, true); localizedErr != nil {
		t.Fatalf("A lock-contended refresh should be skipped, not failed: %v", localizedErr.Error())
	}

	after, err := server.Store.FeedByID(user.ID, feed.ID)
	if err != nil {
		t.Fatal(err)
	}

	if after.ParsingErrorCount != before.ParsingErrorCount {
		t.Fatalf("Skipping a locked feed must not change the parsing error count: before=%d after=%d",
			before.ParsingErrorCount, after.ParsingErrorCount)
	}
	if after.CheckedAt != before.CheckedAt {
		t.Fatal("A skipped refresh must not touch the feed row")
	}
}

func TestRefreshFeedRunsOnceTheLockIsReleased(t *testing.T) {
	server, user, feed := newLockedFeed(t)

	externalLock, err := server.Store.TryAcquireFeedRefreshLock(context.Background(), feed.ID)
	if err != nil {
		t.Fatal(err)
	}

	if localizedErr := feedHandler.RefreshFeed(server.Store, user.ID, feed.ID, true); localizedErr != nil {
		t.Fatalf("A lock-contended refresh should be skipped: %v", localizedErr.Error())
	}

	externalLock.Release()

	if localizedErr := feedHandler.RefreshFeed(server.Store, user.ID, feed.ID, true); localizedErr != nil {
		t.Fatalf("Refresh should run after the lock is released: %v", localizedErr.Error())
	}

	refreshed, err := server.Store.FeedByID(user.ID, feed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.ParsingErrorCount != 0 {
		t.Fatalf("A successful refresh must reset the error counter, got %d", refreshed.ParsingErrorCount)
	}
}
