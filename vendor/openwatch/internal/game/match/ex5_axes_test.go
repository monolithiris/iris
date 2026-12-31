// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
)

// placeBarrierPitched places her Photon Barrier with her aim pitched (down positive, the command's pitch word).
func placeBarrierPitched(a *bench, p, other *Player, yaw, pitch int) *entities.Entity {
	p.bodyScript.SetUltCharge(p.bodyScript.UltCost())
	a.run(0.2)
	aimed(a, p, aim{0x20, yaw, pitch}, other, aim{})
	for i := 0; i < 30; i++ {
		aimed(a, p, aim{0, yaw, pitch}, other, aim{})
	}
	aimed(a, p, aim{0x01, yaw, pitch}, other, aim{})
	for i := 0; i < 60; i++ {
		aimed(a, p, aim{0, yaw, pitch}, other, aim{})
	}
	barriers := madeOf(a, symBarrier)
	if len(barriers) != 1 {
		return nil
	}
	return barriers[0]
}

// The Photon Barrier stands upright and level whatever her pitch (user fact from the real game). 0x156B n82 sets #2483 to
// her STUConfigVarGetEntityForwardVector and st9's Pet faces it as-is
// (m_vPlacementForward, no flattening node); the made entity keeps only its yaw (entities.Set.yawOf: atan2 of x and z) and no up
// (HasUp false), so each client's movement record carries the yaw word alone: the client draws it upright.
func TestHerPhotonBarrierStandsUprightAimedDownOrUp(t *testing.T) {
	t.Parallel()
	for _, pitch := range []int{4000, -4000} {
		a, p, other := symmetraOn(t, [3]float64{4, 0, 0}, stageLibrary(t, practice([2]int{1, 1})), guidname.HeroReaper)
		start := p.mover.Position
		b := placeBarrierPitched(a, p, other, 8192, pitch)
		if b == nil {
			t.Fatalf("pitch %d: no barrier", pitch)
		}
		t.Logf("pitch %d: barrier at %+v (start %v) yaw %.4f up %v/%v", pitch, b.Position, start, b.Yaw, b.Up, b.HasUp)
		if math.Abs(b.Yaw-math.Pi/4) > 0.01 || b.HasUp {
			t.Errorf("pitch %d: the barrier faces %.3f rad with up %v (%v), want pi/4 and upright", pitch, b.Yaw, b.Up, b.HasUp)
		}
		if d := math.Atan2(b.Position.X-start[0], b.Position.Z-start[2]); math.Abs(d-math.Pi/4) > 0.02 {
			t.Errorf("pitch %d: the barrier stands at bearing %.3f rad from her, want pi/4", pitch, d)
		}
		for _, viewer := range []*Player{p, other} {
			found := false
			for _, u := range a.m.RemoteMovements(viewer) {
				if u.Entity == b.ID && u.Movement != nil {
					found = u.Movement.Yaw == 8192
				}
			}
			if !found {
				t.Errorf("pitch %d: player %d's client got no record of the barrier facing 8192", pitch, viewer.slot)
			}
		}
	}
}
