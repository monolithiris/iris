// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
)

// sigmaBarrierFlight throws Sigma's Experimental Barrier (button 29 held for ticks updates) aimed at the point aim from his
// feet, with a body of the hero other (on Bravo's team unless allied) standing at foe from him, killed first when dead. It
// gives the barrier's place from his feet after each update.
func sigmaBarrierFlight(t *testing.T, aim, foe [3]float64, other uint64, allied, dead bool, ticks int) [][3]float64 {
	t.Helper()
	team := 1
	if allied {
		team = 0
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Sigma"), 0}, sceneHero{"Bravo", other, team})
	a, b := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(b, a, foe)
	feet := a.mover.Position
	yaw, pitch, _ := toward(a, [3]float64{feet[0] + aim[0], feet[1] + aim[1], feet[2] + aim[2]})
	look := input{yaw: yaw, pitch: pitch, held: true}
	s.drive(1, actor{a, steady(look)}, actor{b, steady(input{})})
	if dead {
		if !s.a.m.combat.Kill(b, a) {
			t.Fatal("the body ahead was not killed")
		}
		s.drive(0.5, actor{a, steady(look)}, actor{b, steady(input{})})
	}
	var path [][3]float64
	for i := 0; i < ticks; i++ {
		in := look
		in.buttons = btnSecondary
		s.drive(0.016, actor{a, steady(in)}, actor{b, steady(input{})})
		at, ok := [3]float64{}, false
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF == 0x2D25 && !e.Gone() {
				at, ok = [3]float64{e.Position.X - feet[0], e.Position.Y - feet[1], e.Position.Z - feet[2]}, true
			}
		}
		if !ok {
			t.Fatal("Sigma has no barrier")
		}
		path = append(path, at)
	}
	return path
}

// TestSigmasBarrierFliesWhereHeAims: the barrier's flight (0x1A2A n145, STUStatescriptStateScriptedFlight) goes along the
// aim 0x1B55 n491 stored (#2083, pitch included) at m_speed 16.5 m/s and keeps m_hoverHeight 1.75 over the floor below it
// (its m_hoverRaycastType 0x...A1 cast along -m_gravityUp). Before (F-2410, player report U-0080: "can't be angled where you
// face"), the flight took a teleport's settle, which kept a barrier within 2 m of the floor at its height: aimed down it flew
// level at 2.00 m.
func TestSigmasBarrierFliesWhereHeAims(t *testing.T) {
	t.Parallel()
	away := [3]float64{30, 0, 0}
	down := sigmaBarrierFlight(t, [3]float64{0, -2, 15}, away, tankHero, false, false, 90)
	if low := down[len(down)-1][1]; math.Abs(low-1.75) > 0.02 {
		t.Errorf("aimed down the barrier ends %.2f m over the floor, want it sunk to its hover height 1.75 m", low)
	}
	if mid := down[5][1]; !(mid < 1.99) {
		t.Errorf("aimed down the barrier is %.2f m up after 6 updates, want it going down from 2 m", mid)
	}
	up := sigmaBarrierFlight(t, [3]float64{0, 9, 15}, away, tankHero, false, false, 90)
	first, last := up[11], up[len(up)-1]
	climb, run := last[1]-first[1], math.Hypot(last[0]-first[0], last[2]-first[2])
	if climb < 5 {
		t.Errorf("aimed up the barrier climbed %.2f m in %d updates, want it flown up the aim", climb, len(up)-12)
	}
	if speed := math.Hypot(climb, run) / (float64(len(up)-12) * 0.016); math.Abs(speed-16.5) > 0.3 {
		t.Errorf("the barrier flew at %.2f m/s, want m_speed 16.5", speed)
	}
}

// TestSigmasBarrierPassesCorpsesAndAllies: the flight stops where its 0.9 m ray (0x1A2A n24, filter 0x...11D) meets
// something: an enemy's standing body tall enough to stand in it (Roadhog: the filter leaves a body to its receiver 0x...15,
// which counts a foe, 7), never an ally's (0) nor a corpse (its node filter does not ask for the dead: driver.CastCorpses), and
// it passes them at its flight's height.
// Before (F-2410), an enemy's corpse stopped it 0.98 m short.
func TestSigmasBarrierPassesCorpsesAndAllies(t *testing.T) {
	t.Parallel()
	ahead := [3]float64{0, 0, 6}
	level := [3]float64{0, 1.8, 20}
	for _, c := range []struct {
		name         string
		hero         uint64
		allied, dead bool
		passes       bool
	}{
		{"a standing enemy Roadhog", tankHero, false, false, false},
		{"an enemy Roadhog's corpse", tankHero, false, true, true},
		{"an allied Roadhog", tankHero, true, false, true},
		{"a standing enemy Tracer", guidname.HeroTracer, false, false, true},
	} {
		path := sigmaBarrierFlight(t, level, ahead, c.hero, c.allied, c.dead, 60)
		reached := path[len(path)-1][2]
		// the hover cast (m_hoverRaycastType, no node filter) lifts it over the floor alone: over a body it would keep 1.75 m above it
		high := path[12][1]
		for _, at := range path[12:] {
			high = max(high, at[1])
		}
		if c.passes && high > path[12][1]+0.2 {
			t.Errorf("passing %s the barrier rose to %.2f m from %.2f m, want it kept at its flight's height", c.name, high, path[12][1])
		}
		if passed := reached > 7; passed != c.passes {
			t.Errorf("with %s 6 m ahead the barrier reached %.2f m, want passed %v", c.name, reached, c.passes)
		}
	}
}
