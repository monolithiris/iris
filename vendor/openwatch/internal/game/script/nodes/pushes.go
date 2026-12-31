// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// movementActionClass is the action that pushes its entity's mover (client exec 0xd2b350, vtable 0x266e528 slot 0x48): it runs
// once and gives the mover its operations for one frame, as a roll, a jet and a lunge do.
const movementActionClass = stuname.STUStatescriptActionMovementMod

// BodyPusher is a world that runs its entity's mover.
type BodyPusher interface {
	// Push hands the mover the operations of an action; false when the world does not take them. Their Start, End and ID[2] are 0:
	// the world, which knows the frame, sets them.
	Push(entries []mover.VelocityEntry) bool
}

// movementOp is what an operation class does, and the value it has when the node sets none.
type movementOp struct {
	op    int
	empty float64
}

// velocityOps are the operations on the velocity.
var velocityOps = map[string]movementOp{
	stuname.STUStatescriptActionMovementModOp_Add_Vec: {mover.OpAdd, 0},
	stuname.STUStatescriptActionMovementModOp_Mul_Vec: {mover.OpMultiply, 1},
	stuname.STUStatescriptActionMovementModOp_Set_Vec: {mover.OpSet, 0},
}

// capOps are the operations on a speed cap, the mover parameter 0x20 plus m_float (0xc32860): 0 the speed, 1 the speed on the
// ground plane, 2 the speed up and down, 3 that speed relative to the jump speed. The empties of the minimum and the maximum are
// the largest and the smallest normal float32, which change nothing.
var capOps = map[string]movementOp{
	stuname.STUStatescriptActionMovementModOp_Set_Float:   {mover.OpSet, 0},
	stuname.STUStatescriptActionMovementModOp_Min_Float:   {mover.OpMinimum, 3.4028234663852886e38},
	stuname.STUStatescriptActionMovementModOp_Mul_Float:   {mover.OpMultiply, 1},
	stuname.STUStatescriptActionMovementModOp_Max_Float:   {mover.OpMaximum, 1.1754943508222875e-38},
	stuname.STUStatescriptActionMovementModOp_Clamp_Float: {mover.OpClamp, 0},
}

// The fields of an operation.
const (
	opValue    = stuname.M_val
	opPriority = "m_priority"
	opKind     = stuname.M_vec    // of a velocity operation: what the vector is (the kinds below)
	opCapKind  = stuname.M_float  // of a cap operation: which speed it caps
	opLow      = stuname.M_minVal // the clamp's lower bound: 0xd2b350 gives it the maximum cap's empty (FLT_MIN), m_maxVal the minimum's (FLT_MAX)
	opHigh     = stuname.M_maxVal
)

// The values of m_vec, which 0xc329c0 turns into the mover's own with the velocity v of the moment.
const (
	kindPlace    = 0 // a position modifier to op(position): the spectator camera's 0D08 n7 (Set to #1629, placeOps)
	kindDelta    = 1 // every lane: adds op(v) - v
	kindMinSpeed = 2 // mover kind 3 with the action's op and vector (0xc32c55): at least this speed, flat and vertical apart
	kindMinAlong = 3 // mover kind 4 with the action's op and vector (0xc32b95): at least this speed along the whole vector
	kindSet      = 4 // every lane: set to op(v)
)

// movementAction reads the velocity its entity has at this moment, evaluates the operations against it and hands them to the
// mover. The graph goes on out of m_outPlug whether or not a mover took them.
func movementAction(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	placeOps(inst, node)
	if world, ok := inst.Comp.World.(MovementWorld); ok {
		if m, known := world.MovementOf(inst.Comp.Entity); known {
			if entries := movementEntries(inst, node, m.Velocity); len(entries) > 0 {
				if pusher, ok := inst.Comp.World.(BodyPusher); !ok || !pusher.Push(entries) {
					inst.Comp.Warn().Once(movementActionClass, "node class %s: no mover here to push, its operations are the client's alone", movementActionClass)
				}
			}
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// placeOps runs the place operations (kind 0) of a node on its entity's place, op(position) as 0xc329c0 remaps them, for a
// world that places the entity's mover (MoverPlacer); elsewhere they stay the client's.
func placeOps(inst *runtime.Instance, node *graph.Node) {
	placer, ok := inst.Comp.World.(MoverPlacer)
	if !ok {
		return
	}
	at := inst.Comp.World.Position(inst.Comp.Entity)
	lanes, placed := [3]float64{at.X, at.Y, at.Z}, false
	for _, item := range data.Lst(node.Fields[stuname.M_ops]) {
		op := data.Obj(item)
		velocity, ok := velocityOps[data.Str(op["$"])]
		if !ok || data.Int(op[opKind]) != kindPlace {
			continue
		}
		vec, ok := configVector(inst, op[opValue], velocity.empty)
		if !ok {
			continue
		}
		for k := range lanes {
			switch velocity.op {
			case mover.OpAdd:
				lanes[k] += vec[k]
			case mover.OpMultiply:
				lanes[k] *= vec[k]
			default:
				lanes[k] = vec[k]
			}
		}
		placed = true
	}
	if placed {
		placer.PlaceMover(inst.Comp.Entity, expr.Vec3{X: expr.F32(lanes[0]), Y: expr.F32(lanes[1]), Z: expr.F32(lanes[2])})
	}
}

// velocityAfter is the velocity an operation with the operand by makes of v.
func velocityAfter(operation movementOp, v, by [3]float64) [3]float64 {
	for axis, before := range v {
		if operation.op == mover.OpAdd {
			by[axis] = expr.F32(before + by[axis])
		} else if operation.op == mover.OpMultiply {
			by[axis] = expr.F32(before * by[axis])
		}
	}
	return by
}

// movementEntries are the node's operations for a body that moves at v, as the mover's entries. One the
// mover cannot run is left out and named once. The entries of an instance no client runs (runtime.Instance.ServerRun: a
// Workshop Apply Impulse, 0x137B) are ServerOnly: the body's owner takes them from its movement record alone.
func movementEntries(inst *runtime.Instance, node *graph.Node, v [3]float64) []mover.VelocityEntry {
	var entries []mover.VelocityEntry
	for i, field := range data.Lst(node.Fields[stuname.M_ops]) {
		op := data.Obj(field)
		class := data.Str(op["$"])
		entry := mover.VelocityEntry{Priority: configNumber(inst, op[opPriority], 0), ID: [4]int{inst.ID, node.Pos, 0, i}, ServerOnly: inst.ServerRun}
		if capped, caps := capOps[class]; caps {
			kind := data.Int(op[opCapKind]) // the mover has four caps from CapLength on
			if uint(kind) > 3 {
				inst.Comp.Warn().Once(movementActionClass+"/cap", "node class %s: cap kind %d is not run", movementActionClass, kind)
				continue
			}
			entry.Cap, entry.Op = mover.CapLength+kind, capped.op
			if capped.op == mover.OpClamp {
				// 0xd2b350 evaluates an unset bound as the smallest normal float (low, +0x10) and the largest float (high, +0x18),
				// the empties of the maximum and minimum caps: a clamp naming one bound leaves the other open.
				entry.Value, entry.Value2 = configNumber(inst, op[opLow], capOps[stuname.STUStatescriptActionMovementModOp_Max_Float].empty), configNumber(inst, op[opHigh], capOps[stuname.STUStatescriptActionMovementModOp_Min_Float].empty)
			} else {
				entry.Value = configNumber(inst, op[opValue], capped.empty)
			}
			entries = append(entries, entry)
			continue
		}
		velocity, ok := velocityOps[class]
		if !ok {
			inst.Comp.Warn().Once(movementActionClass+"/"+class, "node class %s: operation %s is not run", movementActionClass, class)
			continue
		}
		vec, ok := configVector(inst, op[opValue], velocity.empty)
		if !ok {
			inst.Comp.Warn().Once(movementActionClass+"/vector", "node class %s: the value of an operation %s is no vector", movementActionClass, class)
			continue
		}
		switch kind := data.Int(op[opKind]); kind {
		case kindDelta, kindSet:
			entry.Kind, entry.Op, entry.Vec = mover.KindAll, mover.OpSet, velocityAfter(velocity, v, vec)
			if kind == kindDelta {
				entry.Op = mover.OpAdd
				for axis, before := range v {
					entry.Vec[axis] = expr.F32(entry.Vec[axis] - before)
				}
			}
			entries = append(entries, entry)
		case kindMinSpeed, kindMinAlong:
			entry.Kind, entry.Op, entry.Vec = mover.KindAtLeast, velocity.op, vec
			if kind == kindMinAlong {
				entry.Kind = mover.KindAtLeast3D
			}
			entries = append(entries, entry)
		case kindPlace: // placeOps
		default:
			inst.Comp.Warn().Once(movementActionClass+"/kind", "node class %s: velocity kind %d is not run", movementActionClass, kind)
		}
	}
	return entries
}

// configNumber is the float32 a config var gives, def for none.
func configNumber(inst *runtime.Instance, cfg any, def float64) float64 {
	if cfg == nil {
		return def
	}
	return expr.F32(expr.Float(inst.Evaluate(cfg, nil)))
}

// configVector is the float32 lanes of the vector a config var gives, def in each for none; false when it gives something else.
func configVector(inst *runtime.Instance, cfg any, def float64) ([3]float64, bool) {
	if cfg == nil {
		return [3]float64{def, def, def}, true
	}
	v, ok := inst.Evaluate(cfg, nil).(expr.Vec3)
	if !ok {
		return [3]float64{}, false
	}
	return [3]float64{expr.F32(v.X), expr.F32(v.Y), expr.F32(v.Z)}, true
}
