// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// aiFly is STUStatescriptStateScriptedFlight, "Move in a direction: while on, moves in m_direction at m_speed" (the client's plain table, ow-formats
// nodes/plain.rs; scriptedit). The client has no impl record for it (stock catalog stock_class=failed, verified.csv vq21
// SERVER-ONLY), so the move is the server's: its entity's place is what every client draws from the movement records. Sigma's
// Experimental Barrier 0x2D25 flies by it (graph 0x1A2A n22, in state 2 of its var 59: m_speed 16.5, m_direction #40.id(2083),
// the direction its owner's graph 0x1B55 n24 stored at the throw); it stops when the state ends (the owner's second press sets
// its 19777 to 3 and n26 moves the pet to state 3; n24's 0.9 m ray ahead ends it at a wall). Besides the move it stays an AI
// request (ai.fly), as before (Junkenstein's 0xD5D n37).
// HYPOTHESIS (sh5): the move is a straight line at m_speed along the unit direction, one update's share each update, read anew
// each update (m_direction can change). Refuted by a recording of the barrier's flight.
// HYPOTHESIS: m_hoverHeight (1.75 for the barrier) is the
// least height the flight keeps over what a cast of m_hoverRaycastType (0x...A1) meets along -m_gravityUp, so a flight aimed
// down sinks to it and glides on and one aimed up or level above it goes its own line. Before, the flight took a teleport's
// settle (2 m under the old and the new place): a flight within 2 m of the floor kept its height whatever its pitch, so the
// barrier never went down where Sigma aimed it. A flight with no m_hoverHeight keeps that settle (Flier.Fly's settle): MEASURED
// (classdump of the collected graphs) the class has two nodes, the barrier's and Junkenstein's 0x0D5D n37 (m_hoverHeight 1,
// m_hoverRaycastType 0x...A1 too), so no shipped flight takes it. m_velocityLerpPower 2, m_facingLerpPower 9999 and
// m_positionLerpPower 4.5 are not read.
type aiFly struct{ aiState }

func (f *aiFly) OnEnter() {
	f.aiState.OnEnter()
	f.Ticks()
}

func (f *aiFly) Tick() {
	f.aiState.Tick()
	if !f.Active || f.Ending {
		return
	}
	inst := f.Inst
	placer, ok := inst.Comp.World.(Placer)
	if !ok {
		return
	}
	dir, ok := f.EvalField("m_direction", false).(expr.Vec3)
	if !ok {
		return
	}
	length := math.Sqrt(dir.X*dir.X + dir.Y*dir.Y + dir.Z*dir.Z)
	speed := expr.Float(f.EvalField("m_speed", false))
	step := speed * float64(inst.Comp.FrameMS) / 1000
	if length < 1e-6 || step <= 0 {
		return
	}
	at, ok := placer.Stands(inst.Comp.Entity)
	if !ok {
		return
	}
	k := step / length
	to, hovers := f.hover(expr.Vec3{X: at.X + dir.X*k, Y: at.Y + dir.Y*k, Z: at.Z + dir.Z*k})
	if flier, ok := placer.(Flier); ok {
		flier.Fly(inst.Comp.Entity, to, !hovers)
		return
	}
	placer.Teleport(inst.Comp.Entity, to)
}

// hover lifts a flight's next place to m_hoverHeight over what a cast of m_hoverRaycastType meets below it (along
// -m_gravityUp, straight down when the field gives no direction); a place at that height or higher stays. hovers is false for a
// flight with no m_hoverHeight (or a world that casts no ray), which keeps the place as it is.
func (f *aiFly) hover(to expr.Vec3) (_ expr.Vec3, hovers bool) {
	inst := f.Inst
	height := expr.Float(f.EvalField("m_hoverHeight", false))
	caster, ok := inst.Comp.World.(RayCaster)
	if !(height > 0) || !ok {
		return to, false
	}
	up, ok := f.EvalField("m_gravityUp", false).(expr.Vec3)
	if n := math.Sqrt(up.X*up.X + up.Y*up.Y + up.Z*up.Z); !ok || n < 1e-6 {
		up = expr.Vec3{Y: 1}
	} else {
		up = vScale(up, 1/n)
	}
	cfg := f.Node.Fields["m_hoverRaycastType"]
	asset := filterAsset(cfg)
	if asset == 0 { // the field holds the asset's own struct, not a filter around it
		asset = data.GUID(data.Obj(cfg)[stuname.M_rayCastType])
	}
	res := caster.CastRay(RayQuery{Origin: to, End: vAdd(to, vScale(up, -height)), Asset: asset, Caster: inst.Comp.Entity,
		Ignore: []uint32{inst.Comp.Entity}})
	if !res.Ran || !res.Hit {
		return to, true
	}
	dx, dy, dz := to.X-res.Point.X, to.Y-res.Point.Y, to.Z-res.Point.Z
	below := dx*up.X + dy*up.Y + dz*up.Z
	if below >= height {
		return to, true
	}
	return vAdd(to, vScale(up, height-below)), true
}

// Flier is a world that moves an entity on a flight: a step with no jump, so each client blends the entity's records as it
// moves (a teleport's move raises its break counter, and the client starts its place over at each record). settle asks for a
// teleport's settle on the ground below (a flight with no m_hoverHeight); a hovering flight keeps its own height.
type Flier interface {
	Placer
	Fly(entity uint32, to expr.Vec3, settle bool) bool
}

// Slider is a world that moves an entity with no jump: Teleport keeps it its height over the floor and starts its place over on each client.
type Slider interface {
	Placer
	Slide(entity uint32, to expr.Vec3) bool
}

// aiPlace is STUStatescriptStateSimpleMoveTo, "Arm a placed object at m_targetPos" (role ai.move_target), a server-side move
// drawn by clients from movement records. Its two uses put a device off the surface: Wrecking
// Ball's mine 0x151A n58 (#17085, over m_duration = #2277 * 0.1 = 0.15 s) and Baptiste's 0x1762 n22 (the same #17085, 0.75 s). Besides the move it
// stays an AI request. The compiled motion curve maps elapsed time to distance along the move. With no curve the move
// stays linear. The server behavior of m_moveAsCharacter is unknown.
type aiPlace struct {
	aiState
	from, to      expr.Vec3
	times, values expr.Array
	seconds       float64
	elapsed       float64
	moving        bool
}

func (a *aiPlace) OnEnter() {
	a.aiState.OnEnter()
	a.moving = false
	placer, ok := a.Inst.Comp.World.(Slider)
	if !ok {
		return
	}
	to, ok := a.EvalField("m_targetPos", false).(expr.Vec3)
	if !ok {
		return
	}
	from, ok := placer.Stands(a.Inst.Comp.Entity)
	if !ok {
		return
	}
	a.from, a.to, a.elapsed, a.moving = from, to, 0, true
	a.seconds = expr.Float(a.EvalField("m_duration", false))
	a.times, a.values = expr.CompiledCurve(a.Field("m_motionCurve"))
	a.Ticks()
}

func (a *aiPlace) Tick() {
	a.aiState.Tick()
	if !a.Active || a.Ending || !a.moving {
		return
	}
	placer, ok := a.Inst.Comp.World.(Slider)
	if !ok {
		return
	}
	a.elapsed += float64(a.Inst.Comp.FrameMS) / 1000
	k := 1.0
	if a.seconds > 0 {
		k = math.Min(a.elapsed/a.seconds, 1)
	}
	a.moving = k < 1
	if len(a.times) != 0 {
		k = expr.SampleCurve(k, a.times, a.values)
	}
	placer.Slide(a.Inst.Comp.Entity, expr.Vec3{X: a.from.X + (a.to.X-a.from.X)*k, Y: a.from.Y + (a.to.Y-a.from.Y)*k, Z: a.from.Z + (a.to.Z-a.from.Z)*k})
}
