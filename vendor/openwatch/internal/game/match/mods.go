// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// movementMod is the statescript's MovementMod state (STUStatescriptStateMovementMod) and its mod classes (STUStatescriptStateMovementModOp_Float: m_float
// index, m_val value): class -> (op, value of an empty config var) (client routine, by their type objects).
const movementMod = stuname.STUStatescriptStateMovementMod

// componentMod is a MovementMod's component entry (the role movement_mod.component, STUStatescriptStateMovementModOp_Base: CODE client routine), whose
// value m_val is a whole STUCharacterMoverComponent in place of the body's while the state is on (mover.ComponentValues).
const componentMod = stuname.STUStatescriptStateMovementModOp_Base

const (
	fltMax = 3.4028234663852886e38
	fltMin = 1.1754943508222875e-38
)

var modOps = map[string]struct {
	op    int
	empty float64
}{
	stuname.STUStatescriptStateMovementModOp_Add_Float: {mover.OpAdd, 0},
	stuname.STUStatescriptStateMovementModOp_Mul_Float: {mover.OpMultiply, 1},
	stuname.STUStatescriptStateMovementModOp_Set_Float: {mover.OpSet, 0},
	stuname.STUStatescriptStateMovementModOp_Min_Float: {mover.OpMinimum, fltMax},
	stuname.STUStatescriptStateMovementModOp_Max_Float: {mover.OpMaximum, fltMin},
}

// stateClamp is a movement state's clamp operation (STUStatescriptStateMovementModOp_Clamp_Float, base STUStatescriptStateMovementModOp: m_minVal low +0x10, m_maxVal high
// +0x18, m_float index +0x20). The client's apply 0xd3c1e0 (cast 0xd35430, 0xd3c8be) hangs it as op 5 (0xc33f20) with the
// low bound's empty FLT_MIN and the high bound's FLT_MAX (the empties of the maximum and minimum operations), so a clamp naming
// one bound leaves the other open, as the movement action's clamp (nodes/pushes.go, 0xd2b350). An absent index is 0.
const (
	stateClamp     = stuname.STUStatescriptStateMovementModOp_Clamp_Float
	stateClampLow  = stuname.M_minVal
	stateClampHigh = stuname.M_maxVal
)

// number is a config value as a float32 number: def when it names no config var or its config var answers none, except that
// an unwritten variable reads as 0 (expr.NoneIsZero). The emote 0x23A n111 multiplies the throttle intents 17/18/19 by its var
// 2101 (Scale), written only after its animation has played: the stock client predicted throttles 0 for a whole emote
// (playtest 20261107-1032 Lijiang, Hanzo frames 70693..71248: +0x20/+0x21 0 against the command's 127), which the multiply's
// empty value 1 cannot give.
func number(inst *runtime.Instance, cfg any, def float64) float64 {
	if cfg == nil {
		return def
	}
	switch v := inst.Evaluate(cfg, nil).(type) {
	case nil:
		if expr.NoneIsZero(cfg) {
			return 0
		}
	case bool:
		if v {
			return 1
		}
		return 0
	case int:
		return expr.F32(float64(v))
	case float64:
		return expr.F32(v)
	}
	return def
}

// stateVelocityOps are the operations of a movement state on the velocity (client 0xd3c1e0, into 0xc33fc0); empty is the
// value of one that has no value field.
var stateVelocityOps = map[string]struct {
	op    int
	empty float64
}{
	stuname.STUStatescriptStateMovementModOp_Add_Vec: {mover.OpAdd, 0},
	stuname.STUStatescriptStateMovementModOp_Set_Vec: {mover.OpSet, 0},
	stuname.STUStatescriptStateMovementModOp_Mul_Vec: {mover.OpMultiply, 1},
}

// The fields of a movement state and of its operations.
const (
	stateOperations = stuname.M_ops
	operationValue  = stuname.M_val
	operationKind   = stuname.M_vec // the kind of velocity
	operationIndex  = stuname.M_float

	// The parameters 32 to 35 of a state cap the velocity phase: length, horizontal, vertical and per jump speed.
	capIndexFirst = 32
	capIndexLast  = 35
)

// vector is a config's value as a vector, def in every lane without a config, and false for a value that is none. A number
// fills every lane: graph 0x2B holds a body still with a float 0. HYPOTHESIS for any number but 0; refuted by a recording
// that shows another number on one lane alone.
func vector(inst *runtime.Instance, cfg any, def float64) ([3]float64, bool) {
	if cfg == nil {
		return [3]float64{def, def, def}, true
	}
	switch v := inst.Evaluate(cfg, nil).(type) {
	case expr.Vec3:
		return [3]float64{expr.F32(v.X), expr.F32(v.Y), expr.F32(v.Z)}, true
	case float64, int, bool:
		n := number(inst, cfg, def)
		return [3]float64{n, n, n}, true
	}
	return [3]float64{}, false
}

// statescriptMovement is what a body's script has on for the mover: the movement mods and the velocity pushes. The client
// gives the mover each operation of a MovementMod state for as long as the state is on (it begins, ticks
// and ends). An operation on a parameter changes a value of the mover (ModSpec), but
// for the indexes 32 to 35,
// which are caps and act in the velocity phase with the velocity operations (StatePush; mover/pushes.go). A component entry
// gives mv its values in place of the body's (after LeSqueed's vm-casc-parser commit e94a48c6, match/mods.go).
func statescriptMovement(c *runtime.Component, mv *mover.Mover) (map[mover.ModKey]mover.ModSpec, []mover.StatePush) {
	return statescriptMovementInto(map[mover.ModKey]mover.ModSpec{}, c, mv)
}

// statescriptMovementInto is statescriptMovement with the mods in found, an empty map of the caller's.
func statescriptMovementInto(found map[mover.ModKey]mover.ModSpec, c *runtime.Component, mv *mover.Mover) (map[mover.ModKey]mover.ModSpec, []mover.StatePush) {
	var pushes []mover.StatePush
	// the states of the class in the order of walking every instance's states (StatesOf), as that walk met them
	for _, state := range c.StatesOf(movementMod) {
		if !state.Active {
			continue
		}
		inst := state.Inst
		mods, _ := state.Node.Fields[stateOperations].([]any)
		so := state.Node.ServerOnly // the client never runs it: its operations end in the frame the state went off in (TrackMods)
		for slot, item := range mods {
			mod, ok := item.(map[string]any)
			if !ok {
				continue
			}
			class := data.Str(mod["$"])
			id := [4]int{inst.ID, state.Index, state.Counter, slot}
			priority := number(inst, mod["m_priority"], 0)
			if velocity, ok := stateVelocityOps[class]; ok {
				kind := data.Int(mod[operationKind])
				vec, isVector := vector(inst, mod[operationValue], velocity.empty)
				switch {
				case kind < mover.KindAll || kind > mover.KindAtLeast3D:
					c.Warn().Once(class+"/kind", "movement state %s: velocity kind %d is not run", movementMod, kind)
				case !isVector:
					c.Warn().Once(class+"/value", "movement state %s: the value of its operation %s is no vector, the operation is skipped", movementMod, class)
				default:
					pushes = append(pushes, mover.StatePush{Entry: mover.VelocityEntry{
						Kind: kind, Op: velocity.op, Vec: vec, Priority: priority, ID: id, ServerOnly: so}})
				}
				continue
			}
			if class == componentMod {
				if mv == nil { // a caller that has no mover asks for the velocity entries alone (botPushed)
					continue
				}
				if component, ok := mod[operationValue].(map[string]any); ok {
					values := mv.ComponentValues(component)
					found[mover.ModKey{inst.ID, state.Index, slot}] = mover.ModSpec{Priority: priority, Values: &values, ServerOnly: so}
				} else {
					c.Warn().Once(class+"/value", "movement state %s: the component of %s is no object, it is not run", movementMod, class)
				}
				continue
			}
			if class == stateClamp {
				index := data.Int(mod[operationIndex])
				low, high := number(inst, mod[stateClampLow], fltMin), number(inst, mod[stateClampHigh], fltMax)
				if index >= capIndexFirst && index <= capIndexLast {
					pushes = append(pushes, mover.StatePush{Entry: mover.VelocityEntry{
						Cap: mover.CapLength + index - capIndexFirst, Op: mover.OpClamp, Value: low, Value2: high, Priority: priority, ID: id, ServerOnly: so}})
					continue
				}
				found[mover.ModKey{inst.ID, state.Index, slot}] = mover.ModSpec{Index: index, Op: mover.OpClamp, Value: low, Value2: high, Priority: priority, ServerOnly: so}
				continue
			}
			kind, ok := modOps[class]
			if !ok || mod[operationIndex] == nil {
				c.Warn().Once(class, "movement state %s: its operation %s is not run", movementMod, class)
				continue
			}
			index := data.Int(mod[operationIndex])
			empty := kind.empty
			if mod[operationValue] != nil { // a variable no one wrote reads 0, not "no value" (LIVE 2026-11-07: the emote 0x23A n2 multiplies the throttles by an unset #2101, and the client's state keeps them at 0)
				empty = 0
			}
			value := number(inst, mod[operationValue], empty)
			if index >= capIndexFirst && index <= capIndexLast {
				pushes = append(pushes, mover.StatePush{Entry: mover.VelocityEntry{
					Cap: mover.CapLength + index - capIndexFirst, Op: kind.op, Value: value, Priority: priority, ID: id, ServerOnly: so}})
				continue
			}
			found[mover.ModKey{inst.ID, state.Index, slot}] = mover.ModSpec{Index: index, Op: kind.op, Value: value, Priority: priority, ServerOnly: so}
		}
	}
	return found, pushes
}

// The thrust state, its acceleration and the speed it works up to (mover/thrust.go).
const (
	thrustState  = stuname.STUStatescriptStateAccelerate
	thrustVector = stuname.M_acceleration
	thrustSpeed  = stuname.M_terminalVelocity
)

// statescriptThrusts are the thrust states that are on and that the client runs too.
func statescriptThrusts(c *runtime.Component) []mover.Thrust {
	var found []mover.Thrust
	for _, state := range c.StatesOf(thrustState) { // in the order of walking every instance's states, as statescriptMovement
		if !state.Active || state.Node.ServerOnly {
			continue
		}
		inst := state.Inst
		vec, ok := vector(inst, state.Node.Fields[thrustVector], 0)
		if !ok {
			c.Warn().Once(thrustState, "thrust state %s: its acceleration is no vector, the state is skipped", thrustState)
			continue
		}
		found = append(found, mover.Thrust{Vector: vec, Speed: number(inst, state.Node.Fields[thrustSpeed], mover.DefaultThrustSpeed),
			Key: [3]int{inst.ID, state.Index, state.Counter}, ServerRun: inst.ServerRun})
	}
	return found
}

// trackWall keeps the wall controller on the mover for as long as its state is on; the configuration is read once, when the
// state comes on.
func trackWall(mv *mover.Mover, script *driver.BodyScript) {
	state, on := script.Wall()
	switch {
	case !on:
		mv.DropWall()
	case !mv.WallHung(state.Key):
		mv.HangWall(state.Key, mv.ClimbConfigFrom(state.ClimbFields()))
	}
}

// trackLedge is trackWall for the ledge's controller.
func trackLedge(mv *mover.Mover, script *driver.BodyScript) {
	state, on := script.Ledge()
	switch {
	case !on:
		mv.DropLedge()
	case !mv.LedgeHung(state.Key):
		mv.HangLedge(state.Key, mv.LedgeConfigFrom(state.LedgeFields()))
	}
}

// trackTimedMove is trackLedge for the timed move's controller (mover/timedmove.go): hung while a state of its class is on in
// a body the mover moves, its point read again every tick.
func trackTimedMove(mv *mover.Mover, script *driver.BodyScript) {
	if key, point, seconds, on := script.TimedMove(); on {
		mv.HangTimedMove(key, point, seconds)
		return
	}
	mv.DropTimedMove()
}

// trackSetPosition hangs the mover's class 5 while a set-position state is on in a body the mover moves, with its point read
// again every tick (driver.BodyScript.SetPosition, mover.StartSetPosition), and takes it off when none is.
func trackSetPosition(mv *mover.Mover, script *driver.BodyScript) {
	if f, on := script.SetPosition(); on {
		mv.StartSetPosition(f)
		return
	}
	mv.EndSetPosition()
}

// trackFlight starts the mover's flight when a free-flight state comes on in the body's script and ends it when none is on
// (driver.BodyScript.FreeFlight, mover.StartFlight), for the next tick.
func trackFlight(mv *mover.Mover, script *driver.BodyScript) {
	switch rate, on := script.FreeFlight(); {
	case on && !mv.Flying():
		mv.StartFlight(rate)
	case !on && mv.Flying():
		mv.EndFlight()
	}
}

// trackTopDown hangs the mover's class 13 when a top-down view state comes on in the body's script and takes it off when none
// is on (driver.BodyScript.TopDown, mover.StartTopDown), for the next tick, as the flight. While on it follows the fields.
func trackTopDown(mv *mover.Mover, script *driver.BodyScript) {
	switch on := script.TopDown(); {
	case on && !mv.TopDown():
		mv.StartTopDown(script.TopDownFields())
		mv.UseDamageAreas(script.DamageAreaEntry(), script.BarredHeight())
	case !on && mv.TopDown():
		mv.EndTopDown()
	case on:
		mv.ConfigureTopDown(script.TopDownFields())
	}
}

// trackControllers hangs and drops the statescript-driven mover controllers of a body: the wall's, the ledge's, the held
// flight of a MoveTo and the rope (the mover hangs, configures or drops each at the start of its next tick: mover.SetPull,
// mover.SetRope) and the roll (mover.SetRoll: its configure every tick, its activation at a new state's begin), each for the
// next tick.
func trackControllers(mv *mover.Mover, script *driver.BodyScript) {
	trackWall(mv, script)
	trackLedge(mv, script)
	trackTimedMove(mv, script)
	trackSetPosition(mv, script)
	mv.SetPull(script.Held())
	mv.SetRoll(script.Roll())
	mv.SetRope(script.Rope())
}
