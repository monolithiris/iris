// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"testing"

	"openwatch/internal/game/script/expr"
)

// Doomfist's Rocket Punch on the struck body is graph 0xD07 (gdump D07, hpres --hero Doomfist):
// - n31..n36 set the ranges: knockback #11273..#11272 = 15..30 m/s, impact #11275..#11274 = 50..100, wall slam
// #11277..#11276 = 50..150; n22/n24/n23 scale each by the charge (#215 - #11271) / (#567 - #11271);
// - ModifyHealth n14 deals the impact #9392, the impulse n58 throws the body along the punch (#2083) at #9275;
// - n59 -> the wall test n43 (STUStatescriptStateTrackSlamming: way = the body's level velocity or #2083, reach 0.6 m, 44 degrees) writes #2413,
// and TrackTargets n54 (radius 0.5) sets it too (n55/n56) when the thrown body meets another; n16 on #2413 begins
// ModifyHealth n17, the wall slam #9276 on the thrown body.
//
// So a full-charge punch deals 100 in the open and 100 + 150 against a wall.
const (
	punchGraph    = 0xD07
	punchImpact   = 100.0 // #11274
	punchWallSlam = 150.0 // #11276
	punchHold     = 90    // ticks of the secondary held: past the full charge
)

type punchRun struct {
	lost      float64
	travelled float64 // along the punch, metres
}

// punchAt runs a full-charge Rocket Punch at a foe gap metres ahead, with a wall (when wall > 0) that far behind the foe.
func punchAt(t *testing.T, gap, wall float64) punchRun {
	t.Helper()
	doom := heroNamed(t, "Doomfist")
	// where pair puts the attacker: learnt from a scene without a wall (the wall's place is absolute)
	var extra func(*Deps)
	if wall > 0 {
		_, a0, _ := pair(t, doom, [3]float64{0, 0, gap})
		at := a0.mover.Position
		walls := wallPlane([3]float64{at[0], at[1], at[2] + gap + wall}, 0)
		game := practice([2]int{1, 1})
		library := solidLibrary(t, game, walls)
		extra = func(d *Deps) { d.Collision = library }
	}
	s := newSceneTuned(t, [2]int{1, 1}, extra, sceneHero{"Alpha", doom, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, gap})
	s.drive(5, actor{a, steady(input{})}, actor{e, steady(input{})}) // the start cooldowns
	s.placeFrom(e, a, [3]float64{0, 0, gap})
	start, from := healthOf(s, e), e.mover.Position
	var run punchRun
	trace := os.Getenv("RP1_TRACE") != ""
	i := 0
	s.a.onTick = func() {
		i++
		for _, inst := range e.bodyScript.Comp.Instances() {
			if inst.Graph.Index != punchGraph {
				continue
			}
			if trace {
				var wallVar any
				if v := inst.FindVar(expr.InstanceScope, 2413, false); v != nil {
					wallVar = v.Value()
				}
				var on []int
				for _, st := range inst.States() {
					if st.Active {
						on = append(on, st.Node.Pos)
					}
				}
				fmt.Printf("RP1 %d hp %.1f pos %.2f vel %.2f wall %v on %v\n", i, healthOf(s, e), e.mover.Position, e.mover.Velocity, wallVar, on)
			}
		}
	}
	press := func(i int) input {
		if i < punchHold {
			return input{buttons: btnSecondary, held: true}
		}
		return input{}
	}
	s.drive(3, actor{a, press}, actor{e, steady(input{})})
	run.lost = start - healthOf(s, e)
	run.travelled = e.mover.Position[2] - from[2]
	return run
}

// Catches: the thrown body meeting a wall without the wall slam (n43's answer never true, n16/n17 never begun), and the
// slam dealt in the open (fx16: 250 with no wall).
func TestARocketPunchIntoAWallAddsTheWallSlam(t *testing.T) {
	t.Parallel()
	open := punchAt(t, 2, 0)
	if open.lost != punchImpact || open.travelled < 5 {
		t.Errorf("in the open: lost %.1f, thrown %.1f m, want the impact %.0f alone and a throw at 30 m/s (n58)", open.lost, open.travelled, punchImpact)
	}
	walled := punchAt(t, 2, 2)
	if walled.lost != punchImpact+punchWallSlam || walled.travelled > 2 {
		t.Errorf("2 m before a wall: lost %.1f, thrown %.1f m, want %.0f + %.0f and stopped short of the wall", walled.lost, walled.travelled, punchImpact, punchWallSlam)
	}
}
