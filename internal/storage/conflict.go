// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage // import "miniflux.app/v2/internal/storage

import (
	"errors"

	"github.com/lib/pq"
)

// pgUniqueViolation is the PostgreSQL SQLSTATE code returned when a write
// violates a unique constraint, e.g. two instances inserting the same entry
// hash at the same time. See https://www.postgresql.org/docs/current/errcodes-appendix.html
const pgUniqueViolation pq.ErrorCode = "23505"

// IsConcurrentWriteConflict reports whether the error is a unique-constraint
// violation caused by a concurrent writer. Such a conflict means two
// refreshes collided on the same rows; it is an instance-level race, not a
// defect of the feed, so it must never increment the feed parsing error
// counter or disable the feed.
func IsConcurrentWriteConflict(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == pgUniqueViolation
}
