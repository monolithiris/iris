// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/world"
)

// Catches: Torbjörn's turret whose head snaps (ta3, client 20261102-070234): told the enemy's way in one record. Its controller
// 0x0070 names rates 6 and 8 (n4, n5, n31: 6 * (1 - #6074), 8 * (1 - #6074)), so the scene's turret must carry them and arrive on
// the enemy, and a head with half a turn to go takes about half a second, never more than the rate in a frame. Fails without
// driver.AIEngine.AimRates and madeHead.
func TestTorbjornsTurretHeadTurnsAtItsControllersRate(t *testing.T) {
	t.Parallel()
	var yawRate, pitchRate float64
	arrived := false
	torbScene(t, 6, func(s *scene, e *entities.Entity, at float64) {
		if e == nil {
			return
		}
		if y, p, ok := s.a.m.made.ShooterAimRates(e.ID); ok {
			yawRate, pitchRate = y, p
		}
		if h := s.a.m.madeHeads[e.ID]; h != nil && at >= 3 {
			arrived = arrived || (h.lateYaw == 0 && h.latePitch == 0)
		}
	})
	if yawRate != 6 || pitchRate != 8 {
		t.Fatalf("the turret's aim rates are %v and %v, want 0x0070's 6 and 8", yawRate, pitchRate)
	}
	if !arrived {
		t.Fatal("the head never arrived on the enemy")
	}
	h := &madeHead{yawRate: 6, pitchRate: 8}
	frames := 0
	for ; frames < 200 && (frames == 0 || h.lateYaw != 0); frames++ {
		last := h.yaw
		h.turn(3, 0.5)
		if d := math.Abs(math.Remainder(h.yaw-last, 2*math.Pi)); d > 6*world.TickSeconds+1e-9 {
			t.Fatalf("frame %d: the head turned %v, want at most %v", frames, d, 6*world.TickSeconds)
		}
	}
	if want := int(math.Ceil(3 / (6 * world.TickSeconds))); frames != want {
		t.Fatalf("3 radians took %d frames at 6 radians a second, want %d", frames, want)
	}
}

// The aim the head's lateness gives: exact once arrived, the head's way while late.
func TestAMadeHeadAimsBehindByWhatItHasNotTurned(t *testing.T) {
	t.Parallel()
	want := [3]float64{0, 0, 1}
	if got := (*madeHead)(nil).behind(want); got != want {
		t.Fatalf("no head: %v", got)
	}
	h := &madeHead{yawRate: 6, pitchRate: 8}
	h.turn(1, 0) // wants 1 radian, has turned 6*tick: late by the rest
	got := h.behind([3]float64{math.Sin(1), 0, math.Cos(1)})
	if y, _ := aimAngles(got); math.Abs(y-6*world.TickSeconds) > 1e-9 {
		t.Fatalf("late head aims at yaw %v, want %v", y, 6*world.TickSeconds)
	}
}

// Catches: Torbjorn's turret with no beam (0x1688 n97 asks STUConfigVarGetAITarget of the controller on the client, which reads component 70's
// replicated list): the controller's update must name the foe in slot 0 while it engages. Fails without Match.fireTargets.
func TestTorbjornsTurretControllerTellsTheClientItsTarget(t *testing.T) {
	t.Parallel()
	told := uint32(0)
	torbScene(t, 5, func(s *scene, e *entities.Entity, at float64) {
		if e == nil {
			return
		}
		s.a.m.RemoteMovements(s.order[0])
		for _, c := range s.madeAll() {
			if c.Pawn == e.ID {
				if v, ok := s.order[0].firesTold[c.ID]; ok {
					told = v
				}
			}
		}
	})
	if told == 0 {
		t.Fatal("the turret's controller never told Torbjorn's client a target in 5 s")
	}
}
