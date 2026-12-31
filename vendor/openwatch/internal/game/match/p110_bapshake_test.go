// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
)

// Baptiste's Biotic Launcher (graph 0x1932) begins its volley n10 (s6) at each burst; the volley's begin runs SetVar n80
// (#1769 = 0) and begins ChaseVar n21 (s12, toward 100, out #1769, m_varResetsToInitialValueOnStateReentry = 1, m_onVarInterrupt = 0), which is still on from the
// first burst. The write lets the chase's link go (m_onVarInterrupt = 0) and the begin is a re-entry: (ChaseVar vt+0x68)
// re-initialises when node+0x14D (m_varResetsToInitialValueOnStateReentry) is set and node+0x120 (m_out_Var, hash m_out_Var) names a variable: it lets the
// link go and runs the setup again, which links #1769 again. Live p110_bap run (2026-11-03): from the
// second burst on the client held #1769 bound (b1) while the confirmed frame had it unbound, a rollback at every burst's start.
func TestBaptistesChaseKeepsItsVariableBoundAcrossBursts(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var hero uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Baptiste" {
			hero = h.GUID
		}
	}
	if hero == 0 {
		t.Skip("no Baptiste in the data")
	}
	const graph, chase, chased = 0x1932, 12, 1769
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Baptiste", hero, 0})
	p := s.order[0]
	s.drive(0.5, actor{p, steady(input{})})
	weapon := -1
	for id, info := range p.bodyScript.Snapshot().Instances {
		if info.Graph == graph {
			weapon = id
		}
	}
	if weapon < 0 {
		t.Fatalf("no instance of graph %#x", graph)
	}
	volleys, seen := 0, 0
	wasFiring := false
	for step := 0; step < 90; step++ {
		s.drive(0.016, actor{p, steady(input{buttons: btnPrimary})})
		snap := p.bodyScript.Snapshot()
		volley, _ := snap.States.Get(driver.StateKey{weapon, 6})
		if volley.Active && !wasFiring {
			volleys++
		}
		wasFiring = volley.Active
		st, ok := snap.States.Get(driver.StateKey{weapon, chase})
		if !ok || !st.Active {
			continue
		}
		seen++
		v, ok := snap.Vars.Get(driver.VarKey{weapon, chased})
		if !ok || len(v.Bindings) != 1 || v.Bindings[0].State != chase {
			t.Fatalf("step %d (burst %d): #%d is %+v (%v) while the chase s%d is on: want it bound to the chase", step, volleys, chased, v, ok, chase)
		}
	}
	if volleys < 2 || seen == 0 {
		t.Fatalf("%d bursts, chase on in %d samples: want two bursts or more with the chase on", volleys, seen)
	}
}

// Catches: Mei's stream hurting the Reinhardt who holds the barrier it stops at (live p110_mei run 2026-11-03: the bot took 1.36 a
// hit, a full 2.75 under his armour, beside the barrier's 2.75). Mei holds her primary at the chest of an enemy Reinhardt 4 m and
// 6 m ahead whose barrier faces her: the barrier takes the stream, he takes nothing.
func TestMeisStreamStopsAtTheBarrierBeforeItsHolder(t *testing.T) {
	t.Parallel()
	for _, d := range []float64{4, 6} {
		s := newSceneTuned(t, [2]int{1, 1}, func(dd *Deps) { dd.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
			sceneHero{"Mei", heroNamed(t, "Mei"), 0}, sceneHero{"Rein", heroNamed(t, "Reinhardt"), 1})
		mei, rein := s.order[0], s.order[1]
		s.placeFrom(mei, mei, [3]float64{0, 0, 30})
		s.placeFrom(rein, mei, [3]float64{0, 0, d})
		eye := mei.mover.Position
		eye[1] += 1.6
		ry, rp, _ := toward(rein, eye)
		shield := input{buttons: btnSecondary, yaw: ry, pitch: rp, held: true}
		at := rein.mover.Position
		at[1] += 1.3
		yaw, pitch, _ := toward(mei, at)
		s.drive(0.6, actor{mei, steady(input{yaw: yaw, pitch: pitch, held: true})}, actor{rein, steady(shield)})
		host := madeHost{s.a.m}
		barrier := func() float64 {
			total := 0.0
			for _, m := range s.madeAll() {
				if v, ok := host.Health(m.ID); ok && !m.Gone() && !m.Died() {
					total += v[0] + v[1] + v[2]
				}
			}
			return total
		}
		b0, h0 := barrier(), healthOf(s, rein)
		s.drive(1.0, actor{mei, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})}, actor{rein, steady(shield)})
		took, held := b0-barrier(), h0-healthOf(s, rein)
		if took <= 0 {
			t.Fatalf("%.0f m: the barrier took %.2f: the stream never reached it (the control fails)", d, took)
		}
		if held > 0 {
			t.Errorf("%.0f m: Reinhardt lost %.2f behind his barrier (it took %.2f), want 0", d, held, took)
		}
	}
}
