// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/entities"
)

// sombraGUID is Sombra's hero GUID from the roster.
func sombraGUID(t *testing.T) uint64 {
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Sombra" {
			return h.GUID
		}
	}
	t.Fatal("no Sombra")
	return 0
}

func beaconOf(s *scene) *entities.Entity {
	for _, e := range s.madeAll() {
		if uint32(e.Definition)&0xFFFF == 0x1575 {
			return e
		}
	}
	return nil
}

// Catches: Sombra's Translocator (graph 0x0C19, beacon 0x1575): the beacon must fall to the floor and stay there, and the second
// press must put Sombra where the beacon is (TeleportTo n18 at #1598 ? #2478 : #8472 - #5152).
func TestSombrasTranslocatorLandsAndTakesHerThere(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", sombraGUID(t), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{0, 0, 40})
	s.drive(0.5, actor{a, steady(input{})}, actor{foe, steady(input{})})
	start := a.mover.Position
	s.drive(0.016, actor{a, steady(input{buttons: zBtnE})}, actor{foe, steady(input{})})
	var landed [3]float64
	for i := 0; i < 120; i++ {
		s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
		if b := beaconOf(s); b != nil {
			landed = [3]float64{b.Position.X, b.Position.Y, b.Position.Z}
			if i%10 == 0 {
				t.Logf("tick %d beacon %v", i, landed)
			}
		} else if i%10 == 0 {
			t.Logf("tick %d no beacon", i)
		}
	}
	if beaconOf(s) == nil {
		t.Fatalf("no beacon 2 s after the throw")
	}
	if landed[1]-start[1] > 0.3 {
		t.Errorf("beacon rests %.2f m above the floor at %v (Sombra started at %v)", landed[1]-start[1], landed, start)
	}
	s.drive(0.016, actor{a, steady(input{buttons: zBtnE})}, actor{foe, steady(input{})})
	for i := 0; i < 60; i++ {
		if i%6 == 0 {
			var on []string
			for k := range activeStates(a) {
				if strings.HasPrefix(k, "gC19:") {
					on = append(on, k)
				}
			}
			sort.Strings(on)
			t.Logf("after press tick %d pos %v C19 %v", i, a.mover.Position, on)
		}
		s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
	}
	end := a.mover.Position
	t.Logf("start %v landed %v end %v", start, landed, end)
	if dx, dz := end[0]-landed[0], end[2]-landed[2]; dx*dx+dz*dz > 1.0 {
		t.Errorf("Sombra at %v after the translocate, want at the beacon %v", end, landed)
	}
}

// Catches: the Translocator's cancel on the wrong button or not ending the beacon. DATA 0x0C19: n100 LogicalButton 30
// (Interact, wire 0x04: driver/input.go) onGoingDown -> n101 SendGameMessage 0x3F to #5875 (the beacon), and the UX hints
// n94/n108/n118 name button 30; the secondary (29) is no cancel in 1.74 (sb3's cancel row pressed 0x02 and translocated).
// After Interact the beacon is gone and Sombra stays where she is.
func TestSombrasTranslocatorCancelsOnInteract(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", sombraGUID(t), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{0, 0, 40})
	s.drive(0.5, actor{a, steady(input{})}, actor{foe, steady(input{})})
	s.drive(0.016, actor{a, steady(input{buttons: zBtnE})}, actor{foe, steady(input{})})
	s.drive(1.9, actor{a, steady(input{})}, actor{foe, steady(input{})})
	if beaconOf(s) == nil {
		t.Fatalf("no beacon 1.9 s after the throw")
	}
	here := a.mover.Position
	s.drive(0.1, actor{a, steady(input{buttons: 0x04})}, actor{foe, steady(input{})})
	s.drive(0.6, actor{a, steady(input{})}, actor{foe, steady(input{})})
	if b := beaconOf(s); b != nil {
		t.Errorf("beacon still at %v 0.6 s after Interact", b.Position)
	}
	if end := a.mover.Position; (end[0]-here[0])*(end[0]-here[0])+(end[2]-here[2])*(end[2]-here[2]) > 1.0 {
		t.Errorf("Sombra moved %v -> %v on the cancel, want her kept", here, end)
	}
}

// Sombra recalls to the last valid point when the wall blocks the probe at the beacon's resting position.
func TestSombrasTranslocatorAgainstAWallKeepsHerOutOfIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		gap           float64
		usesLastValid bool
	}{{"0.09 m: last valid point", 0.09, true}, {"0.39 m: pushed out", 0.39, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sizes := [2]int{1, 1}
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
				sceneHero{"Alpha", sombraGUID(t), 0}, sceneHero{"Bravo", tankHero, 1})
			s.placeFrom(s.order[1], s.order[0], [3]float64{0, 0, 40})
			at := s.order[0].mover.Position // the throw spot (the wall's place is absolute)
			// the beacon's rest without a wall, thrown the same way (so the wall sits c.gap past it)
			s.drive(0.5, actor{s.order[0], steady(input{})}, actor{s.order[1], steady(input{})})
			s.drive(0.016, actor{s.order[0], steady(input{buttons: zBtnE})}, actor{s.order[1], steady(input{})})
			var free [3]float64
			for i := 0; i < 120; i++ {
				s.drive(0.016, actor{s.order[0], steady(input{})}, actor{s.order[1], steady(input{})})
				if b := beaconOf(s); b != nil {
					free = [3]float64{b.Position.X, b.Position.Y, b.Position.Z}
				}
			}
			wallZ := free[2] + c.gap
			s = newSceneTuned(t, sizes, func(d *Deps) {
				d.Collision = solidLibrary(t, practice(sizes), wallPlane([3]float64{at[0], at[1], wallZ}, 0))
			}, sceneHero{"Alpha", sombraGUID(t), 0}, sceneHero{"Bravo", tankHero, 1})
			a, foe := s.order[0], s.order[1]
			s.placeFrom(foe, a, [3]float64{0, 0, 40})
			s.drive(0.5, actor{a, steady(input{})}, actor{foe, steady(input{})})
			start := a.mover.Position
			s.drive(0.016, actor{a, steady(input{buttons: zBtnE})}, actor{foe, steady(input{})})
			var landed [3]float64
			for i := 0; i < 120; i++ {
				s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
				if b := beaconOf(s); b != nil {
					landed = [3]float64{b.Position.X, b.Position.Y, b.Position.Z}
				}
			}
			if beaconOf(s) == nil {
				t.Fatalf("no beacon 2 s after the throw")
			}
			s.drive(0.016, actor{a, steady(input{buttons: zBtnE})}, actor{foe, steady(input{})})
			s.drive(0.96, actor{a, steady(input{})}, actor{foe, steady(input{})})
			end := a.mover.Position
			t.Logf("wall z %.3f start %v beacon %v end %v", wallZ, start, landed, end)
			if g := wallZ - landed[2]; math.Abs(g-c.gap) > 0.02 {
				t.Fatalf("beacon at %v is %.3f m from the wall, want %.2f", landed, g, c.gap)
			}
			if c.usesLastValid {
				if clearance := wallZ - end[2]; clearance < 0.49 || clearance > 2 {
					t.Errorf("Sombra ends %.3f m before the wall, want the last valid position near the beacon", clearance)
				}
				return
			}
			if want := wallZ - 0.625 - 0.005; math.Abs(end[2]-want) > 0.02 {
				t.Errorf("Sombra ends at z %.4f, want %.4f (1.25r + skin in front of the wall at %.3f)", end[2], want, wallZ)
			}
		})
	}
}

// CODE the Teleport state (STUStatescriptStateTeleportOverDuration): its begin takes the move's length from m_duration (config +0x110
// +0x1f4) and posts timer param 1 at now, and slot 18 on param 1 puts the entity at the destination
// with nothing in the way. Param 3, at the due time, only finishes the state. So she is at the beacon from
// the press; only the local view's pose glides there over the 0.4 s, and
// the state holds until the due. Placed at the due instead, her view's glide ended while her entity was still at the start and a
// correction took her there frames later (measured: desync rows 2895, 2896). The place lands before the step after the press
// (driver.BodyWorld.PlaceOwn): placed inside the press frame, that frame's raycasts C19 n43/n44 read the beacon's place where her
// client's read the place she walked to (LIVE 2026-11-18, a visible rollback of #5054/#8526/#1261).
func TestSombrasTranslocatePlacesHerAtThePressAndHoldsTheStateToTheDue(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", sombraGUID(t), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{0, 0, 40})
	s.drive(0.5, actor{a, steady(input{})}, actor{foe, steady(input{})})
	s.drive(0.016, actor{a, steady(input{buttons: zBtnE})}, actor{foe, steady(input{})})
	for i := 0; i < 120; i++ {
		s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
	}
	b := beaconOf(s)
	if b == nil {
		t.Fatalf("no beacon 2 s after the throw")
	}
	landed := [3]float64{b.Position.X, b.Position.Y, b.Position.Z}
	from := a.mover.Position
	far := func(p [3]float64) float64 { dx, dz := p[0]-landed[0], p[2]-landed[2]; return math.Sqrt(dx*dx + dz*dz) }
	if far(from) < 2 {
		t.Fatalf("Sombra at %v already within 2 m of the beacon %v", from, landed)
	}
	s.drive(0.016, actor{a, steady(input{buttons: zBtnE})}, actor{foe, steady(input{})})
	if now := a.mover.Position; far(now) < 2 {
		t.Errorf("Sombra at %v the tick of the press, want still where she walked to %v", now, from)
	}
	s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
	if now := a.mover.Position; far(now) > 1 {
		t.Errorf("Sombra at %v the tick after the press, want at the beacon %v (started %v)", now, landed, from)
	}
	for i := 0; i < 12; i++ { // ~0.2 s: half way through the 0.4 s state
		s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
	}
	if mid := a.mover.Position; far(mid) > 1 {
		t.Errorf("Sombra at %v 0.2 s after the press, want held at the beacon %v", mid, landed)
	}
	for i := 0; i < 30; i++ { // to ~0.7 s
		s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
	}
	if end := a.mover.Position; far(end) > 1 {
		t.Errorf("Sombra at %v 0.7 s after the press, want at the beacon %v", end, landed)
	}
}

// Catches: a thrown projectile taking its thrower's velocity. CODE (1.74 client): Volley_shoot fills the shot data
// it hands the projectile system with the origin from the aim record and
// zeroes the added velocity +0xA0; speed +0xB0 from. The only writer of a
// non-zero +0xA0 is the child spawn and the remote-record
// copy. So a volley's projectile flies aim*speed alone, from the eye, whether its thrower runs or not. The
// Translocator (0x0C19 n7, m_localPrediction 0: never predicted) leaves this to the server alone: a running throw's beacon must fly
// the standing throw's path, shifted only by where she stood.
func TestSombrasTranslocatorDoesNotTakeHerVelocity(t *testing.T) {
	t.Parallel()
	path := func(forward int) (eye [3]float64, out [][3]float64) {
		sizes := [2]int{1, 1}
		s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
			sceneHero{"Alpha", sombraGUID(t), 0}, sceneHero{"Bravo", tankHero, 1})
		a, foe := s.order[0], s.order[1]
		s.placeFrom(foe, a, [3]float64{0, 0, 40})
		s.drive(0.5, actor{a, steady(input{forward: forward, held: true})}, actor{foe, steady(input{})})
		eye = a.mover.Position
		s.drive(0.016, actor{a, steady(input{buttons: zBtnE, forward: forward})}, actor{foe, steady(input{})})
		for i := 0; i < 12 && len(out) < 8; i++ {
			s.drive(0.016, actor{a, steady(input{forward: forward, held: true})}, actor{foe, steady(input{})})
			if b := beaconOf(s); b != nil {
				out = append(out, [3]float64{b.Position.X, b.Position.Y, b.Position.Z})
			}
		}
		return eye, out
	}
	_, still := path(0)
	_, run := path(127)
	if len(still) < 6 || len(run) < 6 {
		t.Fatalf("beacon samples standing %d running %d, want 6 each", len(still), len(run))
	}
	for k := 1; k < 6; k++ {
		for i := range 3 {
			ds, dr := still[k][i]-still[0][i], run[k][i]-run[0][i]
			if math.Abs(ds-dr) > 0.02 {
				t.Errorf("sample %d axis %d: running beacon moved %.3f from its first place, standing %.3f (want equal: no thrower velocity)", k, i, dr, ds)
			}
		}
	}
	t.Logf("standing %v\nrunning %v", still, run)
}
