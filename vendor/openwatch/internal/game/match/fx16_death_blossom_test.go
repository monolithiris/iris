// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strconv"
	"strings"
	"testing"
)

// fx16: Death Blossom (0x44) hurts heroes only through its aura's volley (0x45 n0: 5 shots/s of 34, the amount's fallback
// when #6906 is 0), 170/s; its 170/s ModifyHealth (n79, SO) runs on #1184, the list of n78 (kinds 0x40 with any of tag 0x3A,
// a barrier's), which a hero body (no tag 0x3A) is not on. Before, a body's tags were unknown to the searches
// (query.Facts.Tags nil), the any-of list did not refuse it, and the foe took both: 2.7 a tick plus 36.5 every 12 ticks,
// 343/s (os3 sweep, abilities_1029c.csv).
func TestFx16DeathBlossomHeroDamage(t *testing.T) {
	t.Parallel()
	var reaper uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Reaper" {
			reaper = h.GUID
		}
	}
	if reaper == 0 {
		t.Skip("no Reaper in the data")
	}
	row, loss := os1Run(t, reaper, 37, os1Bits[37].bits, false, true, false, 0)
	cols := strings.Split(row, ",")
	events := strings.Fields(cols[len(cols)-2]) // foe_events
	small := 0
	for _, e := range events {
		_, amount, _ := strings.Cut(e, ":")
		if a, err := strconv.ParseFloat(amount, 64); err == nil && a < 10 {
			small++
		}
	}
	if small > 1 || loss > 560 || loss < 400 {
		t.Fatalf("Death Blossom on a hero: loss %.0f (want ~510 = 34 x 5/s x 3 s), %d ticks of continuous damage (want 0); events %v",
			loss, small, events)
	}
}
