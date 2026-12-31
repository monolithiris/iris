// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/bits"
)

// Two deltas built between two sends (Join): the second begins one past the first's first, so the client's enqueue keeps both.
// Its acknowledgement counts only once the client is known to have a chunk up to its first - 1: with the first one's datagram
// lost the base stays, and the next delta goes from it; the first one's late acknowledgement then takes the second's too.
func TestAJoinedDeltaBeginsPastTheOneItGoesWith(t *testing.T) {
	s := NewStream(1)
	delta := func() int { return s.Delta(&bits.Writer{}, newSnapshot(0), KeySet{}).ChunkFirst }
	delta()
	s.Arrived(1)
	if a, b := delta(), (func() int { s.Join(); return delta() })(); a != 2 || b != 3 {
		t.Fatalf("joined deltas begin at %d and %d, want 2 and 3", a, b)
	}
	s.Went()
	s.Arrived(3)
	if s.BaseLast() != 1 {
		t.Fatalf("base %d after the joined delta's acknowledgement alone, want 1: the client lacks chunk 2", s.BaseLast())
	}
	if first := delta(); first != 2 {
		t.Fatalf("the next delta begins at %d, want 2: from the base", first)
	}
	s.Arrived(2)
	if s.BaseLast() != 3 {
		t.Fatalf("base %d after chunk 2's late acknowledgement, want 3", s.BaseLast())
	}
}
