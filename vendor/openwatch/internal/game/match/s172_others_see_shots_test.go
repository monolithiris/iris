// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/projectiles"
)

// Pins (s172): every client that has the shooter's body gets a thrown or fired shot's copy and its shot record, ally or
// enemy, near or far: showOthers' only filters are Seen (the body's create went and a movement record followed,
// RemoteMovements) and Observers.Has (its first statescript frame arrived); there is no distance or team filter, and the
// server sends every player's body to every client (visibility.go). s165's bench (nzTrapScene) had Bravo get no copy of
// Junkrat's Steel Trap only because it never ran RemoteMovements nor acked before the throw: Seen and Has stayed false.
// The copy create goes in the tick of the server's volley, the record (held one tick) in the next.
func TestEveryViewerOfTheShooterGetsTheShotsCopyAndRecord(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, hero string
		buttons    int
	}{{"trap", "Junkrat", btnAbility2}, {"frag", "Junkrat", 0x01}, {"rocket", "Soldier: 76", 0x02}, {"dart", "Ana", btnShift}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newSceneOn(t, "s172", [2]int{3, 2}, []block{}, sceneHero{"Shooter", heroNamed(t, c.hero), 0},
				sceneHero{"Ally6", guidname.HeroReaper, 0}, sceneHero{"Ally30", guidname.HeroReaper, 0}, sceneHero{"Foe6", guidname.HeroReaper, 1}, sceneHero{"Foe30", guidname.HeroReaper, 1})
			pastAssemble(s.a, s.order[0])
			sh := s.order[0]
			outOfSpawnRoom(sh)
			q := sh.mover.Position
			for i, dx := range []float64{6, 30, -6, -30} {
				s.order[i+1].mover.Relocate([3]float64{q[0] + dx, q[1], q[2]})
			}
			var idle []actor
			for _, p := range s.order {
				idle = append(idle, actor{p, steady(input{})})
			}
			s.drive(0.5, idle...)
			from := map[*Player]int{}
			for _, p := range s.order {
				from[p] = len(s.a.boxes[p].entities)
			}
			start := s.a.tick
			s.drive(0.016, append([]actor{{sh, steady(input{buttons: c.buttons})}}, idle[1:]...)...)
			s.drive(0.5, idle...)
			first := -1 // the tick the first viewer got its copy
			for _, p := range s.order[1:] {
				box := s.a.boxes[p]
				record, copied := -1, -1
				for i := from[p]; i < len(box.entities); i++ {
					u := box.entities[i]
					if u.Entity == sh.body && u.Ch2 != nil && record < 0 && copied >= 0 {
						record = box.ticks[i] - start
					}
					if u.Entity >= projectiles.SeenFirst && u.Entity < projectiles.SeenFirst+projectiles.SeenSpan && copied < 0 {
						copied = box.ticks[i] - start
					}
				}
				if copied < 0 || record < copied || record > copied+1 {
					t.Errorf("%s: copy create at +%d, the shooter's record at +%d: want a copy and its record a tick on", p.name, copied, record)
				}
				if first < 0 {
					first = copied
				} else if copied != first {
					t.Errorf("%s got the copy at +%d, the first viewer at +%d: want one tick for all", p.name, copied, first)
				}
			}
		})
	}
}

// Pins (s172) that nzTrapScene's Bravo, 6 m from the bot and about 20 m from Junkrat, gets his own copy of the Steel Trap's
// flight, as a live client does (the scene now runs the live frame loop: RemoteMovements and the acks).
func TestSteelTrapSceneBravoGetsTheTrapsCopy(t *testing.T) {
	t.Parallel()
	a, p, _, _, press := nzTrapScene(t, 20)
	got := false
	press(10, func(int) {
		for _, s := range a.m.combat.Projectiles().Shots() {
			for _, id := range s.SeenIDs {
				if s.Definition&0xFFFF == 0x11A9 && id[0] != uint32(p.slot) {
					got = true
				}
			}
		}
	})
	if !got {
		t.Fatal("Bravo got no copy of the trap's flight 0x11A9")
	}
}
