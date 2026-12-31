// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/world"
)

// A Storm Rising Trooper on its made controller files its 0x11E3 n28 orientation state's record (DATA: yaw 4, pitch 12 rad/s)
// and its view never turns faster than the record's yaw rate (driver.Turn). Engaged, its aim turns slower than that on this
// lane; walking with no target it faced the way it walked in one tick before, and now turns that way at 4 rad/s
// (orientedYaw: 695 view units a tick, not 32768).
func TestAStormRisingTroopersViewTurnsAtItsOrientationRate(t *testing.T) {
	a, p := stormRisingStory(t)
	openStormGarage(t, a, p)
	a.m.base = collision.NewWorld(blockTriangles(block{440, 540, -1, 0, 440, 540}), nil, nil, "turn lane", nil)
	p.mover.Relocate([3]float64{480, 0, 470})
	unit := a.stormMake(guidname.HeroTrooper, [3]float64{480, 0, 480}, [3]float64{480, 0, 500})
	if unit == nil || unit.Mover() == nil {
		t.Fatal("could not make a Trooper")
	}
	engine, _, ok := a.m.made.AIOf(unit.ID)
	if !ok {
		t.Fatal("the Trooper has no made controller")
	}
	limit := 4 * world.TickSeconds * 65536 / (2 * math.Pi)
	filed, worst, turned := false, 0.0, 0
	last := unit.Mover().Yaw
	for range 6 * 60 {
		a.step()
		o, on := engine.Orientation()
		if on && o.Kind == driver.OrientationBasic && o.YawRate == 4 && o.PitchRate == 12 {
			filed = true
		}
		step := math.Abs(float64(int16(unit.Mover().Yaw - last)))
		if filed && step > 0 {
			worst = max(worst, step)
			turned++
		}
		last = unit.Mover().Yaw
	}
	if !filed {
		t.Fatal("the Trooper's controller never filed its 0x11E3 n28 orientation record (4, 12)")
	}
	if turned == 0 {
		t.Fatal("the Trooper's view never turned while its orientation record was filed")
	}
	if worst > limit+1 {
		t.Fatalf("the Trooper's view turned %.0f units in a tick, more than its 4 rad/s allow (%.0f)", worst, limit)
	}
	if got := orientedYaw(engine, 0, -32768); math.Abs(float64(got)) > limit+1 || got == 0 {
		t.Fatalf("walking with no target the Trooper's view turned %d units in a tick toward the way behind it, want at most %.0f", got, limit)
	}
}
