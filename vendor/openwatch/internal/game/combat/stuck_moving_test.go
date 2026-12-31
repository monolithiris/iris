// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/observers"
)

// emptyArena is an arena with no made entities and no map.
type emptyArena struct{ madeArena }

func (emptyArena) Ghosts() []observers.Body            { return nil }
func (emptyArena) MadeTargets(uint64, uint32) []Target { return nil }

// Catches: a projectile that sticks to a running body taking its place on the body from where the body stands now, not from
// the pose the shooter's client hit (shownTo). The client attaches its copy through the hit's own transform (AttachAtHit,
// ), the pose it cast at, so the stuck point sits where the shot met the body. The server measured it from the body
// as it is now, so a Pulse Bomb stuck to a strafing target rode beside him by the distance he moved in the delay.
func TestAProjectileStuckToARunningBodySitsWhereItMetIt(t *testing.T) {
	t.Parallel()
	c := &Combat{cfg: Config{Arena: emptyArena{}}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{7: {
		{tick: 100, feet: Vec{0, 0, 10}, height: 2},
		{tick: 101, feet: Vec{0.1, 0, 10}, height: 2},
		{tick: 102, feet: Vec{0.2, 0, 10}, height: 2},
		{tick: 103, feet: Vec{0.3, 0, 10}, height: 2},
		{tick: 104, feet: Vec{0.4, 0, 10}, height: 2},
	}}}
	c.vitals[7] = NewVitals(7, 200, 0, 0)
	now := Target{Entity: 7, Team: 1, Feet: Vec{0.4, 0, 10}, Height: 2, Radius: 0.3, EndsPierce: true}
	// the step from frame 104 of a launch 3 frames behind: the shooter's client drew the body at x 0.1
	r := &Rocket{Shooter: shooterOf{team: 0}, framed: true, frame: 105, viewBack: 3, Left: 5, Velocity: Vec{0, 0, 20},
		Flight: Flight{Stick: &Stick{Max: 1, Entity: true, Characters: true, Fuse: 1, Hold: 999}}}
	m := move{from: Vec{0.1, 1, 0}, to: Vec{0.1, 1, 12}, direction: Vec{0, 0, 1}, length: 12}
	best := c.firstHit(r, m, []Target{now})
	if !best.found || !best.body || best.enemy.Entity != 7 {
		t.Fatalf("the step met %+v, want the body", best)
	}
	point := r.hitAt(m, best.t)
	c.stick(r, best, point, "hit")
	if r.Carrier != 7 {
		t.Fatalf("stuck to %d, want the body 7", r.Carrier)
	}
	// on the body's axis line, as it met it: 0 to the side of its feet
	if x := r.CarrierOffset[0]; math.Abs(x) > 1e-6 {
		t.Errorf("stuck %.3f m to the side of the body's feet, want 0 (where the shot met the body)", x)
	}
}
