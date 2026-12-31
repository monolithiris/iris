// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "math"

// leapCase is Winston's leap (graph 0x10A) as the server's statescript hands it to the mover, with the node settings of the graph
// data (OW_SERVER_WT gdump 10A --node 10,12,83,84,85,86,87):
// - n85 sets var 681 = ClampedDirection(aim) * 30 * ruleset(#10606e); n10 (ActionMovementMod STUStatescriptActionMovementMod) then hangs, for one
// frame, a cap of kind 2 (vertical) set to 0 (STUStatescriptActionMovementModOp_Set_Float, value int 0) and a velocity add of kind 1 (STUStatescriptActionMovementModOp_Add_Vec, value var
// 681), which nodes.movementEntries remaps against the velocity v of the moment to an all-lanes add of f32(v + d) - v;
// - n12 (MovementMod STUStatescriptStateMovementMod, state 2) begins with it: gravity (11) x1.5, air deceleration (7) x0.5, collision (22) set 0,
// ground deceleration (4) set 0, jump intent (20) set 0 at priority 99;
// - n83 (Wait, state 30, timeout var 8612 = 0.2 from n87) holds n84 (MovementMod, state 31): land limit (36) set -99999 at
// priority 1; at its end n86 (ActionMovementMod) hangs a vertical cap clamp (STUStatescriptActionMovementModOp_Clamp_Float) between -100 (m_minVal) and
// y(var 681) (m_maxVal).
//
// Test inputs, not graph data: the aim (ClampedDirection's result, the expr package's evaluator, here the facing pitched up),
// the ruleset scale 1 (the default ruleset's 100%), the frame the wait ends (the first script frame at least 0.2 s after its
// begin: HYPOTHESIS on the Wait's rounding) and the end of n12 at the first landing (its transitions read script vars:
// HYPOTHESIS). Entries and mods start at the script's frame + 1 as match hangPushes and TrackMods put them.
type leapCase struct {
	at, waitEnd int
	dir         [3]float64
	n12, n84    []*Mod
	n12Ended    bool
}

const (
	leapSpeed      = 30.0 // n85: the direction times 30.0
	leapRuleset    = 1.0  // ruleset(#10606e) at the default ruleset (test input)
	leapWait       = 0.2  // n87: var 8612, n83's timeout
	leapClampLow   = -100 // n86 m_minVal
	leapLandLimit  = -99999.0
	leapJumpPrio   = 99.0
	leapLandPrio   = 1.0
	leapInstance   = 1
	leapActionNode = 10
	leapEndNode    = 86
)

func newLeapCase(at int, pitch float64) *leapCase {
	l := &leapCase{at: at}
	if at <= 0 {
		return l
	}
	// The Wait begins at the script frame at-1 and finishes at the first script frame whose time since is at least its timeout;
	// n84 goes off and n86 acts the frame after.
	l.waitEnd = at + int(math.Ceil(leapWait/0.016-1e-9))
	a, p := 16384*turn, pitch*math.Pi/180
	l.dir = [3]float64{f32(math.Cos(p) * math.Sin(a)), f32(math.Sin(p)), f32(math.Cos(p) * math.Cos(a))}
	mod := func(node, slot, index, op int, value, priority float64) *Mod {
		return &Mod{Index: index, Op: op, Value: value, Start: at, Priority: priority, Key: ModKey{leapInstance, node, slot}}
	}
	l.n12 = []*Mod{
		mod(12, 0, modGravity, OpMultiply, 1.5, 0),
		mod(12, 1, modDecelAir, OpMultiply, 0.5, 0),
		mod(12, 2, modCollision, OpSet, 0, 0),
		mod(12, 3, modDecelGround, OpSet, 0, 0),
		mod(12, 4, JumpIntent, OpSet, 0, leapJumpPrio),
	}
	l.n84 = []*Mod{mod(84, 0, landLimitMod, OpSet, leapLandLimit, leapLandPrio)}
	for _, md := range l.n84 {
		md.End, md.HasEnd = l.waitEnd, true
	}
	return l
}

// vector is var 681: the direction times the leap speed and the ruleset scale, float32 lanes as configVector reads them.
func (l *leapCase) vector() [3]float64 {
	return [3]float64{f32(l.dir[0] * leapSpeed * leapRuleset), f32(l.dir[1] * leapSpeed * leapRuleset), f32(l.dir[2] * leapSpeed * leapRuleset)}
}

func (l *leapCase) hang(m *Mover, sc *heldScenario, frame int, entries []VelocityEntry) {
	for i := range entries {
		entries[i].Start, entries[i].End = frame, frame+1
		if !m.HangVelocity(entries[i]) {
			panic("leap entry too late")
		}
	}
	sc.Hangs = append(sc.Hangs, heldHang{Frame: frame, Entries: entries})
}

// before runs before the mover's step of command frame frame.
func (l *leapCase) before(m *Mover, sc *heldScenario, frame int) {
	switch frame {
	case l.at:
		v, d := m.Velocity, l.vector()
		var delta [3]float64
		for k := range delta {
			delta[k] = f32(f32(v[k]+d[k]) - v[k])
		}
		l.hang(m, sc, frame, []VelocityEntry{
			{Cap: CapVertical, Op: OpSet, Value: 0, ID: [4]int{leapInstance, leapActionNode, frame, 0}},
			{Kind: KindAll, Op: OpAdd, Vec: delta, ID: [4]int{leapInstance, leapActionNode, frame, 1}},
		})
		for _, md := range append(append([]*Mod{}, l.n12...), l.n84...) {
			m.mods[md.Key] = md
		}
	case l.waitEnd:
		l.hang(m, sc, frame, []VelocityEntry{
			{Cap: CapVertical, Op: OpClamp, Value: leapClampLow, Value2: l.vector()[1], ID: [4]int{leapInstance, leapEndNode, frame, 0}},
		})
	}
}

// after runs after the step: n12 goes off with the first landing.
func (l *leapCase) after(m *Mover, frame int) {
	if frame > l.at && m.landed && !l.n12Ended {
		l.n12Ended = true
		for _, md := range l.n12 {
			md.End, md.HasEnd = frame+1, true
		}
	}
}

func (l *leapCase) mods() []heldMod {
	var out []heldMod
	for _, md := range append(append([]*Mod{}, l.n12...), l.n84...) {
		out = append(out, heldMod{Index: md.Index, Op: md.Op, Value: md.Value, Start: md.Start, End: md.End, HasEnd: md.HasEnd,
			Priority: md.Priority, Key: [3]int{md.Key[0], md.Key[1], md.Key[2]}})
	}
	return out
}

// heldHang is the velocity entries hung on the mover before the step of command frame Frame (HangVelocity).
type heldHang struct {
	Frame   int             `json:"frame"`
	Entries []VelocityEntry `json:"entries"`
}
