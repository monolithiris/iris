// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
)

// deck is beltWorld's carrying top (entity 77) cut at x = edge: the floor alone lies past it.
type deck struct{ edge float64 }

func (d deck) Ray(origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	if origin[0] >= d.edge {
		return 0, collision.TriInfo{}, false
	}
	return belt{}.Ray(origin, direction, length, category)
}

// A recall from a moving carrier to a place off it stands the body at the recorded world place with no parent from the hold's first
// tick: the keeper's ring entries name no parent (clears the link with after turning the place into the
// world's), so the state the rewinder puts on the body has none. The server kept the carrier for its detach ticks.
func TestARecallFromACarrierLeavesItsParentAtOnce(t *testing.T) {
	t.Parallel()
	const s = 40.0
	world := collision.NewWorld([]collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}, nil, nil, "deck", nil).WithOverlay(deck{edge: 20})
	m, step := rideBelt(t, world, 0, 3)
	for i := 0; i < 10; i++ { // riding the moving deck
		step(0)
	}
	target := [3]float64{30, m.Position[1], m.Position[2]} // recorded off the deck, on the floor
	m.Rewind(target, 0.1)
	step(0)
	if m.Parent() != 0 {
		t.Fatalf("the body recalled off the deck still has parent %d in the hold's first tick, want none (the ring's state names no parent)", m.Parent())
	}
	for i := 0; i < 5; i++ { // the rest of the hold: int(0.1/0.016 + 0.5) = 6 ticks
		step(0)
	}
	if math.Abs(m.Position[0]-30) > 0.01 || m.Parent() != 0 {
		t.Fatalf("the recall's last tick stands the body at %v with parent %d, want x 30 (the recorded world place) and none", m.Position, m.Parent())
	}
}

// A recall to a place on the moving deck ends on the recorded world place, not where the deck has since taken that place, and the
// body is parented to the deck again by the probe after (attach 1). Its velocity is the hold's steps' (pin), unmeasured over a
// carrier, so how it rides on after is not pinned here.
func TestARecallOntoAMovingCarrierLandsAtTheWorldPlaceAndRides(t *testing.T) {
	t.Parallel()
	const s = 40.0
	world := collision.NewWorld([]collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}, nil, nil, "deck", nil).WithOverlay(deck{edge: 20})
	m, step := rideBelt(t, world, 0, 3)
	for i := 0; i < 10; i++ {
		step(0)
	}
	target := [3]float64{-5, m.Position[1], m.Position[2]}
	m.Rewind(target, 0.1)
	for i := 0; i < 6; i++ { // the hold: int(0.1/0.016 + 0.5) = 6 ticks
		step(0)
	}
	if math.Abs(m.Position[0]+5) > 0.01 {
		t.Fatalf("the recall's last tick stands the body at x %.4f, want the recorded world place x -5", m.Position[0])
	}
	if m.Parent() != 0 {
		t.Fatalf("the body recalled onto the deck has parent %d in the hold's last tick, want none (the rewinder's held state clears the link each frame; no step relinks in the hold)", m.Parent())
	}
	step(0)
	if m.Parent() != 77 {
		t.Fatalf("the body recalled onto the deck has parent %d in the first tick after the hold, want the deck (77, the step's probe, attach 1)", m.Parent())
	}
}

// A statescript teleport (Shadow Step, a teleporter: Relocate) from a moving carrier to a place off it leaves the parent at once: the
// client's next step probes at the new place, which names no carrier, so gives no carry and drops the link. The
// server kept the parent for its detach ticks and the old carrier carried the teleported body in them.
func TestATeleportOffACarrierDropsItsParentAtOnce(t *testing.T) {
	t.Parallel()
	const s = 40.0
	world := collision.NewWorld([]collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}, nil, nil, "deck", nil).WithOverlay(deck{edge: 20})
	m, step := rideBelt(t, world, 0, 3)
	for i := 0; i < 10; i++ {
		step(0)
	}
	m.Relocate([3]float64{30, m.Position[1], m.Position[2]})
	if m.Parent() != 0 {
		t.Fatalf("the body teleported off the deck keeps parent %d, want none (the probe at its place names no carrier)", m.Parent())
	}
	step(0)
	if m.Parent() != 0 {
		t.Fatalf("the body teleported off the deck has parent %d after a tick, want none", m.Parent())
	}
}

// A teleport along the carrier's deck keeps the parent and rides on from the new place.
func TestATeleportAlongACarrierKeepsItsParent(t *testing.T) {
	t.Parallel()
	const s = 40.0
	world := collision.NewWorld([]collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}, nil, nil, "deck", nil).WithOverlay(deck{edge: 20})
	m, step := rideBelt(t, world, 0, 3)
	for i := 0; i < 10; i++ {
		step(0)
	}
	m.Relocate([3]float64{-6, m.Position[1], m.Position[2]})
	before := m.Position[0]
	step(0)
	if m.Parent() != 77 || m.Position[0]-before < 0.03 {
		t.Fatalf("the body teleported along the deck has parent %d and moved %.4f m in a tick, want the deck (77) and about 0.048 (carried)", m.Parent(), m.Position[0]-before)
	}
}

// A teleport from the floor onto the moving deck (a Shadow Step or a teleporter landing on a platform) names no parent in its state
// and is not carried in the next tick; that tick's step links the deck (attach 1) and carries from the tick after. TeleportTo is
// unpredicted (the owner takes the server's state, Discontinue), and the client's next step does the same with it: carries
// only when the probe's ground is the state's parent (none), and then links the ground the probe met.
func TestATeleportOntoACarrierLinksItInTheNextStep(t *testing.T) {
	t.Parallel()
	const s = 40.0
	world := collision.NewWorld([]collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}, nil, nil, "deck", nil).WithOverlay(deck{edge: 20})
	m, step := rideBelt(t, world, 0, 3)
	m.Relocate([3]float64{30, m.Position[1], m.Position[2]})
	for i := 0; i < 4; i++ {
		step(0)
	}
	m.Relocate([3]float64{-6, m.Position[1], m.Position[2]})
	if m.Parent() != 0 {
		t.Fatalf("the body teleported onto the deck from the floor has parent %d at once, want none (no step has probed)", m.Parent())
	}
	step(0)
	if m.Parent() != 77 {
		t.Fatalf("the body teleported onto the deck has parent %d after a step, want the deck (77)", m.Parent())
	}
	before := m.Position[0]
	step(0)
	if m.Position[0]-before < 0.01 {
		t.Fatalf("the body teleported onto the deck moved %.4f m in its second tick, want it carried (0.048 less the boarding velocity taken off, decelerating)", m.Position[0]-before)
	}
}
