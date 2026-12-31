// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The wall sweep (STUStatescriptStateValidateWidth) and the ground probe (STUStatescriptStateValidateColumnHeight), after commit c6a7e5c6
// (nodes/probes.go), read again in the 1.74 client and fitted to linked outputs. Both are states whose begin links
// their output variables to the state (through: the sweep's four, slots 0..3; the probe's two,
// slots 0 and 1) and whose output getter runs the casts again the first time it is read in a frame
// , so a graph reads what the casts
// find now. Their casts are rays of the map (World.Cast) from the node's m_position (the vector evaluator with the
// default (0,0,0)).
//
// The client casts under the node's m_castFilter (+0x118 / +0x110, put in the query; in the one graph that
// has these states, 0x622, the filter's masks are all 0 and it names the filter asset 0x0690000000000107, whose category is
// 0x1F9F) and leaves the state's own entity out: World.Cast takes the asset and casts in its
// category. HYPOTHESIS (gap-probe-filter): World.Cast meets no entity, and the asset's entity stage lets none through that
// matters for these casts. Refuted by a recorded wall placement next to a body or a map object the filter lets through.

// sweepOutputs are the wall sweep's outputs in slot order: the shortest and the longest clear distance along m_direction, the
// shortest and the longest against it (the begin links +0x130, +0x138, +0x140 and +0x148 to slots 0..3; the getter answers
// +0x1C0, +0x1C4, +0x1C8 and +0x1CC).
var sweepOutputs = [4]string{stuname.M_out_minimumWidthForward, stuname.M_out_maximumWidthForward, stuname.M_out_minimumWidthBackward, stuname.M_out_maximumWidthBackward}

// probeRun is the probes' STUStatescriptInputPlugExecute input plug (sweep +0x120, probe +0x118) and probeDone their output plug (sweep +0x128, probe
// +0x120). The wall ability's graph (0x622) links its aim's found plug into the sweep's probeRun, the sweep's probeDone into the
// first probe's probeRun, each probe's probeDone into the next one's, and the last one's into the actions that stand the wall
// (n74 n50, the stack that runs the creates). The client's classes leave the plug to the base (vt+0x198 is, which
// returns 0, so asks for a begin) and no client code of the two classes reads the output plug (begins /
// , ticks /, getters, casts /, ends /): the client never runs
// the chain, the server does. HYPOTHESIS (gap-probe-run): an active probe takes probeRun as PickEntity takes its plug: it casts
// now and fires probeDone; an inactive one is begun as the base does. Refuted by a recorded wall whose pieces stand on heights
// the casts at the confirm do not give, or a wall that stands without the confirm.
const (
	probeRun  = stuname.M_executeOnServer
	probeDone = stuname.M_onServerExecutionComplete
)

// run takes probeRun: an active state casts now (cast runs the casts and keeps them for this frame), keeps what they found as
// its outputs' base values and follows probeDone.
//
// Why the casts are kept (derived from the client and the graph, mw7): the client's values exist only through the links -- the
// getters answer the per-frame cache +0x1C0 and the ends drop
// the links through without copying a value; the var getter answers the base +0x50 once no link is left
// . In 0x622 the casts' only readers that are not client-only are the gates n67..n70 of the side pieces, run by
// n11's subgraph after probeDone -> n74..n75 -> n50 has put n50 over n10 on var 33 (priority ..03 over ..01), and n10's top
// subgraph [n103] holds every probe (n103 top list s15..s20), so in stock too the links are gone when the gates read
// 1164/1168/6320..6323. The client never fires probeDone (no read
// of +0x120 / +0x128 in any of the classes' slots or casts /), so this path is the server's own: it is the
// only point where the found values can outlive the links, and the gates need them there. HYPOTHESIS (gap-probe-keep):
// refuted by a recorded wall on flat open ground that stands only its centre piece.
func (l *linkedOutputs) run(inputPath string, cast func(), names []string) bool {
	if inputPath != probeRun || !l.Active {
		return l.Base.PlugEnter(inputPath)
	}
	l.cast, l.frame = true, l.Inst.Comp.Frame
	cast()
	for slot, name := range names {
		if target, ok := expr.Lvalue(l.Field(name)); ok {
			l.Inst.FindVar(target.Scope, target.ID, true).SetBase(l.State.H.Output(slot))
		}
	}
	l.Inst.Follow(l.Node, probeDone, l.State)
	return true
}

// probeOutputs are the ground probe's outputs in slot order: the lowest and the highest of its casts (+0x128 and +0x130).
var probeOutputs = [2]string{stuname.M_out_minimumHeight, stuname.M_out_maximumHeight}

// linkedOutputs is what the two states share: their links and the frame they last cast in.
type linkedOutputs struct {
	runtime.Base
	linked []*runtime.Var
	frame  int
	cast   bool
}

// link links the named outputs to their slots and forgets the last casts.
func (l *linkedOutputs) link(names []string) {
	l.unlink()
	l.cast = false
	for slot, name := range names {
		if target, ok := expr.Lvalue(l.Field(name)); ok {
			l.linked = append(l.linked, l.Link(target, slot, 0, true, false))
		}
	}
}

func (l *linkedOutputs) unlink() {
	for _, v := range l.linked {
		l.Unlink(v, false)
	}
	l.linked = l.linked[:0]
}

// due reports whether the casts are to run again: not yet in this frame.
func (l *linkedOutputs) due() bool {
	if l.cast && l.frame == l.Inst.Comp.Frame {
		return false
	}
	l.cast, l.frame = true, l.Inst.Comp.Frame
	return true
}

// vectorOf is a vector field evaluated, the client's default when the node leaves it out or it is no vector.
func (l *linkedOutputs) vectorOf(field string, otherwise expr.Vec3) expr.Vec3 {
	if cfg := l.Field(field); cfg != nil {
		if v, ok := l.Evaluate(cfg, false).(expr.Vec3); ok {
			return v
		}
	}
	return otherwise
}

// floatOf is a float field evaluated as float32, 0 when the node leaves it out.
func (l *linkedOutputs) floatOf(field string) float64 {
	if cfg := l.Field(field); cfg != nil {
		return expr.F32(expr.Float(l.Evaluate(cfg, false)))
	}
	return 0
}

// fraction is how far along the ray from one point to another the map is met: the share of the way, false when nothing is.
func (l *linkedOutputs) fraction(from, to expr.Vec3) (float64, bool) {
	dx, dy, dz := to.X-from.X, to.Y-from.Y, to.Z-from.Z
	length := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if !(length > 0) {
		return 0, false
	}
	way := expr.Vec3{X: dx / length, Y: dy / length, Z: dz / length}
	point, _, hit := l.Inst.Comp.World.Cast(from, way, length, filterAsset(l.Field("m_castFilter")))
	if !hit {
		return 0, false
	}
	px, py, pz := point.X-from.X, point.Y-from.Y, point.Z-from.Z
	return math.Min(math.Sqrt(px*px+py*py+pz*pz)/length, 1), true
}

// wallSweep is STUStatescriptStateValidateWidth: it casts m_numberOfRaycasts rays
// from points stacked over m_position, once along
// m_direction (default (1,0,0)) and once against it, each of length L = max(m_maxWidthToCheck,
// e), from the heights F + (i / n)(T - F), i = 0..n-1, F = max(m_minHeight, e), T = max(L, F + e), e = nodes.probe.epsilon
// . m_maxHeight (+0x100) is evaluated and not used. A ray that meets something gives L times
// the share of the way it met it at, one that meets nothing L. Each side's outputs start at (L, 0) and
// keep the shortest and the longest, the longest at least the shortest
// . The graph of a wall ability (0x622) compares the two longest with 1.5 and 0.5 times the entity's scale.
type wallSweep struct {
	linkedOutputs
	out [4]float64
}

func (w *wallSweep) OnBegin() {
	w.out = [4]float64{}
	w.link(sweepOutputs[:])
}

func (w *wallSweep) OnEnd(finished bool) { w.unlink() }

func (w *wallSweep) PlugEnter(inputPath string) bool {
	return w.run(inputPath, w.sweep, sweepOutputs[:])
}

func (w *wallSweep) Output(slot int) expr.Value {
	if w.due() {
		w.sweep()
	}
	if slot < 0 || slot >= len(w.out) {
		return nil
	}
	return w.out[slot]
}

func (w *wallSweep) sweep() {
	e := w.Inst.Comp.Names().Probes().Epsilon
	centre := w.vectorOf("m_position", expr.Vec3{})
	direction := w.vectorOf("m_direction", expr.Vec3{X: 1})
	count := int(expr.F32(expr.Float(w.EvalField(stuname.M_numberOfRaycasts, false))))
	floor := expr.F32(math.Max(w.floatOf(stuname.M_minHeight_FE7D7AE1), e))
	length := expr.F32(math.Max(w.floatOf(stuname.M_maxWidthToCheck), e))
	top := math.Max(length, expr.F32(floor+e))
	step, span := 0.0, expr.F32(top-floor)
	if count > 0 {
		step = expr.F32(1 / float64(count))
	}
	w.out = [4]float64{length, 0, length, 0}
	for side := 0; side < 2; side++ {
		d := direction
		if side == 1 {
			d = expr.Vec3{X: -d.X, Y: -d.Y, Z: -d.Z}
		}
		for i := 0; i < count; i++ {
			height := expr.F32(expr.F32(expr.F32(float64(i)*step)*span) + floor)
			start := expr.Vec3{X: centre.X, Y: expr.F32(centre.Y + height), Z: centre.Z}
			end := expr.Vec3{X: expr.F32(start.X + expr.F32(d.X*length)), Y: expr.F32(start.Y + expr.F32(d.Y*length)),
				Z: expr.F32(start.Z + expr.F32(d.Z*length))}
			got := length
			if f, hit := w.fraction(start, end); hit {
				got = expr.F32(length * expr.F32(f))
			}
			w.out[2*side] = math.Min(w.out[2*side], got)
			w.out[2*side+1] = math.Max(w.out[2*side+1], got)
		}
	}
	w.out[1] = math.Max(w.out[1], w.out[0])
	w.out[3] = math.Max(w.out[3], w.out[2])
}

// probeOffsets are the ground probe's five cast points round m_position, in units of half m_width (: the
// point, +x, -x, +z, -z).
var probeOffsets = [5][3]float64{{0, 0, 0}, {1, 0, 0}, {-1, 0, 0}, {0, 0, 1}, {0, 0, -1}}

// groundProbe is STUStatescriptStateValidateColumnHeight: five vertical casts, at m_position and
// at m_width / nodes.probe.half from it along x and z, each from m_minHeight over the point to m_maxHeight over it (
// ). A cast that meets something gives m_maxHeight times the share of the way it met it at, one that meets nothing
// m_maxHeight. The outputs start at (m_maxHeight, m_minHeight) and keep the lowest and the highest
// , the highest at least the lowest. m_direction is not read. The wall ability's
// graph (0x622) runs five in a row on m_onServerExecutionComplete and reads the highest to stand each piece of the wall.
type groundProbe struct {
	linkedOutputs
	out [2]float64
}

func (g *groundProbe) OnBegin() {
	g.out = [2]float64{}
	g.link(probeOutputs[:])
}

func (g *groundProbe) OnEnd(finished bool) { g.unlink() }

func (g *groundProbe) PlugEnter(inputPath string) bool {
	return g.run(inputPath, g.probe, probeOutputs[:])
}

func (g *groundProbe) Output(slot int) expr.Value {
	if g.due() {
		g.probe()
	}
	if slot < 0 || slot >= len(g.out) {
		return nil
	}
	return g.out[slot]
}

func (g *groundProbe) probe() {
	half := g.Inst.Comp.Names().Probes().Half
	centre := g.vectorOf("m_position", expr.Vec3{})
	width := g.floatOf("m_width")
	from, to := g.floatOf(stuname.M_minHeight_FE7D7AE1), g.floatOf(stuname.M_maxHeight_AB733228)
	rise := expr.F32(to - from)
	g.out = [2]float64{to, from}
	for _, offset := range probeOffsets {
		start := expr.Vec3{
			X: expr.F32(centre.X + expr.F32(expr.F32(width*offset[0])/half)), Y: expr.F32(centre.Y + from),
			Z: expr.F32(centre.Z + expr.F32(expr.F32(width*offset[2])/half)),
		}
		end := expr.Vec3{X: start.X, Y: expr.F32(start.Y + rise), Z: start.Z}
		got := to
		if f, hit := g.fraction(start, end); hit {
			got = expr.F32(expr.F32(f) * to)
		}
		g.out[0], g.out[1] = math.Min(g.out[0], got), math.Max(g.out[1], got)
	}
	g.out[1] = math.Max(g.out[1], g.out[0])
}

func registerProbes(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks {
		return &wallSweep{linkedOutputs: linkedOutputs{Base: runtime.Base{State: s}}}
	}, stuname.STUStatescriptStateValidateWidth)
	r.State(func(s *runtime.State) runtime.Hooks {
		return &groundProbe{linkedOutputs: linkedOutputs{Base: runtime.Base{State: s}}}
	}, stuname.STUStatescriptStateValidateColumnHeight)
}
