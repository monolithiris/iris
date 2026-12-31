// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "slices"

// chunks are a stream's unacknowledged chunks (Stream.pending), by their last frame number, oldest first. A chunk is only ever
// added with a number past every other's (Stream.last counts up), so adding one appends, and the few on their way at once (a
// round trip of chunks) are found by a search of a short slice, not a map's hash.
type chunks struct{ list []pendingEntry }

type pendingEntry struct {
	last int
	p    pendingChunk
}

// find is the index of the chunk ending at last, or where it would go. It looks from the newest: most asks are for the newest
// chunk or one just before it (LastSent, Sent, Arrived).
func (c *chunks) find(last int) (int, bool) {
	for i := len(c.list) - 1; i >= 0; i-- {
		switch l := c.list[i].last; {
		case l == last:
			return i, true
		case l < last:
			return i + 1, false
		}
	}
	return 0, false
}

func (c *chunks) get(last int) (pendingChunk, bool) {
	if i, ok := c.find(last); ok {
		return c.list[i].p, true
	}
	return pendingChunk{}, false
}

// put sets the chunk ending at last, adding it in its place when there is none.
func (c *chunks) put(last int, p pendingChunk) {
	if n := len(c.list); n == 0 || c.list[n-1].last < last {
		c.list = append(c.list, pendingEntry{last, p})
		return
	}
	i, ok := c.find(last)
	if ok {
		c.list[i].p = p
		return
	}
	c.list = slices.Insert(c.list, i, pendingEntry{last, p})
}

func (c *chunks) len() int { return len(c.list) }

// dropOldest drops the n oldest chunks, keeping the slice's room.
func (c *chunks) dropOldest(n int) {
	if n == 0 {
		return
	}
	k := copy(c.list, c.list[n:])
	clear(c.list[k:])
	c.list = c.list[:k]
}

// reset drops every chunk, keeping the slice's room.
func (c *chunks) reset() {
	clear(c.list)
	c.list = c.list[:0]
}
