// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package googlereader // import "miniflux.app/v2/internal/googlereader"

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"time"
)

// streamContinuation is the keyset pagination cursor returned to Google Reader
// clients in the "continuation" field and received back through the "c"
// parameter. It points at the last entry of the previous page by its
// publication date and entry ID, and records the sort order and filter
// conditions so a cursor cannot be replayed against a different query.
type streamContinuation struct {
	PublishedAtUnixMicro int64  `json:"published_at_us"`
	EntryID              int64  `json:"entry_id"`
	Direction            string `json:"direction"`
	FilterHash           string `json:"filter_hash"`
}

// continuationFilterParams are the request parameters that define the result
// set. Pagination parameters ("c" and "n") are intentionally excluded.
var continuationFilterParams = []string{
	paramStreamID,
	paramStreamExcludes,
	paramStreamFilters,
	paramStreamOrder,
	paramStreamStartTime,
	paramStreamStopTime,
}

// encodeContinuation serializes a cursor into the opaque string clients pass
// back unchanged through the "c" parameter.
func encodeContinuation(cursor streamContinuation) (string, error) {
	payload, err := json.Marshal(cursor)
	if err != nil {
		return "", fmt.Errorf("googlereader: unable to encode continuation: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

// decodeContinuation parses an opaque cursor produced by encodeContinuation.
func decodeContinuation(token string) (streamContinuation, error) {
	payload, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return streamContinuation{}, fmt.Errorf("googlereader: invalid continuation token: %v", err)
	}

	var cursor streamContinuation
	if err := json.Unmarshal(payload, &cursor); err != nil {
		return streamContinuation{}, fmt.Errorf("googlereader: invalid continuation token: %v", err)
	}
	if cursor.EntryID == 0 || cursor.PublishedAtUnixMicro == 0 {
		return streamContinuation{}, fmt.Errorf("googlereader: invalid continuation token: missing cursor position")
	}
	return cursor, nil
}

func (cursor streamContinuation) publishedAt() time.Time {
	return time.UnixMicro(cursor.PublishedAtUnixMicro).UTC()
}

// matchesRequest reports whether the cursor was issued for a request with the
// same sort order and filter conditions. A mismatch means the client mixed
// pages from different queries, for example an ascending cursor on a
// descending request, and the cursor must be rejected.
func (cursor streamContinuation) matchesRequest(rm requestModifiers) bool {
	return cursor.Direction == rm.SortDirection && cursor.FilterHash == rm.FilterHash
}

// streamFilterHash summarizes the parameters that shape the result set, so a
// cursor generated for one filtered query cannot continue another one.
func streamFilterHash(query url.Values) string {
	hash := sha256.New()
	for _, param := range continuationFilterParams {
		values := query[param]
		fmt.Fprintf(hash, "%s=%d", param, len(values))
		for _, value := range values {
			hash.Write([]byte(value))
			hash.Write([]byte{0})
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}
