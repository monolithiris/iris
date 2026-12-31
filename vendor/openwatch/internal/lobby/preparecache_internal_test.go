// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestThePrepareCacheKeepsItsBounds(t *testing.T) {
	c := PrepareCache{maxEntries: 2, maxBytes: 10}
	key := func(b byte) [2][32]byte { return [2][32]byte{{b}} }
	c.Put(key(1), json.RawMessage("aaaa"), nil)
	c.Put(key(2), nil, errors.New("failed"))
	if _, err, ok := c.Get(key(2)); !ok || err == nil {
		t.Fatal("a failed prepare is not kept")
	}
	c.Get(key(1))
	c.Put(key(3), json.RawMessage("bbbb"), nil) // drops 2, the least recently used
	if _, _, ok := c.Get(key(2)); ok {
		t.Fatal("the cache keeps more than its entries")
	}
	c.Put(key(4), json.RawMessage("cccccccc"), nil) // 4+8 > 10 bytes: drops 1, then 3
	if _, _, ok := c.Get(key(1)); ok {
		t.Fatal("the cache keeps more than its bytes")
	}
	c.Put(key(5), json.RawMessage("ddddddddddd"), nil)
	if _, _, ok := c.Get(key(5)); ok {
		t.Fatal("the cache keeps a result larger than itself")
	}
}
