// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// madeChargeLane uses the installed roster and body graph on a level floor.
// The fixture positions the player, then waits for the roster controller to
// start its charge from that encounter.
func madeChargeLane(t *testing.T, floor []collision.Triangle9) (*bench, *Player, *entities.Entity) {
	t.Helper()
	a, p := stormRisingStory(t)
	openStormGarage(t, a, p)
	a.m.base = collision.NewWorld(floor, nil, nil, "charge lane", nil)
	deps := *a.m.deps
	deps.Collision, a.m.grid = nil, nil // the garage's walkable grid does not hold the lane: with it no goal is found and the charge has nowhere to steer
	a.m.deps = &deps
	p.mover.Relocate([3]float64{480, 0, 509})
	charger := a.stormMake(guidname.HeroHeavyAssault, [3]float64{480, 0, 480}, p.feet())
	if charger == nil || a.unitControl(charger) == nil {
		t.Fatal("charger has no made controller")
	}
	for until := a.now + 12; firstOn(charger.Component(), turnClass) == nil; {
		if a.now >= until {
			t.Fatal("the controller never started a charge")
		}
		a.step()
	}
	return a, p, charger
}

// ASSISTED: the fixture positions the player and adds a wall mid-charge.
// The body graph's wall probe (0x1408 n9) must trigger the impact transition
// when a blocker appears in its path.
func TestAMadeChargeDetectsAWallThatClosesDuringTheRun(t *testing.T) {
	floor := blockTriangles(block{440, 540, -1, 0, 440, 540})
	a, _, charger := madeChargeLane(t, floor)
	charge := charger.Component().Running(0x1408)
	if charge == nil {
		t.Fatal("charger has no charge graph")
	}

	front := charger.Mover().Position[2] + 4
	closed := append(floor, blockTriangles(block{470, 490, 0, 5, front, front + 0.5})...)
	a.m.base = collision.NewWorld(closed, nil, nil, "closed charge lane", nil)
	for until := a.now + 1; a.now < until; {
		a.step()
		if phase := charge.FindVar(expr.InstanceScope, 59, false); phase != nil && expr.Int(phase.Value()) == 2 {
			if at := charger.Mover().Position[2]; at >= front {
				t.Fatalf("charge registered a wall impact after passing through it: z = %.2f, wall = %.2f", at, front)
			}
			return
		}
	}
	t.Fatalf("the charge did not transition to wall impact at z = %.2f (wall at %.2f)", charger.Mover().Position[2], front)
}

// ASSISTED: the target is moved to one side after the charge starts and the
// destination is recalculated. The controller's steering input should turn the
// body within the active Steer state's authored 30 degrees per second (0x1408 n20).
func TestAMadeChargeSteersAtItsAuthoredRate(t *testing.T) {
	a, p, charger := madeChargeLane(t, blockTriangles(block{440, 540, -1, 0, 440, 540}))
	p.mover.Relocate([3]float64{470, 0, 509})
	delete(a.m.madeGoals, charger.ID)
	mv := charger.Mover()
	start := mv.Yaw
	maxStep := int(math.Ceil(30 * s16PerDegree * world.TickSeconds))
	for range 24 {
		before := mv.Yaw
		a.step()
		if mv.Flags()&mover.Steering == 0 {
			t.Fatal("the active Steer state did not reach the made mover")
		}
		if turn := wrapYaw(mv.Yaw - before); turn < -maxStep || turn > maxStep {
			t.Fatalf("body yaw changed by %d in one step, want at most %d", turn, maxStep)
		}
	}
	if turn := wrapYaw(mv.Yaw - start); turn >= 0 {
		t.Fatalf("body yaw changed by %d, want a turn toward the target on its right", turn)
	}
}
