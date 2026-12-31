// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"reflect"
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/query"
)

// Catches: D.Va's boosting mech hopping ahead for the others at a Self-Destruct (0.77 m in one tick): its records went from two
// ticks late, as its driver's commands left it, to the mech as it is now. And both steps of that tick, her command's and the set's, shown at
// once when her commands come later than that.
func TestABoostingMechShowsNoHopAtTheEject(t *testing.T) {
	t.Parallel()
	for name, behind := range map[string]int{"in time": 0, "3 ticks late": 3} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			boostAndEject(t, behind)
		})
	}
}

// boostAndEject plays a Self-Destruct of a boosting D.Va whose commands come behind ticks late, and checks what the others are shown.
func boostAndEject(t *testing.T, behind int) {
	s, a, foe, mech := mechScene(t, &bots.Table{})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	var steps []float64
	var last [3]float64
	seen, ejected := false, -1
	play := func(ticks int, in input) {
		for range ticks {
			s.drive(0.016, actor{a, steady(in)})
			if a.driving == nil && ejected < 0 {
				ejected = len(steps)
				// the mech stepped twice in this tick, by her command and by the set: the others see it a tick later than the delay
				late := s.a.m.lateShown[mech.ID]
				if late == nil || late.ahead != late.ring[len(late.ring)-1].frame-s.a.m.tick {
					t.Fatalf("the kept records at the eject: %+v", late)
				}
				if got, want := s.a.m.shownLag(foe, mech.ID), s.a.m.shownDelay()+late.ahead; got != want {
					t.Errorf("the others' records of the mech trail it %d ticks, want %d", got, want)
				}
				if got := s.a.m.shownLag(a, mech.ID); got != 0 {
					t.Errorf("her own records of the mech she left trail it %d ticks, want 0", got)
				}
			}
			if at, has := recordOf(s, a, mech.ID); has {
				if now := s.a.m.shownPet(mech).Position; at != now {
					t.Errorf("she is shown the mech she left at %v, it is at %v", at, now)
				}
			}
			if at, has := recordOf(s, foe, mech.ID); has {
				if seen {
					steps = append(steps, math.Sqrt(sq(at[0]-last[0])+sq(at[1]-last[1])+sq(at[2]-last[2])))
				}
				last, seen = at, true
			}
		}
	}
	s.frames[a] = uint32(s.a.tick - behind) // a client's commands keep the server's ticks
	play(20, input{forward: 127})
	play(40, input{forward: 127, buttons: btnShift})
	play(3, input{forward: 127, buttons: btnUltimate})
	play(20, input{})
	if ejected < 10 || len(steps) < ejected+10 {
		t.Fatalf("ejected at record %d of %d", ejected, len(steps))
	}
	before := steps[ejected-3]
	if before < 0.1 {
		t.Fatalf("the mech moves %.3f m a tick before the eject: it does not boost", before)
	}
	for i := ejected - 2; i < ejected+10; i++ {
		if steps[i] > 1.3*before {
			t.Errorf("record %d after the eject steps %.3f m, before it %.3f m a tick", i-ejected, steps[i], before)
		}
	}
	t.Logf("steps around the eject: %.3f", steps[ejected-3:ejected+10])
	play(300, input{}) // it explodes
	if !mech.Gone() || len(s.a.m.lateShown) != 0 {
		t.Errorf("the mech is gone: %v, with %d kept records", mech.Gone(), len(s.a.m.lateShown))
	}
}

// Catches: a mech shown a step back when the server takes D.Va out of it after her commands paused: the others saw it as it was by
// then, and the kept records of her last commands were older.
func TestAMechLetGoAfterAPauseShowsNoStepBack(t *testing.T) {
	t.Parallel()
	s, a, foe, mech := mechScene(t, &bots.Table{})
	s.frames[a] = uint32(s.a.tick)
	s.drive(0.6, actor{a, steady(input{forward: 127, buttons: btnShift})})
	s.a.run(0.32) // no command comes
	last, has := recordOf(s, foe, mech.ID)
	if !has {
		t.Fatal("no record of the mech")
	}
	way := mech.Mover().Velocity
	a.giveBack()
	for tick := range 6 {
		s.a.step()
		at, _ := recordOf(s, foe, mech.ID)
		if along := (at[0]-last[0])*way[0] + (at[2]-last[2])*way[2]; along < 0 {
			t.Errorf("tick %d after it was let go the mech is shown back, from %v to %v", tick, last, at)
		}
		last = at
	}
}

// recordOf is where the records of this tick put a body for a viewer.
func recordOf(s *scene, viewer *Player, entity uint32) (at [3]float64, has bool) {
	for _, u := range s.a.m.RemoteMovements(viewer) {
		if u.Entity == entity && u.Movement != nil {
			return u.Movement.Position, true
		}
	}
	return at, false
}

// mechScene is a match with D.Va driving her mech and an enemy who sees it.
func mechScene(t *testing.T, training *bots.Table) (s *scene, a, foe *Player, mech *entities.Entity) {
	t.Helper()
	sizes := [2]int{1, 1}
	s = &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots, d.Collision = training, floorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	a, foe = s.a.join(1, "Alpha", 0), s.a.join(2, "Bravo", 1)
	s.order = []*Player{a, foe}
	s.a.spawn(a)
	s.a.spawn(foe)
	s.a.pick(a, heroGUID(t, testDeps(t), "D.Va"))
	s.a.pick(foe, tankHero)
	s.a.run(1)
	for i := 0; i < 20 && a.handingOver(); i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	d := a.driven()
	if d == nil {
		t.Fatal("D.Va's controls never reached the mech")
	}
	s.placeFrom(foe, a, [3]float64{40, 0, 40})
	return s, a, foe, d.pet
}

// Catches: a cast's candidates (heroCandidates) without the training bots, or without the mech a player drives: they are Candidates' hero bodies.
func TestHeroCandidatesAreTheHeroesOfTheCandidates(t *testing.T) {
	t.Parallel()
	s, _, _, mech := mechScene(t, testDeps(t).Bots)
	m := s.a.m
	if len(m.bots) == 0 {
		t.Fatal("no training bot")
	}
	w := searchWorld{m}
	var want []query.Facts
	has := map[uint32]bool{}
	for _, f := range w.Candidates() {
		if f.Hero {
			want = append(want, f)
			has[f.Entity] = true
		}
	}
	if !has[mech.ID] || !has[m.bots[0].Entity] {
		t.Fatalf("the candidates %v lack the mech %d or the training bot %d", has, mech.ID, m.bots[0].Entity)
	}
	if got := w.heroCandidates(); !reflect.DeepEqual(got, want) {
		t.Errorf("heroCandidates gives\n%+v\nwant\n%+v", got, want)
	}
	// appendCandidates asks heroFacts only for these
	ids := w.heroIDs(nil)
	entities := m.objects.AppendAll(nil)
	for e := range m.made.Each() {
		entities = append(entities, e.ID)
	}
	for _, p := range m.players {
		entities = append(entities, p.body, p.entity)
	}
	for _, e := range entities {
		if _, ok := w.heroFacts(e); ok && !slices.Contains(ids, e) {
			t.Errorf("heroFacts answers %X, which heroIDs lacks", e)
		}
	}
}
