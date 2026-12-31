// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"encoding/json"
	"slices"
	"sync"
)

// PrepareCache keeps the last prepare results a preset's Save or Share made (Server.PresetPrepares), by the Workshop input's
// key, failures too, so a result the profile cannot keep (over accounts.MaxSavedWorkshopBytes) or a failed prepare is not
// prepared again on the next Save or Share under the lobby's lock. It is a small least-recently-used cache; the zero value
// keeps 16 results and 8 MB.
type PrepareCache struct {
	mu         sync.Mutex
	maxEntries int
	maxBytes   int
	bytes      int
	entries    []prepareEntry // the most recently used last
}

type prepareEntry struct {
	key  [2][32]byte
	data json.RawMessage
	err  error
}

// Get is the kept result for key; ok is false when there is none.
func (c *PrepareCache) Get(key [2][32]byte) (data json.RawMessage, err error, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.entries, func(e prepareEntry) bool { return e.key == key })
	if i < 0 {
		return nil, nil, false
	}
	e := c.entries[i]
	c.entries = append(slices.Delete(c.entries, i, i+1), e)
	return e.data, e.err, true
}

// Put keeps a result, dropping the least recently used ones past the bounds. A result larger than the whole cache is not kept.
func (c *PrepareCache) Put(key [2][32]byte, data json.RawMessage, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.maxEntries == 0 {
		c.maxEntries, c.maxBytes = 16, 8<<20
	}
	if key == ([2][32]byte{}) || len(data) > c.maxBytes {
		return
	}
	if i := slices.IndexFunc(c.entries, func(e prepareEntry) bool { return e.key == key }); i >= 0 {
		c.bytes -= len(c.entries[i].data)
		c.entries = slices.Delete(c.entries, i, i+1)
	}
	c.entries = append(c.entries, prepareEntry{key: key, data: slices.Clone(data), err: err})
	c.bytes += len(data)
	for len(c.entries) > c.maxEntries || c.bytes > c.maxBytes {
		c.bytes -= len(c.entries[0].data)
		c.entries = slices.Delete(c.entries, 0, 1)
	}
}
