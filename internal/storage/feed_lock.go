// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage // import "miniflux.app/v2/internal/storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"miniflux.app/v2/internal/urllib"
)

// ErrFeedAlreadyLocked is returned when another instance (or another
// connection) is already refreshing the feed. It is a coordination signal,
// not a feed failure: the feed itself must not be charged a parsing error.
var ErrFeedAlreadyLocked = errors.New("store: feed refresh is already in progress")

// feedLockNamespace isolates Miniflux advisory locks from any other use of
// the shared PostgreSQL advisory-lock space. It is folded with the feed ID
// into one 64-bit key, so every feed gets its own lock and thousands of feeds
// never contend on a single global lock.
const feedLockNamespace uint32 = 0x4D46 // "MF"

// feedLockKey combines the fixed namespace (high 32 bits) with the feed ID
// (low 32 bits) into the single bigint key pg_advisory_lock expects.
func feedLockKey(feedID int64) int64 {
	return int64(uint64(feedLockNamespace)<<32 | uint64(uint32(feedID)))
}

// FeedRefreshLock is a session-level advisory lock held for the duration of a
// single feed refresh. It is bound to one database connection and must always
// be released with Release, even when the refresh fails.
type FeedRefreshLock struct {
	conn   *sql.Conn
	feedID int64
}

// TryAcquireFeedRefreshLock attempts to take the per-feed advisory lock
// without waiting. It returns ErrFeedAlreadyLocked when another instance is
// already refreshing the feed. The lock is taken on a dedicated connection
// because session-level advisory locks are scoped to a connection, and the
// pool may hand different statements to different connections.
func (s *Storage) TryAcquireFeedRefreshLock(ctx context.Context, feedID int64) (*FeedRefreshLock, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: unable to get a connection for feed #%d lock: %w", feedID, err)
	}

	var acquired bool
	if err := conn.QueryRowContext(ctx,
		`SELECT pg_try_advisory_lock($1)`,
		feedLockKey(feedID),
	).Scan(&acquired); err != nil {
		conn.Close()
		return nil, fmt.Errorf("store: unable to acquire lock for feed #%d: %w", feedID, err)
	}

	if !acquired {
		conn.Close()
		return nil, ErrFeedAlreadyLocked
	}

	return &FeedRefreshLock{conn: conn, feedID: feedID}, nil
}

// Release frees the advisory lock and returns its connection to the pool.
// It is safe to call after a failed refresh and on a zero-value lock.
func (l *FeedRefreshLock) Release() {
	if l == nil || l.conn == nil {
		return
	}

	var released bool
	if err := l.conn.QueryRowContext(context.Background(),
		`SELECT pg_advisory_unlock($1)`,
		feedLockKey(l.feedID),
	).Scan(&released); err != nil {
		slog.Error("Unable to release feed refresh lock",
			slog.Int64("feed_id", l.feedID),
			slog.Any("error", err),
		)
	} else if !released {
		slog.Warn("Feed refresh lock was not held anymore when released",
			slog.Int64("feed_id", l.feedID),
		)
	}

	if err := l.conn.Close(); err != nil {
		slog.Error("Unable to return the feed lock connection to the pool",
			slog.Int64("feed_id", l.feedID),
			slog.Any("error", err),
		)
	}
	l.conn = nil
}

// LogSkip records that a refresh was skipped because another instance holds
// the lock. It stays at debug level: a skipped refresh is normal coordination
// between instances, not an error.
func LogFeedRefreshSkipped(feedID int64, feedURL string) {
	slog.Debug("Skipping feed refresh because another instance is already refreshing it",
		slog.Int64("feed_id", feedID),
		slog.String("feed_url", urllib.RedactedURL(feedURL)),
	)
}
