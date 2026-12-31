// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/gamehost"
)

// Bounty Hunter (card 0x1A3, mode 0x0230000000000070) keeps its achievements' criteria in the player's controller graph 0xF74:
// a kill sends 0x1700 to the mode (n35), the mode's answer 0x16EC (0xF73 n291) comes back to the killer's controller (n39), and a
// kill made while the killer is the bounty target counts vG2022 (n40 -> n49) toward Quick on the Draw at 3 (n63 -> n61, a Criteria
// action). The first kill of the match takes the empty bounty (0xF73 n293 #16466) and makes the killer the target; three more
// kills without dying meet the criterion. Without the controller's Speech hook the Criteria action answered nothing and the
// criterion never reached the match.
// Catches: the controller's World.Speech left nil.
func TestBountyHuntersQuickOnTheDrawReachesTheMatch(t *testing.T) {
	t.Parallel()
	const (
		bountyMode  = 0x0230000000000070
		bountyCard  = 0x06300000000001A3
		quickOnDraw = 0x0D80000000008646
	)
	a, ps := ffaBench(t, bountyMode, bountyCard, 2, serverOnly(nil))
	killer, victim := ps[0], ps[1]
	if killer.controller.World.Speech == nil {
		t.Fatal("the controller's script has no Speech hook")
	}
	a.m.TakeProgress()
	met := func(got []gamehost.Progress) bool {
		for _, g := range got {
			for _, c := range g.Criteria {
				if c == quickOnDraw && g.Account == killer.account {
					return true
				}
			}
		}
		return false
	}
	var got []gamehost.Progress
	for kill := 1; kill <= 4; kill++ {
		alive := func() bool { return victim.hasBody && !a.m.combat.IsDead(victim) }
		for i := 0; i < 30*62 && !alive(); i++ {
			a.step()
		}
		if !alive() {
			t.Fatalf("the victim never came back for kill %d", kill)
		}
		a.run(2)
		if !a.m.combat.Kill(victim, killer) {
			t.Fatalf("kill %d did not kill", kill)
		}
		a.run(2)
		got = append(got, a.m.TakeProgress()...)
		if kill < 4 && met(got) {
			t.Fatalf("Quick on the Draw met after %d kills (one claim and %d as the target), want 3 as the target", kill, kill-1)
		}
	}
	if !met(got) {
		t.Fatalf("after a claim and three kills as the target the match reported %+v, want Quick on the Draw (%x)", got, uint64(quickOnDraw))
	}
}
