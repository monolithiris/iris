// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/vec"
)

// The charge graph (0x7D) and what its interactions take from the data, after commit 91f8bac6
// (its charge test):
// - the catch: TrackTargets n117 (state 52) writes the caught enemy into #562 (at most 1, m_maxNumberOfTargets; members kept,
// m_allowTargetsToBeRemoved unset); n34 copies it into #536 and ApplyAura n36 (state 14) puts the aura 0x04A000000000001A on it, whose
// graph 0x83 attaches the victim to its sender (STUStatescriptStateAttach n1, parent #27) and pins it (STUStatescriptStateSuppressMovementPrediction n11);
// - the run ends without a wall (the chase n27 over #561): n29 clears #562 (ArrayClear), n28's false plug waits 0.1 s
// (n109), puts the enemy 0.5 m in front of the charger (TeleportTo n108 of another entity) and knocks it off with
// ModifyHealth n110 (state 49: m_amount 0): no damage.
const (
	chargeGraph   = 0x7D
	chargeVictim  = 536 // the pinned enemy (n34)
	chargeRunning = 59  // 1 while the run is on
	// chargeBone is the charger's bone the aura's Attach (graph 0x83 n1 STUStatescriptStateAttach, m_parentBone STUConfigVarBone, no
	// offset) holds the victim on: the client keeps the sub-index with the parent (configure writes it at +0x24;
	// copies parent/sub into the movement state; stores them at +0x360/+0x364) and the parent's
	// matrix with a sub-index is the bone's current pose (moving-platforms
	// 10.6, payload 19.2), so the victim is held at that bone's posed origin, not at the charger's feet.
	chargeBone uint64 = guidname.BoneChargePin
)

const (
	chargeReleaseZ = 0.5 // n108: forward x STUConfigVarGetEntityCollisionRadius x 0.5 (the catcher's radius since ds3, 0.25 m; the lower bound of the carried distance)
	// tankHero is a body the charge catches (a hero of 600 health), the victim of the tests.
	tankHero uint64 = guidname.HeroRoadhog
	// hammerHero's primary fire is the hammer's sweep (graph 0x48: n5 and n7 fill #375 with m_allowTargetsToBeRemoved unset, ModifyHealth
	// n9 and n10 deal m_amount 85 to it); the same body as chargeHero.
	hammerHero = chargeHero
	hammerHit  = 85.0
	btnPrimary = 0x01
)

// chargeVar is a variable of the charge graph's instance in the body's script.
func chargeVar(p *Player, id int) expr.Value {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == chargeGraph {
			if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
				return v.Value()
			}
		}
	}
	return nil
}

// placeFrom puts the player at offset from the other's place, on the ground there.
func (s *scene) placeFrom(p, from *Player, offset [3]float64) {
	fromMover, _ := from.steered() // a player driving a pet (D.Va's mech) is where the pet is, and it is the pet that moves
	here := fromMover.Position
	at := [3]float64{here[0] + offset[0], here[1] + offset[1], here[2] + offset[2]}
	if mv, _ := p.steered(); mv != p.mover {
		mv.Relocate(at)
		s.a.run(0.2)
		return
	}
	if !p.mover.OnMap && here[1] != p.mover.Position[1] {
		// the bench has no map: each mover has a flat floor at the height its body was made at, and the teams' rooms of the
		// Practice Range are a metre apart; the player gets a floor at the other's
		p.mover = p.MoverFor(p.bodyGUID(), at, p.mover.Yaw)
	}
	p.mover.Relocate(at)
	s.a.run(0.2)
}

// pair is the attacker 30 m on +z of its spawn (clear of the spawn room) with one enemy at offset from it, facing +z.
func pair(t *testing.T, attacker uint64, offset [3]float64) (*scene, *Player, *Player) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", attacker, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, offset)
	return s, a, e
}

// healthOf is a player's pools' total.
func healthOf(s *scene, p *Player) float64 { return s.a.m.combat.VitalsOf(p).Total() }

// Catches: the caught enemy not held on the charger's bone (chargeBone) for the run (TrackTargets dropping a member it keeps, the
// attach not holding it), the run's end not letting it go (the array actions plain in a body's world: #562 never cleared),
// or the release not putting it in front (a TeleportTo of another entity doing nothing).
func TestTheChargeCarriesTheEnemyItCatchesAndLetsItGoUnhurtInTheOpen(t *testing.T) {
	t.Parallel()
	s, a, e := pair(t, chargeHero, [3]float64{0, 0, 8})
	s.acked = map[*Player]int{} // a client that acknowledged no chunk is held by no Attach (holdAttached): the victim's acks its own
	start := healthOf(s, e)
	caught, carried, released, i := -1, 0, -1, 0
	s.a.onTick = func() {
		defer func() { i++ }()
		pinned := expr.ToEntity(chargeVar(a, chargeVictim)) == e.body
		if pinned && caught < 0 {
			caught = i
		}
		if pinned && expr.Int(chargeVar(a, chargeRunning)) == 1 && i > caught+1 {
			want, posed := searchWorld{s.a.m}.nodePoint(a.body, chargeBone, expr.Vec3{})
			if !posed {
				t.Fatalf("tick %d: the charger's bone %#x has no pose", i, chargeBone)
			}
			if d := vec.Length(vec.Sub(e.mover.Position, want)); d > 1e-3 {
				t.Errorf("tick %d: the caught enemy is at %v, %.3f m from the charger's bone %#x at %v (the charger at %v), want held on it",
					i, e.mover.Position, d, chargeBone, want, a.mover.Position)
			}
			carried++
		}
		if caught >= 0 && !pinned && released < 0 {
			released = i
		}
		if h := healthOf(s, e); h != start {
			t.Errorf("tick %d: the enemy has %.0f of %.0f: the catch and the release (n110, m_amount 0) deal nothing", i, h, start)
		}
	}
	s.drive(5, actor{a, steady(input{buttons: btnShift})}, actor{e, steady(input{})})
	if caught < 0 || carried < 60 {
		t.Fatalf("caught at tick %d, carried %d ticks: the catch never held it", caught, carried)
	}
	if released < 0 {
		t.Fatal("the run never let it go")
	}
	at, from := e.mover.Position, a.mover.Position
	if d := vec.Length(vec.Sub(at, from)); d < chargeReleaseZ || at[2] < from[2] {
		t.Fatalf("let go at %v, the charger at %v: want it put in front (n108) and knocked off (n110)", at, from)
	}
}

// Catches: the hammer's sweep dealing nothing, its search's list (#375, members kept) lost before ModifyHealth n9 reads it.
func TestTheHammersSweepTakesItsEightyFive(t *testing.T) {
	t.Parallel()
	s, a, e := pair(t, hammerHero, [3]float64{0, 0, 2.5})
	start := healthOf(s, e)
	s.drive(1.5, actor{a, steady(input{buttons: btnPrimary})}, actor{e, steady(input{})})
	if lost := start - healthOf(s, e); lost != hammerHit {
		t.Fatalf("the enemy 2.5 m ahead lost %.1f to one sweep, want its %.0f", lost, hammerHit)
	}
}

// The run in the open past a second enemy: the first is caught and let go unhurt (n110, m_amount 0), the second, beside
// the run, is brushed off by TrackTargets n33 (#563, the caught one left out) and ModifyHealth n37: m_amount #980, which
// n55 sets to 50. Catches: the brush dealing nothing or more than once, or the catch's release dealing damage.
func TestTheChargeBrushesASecondEnemyForFifty(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 2}, nil, sceneHero{"Alpha", chargeHero, 0}, sceneHero{"Bravo", tankHero, 1},
		sceneHero{"Charlie", tankHero, 1})
	a, caught, brushed := s.order[0], s.order[1], s.order[2]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(caught, a, [3]float64{0, 0, 4})
	s.placeFrom(brushed, a, [3]float64{1.2, 0, 10})
	s.acked = map[*Player]int{}
	h1, h2 := healthOf(s, caught), healthOf(s, brushed)
	s.drive(4, actor{a, steady(input{buttons: btnShift})}, actor{caught, steady(input{})}, actor{brushed, steady(input{})})
	if lost1, lost2 := h1-healthOf(s, caught), h2-healthOf(s, brushed); lost1 != 0 || lost2 != 50 {
		t.Fatalf("the caught enemy lost %.1f and the brushed one %.1f: want 0 (n110) and 50 (n37, #980)", lost1, lost2)
	}
}
