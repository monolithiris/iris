// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

// Round 45 (presentation; docs/RETRIBUTION.md): each test fails without its fix.

// Catches (item 2, live: troopers' muzzle "firework" while they do not shoot, and no tracers): a mission unit's volley (0x102E
// state 23) was held on in every snapshot (HoldVolleys, the training bots' rule), so the client's copy had it on for good. Now it is on
// only through a burst, off between bursts, and the shots still reach the client as shot records.
func TestARetributionTroopersVolleyIsOffBetweenBursts(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	u := unitAt(a, p, guidname.HeroTrooper, 12)
	c := newClientCopies(t, a, p, map[uint32]uint64{u.ID: guidname.HeroTrooper})
	on, offAfter, records := 0, 0, 0
	for end := a.now + 10; a.now < end; {
		a.combatHeal(p)
		a.live(0.016, p)
		a.m.RemoteMovements(p) // the transport's call: the unit's body is "seen" from the frame after its create
		c.apply()
		if c.on(u.ID, 0x102E, 23) {
			on++
		} else if on > 0 {
			offAfter++
		}
	}
	for _, e := range a.boxes[p].entities {
		if e.Entity == u.ID && e.Ch2 != nil {
			records++
		}
	}
	if on == 0 || offAfter == 0 || records == 0 {
		t.Fatalf("the trooper's volley on the client: on %d samples, off after %d; shot records %d", on, offAfter, records)
	}
}

// Catches (item 4, live: "reviving a downed player has no respawn-drone animation"): 0x125E makes the revive drone from #9941e,
// which 0xF45's own entry sets (n22: entity definition 0x1AA5) and the server, which runs only a slice of 0xF45, never did, so no
// drone was made. A down and a teammate's revive now make it.
func TestARetributionReviveMakesTheDrone(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(4, p, q)
	f := p.feet()
	a.m.combat.Kill(p, nil)
	q.mover.Position = [3]float64{f[0] + 1, f[1], f[2]}
	var drone uint32
	for i := 0; i < 400 && drone == 0; i++ {
		a.live(0.05, p, q)
		for _, e := range a.m.madeSet().Entities() {
			if e.Definition == guidname.EntityReviveDrone {
				drone = e.ID
			}
		}
	}
	if drone == 0 {
		t.Fatalf("no revive drone (%X) made; dead %v", uint64(guidname.EntityReviveDrone), a.m.combat.IsDead(p))
	}
	a.live(0.5, p, q)
	for _, viewer := range []*Player{p, q} {
		created := false
		for _, e := range a.boxes[viewer].entities {
			created = created || e.Entity == drone && e.Op == world.OpCreate
		}
		if !created {
			t.Errorf("%s's client was not sent the revive drone %08X", viewer.name, drone)
		}
	}
}
