// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/world"
)

// A Friendly Bot in a healing orb's reach is healed at the data's rate. 10FF n1's filter asks each candidate STUConfigVarGetEntityCombinedRestorableHealth < STUConfigVarGetEntityCombinedMaxRestorableHealth, its flagged
// health now and most; the orb is a made entity, which asks through the bot's filter facts (entities.entityWorld.hostPools), and a bot's had no pools,
// so the two read null and no bot was ever listed, hurt or not. A player's had them (TestMoirasHealingOrbHealsSlowsAndIsSpent). Heals come as
// payouts every 12 frames (1102 n0 m_updateRate 3) of the aura's 65 a second (0x2A1): 12.5. The range's enemy bots shoot it, so a frame may hold a hit
// too: the rate is read from the largest payout and the gaps between them. On a flat floor with the bot brought to her: on the map's own floor her place by
// the bot lies on another level, and the floor between them breaks the orb's sight (m_lineOfSightRequired) whenever she has fallen to it.
func TestMoirasHealingOrbHealsAHurtFriendlyRangeBot(t *testing.T) {
	t.Parallel()
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Collision = beamFloor(t) }), frames: map[*Player]uint32{}}
	a := s.a
	m := a.join(1, "Moira", 0)
	s.order = append(s.order, m)
	a.spawn(m)
	a.pick(m, Moira)
	drive := ackedDrive(s, m)
	drive(2, nil)
	var b *bots.Bot
	for _, x := range a.m.bots {
		if x.Team == m.team && !x.Dead {
			b = x
			break
		}
	}
	if b == nil {
		t.Fatal("no Friendly Bot on the range")
	}
	outOfSpawnRoom(m)
	drive(0.2, nil)
	here := m.mover.Position
	b.Position = [3]float64{here[0], here[1], here[2] + 3}
	subject, _ := a.m.combat.Resolve(b.Entity)
	subject.Vitals.Damage(100)
	press := func(buttons int) { in := input{buttons: buttons}; drive(0.016, &in) }
	press(moiraOrb)
	for range 10 {
		drive(0.016, nil)
	}
	press(0x01)
	payouts, largest, gap, widest := 0, 0.0, 0, 0
	for range 120 {
		before := subject.Vitals.Total()
		drive(0.016, nil)
		gap++
		if got := subject.Vitals.Total() - before; got > 0 {
			largest = max(largest, got)
			if payouts > 0 {
				widest = max(widest, gap)
			}
			payouts, gap = payouts+1, 0
		}
	}
	// the orb's 5 m past a bot 3 m ahead is about 7.7 m at its slowed 5.5 m/s, 88 frames: the first payout within 12 frames of the reach, then one every 12: 6
	if payouts < 6 || widest > 13 || math.Abs(largest/0.192-65) > 5 {
		t.Fatalf("the bot had %d payouts, largest %.1f, widest gap %d frames: want one every 12 frames of 65 a second", payouts, largest, widest)
	}
}

// A healing or damage orb is one entity on every client: the one its graph runs on and the one the aura's tether starts at (#40, the aura's sender),
// named in the shot record so its component 50 flies it (combat.drawnByItsEntity). Before, every client held it where it was made, the tether's start,
// and the owner got a second, bare copy to look at.
func TestMoirasOrbIsOneEntityNamedInTheRecordOnEveryClient(t *testing.T) {
	t.Parallel()
	for _, orb := range []struct {
		name    string
		buttons int
	}{{"healing", 0x01}, {"damage", 0x02}} {
		t.Run(orb.name, func(t *testing.T) {
			t.Parallel()
			s := newSceneOn(t, "orb", [2]int{2, 1}, []block{{40, 70, -4, 6, 152, 154}}, sceneHero{"Moira", Moira, 0}, sceneHero{"Ally", guidname.HeroReaper, 0}, sceneHero{"Foe", guidname.HeroReaper, 1})
			m, ally, foe := s.order[0], s.order[1], s.order[2]
			others := []actor{{ally, steady(input{})}, {foe, steady(input{})}}
			idle := append([]actor{{m, steady(input{})}}, others...)
			s.drive(0.3, idle...)
			from := map[*Player]int{}
			for _, p := range s.order {
				from[p] = len(s.a.boxes[p].entities)
			}
			s.drive(0.05, append([]actor{{m, steady(input{buttons: moiraOrb})}}, others...)...)
			s.drive(0.2, idle...)
			s.drive(0.05, append([]actor{{m, steady(input{buttons: orb.buttons})}}, others...)...)
			s.drive(0.3, idle...)
			var made uint32
			for _, r := range s.a.m.combat.Rockets() {
				if r.Shooter == m && r.Entity != 0 {
					made = r.Entity
				}
			}
			if made == 0 {
				t.Fatal("no orb in flight")
			}
			for _, viewer := range s.order {
				creates, copies, records := 0, 0, 0
				for _, u := range s.a.boxes[viewer].entities[from[viewer]:] {
					if u.Op == world.OpCreate && u.Entity == made {
						creates++
					}
					if u.Op == world.OpCreate && u.Entity >= projectiles.SeenFirst && u.Entity < projectiles.SeenFirst+projectiles.SeenSpan {
						copies++
					}
					if u.Entity == m.body && u.Ch2 != nil {
						records++
					}
				}
				if creates != 1 || copies != 0 || records == 0 {
					t.Errorf("player %d got %d creates of the orb, %d copies, %d records of her body: want 1, 0, some", viewer.slot, creates, copies, records)
				}
			}
			for _, r := range s.a.m.combat.Rockets() {
				if r.Shooter != m || r.Entity != made {
					continue
				}
				if r.Shot == nil || len(projectiles.ClientIDs(r.Shot.SeenIDs)) != 0 || len(projectiles.ClientIDs(r.Shot.BoundIDs)) != len(s.order) {
					t.Fatalf("the orb's shot is %+v, want no copies and every client named on the made entity", r.Shot)
				}
				if r.Shot.FinishBound {
					t.Errorf("the orb's shot finishes its bound entity at its end (Projectiles.finishBound): Sigma's rock alone gets one (review of #419)")
				}
				for _, id := range r.Shot.BoundIDs {
					if id[1] != made {
						t.Errorf("a record names %08X, want the orb %08X", id[1], made)
					}
				}
			}
		})
	}
}

// The damage orb ends at the data's count: 0x1100 n15 adds each "damage dealt" (0012) to #11807 and n4 -> n5 destroys it at #11806 = 200. The orb was not
// told what its aura dealt (combat.tellSourceDealt), so it was never spent: a foe kept in reach took 250 and the orb flew on.
func TestMoirasDamageOrbIsSpentAtTwoHundred(t *testing.T) {
	t.Parallel()
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 30}, nil)
	aside(a, m, ally)
	everyone(a, m, moiraOrb, 0, ally, enemy)
	hold(a, 10, 0, m, ally, enemy)
	everyone(a, m, 0x02, 0, ally, enemy)
	before, frames := benchHealthOf(a, enemy), 0
	for ; frames < 500 && len(orbs(a)) > 0; frames++ {
		at := orbs(a)[0].at
		enemy.mover.Relocate([3]float64{at[0], at[1] - 1.7, at[2] + 1})
		everyone(a, m, 0, 0, ally, enemy)
	}
	gave := before - benchHealthOf(a, enemy)
	if len(orbs(a)) != 0 || gave < 199 || gave > 200+11 || frames > 300 {
		t.Fatalf("the orb gave %.1f over %d frames, in flight %d: want gone at 200 (plus at most one update of 10), about 4 s", gave, frames, len(orbs(a)))
	}
}

// An orb whose 7 s are over is gone from the server too. The flight's end kept the entity for its graphs to end (combat.expire), but 0x10FF and 0x1100 take
// neither stop message and a pet has no life bound: it stood for good where the flight ended, every client's look gone with the flight, its aura
// hurting all in reach (a foe there took 50 a second).
func TestMoirasOrbGoesWithItsFlight(t *testing.T) {
	t.Parallel()
	for _, orb := range []struct {
		name    string
		buttons int
	}{{"healing", 0x01}, {"damage", 0x02}} {
		t.Run(orb.name, func(t *testing.T) {
			t.Parallel()
			a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 300}, nil)
			aside(a, m, ally)
			everyone(a, m, moiraOrb, 0, ally, enemy)
			hold(a, 10, 0, m, ally, enemy)
			everyone(a, m, orb.buttons, 0, ally, enemy)
			var at [3]float64
			for i := 0; i < 500 && len(orbs(a)) > 0; i++ {
				at = orbs(a)[0].at
				everyone(a, m, 0, 0, ally, enemy)
			}
			if len(orbs(a)) != 0 {
				t.Fatal("the orb still flies after 8 s")
			}
			enemy.mover.Relocate([3]float64{at[0], at[1] - 1.7, at[2] + 1})
			before := benchHealthOf(a, enemy)
			hold(a, 125, 0, m, ally, enemy)
			if lost := before - benchHealthOf(a, enemy); lost != 0 {
				t.Errorf("a foe where the orb ended lost %.1f in 2 s after it", lost)
			}
			for e := range a.m.madeSet().Each() {
				if d := e.Definition & 0xFFFF; d == 0x1E60 || d == 0x1E61 {
					t.Errorf("the orb's entity %08X is still in the set", e.ID)
				}
			}
		})
	}
}
