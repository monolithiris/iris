// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
)

// Catches: TrackMovement (0x1C7 n7, STUStatescriptStateTrackMovement) reading an older movement than its command's own step. LIVE 2026-11-13
// : walk start 1817 set KeysHeld (entity
// var 0x816, bit 5) and IsMoving (0x656, bit 4) on the frame of the first throttled step; the stop at 1936 cleared KeysHeld
// and 1940 IsMoving, when the walk had slowed to rest; the server's word, then the movement before the previous command's
// step (s128's reading of rolled-back rows), came two frames after each. This pins both vars to the command's own step.
func TestTrackMovementReadsTheCommandsStep(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	var guid uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == "Tracer" {
			guid = h.GUID
		}
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(3, nil)
	var keys, moves []int
	wasKeys, wasMoving := false, false
	for i := 0; i < 200; i++ {
		in := input{pitch: -4000}
		if i >= 40 && i < 100 {
			in.forward = 127
		}
		drive(0.016, &in)
		held := expr.Truthy(p.bodyScript.Comp.EntityVar(0x816, true).Value())
		moving := expr.Truthy(p.bodyScript.Comp.EntityVar(0x656, true).Value())
		if held != wasKeys {
			keys, wasKeys = append(keys, i), held
		}
		if moving != wasMoving {
			moves, wasMoving = append(moves, i), moving
		}
	}
	t.Logf("KeysHeld changed at %v, IsMoving at %v (throttle on 40..99)", keys, moves)
	if !slices.Equal(keys, []int{40, 100}) {
		t.Errorf("KeysHeld (0x816) changed at %v; want 40 and 100, the throttle's edges", keys)
	}
	if len(moves) != 2 || moves[0] != 40 || moves[1] <= 100 {
		t.Errorf("IsMoving (0x656) changed at %v; want on at 40, the walk's first step, and off after 100, when it is at rest", moves)
	}
}

// Catches: TrackMovement's in-the-air and on-the-ground bits (#417 0x1A1, #545 0x221) read one step late
// (TestTrackMovementReadsTheCommandsStep). The client writes them in the frame of the step that took off or landed
// (match.bodyCommand), and the owner frames carry the server's values: a step-late #417 went back on the client at every
// take-off and landing and moved Seismic Slam's landing (0B27 n8 !#417) a frame, which undid its wave st44 (live autotest
// 2026-11-10, slam-ab). This pins both vars to change in the command whose step changed the mover's in-air flags.
func TestTrackMovementAirFlagsFollowTheCommandsStep(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	var guid uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == "Tracer" {
			guid = h.GUID
		}
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(3, nil)
	var air, inAir, onGround []int
	wasAir, wasInAir, wasOnGround := p.mover.Airborne(), false, true
	wasInAir = expr.Truthy(p.bodyScript.Comp.EntityVar(0x1A1, true).Value())
	wasOnGround = expr.Truthy(p.bodyScript.Comp.EntityVar(0x221, true).Value())
	for i := 0; i < 120; i++ {
		in := input{pitch: -4000}
		if i == 20 {
			in.buttons = 0x40
		}
		drive(0.016, &in)
		a := p.mover.Airborne()
		v417 := expr.Truthy(p.bodyScript.Comp.EntityVar(0x1A1, true).Value())
		v545 := expr.Truthy(p.bodyScript.Comp.EntityVar(0x221, true).Value())
		if a != wasAir {
			air, wasAir = append(air, i), a
		}
		if v417 != wasInAir {
			inAir, wasInAir = append(inAir, i), v417
		}
		if v545 != wasOnGround {
			onGround, wasOnGround = append(onGround, i), v545
		}
	}
	t.Logf("mover in the air changed at %v, #417 at %v, #545 at %v (jump at 20)", air, inAir, onGround)
	if len(air) != 2 {
		t.Fatalf("the mover's in-air flags changed at %v; want a take-off and a landing", air)
	}
	if !slices.Equal(inAir, air) || !slices.Equal(onGround, air) {
		t.Errorf("#417 changed at %v and #545 at %v; want both at %v, the commands whose step took off and landed", inAir, onGround, air)
	}
}
