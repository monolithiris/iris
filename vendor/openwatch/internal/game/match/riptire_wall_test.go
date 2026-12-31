// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/mover"
)

// Catches: the RIP-Tire cast 0.9 m from a wall stood behind it and drove out of the map (U-0150, Hanamura's spawn arcade). Its
// Attach (0x233 n160) holds it with the kept-place path towards a second point 1.4 m ahead of Junkrat; the client's ground
// phase puts the tire at his feet (or keeps it within 1 m of the segment) and lets the mover's step take it towards
// that point, so the wall stops it. The server put it at the point itself, on the far side of the wall. Two casts: one facing
// the wall, one facing away with Junkrat's parked body turned back to the wall over 8 ticks during the hold (the client keeps
// the tire's place in his frame, so his turn swings it; the move from where it stood is swept: review of #448); each again
// with forward held from the cast on (the hold starts each step from where it left the tire, not from the command's walk step).
func TestTheRipTireIsHeldOnJunkratsSideOfAWall(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ turn, walk bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		turn := c.turn
		far, tire := ripTireAtWall(t, c.turn, c.walk, false)
		if far >= 0 {
			t.Errorf("turn %v walk %v: the tire reached z %.2f, %.2f m behind the wall at z 12 (its farthest place %.2f)", turn, c.walk,
				far+12, far, tire)
		}
	}
}

// ripTireAtWall casts the RIP-Tire with Junkrat 0.9 m before a wall across z 12, facing it (or, with turn, facing away and
// his parked body turned back to the wall during the hold, as an outside turn would: the turn input goes to the tire; with walk, forward held from the cast on; with leak, every command's step of the held tire
// starts 0.4 m behind the wall, within the hold's 1 m radius), drives it into the wall for a second, and returns how far past the wall's plane the tire's
// centre came (negative: it stayed before it) and its farthest z.
func ripTireAtWall(t *testing.T, turn, walk, leak bool) (float64, float64) {
	t.Helper()
	sizes := [2]int{1, 1}
	hero, foeHero := heroGUID(t, testDeps(t), "Junkrat"), heroGUID(t, testDeps(t), "Soldier: 76")
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = solidLibrary(t, practice(sizes), stormWall(12))
	}, sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", foeHero, 1})
	a, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	s.placeFrom(foe, a, [3]float64{-30, 0, 0})
	idle := actor{foe, steady(input{})}
	home, _ := a.steered()
	s.placeFrom(a, a, [3]float64{-home.Position[0], 0, 12 - 0.9 - home.Position[2]})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatalf("fill: %v", err)
	}
	yaw := 0
	if turn {
		yaw = -32768
	}
	s.drive(0.3, actor{a, steady(input{yaw: yaw})}, idle)
	farthest, seen := -100.0, false
	s.a.onTick = func() {
		for _, e := range s.madeAll() {
			if uint32(e.Definition) != 0x039C || e.Gone() || e.Mover() == nil {
				continue
			}
			seen = true
			if z := e.Mover().Position[2]; z > farthest {
				farthest = z
			}
		}
	}
	forward := 0
	if walk {
		forward = 127
	}
	s.drive(0.05, actor{a, steady(input{buttons: btnUltimate, yaw: yaw, forward: forward})}, idle)
	if turn {
		// the turn input goes to the tire (the player drives it), so Junkrat's parked body is turned by hand, a tick at a time
		body, from := a.mover, a.mover.Yaw
		track := s.a.onTick
		k := 0
		s.a.onTick = func() {
			track()
			if k < 8 {
				k++
				body.Yaw = int(int16(from + 32768*k/8))
			}
		}
		s.drive(8*0.016, actor{a, func(i int) input { return input{yaw: -32768 + 32768*(i+1)/8, forward: forward} }}, idle)
		s.a.onTick = track
		if turned := int(int16(body.Yaw - from)); turned != -32768 {
			t.Fatalf("Junkrat's parked body turned %d (s16), want half a turn: the case does not swing the tire", turned)
		}
		if facts, ok := (searchWorld{s.a.m}).Facts(a.body); !ok || int(int16(int(facts.Yaw))) != body.Yaw {
			t.Fatalf("the hold's frame does not read Junkrat's turned yaw %d (facts %v %v)", body.Yaw, facts.Yaw, ok)
		}
	}
	s.drive(0.3, actor{a, steady(input{forward: forward})}, idle)
	if leak {
		stepOracle = func(p *Player, mv *mover.Mover, _ commands.Command, _ float64, _ int) {
			for _, e := range s.madeAll() {
				if uint32(e.Definition) == 0x039C && !e.Gone() && e.Mover() == mv {
					mv.Relocate([3]float64{mv.Position[0], mv.Position[1], 12.4})
				}
			}
		}
		defer func() { stepOracle = nil }()
	}
	s.drive(1.0, actor{a, steady(input{forward: forward})}, idle) // the rest of the 1.4 s hold
	stepOracle = nil
	s.drive(0.5, actor{a, steady(input{forward: forward})}, idle)
	s.drive(1, actor{a, steady(input{forward: 127})}, idle) // driven into the wall
	s.a.onTick = nil
	if !seen {
		t.Fatal("no RIP-Tire 039C was made")
	}
	return farthest - 12, farthest
}

// Catches: the command's own step of the held RIP-Tire leaked into its held place (review of #448): the hold started its
// radius test and its slide from where the step took the tire, so a step that ended past the wall but within the 1 m radius
// of the segment to the 1.4 m point was kept there. The kept-place modifier's ground phase replaces the walk's (keptMove): the
// hold starts from where it left the tire the step before. Not parallel: it sets stepOracle.
func TestTheRipTiresHoldStartsWhereItLeftTheTire(t *testing.T) {
	far, tire := ripTireAtWall(t, false, true, true)
	if far >= 0 {
		t.Errorf("the tire reached z %.2f, %.2f m behind the wall at z 12: the step's place leaked into the hold", tire, far)
	}
}
