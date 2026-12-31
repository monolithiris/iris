// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/server/servertest"
)

// TestChunkQueueDropsStaleFullFrame: the client's queue update frees a chunk whose last frame is at or below the
// last it applied before it looks at its first, a full frame too. On Nepal the
// mode entity's hand-written full frame [0, 1] arrives beside the graph's [0, 1025] (match/modesend.go handWrittenRoom): the
// client keeps the graph's. The queue here applied the stale one too and refused the next delta (sc3).
func TestChunkQueueDropsStaleFullFrame(t *testing.T) {
	t.Parallel()
	q := &chunkQueue{applied: 1025}
	payload := &bits.Writer{}
	payload.Bit(true) // never read: the chunk is freed first
	for _, c := range []*servertest.Chunk{
		{First: 0, Span: 1, Part: -1, Payload: payload},     // a stale full frame
		{First: 1000, Span: 25, Part: -1, Payload: payload}, // a stale delta
		{First: 1027, Span: 1, Part: -1, Payload: payload},  // a delta past a gap
	} {
		applied, err := q.take(c)
		if applied || err != nil {
			t.Errorf("chunk [%d, %d] after 1025: applied %v, err %v; want freed unread", c.First, c.Last(), applied, err)
		}
	}
	if q.applied != 1025 {
		t.Errorf("applied = %d, want 1025", q.applied)
	}
}
