// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// graspTargets is #375 of Moira's Biotic Grasp graph (0xF76) instance: the damage beam's lock (n208 TrackTargets, at most one).
func graspTargets(p *Player) expr.Array {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph != nil && inst.Graph.Index == 0xF76 {
			if v := inst.FindVar(expr.InstanceScope, 375, false); v != nil {
				l, _ := v.Value().(expr.Array)
				return l
			}
		}
	}
	return nil
}

// Live 1103 (Boi): Moira's Biotic Grasp damage beam (secondary) "targets nothing for a split second sometimes". Moira holds it
// on an enemy 8 m ahead who walks left and right, aiming at him every tick; once the beam holds him it must not let go.
func TestBioticGraspKeepsItsTargetOnAMovingEnemy(t *testing.T) {
	t.Parallel()
	for _, lag := range []int{0, 7, 14} {
		graspLag(t, lag)
	}
}

// graspLag is the case with Moira aiming where the enemy was lag ticks before (a remote client's view of him, ~ half its round
// trip plus the interpolation delay behind the server's present).
func graspLag(t *testing.T, lag int) {
	var moira uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Moira" {
			moira = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", moira, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 8})
	s.drive(0.3, actor{a, steady(input{})}, actor{foe, steady(input{})})
	held, gaps, first := 0, 0, -1
	var trail [][3]float64
	for i := range 180 {
		trail = append(trail, foe.mover.Position)
		at := trail[max(0, len(trail)-1-lag)]
		yaw, pitch, _ := toward(a, [3]float64{at[0], at[1] + 1, at[2]})
		side := 1
		if (i/40)%2 == 1 {
			side = -1
		}
		s.drive(0.016, actor{a, steady(input{buttons: btnSecondary, held: true, yaw: yaw, pitch: pitch})},
			actor{foe, steady(input{side: side, yaw: 32768})})
		if len(graspTargets(a)) > 0 {
			held++
			if first < 0 {
				first = i
			}
		} else if first >= 0 {
			gaps++
			t.Logf("lag %d tick %d: no target (enemy at %.3v)", lag, i, foe.mover.Position)
		}
	}
	t.Logf("lag %d: first lock at tick %d, held %d ticks, %d ticks without a target after it", lag, first, held, gaps)
	if first < 0 {
		t.Errorf("lag %d: the beam never held the enemy 8 m ahead", lag)
		return
	}
	if gaps > 0 {
		t.Errorf("lag %d: the beam let the enemy go for %d ticks after it held him", lag, gaps)
	}
}
