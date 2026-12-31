// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Round 41 (docs/RETRIBUTION.md).

// Catches (item 3, live round 38: "the Assassin's pin animation still doesn't show"; retail zooms in on her while she keeps
// attacking): her 0x1157 n18 holds 0x8FE up to her victim (#536) while she pins him, and his pin graph 0x1177's n17 takes it
// into n46 (state 36: under it, for the local player, the camera on her hard point, n22) and his pin clips n2/n3 (states 2, 3).
// A unit's message state sent once as it began, before 0x1177 ran, so n17 never took it: none of the three were on, on the
// server or on his client.
func TestARetributionPinnedPlayerTakesTheAssassinsHold(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	u := unitAt(a, p, guidname.HeroAssassin, 2)
	own := newClientCopies(t, a, p, map[uint32]uint64{p.body: p.hero.GUID, u.ID: guidname.HeroAssassin})
	server, client := false, false
	for end := a.now + 8; a.now < end && !(server && client); {
		a.combatHeal(p)
		a.live(0.05, p)
		own.apply()
		if in := p.bodyScript.Comp.Running(0x1177); in != nil && in.State(36) != nil && in.State(36).Active {
			server = true
		}
		client = client || own.on(p.body, 0x1177, 36)
	}
	if !server || !client {
		t.Fatalf("the pin's camera branch (0x1177 state 36): on the server %v, on the victim's client %v", server, client)
	}
}
