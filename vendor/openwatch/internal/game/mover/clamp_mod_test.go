// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// modded keeps its values in arrays, where it kept them in two maps a step: every index (those it keeps, others, below 0 and
// past the last), every op and every value (0, negative, NaN) gives the movement data the maps gave.
func TestModdedGivesWhatItsMapsGave(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(1, 2))
	value := func() float64 {
		switch random.IntN(8) {
		case 0:
			return 0
		case 1:
			return math.NaN()
		case 2:
			return -random.Float64() * 10
		}
		return random.Float64() * 10
	}
	var r rules
	for run := 0; run < 5000; run++ {
		d := MoverData{RunForward: value(), RunBackward: value(), RunStrafe: value(), CrouchForward: value(), CrouchBackward: value(),
			CrouchStrafe: value(), AccelGround: value(), AccelAir: value(), AccelAirTouching: value(), DecelGroundBase: value(),
			DecelGroundBaseSpeed: value(), DecelGroundPerSpeed: value(), DecelAirBase: value(), DecelAirBaseSpeed: value(),
			DecelAirPerSpeed: value(), JumpSpeed: value(), GravityScale: value(), TerminalVelocity: value(), TerminalVelocityUp: value(),
			GroundGravityAccel: value(), GroundGravityDecel: value(), CharacterCollision: random.IntN(2), StepDown: value()}
		var mods []*Mod
		for n := random.IntN(6); n >= 0; n-- {
			mods = append(mods, &Mod{Index: random.IntN(45) - 3, Op: random.IntN(7), Value: value(), Value2: value()})
		}
		if got, want := fmt.Sprintf("%#v", r.modded(d, mods)), fmt.Sprintf("%#v", moddedByMaps(d, mods)); got != want {
			t.Fatalf("run %d: modded gives %s, the maps gave %s", run, got, want)
		}
	}
}

// moddedByMaps is modded as it was with its two maps.
func moddedByMaps(d MoverData, mods []*Mod) MoverData {
	slots := map[int]float64{}
	for k := 0; k < 10; k++ {
		slots[k] = 1.0
	}
	slots[modJumpSpeed], slots[modGravity] = d.JumpSpeed, 1.0
	slots[modTerminal], slots[modTerminalUp] = d.TerminalVelocity, d.TerminalVelocityUp
	slots[modGroundAccel], slots[modGroundDecel] = d.GroundGravityAccel, d.GroundGravityDecel
	slots[modCollision], slots[stepDownMod] = float64(d.CharacterCollision), 1.0
	for _, mod := range mods {
		if v, ok := slots[mod.Index]; ok {
			slots[mod.Index] = applyOp(mod.Op, v, mod.Value, mod.Value2)
		}
	}
	clamp := map[int]float64{}
	for _, k := range []int{0, 1, 2, 3, 4, 5, 7, 8} {
		clamp[k] = max(0, slots[k])
	}
	speed := clamp[modSpeed]
	out := d
	out.RunForward = f32(d.RunForward * speed)
	out.RunBackward = f32(d.RunBackward * speed)
	out.RunStrafe = f32(d.RunStrafe * speed)
	out.CrouchForward = f32(d.CrouchForward * speed)
	out.CrouchBackward = f32(d.CrouchBackward * speed)
	out.CrouchStrafe = f32(d.CrouchStrafe * speed)
	out.AccelGround = f32(d.AccelGround * clamp[modAccelGround])
	out.AccelAir = f32(d.AccelAir * clamp[modAccelAir])
	out.AccelAirTouching = f32(d.AccelAirTouching * clamp[modAccelTouching])
	out.DecelGroundBase = f32(f32(clamp[modDecelGroundBase]*clamp[modDecelGround]) * d.DecelGroundBase)
	out.DecelGroundPerSpeed = f32(clamp[modDecelGround] * d.DecelGroundPerSpeed)
	out.DecelGroundBaseSpeed = f32(f32(speed*slots[modDecelGroundSpeed]) * d.DecelGroundBaseSpeed)
	out.DecelAirBase = f32(f32(clamp[modDecelAirBase]*clamp[modDecelAir]) * d.DecelAirBase)
	out.DecelAirPerSpeed = f32(clamp[modDecelAir] * d.DecelAirPerSpeed)
	out.DecelAirBaseSpeed = f32(f32(speed*slots[modDecelAirSpeed]) * d.DecelAirBaseSpeed)
	out.JumpSpeed = max(0, slots[modJumpSpeed])
	out.GravityScale = f32(slots[modGravity] * d.GravityScale)
	out.TerminalVelocity = max(0, slots[modTerminal])
	out.TerminalVelocityUp = max(0, slots[modTerminalUp])
	out.GroundGravityAccel = slots[modGroundAccel]
	out.GroundGravityDecel = slots[modGroundDecel]
	if slots[modCollision] > capTiny {
		out.CharacterCollision = 1
	} else {
		out.CharacterCollision = 0
	}
	out.StepDown = f32(d.StepDown * max(0, slots[stepDownMod]))
	return out
}

// A movement state's clamp folds a value as the client's case 5:
// max(min(v, max(low, high)), low). Without the case the value passed through unchanged.
func TestAMovementStateClampModFoldsTheValueBetweenItsBounds(t *testing.T) {
	t.Parallel()
	clamp := func(low, high float64) []*Mod { return []*Mod{{Index: 7, Op: OpClamp, Value: low, Value2: high}} }
	cases := []struct {
		name            string
		low, high, v, w float64
	}{
		{"above", 0.6, 0.6, 1, 0.6},
		{"below", 0.6, 0.6, 0.1, 0.6},
		{"inside", 0.2, 0.8, 0.5, 0.5},
		{"high under low takes low", 0.8, 0.2, 0.5, 0.8},
		{"open high", 0.2, 3.4028234663852886e38, 5, 5},
	}
	for _, c := range cases {
		if got := intent(clamp(c.low, c.high), 7, c.v); got != c.w {
			t.Errorf("%s: clamp [%v,%v] of %v = %v, want %v", c.name, c.low, c.high, c.v, got, c.w)
		}
	}
	if got := intent(clamp(0.6, 0.6), 3, 1); got != 1 {
		t.Errorf("a clamp of another index changed the value: %v", got)
	}
}
