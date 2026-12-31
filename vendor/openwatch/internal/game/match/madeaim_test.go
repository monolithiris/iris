// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// Catches: a lead flown at no speed the data gives. The Eradicator's lead state 0xD9F n31 names its weapon graph 0x0D9E (its
// body 0x1775's initial graph) and the identifier 0x0D800000000018E0: the speed is 0x0D9E's local #6368 on the pawn, which its
// n23 sets to 30 * 0.8 (the volley n14 flies at it), not the client's default 10000 for an absent variable. A graph the pawn
// does not run (the turret controller 0x0070 n5's 0x00BB, named by no definition) gives that default.
func TestAnEradicatorsLeadFliesAtItsWeaponGraphsSpeed(t *testing.T) {
	a, p := uprisingBench(t)
	pawn, _ := makeEnemy(t, a, p, eradicatorBody, 0)
	a.run(0.5)
	lead := driver.AimLead{WeaponGraph: 0x0580000000000D9E, SpeedVar: 0x18E0, Multiplier: 0.2, IgnoreVertical: true}
	if got := a.m.aimLeadSpeed(pawn, lead); got != float32(30*0.8) {
		t.Fatalf("the Eradicator's lead flies at %v, want 0x0D9E's #6368, 24", got)
	}
	if got := a.m.aimLeadSpeed(pawn, driver.AimLead{WeaponGraph: 0x05800000000000BB, SpeedVar: 591}); got != driver.AimLeadDefaultSpeed {
		t.Fatalf("a weapon graph the pawn does not run gives %v, want the default 10000", got)
	}
}

// Catches: the made host answering nothing for the fire-angle gate (entities.AimHost), so every engage state pressed at any
// angle. A head late by 0.2 rad in yaw agrees with the way it wants by cos 0.2; a pawn with no head cannot tell.
func TestTheMadeHostTellsHowWellAHeadAgreesWithItsAim(t *testing.T) {
	t.Parallel()
	m := &Match{madeHeads: map[uint32]*madeHead{3: {yaw: 1, pitch: 0.1, lateYaw: 0.2}}}
	got, ok := madeHost{m}.AimAgreement(3)
	want := math.Cos(1)*math.Cos(0.8)*math.Cos(0.1)*math.Cos(0.1) + math.Sin(0.1)*math.Sin(0.1) + math.Sin(1)*math.Sin(0.8)*math.Cos(0.1)*math.Cos(0.1)
	if !ok || math.Abs(got-want) > 1e-6 {
		t.Fatalf("the agreement is %v (%v), want %v", got, ok, want)
	}
	if _, ok := (madeHost{m}).AimAgreement(4); ok {
		t.Fatal("a pawn with no head told an agreement")
	}
}

// A lead that finds no point keeps the head where it points: its shots go there (behind), and it does not turn.
func TestAMadeHeadHoldsItsAimWhenItsLeadFindsNoPoint(t *testing.T) {
	t.Parallel()
	h := &madeHead{yaw: 0.25}
	want := combat.Vec{1, 0, 0}
	h.hold(want)
	if y, _ := aimAngles(h.behind(want)); h.yaw != 0.25 || math.Abs(y-0.25) > 1e-9 {
		t.Fatalf("the held head is at %v and aims at yaw %v, want 0.25 for both", h.yaw, y)
	}
}

// Catches: an engaged made head turned by the server's own rule. By the client's turn (driver.AimTurn) at the Trooper's n29
// rates, a head at yaw 3 wanting yaw -3 goes the shorter way past pi by 2/60 a frame and lifts toward a target 0.5 rad up by
// 12/60 a frame on its own rate; it lands on the wanted way within a step and is then late by nothing.
func TestAnEngagedMadeHeadTurnsByTheClientsAimTurn(t *testing.T) {
	t.Parallel()
	dt := float32(world.TickSeconds)
	h := &madeHead{yaw: 3}
	want := combat.Vec{math.Sin(-3) * math.Cos(0.5), math.Sin(0.5), math.Cos(-3) * math.Cos(0.5)}
	h.aimTurn(want, 2, 12, dt)
	if y := math.Remainder(h.yaw-(3+2*world.TickSeconds), 2*math.Pi); math.Abs(y) > 1e-5 {
		t.Fatalf("the head's yaw is %v, want %v", h.yaw, 3+2*world.TickSeconds)
	}
	if math.Abs(h.pitch-12*world.TickSeconds) > 1e-5 {
		t.Fatalf("the head's pitch is %v, want %v", h.pitch, 12*world.TickSeconds)
	}
	for frames := 0; frames < 600 && (h.lateYaw != 0 || h.latePitch != 0); frames++ {
		h.aimTurn(want, 2, 12, dt)
	}
	if h.lateYaw != 0 || h.latePitch != 0 {
		t.Fatalf("the head never arrived: late %v, %v", h.lateYaw, h.latePitch)
	}
	if got := h.behind(want); got != want {
		t.Fatalf("an arrived head aims %v, want %v", got, want)
	}
}

// The OR14's Halt! engage names instance-local #6368 on weapon graph 0x0CCB
// (0x0DEE n14). The controller graph does not own that variable.
func TestAnOR14LeadsWithItsWeaponGraphsDynamicSpeedIdentifier(t *testing.T) {
	a, p := uprisingBench(t)
	pawn, controller := makeEnemy(t, a, p, or14Body, or14Controller)
	a.step()
	inst := controller.Component().Running(0x0DEE)
	if inst == nil {
		t.Fatal("the OR14 has no weapon controller")
	}
	inst.NodeState(inst.Graph.Node(13)).Begin(0)
	a.step()
	lead, ok := a.m.made.AimLead(pawn.ID, 0)
	if !ok || lead.WeaponGraph != 0x0580000000000CCB || lead.SpeedVar != 6368 {
		t.Fatalf("the OR14's Halt! has lead %+v (%v), want weapon graph 0x0CCB's #6368", lead, ok)
	}
	if got := a.m.aimLeadSpeed(pawn, lead); got != 25 {
		t.Fatalf("the OR14's Halt! leads at %v m/s, want 25 m/s from its weapon graph", got)
	}
}

// The tank volley (0x024F n23, aim record 2) names hard point 0x51.
// With model data withheld, combat starts the shot at the eye.
// The fallback direction must be measured from the same position.
func TestAMadeTankVolleyAimsFromItsFallbackOrigin(t *testing.T) {
	a, p := earlierUprisingBench(t)
	a.uprisingToPlay([]*Player{p})
	const bastionBody, escortBastion = 0x04000000000001FD, 0x0400000000001AA1
	pawn, _ := makeEnemy(t, a, p, bastionBody, escortBastion)
	a.run(2)
	if target, _, _, _ := a.m.made.ShooterAim(pawn.ID); target != p.body {
		t.Fatalf("the escort Bastion targets %08X, want player %08X", target, p.body)
	}
	script := pawn.Script()
	inst := script.Comp.Running(0x024F)
	if inst == nil {
		t.Fatal("the escort Bastion has no tank weapon graph")
	}
	volley := inst.NodeState(inst.Graph.Node(23))
	muzzle := combat.MuzzleHardPoint(volley)
	a.m.deps.Models = nil
	if at, ok := (searchWorld{a.m}).HardPoint(pawn.ID, muzzle); ok {
		t.Fatalf("the tank volley has muzzle %X at %v", muzzle, at)
	}
	p.mover.Velocity = [3]float64{}
	a.m.turnMadeHeads()
	prior := len(a.m.combat.Rockets())
	script.Comp.Shots = []runtime.Shot{{State: volley}}
	a.m.madeShots(a.m.tick)
	rockets := a.m.combat.Rockets()
	if len(rockets) <= prior {
		t.Fatal("the tank volley launched no projectile")
	}
	at, _, _ := a.m.combat.LastWeaponSound(pawn.ID)
	g := &madeGun{m: a.m, e: pawn}
	want := g.aim(at)
	got := rockets[len(rockets)-1].Direction
	if d := math.Hypot(math.Hypot(got[0]-want[0], got[1]-want[1]), got[2]-want[2]); d > 1e-3 {
		t.Fatalf("tank shot from %v went %v, want %v from the same origin", at, got, want)
	}
}

// 0x0DEE runs collocated aim requests for the OR14's rifle and Halt!.
// 0x0BD4 and 0x0CCB set the same local identifier to 120 and 25 m/s.
func TestAMadeFireControlLeadsEachWeaponAtItsOwnSpeed(t *testing.T) {
	a, p := earlierUprisingBench(t)
	a.uprisingToPlay([]*Player{p})
	pawn, _ := makeEnemy(t, a, p, or14Body, or14Controller)
	a.run(1)
	m := a.m
	if target, _, _, _ := m.made.ShooterAim(pawn.ID); target != p.body {
		t.Fatalf("OR14 targets %08X, want player %08X", target, p.body)
	}
	p.mover.Velocity = [3]float64{0, 0, 6}
	points := m.made.FireControlPoints(pawn.ID)
	dirs := m.madeAimPoints(pawn)
	if len(points) != 3 || len(dirs) != 3 {
		t.Fatalf("OR14 has fire-control points %X and directions %v", points, dirs)
	}
	for i, graphID := range []uint64{0x0580000000000BD4, 0x0580000000000CCB} {
		from, ok := (searchWorld{m}).HardPoint(pawn.ID, points[i])
		if !ok {
			from = m.combat.EyeOf(&madeGun{m: m, e: pawn}) // no hard point: the aim starts at the eye (aimFrom)
		}
		lead, ok := m.aimLead(pawn, p.body, from, driver.AimLead{WeaponGraph: graphID, SpeedVar: 6368, Multiplier: 1})
		if !ok {
			t.Fatalf("no lead from weapon graph %X", graphID)
		}
		direction, _ := unit(combat.Vec{lead[0] - from[0], lead[1] - from[1], lead[2] - from[2]})
		want := m.madeHeads[pawn.ID].behind(direction)
		got := dirs[i]
		if d := math.Hypot(math.Hypot(got[0]-want[0], got[1]-want[1]), got[2]-want[2]); d > 1e-5 {
			t.Errorf("fire-control entry %d direction is %v, want %v from weapon graph %X", i, got, want, graphID)
		}
	}
}

func TestMadeMovementAimIsSharedUntilTheNextTick(t *testing.T) {
	a, p := earlierUprisingBench(t)
	a.uprisingToPlay([]*Player{p})
	pawn, _ := makeEnemy(t, a, p, or14Body, or14Controller)
	a.run(1)
	m := a.m

	p.mover.Velocity = [3]float64{0, 0, 6}
	first := m.wireAimOf(pawn)
	p.mover.Velocity = [3]float64{0, 0, -6}
	if changed := world.NewAimPoints(m.madeAimPoints(pawn)); changed == first || first.Count == 0 {
		t.Fatal("fixture did not change the predicted aim")
	}
	if second := m.wireAimOf(pawn); second != first {
		t.Fatalf("movement aim changed between viewers: first %v, second %v", first, second)
	}
	a.step()
	p.mover.Velocity = [3]float64{0, 0, -6}
	want := world.NewAimPoints(m.madeAimPoints(pawn))
	if got := m.wireAimOf(pawn); got != want {
		t.Fatalf("movement aim survived a tick: got %v, want %v", got, want)
	}
}

// Hero bodies created by a graph use the same body records as player bodies.
// Escort Bastion's tank and the OR14's Halt! muzzle both exist in those models.
func TestAMadeHeroPlacesItsHardPointsFromTheBodyModel(t *testing.T) {
	a, p := earlierUprisingBench(t)
	for _, tc := range []struct {
		body, controller, muzzle uint64
	}{
		{0x04000000000001FD, 0x0400000000001AA1, 0x0DC0000000000051},
		{or14Body, or14Controller, 0x0DC000000000000B},
	} {
		pawn, _ := makeEnemy(t, a, p, tc.body, tc.controller)
		model := a.m.deps.Graphs.Bodies()[tc.body].Model
		if _, _, ok := a.m.deps.Models.Node(model, tc.muzzle, 0); !ok {
			t.Fatalf("body model %X has no authored muzzle %X", model, tc.muzzle)
		}
		if _, ok := (searchWorld{a.m}).HardPoint(pawn.ID, tc.muzzle); !ok {
			t.Errorf("made body %X cannot place muzzle %X of its model %X", tc.body, tc.muzzle, model)
		}
	}
}
