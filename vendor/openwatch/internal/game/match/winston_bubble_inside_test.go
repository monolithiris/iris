// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
)

// bubbleScene has Winston deploy his Barrier Projector (a dome of one hit volume, a sphere of radius 5) with an ally and an
// enemy Soldier: 76 away from him; it returns the scene, Winston, the ally, the Soldier and the dome.
func bubbleScene(t *testing.T) (*scene, *Player, *Player, *Player, *entities.Entity) {
	t.Helper()
	s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{2, 1})) },
		sceneHero{"Winston", guidname.HeroWinston, 0}, sceneHero{"Ally", guidname.HeroSoldier76, 0},
		sceneHero{"Soldier", guidname.HeroSoldier76, 1})
	w, ally, so := s.order[0], s.order[1], s.order[2]
	s.placeFrom(w, w, [3]float64{0, 0, 30})
	s.placeFrom(ally, w, [3]float64{-20, 0, 0})
	s.placeFrom(so, w, [3]float64{0, 0, 40})
	s.drive(0.1, actor{w, steady(input{buttons: zBtnE})}, actor{ally, steady(input{})}, actor{so, steady(input{})})
	s.drive(1, actor{w, steady(input{})}, actor{ally, steady(input{})}, actor{so, steady(input{})})
	var dome *entities.Entity
	if s.a.m.made != nil {
		for _, e := range s.a.m.made.Entities() {
			if e.Definition == guidname.EntityBarrierProjector {
				dome = e
			}
		}
	}
	if dome == nil {
		t.Fatal("Winston's barrier was not made")
	}
	return s, w, ally, so, dome
}

// fireAtFor has the Soldier fire at the target for a second; it returns the target's health and the dome's pools lost.
func fireAtFor(s *scene, w, ally, so, target *Player, dome *entities.Entity) (float64, float64) {
	sum := func(p [3]float64) float64 { return p[0] + p[1] + p[2] }
	health, pools := healthOf(s, target), sum(dome.PoolsNow())
	s.drive(1, actor{w, steady(input{})}, actor{ally, steady(input{})},
		actor{so, steady(input{buttons: btnPrimary, held: true, yaw: hk20Yaw(so, target)})})
	return health - healthOf(s, target), pools - sum(dome.PoolsNow())
}

// Catches: a shot from an enemy inside Winston's dome meeting the dome where it starts (distance 0), so the dome took every
// shot and Winston none.
func TestAnEnemyInsideWinstonsBubbleHurtsHim(t *testing.T) {
	t.Parallel()
	s, w, ally, so, dome := bubbleScene(t)
	s.placeFrom(so, w, [3]float64{0, 0, 3})
	lost, domeLost := fireAtFor(s, w, ally, so, w, dome)
	t.Logf("Winston lost %.1f, the dome %.1f", lost, domeLost)
	if lost <= 0 {
		t.Fatalf("a second of fire from inside the dome took nothing from Winston (the dome lost %.1f)", domeLost)
	}
	if domeLost > 0 {
		t.Errorf("fire from inside the dome at Winston took %.1f from the dome", domeLost)
	}
}

// Catches: the dome letting an enemy inside it shoot out at Winston's ally outside it.
func TestTheBubbleStopsShotsFromInsideAtWhatIsOutside(t *testing.T) {
	t.Parallel()
	s, w, ally, so, dome := bubbleScene(t)
	s.placeFrom(so, w, [3]float64{0, 0, 3})
	s.placeFrom(ally, w, [3]float64{9, 0, 10})
	lost, domeLost := fireAtFor(s, w, ally, so, ally, dome)
	t.Logf("the ally lost %.1f, the dome %.1f", lost, domeLost)
	if lost > 0 {
		t.Fatalf("fire from inside the dome took %.1f from the ally outside it", lost)
	}
	if domeLost <= 0 {
		t.Fatal("fire from inside the dome at the ally outside took nothing from the dome")
	}
}

// Catches: the dome letting a shot from outside it through to Winston.
func TestTheBubbleStopsShotsFromOutside(t *testing.T) {
	t.Parallel()
	s, w, ally, so, dome := bubbleScene(t)
	s.placeFrom(so, w, [3]float64{0, 0, 12})
	lost, domeLost := fireAtFor(s, w, ally, so, w, dome)
	t.Logf("Winston lost %.1f, the dome %.1f", lost, domeLost)
	if lost > 0 {
		t.Fatalf("fire from outside the dome took %.1f from Winston", lost)
	}
	if domeLost <= 0 {
		t.Fatal("fire from outside the dome took nothing from the dome")
	}
}

// dome is a made entity of one hit volume, a sphere of radius 5 about its feet, like the Barrier Projector's.
var dome = combat.Target{Feet: combat.Vec{10, 0, 10}, Volumes: []combat.Volume{{Radius: 5}}}

// Catches: a blast point set on the dome's outer face (rounded to float32, so a hair inside it) counting as inside, which let
// a rocket's splash on the dome reach Winston behind it.
func TestABlastOnTheDomesFaceDoesNotReachInside(t *testing.T) {
	t.Parallel()
	for i := range 400 {
		up, around := math.Acos(1-2*(float64(i)+0.5)/400), math.Pi*(1+math.Sqrt(5))*float64(i)
		n := combat.Vec{math.Sin(up) * math.Cos(around), math.Cos(up), math.Sin(up) * math.Sin(around)}
		var at combat.Vec
		for k := range at {
			at[k] = float64(float32(dome.Feet[k] + n[k]*5))
		}
		in := combat.Vec{-n[0], -n[1], -n[2]}
		if d, hit := volumeHit(dome, at, in, 5, 0); !hit || d > 0.01 {
			t.Fatalf("a blast on the dome's face at %v met it at %.3f (hit %v), want 0: its splash passes inside", at, d, hit)
		}
	}
}

// Catches: a shot or a projectile from inside the dome meeting it at once, or not at its edge.
func TestAShotFromInsideTheDomeMeetsItsEdge(t *testing.T) {
	t.Parallel()
	from := combat.Vec{dome.Feet[0] + 2.5, dome.Feet[1], dome.Feet[2]}
	for _, grow := range []float64{0, 0.2} {
		if d, hit := volumeHit(dome, from, combat.Vec{-1, 0, 0}, 40, grow); !hit || math.Abs(d-(7.5+grow)) > 0.01 {
			t.Errorf("grow %.1f: a shot across the dome met it at %.3f (hit %v), want its far edge at %.1f", grow, d, hit, 7.5+grow)
		}
		if d, hit := volumeHit(dome, from, combat.Vec{1, 0, 0}, 40, grow); !hit || math.Abs(d-(2.5+grow)) > 0.01 {
			t.Errorf("grow %.1f: a shot out of the dome met it at %.3f (hit %v), want its near edge at %.1f", grow, d, hit, 2.5+grow)
		}
		if _, hit := volumeHit(dome, from, combat.Vec{-1, 0, 0}, 2, grow); hit {
			t.Errorf("grow %.1f: a reach of 2 m from inside met the dome, which is 7.5 m off along it", grow)
		}
	}
}

// Catches: Moira's Biotic Grasp secondary beam (0x0F76) repeating its initial attach sound (n152) on every server
// confirmation while targeting an enemy Winston dome. Two bugs caused it: (1) runtime.InstanceContext.fact withheld
// condition-free STUConfigVarGetEntityPassesFilter (0xF76 n203, s101) from owner frames, so the client kept dropping
// and re-entering the attach state; (2) inside the dome, 0xF76 n54 zero-radius raycast missed the dome's inner shell.
func TestMoirasBeamHoldsWinstonBubbleWithoutReattaching(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		offset [3]float64 // Moira relative to Winston's dome center, facing +z toward dome
		yaw    int
	}{
		{"outside dome", [3]float64{0, 0, -9}, 0},
		{"inside dome facing out", [3]float64{0, 0, 2}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sizes := [2]int{1, 1}
			s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
				d.Bots = &bots.Table{}
				d.Collision = modelFloorLibrary(t, practice(sizes))
			}), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
			moira := s.a.join(1, "Moira", 0)
			winston := s.a.join(2, "Winston", 1)
			s.order = []*Player{moira, winston}
			ownerView := viewOf(t, s.a, moira)
			s.a.spawn(moira)
			s.a.spawn(winston)
			s.a.pick(moira, guidname.HeroMoira)
			s.a.pick(winston, guidname.HeroWinston)
			s.a.run(1)
			s.placeFrom(winston, winston, [3]float64{0, 0, 30})
			s.placeFrom(moira, winston, tc.offset)
			s.drive(0.1, actor{moira, steady(input{yaw: tc.yaw})}, actor{winston, steady(input{buttons: zBtnE})})
			s.drive(0.6, actor{moira, steady(input{yaw: tc.yaw})}, actor{winston, steady(input{})})
			// Move Winston away so Moira targets only the barrier dome.
			s.placeFrom(winston, winston, [3]float64{25, 0, 0})
			s.drive(0.2, actor{moira, steady(input{yaw: tc.yaw})}, actor{winston, steady(input{})})

			var dome *entities.Entity
			for _, e := range s.madeAll() {
				if e.Definition == guidname.EntityBarrierProjector && !e.Gone() {
					dome = e
				}
			}
			if dome == nil {
				t.Fatal("Winston's dome was not created")
			}
			sum := func(p [3]float64) float64 { return p[0] + p[1] + p[2] }
			before := sum(dome.PoolsNow())
			beam := steady(input{buttons: btnSecondary, held: true, yaw: tc.yaw})
			idle := steady(input{})
			s101OnOwner := 0
			s101Edges := 0
			prevS101 := false
			for range 75 {
				s.drive(0.016, actor{moira, beam}, actor{winston, idle})
				cur := ownerView.State(moira.body, 0x0F76, 101)
				if cur {
					s101OnOwner++
				}
				if cur && !prevS101 {
					s101Edges++
				}
				prevS101 = cur
			}
			lost := before - sum(dome.PoolsNow())
			t.Logf("%s: dome lost %.1f HP, owner 0xF76 s101 ticks=%d rising_edges=%d", tc.name, lost, s101OnOwner, s101Edges)
			if lost < 40 {
				t.Errorf("%s: Moira's beam dealt only %.1f HP to Winston's dome over 1.2 s, want >= 40", tc.name, lost)
			}
			if s101OnOwner < 50 {
				t.Errorf("%s: owner client held 0xF76 s101 (n203 filter) for only %d/75 ticks (withheld?)", tc.name, s101OnOwner)
			}
			if s101Edges != 1 {
				t.Errorf("%s: owner 0xF76 s101 re-entered %d times, want 1 steady lock", tc.name, s101Edges)
			}
		})
	}
}
