// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// probeWorld is a map of a floor whose height is 0 for x under 0.5 and 0.5 past it, a wall at x = 2 and another at x = -1, both
// 1.2 m high; its casts meet whichever comes first along the ray.
type probeWorld struct {
	runtime.BaseWorld
	casts   int
	filters map[uint64]int
}

func (w *probeWorld) Cast(o, d expr.Vec3, length float64, filter uint64) (expr.Vec3, expr.Vec3, bool) {
	w.casts++
	if w.filters == nil {
		w.filters = map[uint64]int{}
	}
	w.filters[filter]++
	best := math.Inf(1)
	if d.Y != 0 {
		floor := 0.0
		if o.X > 0.5 {
			floor = 0.5
		}
		if t := (floor - o.Y) / d.Y; t >= 0 && t <= length {
			best = t
		}
	}
	for _, x := range []float64{2, -1} {
		if d.X == 0 {
			continue
		}
		if t := (x - o.X) / d.X; t >= 0 && t <= length && t < best && o.Y+d.Y*t <= 1.2 {
			best = t
		}
	}
	if math.IsInf(best, 1) {
		return expr.Vec3{}, expr.Vec3{}, false
	}
	return expr.Vec3{X: o.X + d.X*best, Y: o.Y + d.Y*best, Z: o.Z + d.Z*best}, expr.Vec3{Y: 1}, true
}

func vec3Cfg(x, y, z float64) string {
	return fmt.Sprintf(`{"$": "STUConfigVarVec3", "m_value": {"$": "teVec3", "X": %v, "Y": %v, "Z": %v}}`, x, y, z)
}

type blockedCapsuleWorld struct {
	runtime.BaseWorld
	blocked bool
}

func (w *blockedCapsuleWorld) Overlap(q nodes.CapsuleQuery, _ bool) (bool, bool, expr.Vec3, bool) {
	return w.blocked, false, q.At, true
}

func (*blockedCapsuleWorld) PushOut(q nodes.CapsuleQuery) (expr.Vec3, bool) { return q.At, false }

func TestPositionProbeKeepsTheLastValidPointUntilRestart(t *testing.T) {
	t.Parallel()
	world := &blockedCapsuleWorld{}
	c, inst := rigOn(t, world, []int{0}, node(0, 0, stuname.STUStatescriptStateTrackLastValidatedPosition,
		`, "m_trackPosition": `+vec3Cfg(4, 2, 6)+`, "m_out_lastValidPosition": `+dynamicVar(10)+
			`, "m_out_haveValidPosition": `+dynamicVar(11)))
	probe := inst.State(0)
	probe.Begin(0)
	world.blocked = true
	c.RunFrame(1, nil)
	if got := varOf(inst, 10); got != (expr.Vec3{X: 4, Y: 2, Z: 6}) {
		t.Errorf("blocked probe reports position %v, want its last valid point", got)
	}
	if got := varOf(inst, 11); got != true {
		t.Errorf("blocked probe reports validity %v after a valid sample, want true", got)
	}
	probe.End(false)
	probe.Begin(0)
	if got := varOf(inst, 11); got != false {
		t.Errorf("restarted probe reports validity %v before a valid sample, want false", got)
	}
}

// The wall sweep's outputs are linked to the state and cast when read: four rays a side from 0.5 m up to the top of the stack
// (max(L, F + e) = 2.5) along +x and -x, the shortest and the longest clear distance each side, cast once a frame.
func TestTheWallSweepGivesTheClearDistanceEachSide(t *testing.T) {
	t.Parallel()
	w := &probeWorld{}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateValidateWidth, `, "m_position": `+vec3Cfg(0, 0, 0)+`, "m_direction": `+
		vec3Cfg(1, 0, 0)+`, "m_numberOfRaycasts": `+intVar(4)+`, "m_minHeight": `+floatVar(0.5)+`, "m_maxHeight": `+floatVar(3.5)+
		`, "m_maxWidthToCheck": `+floatVar(2.5)+`, "m_out_minimumWidthForward": `+dynamicVar(10)+`, "m_out_maximumWidthForward": `+dynamicVar(11)+
		`, "m_out_minimumWidthBackward": `+dynamicVar(12)+`, "m_out_maximumWidthBackward": `+dynamicVar(13)))
	inst.State(0).Begin(0)
	want := []float64{2, 2.5, 1, 2.5}
	for i, id := range []int{10, 11, 12, 13} {
		if got := expr.Float(varOf(inst, id)); got != want[i] {
			t.Fatalf("output %d (variable %d) is %v, want %v", i, id, got, want[i])
		}
	}
	if w.casts != 8 {
		t.Fatalf("the outputs read four times in a frame cast %d rays, want 8 (one sweep)", w.casts)
	}
	inst.State(0).End(true)
	if got := varOf(inst, 11); got != nil {
		t.Fatalf("the sweep's output after its end is %v, want the variable let go", got)
	}
}

// The ground probe casts up from m_minHeight under its five points to m_maxHeight over them and gives the lowest and the highest
// of m_maxHeight times the share of the way the floor met each cast at: 0.5 at the point, -x, +z and -z, 0.75 at +x.
func TestTheGroundProbeGivesTheLowestAndHighestOfItsFiveCasts(t *testing.T) {
	t.Parallel()
	_, inst := rigOn(t, &probeWorld{}, []int{0}, node(0, 0, stuname.STUStatescriptStateValidateColumnHeight, `, "m_position": `+vec3Cfg(0, 0, 0)+
		`, "m_width": `+floatVar(2)+`, "m_minHeight": `+floatVar(-1)+`, "m_maxHeight": `+floatVar(1)+
		`, "m_out_minimumHeight": `+dynamicVar(20)+`, "m_out_maximumHeight": `+dynamicVar(21)))
	inst.State(0).Begin(0)
	if lowest, highest := expr.Float(varOf(inst, 20)), expr.Float(varOf(inst, 21)); lowest != 0.5 || highest != 0.75 {
		t.Fatalf("the probe gave (%v, %v), want (0.5, 0.75)", lowest, highest)
	}
}

// The ground probe casts under the filter asset its m_castFilter names (the client puts the node's filter in its query at
// ), as the wall probes' 0x0690000000000107 of graph 0x622.
func TestTheGroundProbeCastsUnderItsNodesFilterAsset(t *testing.T) {
	t.Parallel()
	w := &probeWorld{}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateValidateColumnHeight, `, "m_position": `+vec3Cfg(0, 0, 0)+
		`, "m_width": `+floatVar(2)+`, "m_minHeight": `+floatVar(-1)+`, "m_maxHeight": `+floatVar(1)+
		`, "m_castFilter": {"$": "STUConfigVarFilter", "m_rayCastType": {"$": "STUConfigVarRayCastType", "m_rayCastType": "0x0690000000000107"}}`+
		`, "m_out_minimumHeight": `+dynamicVar(20)+`, "m_out_maximumHeight": `+dynamicVar(21)))
	inst.State(0).Begin(0)
	_ = varOf(inst, 20)
	if w.filters[guidname.FilterWallProbe] != 5 || len(w.filters) != 1 {
		t.Fatalf("the probe's casts named the filters %v, want 0x0690000000000107 five times", w.filters)
	}
}

// wallWorld runs the wall test's trial as its mover would: it answers the progress it is set to, and keeps the query.
type wallWorld struct {
	runtime.BaseWorld
	progress float64
	q        nodes.WallQuery
}

func (w *wallWorld) WallProgress(q nodes.WallQuery) (float64, bool) {
	w.q = q
	return w.progress, true
}

// The wall test writes asin(progress) < m_angleToleranceInDegrees degrees into m_out_Slammed every tick, with the client's 4 steps when
// the node gives none, and false at its enter.
func TestTheWallTestIsBlockedWhenTheTrialGetsLessThanTheSineOfItsAngle(t *testing.T) {
	t.Parallel()
	w := &wallWorld{progress: 1}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateTrackSlamming, `, "m_traceDist": `+floatVar(2)+`, "m_angleToleranceInDegrees": `+intVar(45)+
		`, "m_out_Slammed": `+dynamicVar(30)))
	inst.State(0).Begin(0)
	if expr.Truthy(varOf(inst, 30)) {
		t.Fatal("the wall test is blocked at its enter")
	}
	w.progress = 0.6 // asin 0.6 = 36.9 degrees, under 45
	inst.Comp.RunFrame(1, nil)
	if !expr.Truthy(varOf(inst, 30)) {
		t.Fatal("a trial that got 0.6 of the way is not blocked at 45 degrees")
	}
	if w.q.Reach != 2 || w.q.Steps != 4 || w.q.Slide || w.q.HasDirection {
		t.Fatalf("the trial asked %+v, want reach 2, the default 4 steps, no slide and the body's facing", w.q)
	}
	w.progress = 0.8 // 53.1 degrees
	inst.Comp.RunFrame(2, nil)
	if expr.Truthy(varOf(inst, 30)) {
		t.Fatal("a trial that got 0.8 of the way is blocked at 45 degrees")
	}
}
