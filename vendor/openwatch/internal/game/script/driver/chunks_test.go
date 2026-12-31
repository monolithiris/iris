// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "testing"

// The chunk list keeps its chunks by number whatever order they are put in, replaces one put again, and gets each back.
// Catches: a put that appends a number below the newest (a test's, or NumberAfter's jump) and leaves the list unsorted, so the
// search no longer finds the chunks after it.
func TestChunksStayInOrderAndFindEachChunk(t *testing.T) {
	var c chunks
	for _, last := range []int{4, 9, 6, 12, 1} {
		c.put(last, pendingChunk{first: last})
	}
	c.put(6, pendingChunk{first: 60})
	want := []int{1, 4, 6, 9, 12}
	if c.len() != len(want) {
		t.Fatalf("%d chunks, want %d", c.len(), len(want))
	}
	for i, last := range want {
		if c.list[i].last != last {
			t.Fatalf("chunk %d ends at %d, want %d", i, c.list[i].last, last)
		}
		p, ok := c.get(last)
		if want := last; last == 6 {
			want = 60
			if !ok || p.first != want {
				t.Fatalf("chunk 6: %v %v, want first %d", p, ok, want)
			}
		} else if !ok || p.first != want {
			t.Fatalf("chunk %d: %v %v", last, p, ok)
		}
	}
	if _, ok := c.get(5); ok {
		t.Fatal("a chunk that was never put is found")
	}
	c.dropOldest(2)
	if c.len() != 3 || c.list[0].last != 6 {
		t.Fatalf("after dropping the 2 oldest: %d chunks, the oldest %d; want 3 from 6", c.len(), c.list[0].last)
	}
	if _, ok := c.get(4); ok {
		t.Fatal("a dropped chunk is found")
	}
	c.reset()
	if c.len() != 0 {
		t.Fatalf("%d chunks after reset", c.len())
	}
}
