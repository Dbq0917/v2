// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package googlereader

import (
	"net/url"
	"testing"
	"time"
)

var (
	validCursor = streamContinuation{
		PublishedAtUnixMicro: time.Date(2025, time.January, 2, 10, 0, 0, 0, time.UTC).UnixMicro(),
		EntryID:              42,
		Direction:            "desc",
		FilterHash:           streamFilterHash(url.Values{}),
	}
	validCursorToken = mustEncodeContinuation(validCursor)
)

func mustEncodeContinuation(cursor streamContinuation) string {
	token, err := encodeContinuation(cursor)
	if err != nil {
		panic(err)
	}
	return token
}

func TestContinuationRoundTrip(t *testing.T) {
	cursor := streamContinuation{
		PublishedAtUnixMicro: time.Date(2025, time.January, 2, 10, 0, 0, 0, time.UTC).UnixMicro(),
		EntryID:              7,
		Direction:            "asc",
		FilterHash:           "deadbeef",
	}

	token, err := encodeContinuation(cursor)
	if err != nil {
		t.Fatalf(`Unexpected encoding error: %v`, err)
	}

	decoded, err := decodeContinuation(token)
	if err != nil {
		t.Fatalf(`Unexpected decoding error: %v`, err)
	}
	if decoded != cursor {
		t.Errorf("Unexpected cursor, got %#v instead of %#v", decoded, cursor)
	}

	expectedTime := time.UnixMicro(cursor.PublishedAtUnixMicro).UTC()
	if decoded.publishedAt() != expectedTime {
		t.Errorf("Unexpected publication date, got %v instead of %v", decoded.publishedAt(), expectedTime)
	}
}

func TestDecodeContinuationRejectsInvalidTokens(t *testing.T) {
	for _, token := range []string{
		"",
		"not base64!",
		"bnVsbA", // base64 of "null"
		mustEncodeContinuation(streamContinuation{EntryID: 42, Direction: "desc"}),
		mustEncodeContinuation(streamContinuation{PublishedAtUnixMicro: 1, Direction: "desc"}),
	} {
		if _, err := decodeContinuation(token); err == nil {
			t.Errorf(`Expected an error for token %q`, token)
		}
	}
}

func TestStreamContinuationMatchesRequest(t *testing.T) {
	base := requestModifiers{SortDirection: "desc", FilterHash: "hash"}

	if !validCursor.matchesRequest(requestModifiers{SortDirection: "desc", FilterHash: streamFilterHash(url.Values{})}) {
		t.Error("Expected the cursor to match an identical request")
	}

	if validCursor.matchesRequest(requestModifiers{SortDirection: "asc", FilterHash: base.FilterHash}) {
		t.Error("Expected the cursor not to match a request with another sort order")
	}

	if validCursor.matchesRequest(requestModifiers{SortDirection: "desc", FilterHash: "other"}) {
		t.Error("Expected the cursor not to match a request with other filters")
	}
}

func TestStreamFilterHash(t *testing.T) {
	first := url.Values{
		"s":  {"user/-/state/com.google/reading-list"},
		"xt": {"user/-/state/com.google/read"},
		"r":  {"d"},
	}

	equal := url.Values{
		"s":  {"user/-/state/com.google/reading-list"},
		"xt": {"user/-/state/com.google/read"},
		"r":  {"d"},
		// Pagination parameters do not identify the result set.
		"n": {"20"},
		"c": {"some-cursor"},
	}

	if streamFilterHash(first) != streamFilterHash(equal) {
		t.Error("Expected pagination parameters to be ignored by the filter hash")
	}

	otherOrder := url.Values{
		"s": {"user/-/state/com.google/reading-list"},
		"r": {"o"},
	}
	if streamFilterHash(first) == streamFilterHash(otherOrder) {
		t.Error("Expected a different sort order to change the filter hash")
	}

	otherFilters := url.Values{
		"s":  {"feed/12"},
		"xt": {"user/-/state/com.google/read"},
		"r":  {"d"},
	}
	if streamFilterHash(first) == streamFilterHash(otherFilters) {
		t.Error("Expected different stream filters to change the filter hash")
	}

	reordered := url.Values{
		"r":  {"d"},
		"xt": {"user/-/state/com.google/read"},
		"s":  {"user/-/state/com.google/reading-list"},
	}
	if streamFilterHash(first) != streamFilterHash(reordered) {
		t.Error("Expected the filter hash to be independent of the query parameter order")
	}
}
