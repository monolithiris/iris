// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/world"
)

// throwCounts plays one press of a hero's projectile ability and counts, per client, the entities of the projectile it is created.
func throwCounts(t *testing.T, hero string, button int, def uint64) (int, int, int) {
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroNamed(t, hero), 0}, sceneHero{"Bravo", tankHero, 1})
	s.acked = map[*Player]int{}
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{6, 0, 0})
	view := newRemoteView(t, s.a, foe, a.body, heroNamed(t, hero))
	s.a.onTick = func() { view.take(s.a.tick) }
	foe.seen.add(a.body, true)
	s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	from := map[*Player]int{a: len(s.a.boxes[a].entities), foe: len(s.a.boxes[foe].entities)}
	s.drive(0.05, actor{a, steady(input{buttons: button})}, actor{foe, steady(input{})})
	shots := map[*projectiles.Shot]bool{}
	ids := map[uint32]bool{}
	for range 250 {
		for _, r := range s.a.m.combat.Rockets() {
			if r.Definition != def {
				continue
			}
			if r.Entity != 0 {
				ids[r.Entity] = true
			}
			if r.Shot != nil {
				shots[r.Shot] = true
			}
		}
		for shot := range shots {
			for _, id := range slices.Concat(shot.SeenIDs, shot.BoundIDs) {
				ids[id[1]] = true
			}
			for _, id := range shot.Created {
				ids[id] = true
			}
		}
		s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
	}
	count := func(p *Player) int {
		created := map[uint32]bool{}
		for _, u := range s.a.boxes[p].entities[from[p]:] {
			if ids[u.Entity] && u.Op == world.OpCreate {
				created[u.Entity] = true
			}
		}
		return len(created)
	}
	return len(shots), count(a), count(foe)
}

// Catches (user 2026-12-06, "fix the being drawn twice"): a thrown projectile drawn twice. Echo's Sticky Bombs 0x2CBA were her predicted
// copy plus the server's bound entity on her own client (12 for 6); Junkrat's Concussion Mine 0x0F9B was the copy plus the shown entity on
// every client. Each projectile must be one entity on the thrower's client and on a foe's (combat.carriedToItsStick, OwnerLeaseID).
func TestAThrownStickyBombOrMineIsOneEntityOnEachClient(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, hero string
		button     int
		def        uint64
	}{{"Sticky Bombs", "Echo", btnSecondary, guidname.EntityStickyBomb}, {"Concussion Mine", "Junkrat", btnShift, guidname.EntityConcussionMine}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			n, own, foe := throwCounts(t, c.hero, c.button, c.def)
			if n == 0 {
				t.Fatalf("no shot of %s", c.name)
			}
			if own != n || foe != n {
				t.Errorf("%d shots of %s gave the thrower's client %d entities and the foe's %d, want %d each", n, c.name, own, foe, n)
			}
		})
	}
}
