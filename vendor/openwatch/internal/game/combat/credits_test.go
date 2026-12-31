// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/script/nodes"
)

// Catches: an effect link not kept for its duration after its state ended, or kept past it.
func TestAnEffectLinkHoldsForItsSecondsAfterItsStateEnds(t *testing.T) {
	t.Parallel()
	c := &Combat{}
	link := nodes.EffectLink{Credit: 7, Target: 9, Seconds: 3, Key: [3]int{1, 2, 3}}
	c.EffectLink(link, true)
	c.now = 1
	c.EffectLink(link, false)
	c.now = 3.5
	if got := c.LinksOn(9); len(got) != 1 || got[0].Open {
		t.Fatalf("2.5 s after its end the links on 9 are %+v, want the closed one", got)
	}
	c.now = 4.5
	if got := c.LinksOn(9); len(got) != 0 {
		t.Fatalf("3.5 s after its end the links on 9 are %+v, want none", got)
	}
}
