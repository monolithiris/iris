// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/world"
)

// fx3 (user, w166): Ashe's Dynamite and Junkrat's Concussion Mine exploded with no explosion visual. The effects live in the made
// entity's graphs (Dynamite 0x1502 n2 -> n44 0x26EF; mine 0x096B n10 -> 0x26A3), and the entity was unshown for as long as its
// shot was leased, so no client had a statescript of it: the copies the clients draw are their own projectiles. Catches: a
// stopped leased projectile whose entity runs graphs not reaching the owner's and another client's view (create + statescript).
func TestAStoppedProjectileEntityReachesTheOwnerAndAnotherClient(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		hero       string
		definition uint64
		buttons    int
	}{{"Ashe", 0x2533, 0x10}, {"Junkrat", 0x0F9B, btnShift}} {
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Alpha", heroNamed(t, c.hero), 0}, sceneHero{"Foe", tankHero, 1})
			s.acked = map[*Player]int{}
			a, foe := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(foe, a, [3]float64{3, 0, 8})
			look := input{held: true}
			view := newRemoteView(t, s.a, foe, a.body, heroNamed(t, c.hero))
			s.a.onTick = func() { view.take(s.a.tick) }
			foe.seen.add(a.body, true) // its client has the thrower's statescript, so the record names the entity (a client without: TestAClientWithNoRecordGetsTheCarriedEntityWhereItStops)
			s.drive(1, actor{a, steady(look)}, actor{foe, steady(input{})})
			const dynamite = 0x0400000000002533
			acked := s.acked
			if c.hero == "Ashe" {
				s.acked = nil
			}
			press := look
			press.buttons, press.held = c.buttons, false
			s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
			var id uint32
			for i := 0; i < 150 && id == 0; i++ {
				s.drive(0.02, actor{a, steady(look)}, actor{foe, steady(input{})})
				for _, m := range s.madeAll() {
					if m.Definition&0xFFFF == c.definition {
						id = m.ID
					}
				}
			}
			if id == 0 {
				t.Fatalf("no made entity %04X after the throw", c.definition)
			}
			if c.hero == "Ashe" {
				var lease uint32
				projectiles := s.a.m.combat.Projectiles()
				for _, shot := range projectiles.Shots() {
					if shot.Definition == dynamite {
						lease, _ = projectiles.LeaseID(a, dynamite, shot.Frame)
					}
				}
				if lease == 0 || id != lease {
					t.Errorf("the made Dynamite has ID %08X, want the thrower's predicted ID %08X", id, lease)
				}
				owner, _ := formsOf(s.a.boxes[a].entities, a.body).count(dynamite)
				observer, _ := formsOf(s.a.boxes[foe].entities, a.body).count(dynamite)
				if owner != 0 || observer != 1 {
					t.Errorf("before the owner ACK, created %d Dynamites for the owner and %d for the observer, want 0 and 1", owner, observer)
				}
				s.acked = acked
				s.ack(a)
				s.ack(foe)
			}
			// in flight (0.1 s after the made entity exists): a Dynamite shot or a mine set off now explodes in the air
			s.drive(0.1, actor{a, steady(look)}, actor{foe, steady(input{})})
			for _, who := range []*Player{a, foe} {
				n := 0
				for _, u := range s.a.boxes[who].entities {
					if u.Entity == id && u.Op == world.OpCreate {
						n++
					}
				}
				if n != 1 {
					t.Errorf("%s's client had %d creates of the entity %08X 0.1 s after the throw, still in flight; want 1", who.Name(), n, id)
				}
			}
			s.drive(4.5, actor{a, steady(look)}, actor{foe, steady(input{})})
			for _, who := range []*Player{a, foe} {
				if c.hero == "Ashe" {
					// The thrower used to get a leased copy beside the entity with the fuse graph.
					forms := formsOf(s.a.boxes[who].entities, a.body)
					if creates, scripted := forms.count(dynamite); creates != 1 || scripted != 1 {
						t.Errorf("%s's client got %d Dynamite entities (%d scripted) for one E press, want one scripted entity", who.Name(), creates, scripted)
					}
				}
				creates, chunks, destroys := 0, 0, 0
				for _, u := range s.a.boxes[who].entities {
					if u.Entity != id {
						continue
					}
					if u.Op == world.OpCreate {
						creates++
					}
					if u.Chunk != nil {
						chunks++
					}
					if u.Op == world.OpDestroy {
						destroys++
					}
				}
				if creates != 1 || chunks == 0 {
					t.Errorf("%s's client got %d creates and %d statescript chunks of %04X's entity %08X; want one create and some chunks",
						who.Name(), creates, chunks, c.definition, id)
				}
				if c.hero == "Ashe" && destroys != 1 {
					t.Errorf("%s's client got %d destroys of the Dynamite %08X after its fuse, want one", who.Name(), destroys, id)
				}
			}
			if c.hero == "Ashe" {
				s.drive(8.5, actor{a, steady(look)}, actor{foe, steady(input{})})
				s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
				s.drive(0.7, actor{a, steady(look)}, actor{foe, steady(input{})})
				for _, who := range []*Player{a, foe} {
					if n, _ := formsOf(s.a.boxes[who].entities, a.body).count(dynamite); n != 2 {
						t.Errorf("%s's client got %d distinct Dynamite IDs after the second legal E press, want two", who.Name(), n)
					}
				}
			}
		})
	}
}
