// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"math"

	"openwatch/internal/game/script/expr"
)

// The chase actions run in the executor, on the Workshop's own variable store. Their graphs (Chase Player Variable Over Time
// 0x1CCA, At Rate 0x1CCC, Global 0x1CC9...) play 0x1CD0 on the player's entity, whose ChaseVar (n4) writes owner.var[index]
// (opcode 72) where it runs: on our server that is the player's body, not the component that keeps the player's Workshop
// variables (Globals.live), so the variable never moved. The parkour's bot beam waits for its timer to reach 0 (Chase Player
// Variable Over Time(beamTimer, 0, ...) -> "Destroy bot beam") and stayed on (live 2026-11-09).
// shortcut: the server's variable only; the client's own copy of a chase (its interpolation) is not sent, as no graph of the
// client reads a Workshop variable.

// chase is one chased variable.
type chase struct {
	entity uint32 // the player, or the settings entity for a global
	key    int    // entity variable key (0xFF7F + index)
	dest   Value
	amount Value // the duration (Over Time) or the rate (At Rate), in seconds / units per second
	rate   bool
	ev     Event
	left   float64 // Over Time: the seconds still to go
}

var chaseActions = map[string]struct{ global, rate, stop bool }{
	"Chase Player Variable Over Time": {},
	"Chase Player Variable At Rate":   {rate: true},
	"Chase Global Variable Over Time": {global: true},
	"Chase Global Variable At Rate":   {global: true, rate: true},
	"Stop Chasing Player Variable":    {stop: true},
	"Stop Chasing Global Variable":    {global: true, stop: true},
}

// chaseAction runs a chase action (false: not one). A chase of a variable already chased replaces it; a reevaluation of None
// evaluates the destination and the duration or rate once.
func (x *Executor) chaseAction(name string, c Call, ev Event) bool {
	kind, ok := chaseActions[name]
	if !ok || x.Vars == nil {
		return false
	}
	args := c.Args
	var targets []uint32
	if kind.global {
		targets = []uint32{x.Vars.Entity}
	} else {
		if len(args) == 0 {
			return true
		}
		targets = entitiesOfValue(args[0].Eval(ev))
		args = args[1:]
	}
	if len(args) == 0 {
		return true
	}
	key := int(expr.EntityVarKey(int(num(args[0].Eval(ev)))))
	for _, e := range targets {
		k := [2]uint64{uint64(e), uint64(key)}
		if kind.stop {
			delete(x.chases, k)
			continue
		}
		if len(args) < 3 {
			continue
		}
		// the inputs keep the rule's Event Player ("The Player executing this Rule"), not the chased player's or settings entity
		ch := &chase{entity: e, key: key, dest: Freeze(args[1], ev), amount: Freeze(args[2], ev), rate: kind.rate, ev: ev}
		if len(args) > 3 {
			if m, ok := args[3].Eval(ev).(expr.Asset); ok && x.noneMembers[m.GUID] {
				ch.dest, ch.amount = Literal{V: ch.dest.Eval(ch.ev)}, Literal{V: ch.amount.Eval(ch.ev)}
			}
		}
		ch.left = num(ch.amount.Eval(ch.ev))
		if x.chases == nil {
			x.chases = map[[2]uint64]*chase{}
		}
		x.chases[k] = ch
	}
	return true
}

func entitiesOfValue(v expr.Value) []uint32 {
	if arr, ok := v.(expr.Array); ok {
		var out []uint32
		for _, a := range arr {
			if e := entity(a); expr.ValidEntity(e) {
				out = append(out, e)
			}
		}
		return out
	}
	if e := entity(v); expr.ValidEntity(e) {
		return []uint32{e}
	}
	return nil
}

// stepChases moves every chased variable one tick toward its destination: Over Time the share tick/left of the way left (it
// ends at the destination when its time is up), At Rate by rate*tick (it stays on, following the destination).
func (x *Executor) stepChases() {
	const tick = 1 / ticksPerSecond
	for k, ch := range x.chases {
		cur, _ := x.Vars.PlayerVar(ch.entity, ch.key)
		if ch.entity == x.Vars.Entity {
			cur = x.Vars.EntityVar(ch.entity, ch.key)
		}
		dest := ch.dest.Eval(ch.ev)
		var next expr.Value
		if ch.rate {
			next = chaseToward(cur, dest, num(ch.amount.Eval(ch.ev))*tick)
		} else {
			if ch.left <= tick {
				next = chaseValueOf(dest)
				delete(x.chases, k)
			} else {
				next = chaseLerp(cur, dest, tick/ch.left)
				ch.left -= tick
			}
		}
		x.Vars.WriteEntityVar(ch.entity, ch.key, next)
	}
}

func chaseValueOf(v expr.Value) expr.Value {
	if vec, ok := v.(expr.Vec3); ok {
		return vec
	}
	return expr.F32(num(v))
}

func chaseLerp(cur, dest expr.Value, share float64) expr.Value {
	if d, ok := dest.(expr.Vec3); ok {
		c, _ := cur.(expr.Vec3)
		return expr.Vec3{X: expr.F32(c.X + (d.X-c.X)*share), Y: expr.F32(c.Y + (d.Y-c.Y)*share), Z: expr.F32(c.Z + (d.Z-c.Z)*share)}
	}
	c := num(cur)
	return expr.F32(c + (num(dest)-c)*share)
}

func chaseToward(cur, dest expr.Value, step float64) expr.Value {
	if d, ok := dest.(expr.Vec3); ok {
		c, _ := cur.(expr.Vec3)
		dx, dy, dz := d.X-c.X, d.Y-c.Y, d.Z-c.Z
		length := math.Sqrt(dx*dx + dy*dy + dz*dz)
		if length <= step {
			return d
		}
		f := step / length
		return expr.Vec3{X: expr.F32(c.X + dx*f), Y: expr.F32(c.Y + dy*f), Z: expr.F32(c.Z + dz*f)}
	}
	c, d := num(cur), num(dest)
	if math.Abs(d-c) <= step {
		return expr.F32(d)
	}
	if d > c {
		return expr.F32(c + step)
	}
	return expr.F32(c - step)
}
