// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The flow trackers of the PvE missions, which the client builds as plain states (roles table: kind engine, no client
// code) and the server's engine filled:
// - STUStatescriptStateTrackAtoB {m_startPos, m_endPos; m_out_flowValue, m_out_normalizedProgress}: how far the players have still to go
// from A to B. Storm Rising's encounter 0x1B31 starts waves on it (n20: #19018 < 22 m to the point tagged 0x6FC, n90: #19233 <
// 40 m to 0x726), so the value is the distance left to B.
// - STUStatescriptStateTrackFlowProgress {m_fromPositions, m_flowGoalPoint; m_out_flowValue, m_out_position, m_out_flowDirection,
// m_out_tacticalVolumeId}: the same from the players to the goal the running task names (0x197B n66 from #8892 to #7595 into
// #8742; the task 0xFE9 n2 ends when #8742 < #11163, and shows its progress from it, n9). The volume output (#8740 in 0x0D28
// n109, 0x100B n87, 0x197B n66) is the map's tactical volume of m_out_position by the client's lookup (TacticalWorld); which
// place's volume it names is INFERRED, as the rest of the tracker.
//
// INFERRED (the distances): the flow's distance is read as a straight one, the players' progress from A to B as their
// projection on the segment (the one furthest along counts), the distance to a goal as the nearest player's. The engine's
// own flow field (its navigation) is not read.
const (
	trackAtoBClass         = "STUStatescriptStateTrackAtoB"
	trackFlowProgressClass = "STUStatescriptStateTrackFlowProgress"
)

// TrackAtoBClass is the A-to-B tracker's class, for a world that measures the flow itself (FlowWorld).
const TrackAtoBClass = trackAtoBClass

// FlowWorld is a world that takes the flow trackers over: told that one is on or off, it answers whether it measures the flow
// itself. A tracker the world takes writes nothing of its own. Two restorations of the missions measure the flow (the join's
// record: this file's straight distances, and the match's nearest player to B for a mission whose spawning it runs with its
// arrivals); the world says which one plays.
type FlowWorld interface {
	TracksFlow(s *runtime.State, on bool) bool
}

// flowTracker is one of the two trackers: while on, it writes its outputs each tick, unless the world took it (FlowWorld).
type flowTracker struct {
	runtime.Base
	taken bool
}

func (f *flowTracker) OnBegin() {
	if w, ok := f.Inst.Comp.World.(FlowWorld); ok {
		f.taken = w.TracksFlow(f.State, true)
	}
	if f.taken {
		return
	}
	f.Ticks()
	f.Tick()
}

func (f *flowTracker) OnEnd(bool) {
	if f.taken {
		f.Inst.Comp.World.(FlowWorld).TracksFlow(f.State, false)
		f.taken = false
	}
}

func (f *flowTracker) Tick() {
	if f.taken {
		return
	}
	switch f.Node.Class {
	case trackAtoBClass:
		f.trackAtoB()
	case trackFlowProgressClass:
		f.trackGoal()
	}
}

// trackAtoB writes the distance the players furthest along from A to B have still to go, and their progress (0 at A, 1 at B).
func (f *flowTracker) trackAtoB() {
	a, okA := f.place(f.Evaluate(f.Field("m_startPos"), true))
	b, okB := f.place(f.Evaluate(f.Field("m_endPos"), true))
	if !okA || !okB {
		return
	}
	ab := [3]float64{b.X - a.X, b.Y - a.Y, b.Z - a.Z}
	length := math.Sqrt(ab[0]*ab[0] + ab[1]*ab[1] + ab[2]*ab[2])
	if length == 0 {
		return
	}
	along, seen := 0.0, false
	for _, p := range f.players() {
		t := ((p.X-a.X)*ab[0] + (p.Y-a.Y)*ab[1] + (p.Z-a.Z)*ab[2]) / length
		if !seen || t > along {
			along, seen = t, true
		}
	}
	if !seen {
		return
	}
	along = min(max(along, 0), length)
	f.out("m_out_flowValue", expr.F32(length-along))
	f.out("m_out_normalizedProgress", expr.F32(along/length))
}

// trackGoal writes the nearest player's distance to the goal, its place and the direction to the goal from it.
func (f *flowTracker) trackGoal() {
	goal, ok := f.place(f.Evaluate(f.Field("m_flowGoalPoint"), true))
	if !ok {
		return
	}
	best, nearest := math.Inf(1), expr.Vec3{}
	for _, p := range f.positions(f.Evaluate(f.Field("m_fromPositions"), true)) {
		if d := distance(p, goal); d < best {
			best, nearest = d, p
		}
	}
	if math.IsInf(best, 1) {
		return
	}
	f.out("m_out_flowValue", expr.F32(best))
	f.out("m_out_position", nearest)
	if w, ok := f.Inst.Comp.World.(TacticalWorld); ok {
		if id, in := w.TacticalVolumeID(nearest); in {
			f.out("m_out_tacticalVolumeId", id)
		}
	}
	if best > 0 {
		f.out("m_out_flowDirection", expr.Vec3{X: (goal.X - nearest.X) / best, Y: (goal.Y - nearest.Y) / best, Z: (goal.Z - nearest.Z) / best})
	}
}

// players are the places of the players' bodies, as the world knows them (PlayerBodiesWorld); none in a world that does not.
func (f *flowTracker) players() []expr.Vec3 {
	w, ok := f.Inst.Comp.World.(PlayerBodiesWorld)
	if !ok {
		return nil
	}
	var out []expr.Vec3
	for _, body := range w.PlayerBodies() {
		out = append(out, f.positions(expr.Entity{ID: body})...)
	}
	return out
}

// TacticalWorld is a world that looks a place's tactical volume up on the map's navigation (nav.Grid.TacticalVolumeAt): its id,
// false for a place in none or a map with none.
type TacticalWorld interface {
	TacticalVolumeID(at expr.Vec3) (int, bool)
}

// PlayerBodiesWorld is a world that knows its players' bodies.
type PlayerBodiesWorld interface {
	PlayerBodies() []uint32
}

// place is where a value stands: a position, an entity's place, or the first entity of a list.
func (f *flowTracker) place(v expr.Value) (expr.Vec3, bool) {
	all := f.positions(v)
	if len(all) == 0 {
		return expr.Vec3{}, false
	}
	return all[0], true
}

// positions are the places of a value's positions and valid entities.
func (f *flowTracker) positions(v expr.Value) []expr.Vec3 {
	switch x := v.(type) {
	case expr.Vec3:
		return []expr.Vec3{x}
	case expr.Array:
		var out []expr.Vec3
		for _, item := range x {
			out = append(out, f.positions(item)...)
		}
		return out
	}
	e := expr.ToEntity(v)
	if !expr.ValidEntity(e) {
		return nil
	}
	if w, ok := f.Inst.Comp.World.(PointWorld); ok { // a body's place, which the world's Position does not know
		if at, ok := w.PlaceOf(e); ok {
			return []expr.Vec3{at}
		}
		return nil
	}
	if f.Inst.Comp.World.EntityValid(e) {
		return []expr.Vec3{f.Inst.Comp.World.Position(e)}
	}
	return nil
}

// out writes an output variable when its value changed.
func (f *flowTracker) out(field string, value expr.Value) {
	ref, ok := expr.Lvalue(f.Field(field))
	if !ok {
		return
	}
	if v := f.Inst.FindVar(ref.Scope, ref.ID, false); v != nil && expr.Equal(v.Value(), value) {
		return
	}
	f.Inst.Write(ref, true, value)
}

func distance(a, b expr.Vec3) float64 {
	return math.Sqrt((a.X-b.X)*(a.X-b.X) + (a.Y-b.Y)*(a.Y-b.Y) + (a.Z-b.Z)*(a.Z-b.Z))
}

func registerFlowTrackers(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &flowTracker{Base: runtime.Base{State: s}} }, trackAtoBClass, trackFlowProgressClass)
}
