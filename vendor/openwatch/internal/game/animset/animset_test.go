// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package animset

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu/stuname"
)

// A kind-8 condition (STUAnimGameData_Condition_AnimAliasCompare) asks whether an alias parameter holds an alias: the server knows no
// parameter that holds one (aliasAt), so "holds some alias" (alias 0, negated) is false and a branch falls through to its
// nil condition, as Reinhardt's set 0x44 item 0 does down to its category tree; kind 13 asks whether the set answers an alias.
func TestAKindEightBranchFallsThroughToTheCategoryTree(t *testing.T) {
	t.Parallel()
	const hold, rest, under = guidname.ClipBarrierHold, guidname.ClipBarrierRest, guidname.AnimCategoryHold
	holdsAlias := &Condition{Kind: ConditionAlias, Slot: 1, Outside: true}
	tree := &Tree{ParamSlots: []int{0}, Nodes: []Node{
		{Branch: &Branch{Children: []int{1, 2}, Conditions: []*Condition{holdsAlias, nil}}},
		{},
		{Tree: &Tree{Alias: 0x0C80000080044099, ParamSlots: []int{0}, Nodes: []Node{
			{Selector: &Selector{Slot: 1, Children: []int{1, 2}, Categories: []uint32{0xCA, 0}}},
			{Clip: hold}, {Clip: rest}}}},
	}}
	s := &Set{Aliases: []uint64{guidname.AnimMei636}, Items: []*Tree{tree}, Params: []uint32{0x800000B5}}
	if got, ok := s.ClipAt(guidname.AnimMei636, under, nil); !ok || got != hold {
		t.Errorf("under 0x...CA the base tree plays %X (%v), want the hold %X", got, ok, uint64(hold))
	}
	if got, ok := s.ClipAt(guidname.AnimMei636, 0, nil); !ok || got != rest {
		t.Errorf("under no category the base tree plays %X (%v), want %X", got, ok, uint64(rest))
	}
	answers := &Condition{Kind: ConditionAnswers, Value: 0x0C80000080044099}
	if h, known := answers.holds(s, tree, 0, nil, 0); !h || !known {
		t.Errorf("the set answers its inner tree's alias: %v %v", h, known)
	}
	if h, _ := (&Condition{Kind: ConditionAnswers, Value: 0x0C80000000000777}).holds(s, tree, 0, nil, 0); h {
		t.Error("the set answers an alias it does not hold")
	}
}

// The biped's aim pitch parameter is the state's pitch word over a quarter turn with up positive, held in [-1, 1];
// nothing else follows from the pitch.
func TestAimInputsAnswerThePitchOverAQuarterTurn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		pitch int
		want  float64
	}{{0, 0}, {-8192, 0.5}, {8192, -0.5}, {-16384, 1}, {16384, -1}, {-20000, 1}, {65536 - 8192, 0.5}} {
		if got := AimInputs(c.pitch)(0x80000014); math.Abs(got-c.want) > 1e-5 {
			t.Errorf("pitch %d reads %v, want %v", c.pitch, got, c.want)
		}
		if got := AimInputs(c.pitch)(0x800000B6); got != 0 {
			t.Errorf("pitch %d answers parameter 0xB6 with %v", c.pitch, got)
		}
	}
}

// Catches: the movement parameters read as 0 on a moving body. (+0x40, +0x48), (+0xA4, +0xAC).
func TestMoveInputsFollowTheThrottlesAndTheVelocity(t *testing.T) {
	t.Parallel()
	read := func(in Inputs, param uint32) float64 { return in(param) }
	// facing +z: forward held at half throttle, moving 2 m/s forward: 63/127 + 0.2*(63/127)*2
	half := float64(float32(63) * (1.0 / 127))
	in := MoveInputs(nil, Motion{Velocity: [3]float64{0, 0, 2}, Throttles: [2]int{0, 63}})
	if got, want := read(in, 0x8000008E), half*1.4; math.Abs(got-want) > 1e-5 {
		t.Errorf("0x8E = %v, want %v", got, want)
	}
	if got := read(in, 0x8F); got != 0 {
		t.Errorf("0x8F = %v, want 0", got)
	}
	if got := read(in, 0x236); math.Abs(got-2) > 1e-5 {
		t.Errorf("0x236 = %v, want 2", got)
	}
	// strafing right (-x at yaw 0, the model's left is +x): the same sign as the throttle, held to unit length
	in = MoveInputs(nil, Motion{Velocity: [3]float64{-5.5, 0, 0}, Throttles: [2]int{127, 0}})
	if got := read(in, 0x8F); math.Abs(got-1) > 1e-5 {
		t.Errorf("0x8F = %v, want 1", got)
	}
	if got := read(in, 0x235); math.Abs(got+5.5) > 1e-5 {
		t.Errorf("0x235 = %v, want -5.5", got)
	}
	// a quarter turn: facing +x, moving +x is moving forward
	in = MoveInputs(nil, Motion{Velocity: [3]float64{3, 0, 0}, Yaw: 16384})
	if got := read(in, 0x236); math.Abs(got-3) > 1e-5 {
		t.Errorf("turned 0x236 = %v, want 3", got)
	}
	// no throttle: only the throttle's length scales the velocity's share
	if got := read(in, 0x8E); got != 0 {
		t.Errorf("no throttle 0x8E = %v, want 0", got)
	}
	// the rest goes through
	in = MoveInputs(AimInputs(-8192), Motion{})
	if got := read(in, 0x80000014); math.Abs(got-0.5) > 1e-5 {
		t.Errorf("pitch through = %v", got)
	}
}

// Catches: the turn spring's 0xB5 read as 0 on a body at rest. case 0xB5 with the spring's init: 1.
func TestTheTurnParameterIsOneAtRest(t *testing.T) {
	t.Parallel()
	if got := AimInputs(0)(0x800000B5); got != 1 {
		t.Errorf("0xB5 = %v, want 1", got)
	}
}

// Catches: a walking body posed by the wrong direction clip. The sector node holds the value times 127 in
// [-127, 127], cuts it to a whole number and takes the first child whose range holds it, else its last child; Roadhog's ranges.
func TestASectorPicksTheFirstRangeThatHoldsTheValue(t *testing.T) {
	t.Parallel()
	s := &Sector{Children: []int{1, 2, 3, 4, 5, 6, 7, 8}, Ranges: []int8{-15, 15, 15, 47, 47, 79, 79, 111, -111, -79, -79, -47, -47, -15, -128, -128}}
	for _, c := range []struct {
		value float32
		want  int
	}{{0, 1}, {0.5, 3}, {-0.5, 6}, {15.0 / 127, 1}, {1, 8}, {-1, 8}} {
		if got := s.pick(c.value); got != c.want {
			t.Errorf("value %v: child %d, want %d", c.value, got, c.want)
		}
	}
	if got := (&Sector{}).pick(0); got != -1 {
		t.Errorf("a sector with no children picks %d", got)
	}
}

// Catches: a branch on a parameter against a threshold (kind 5, STUAnimGameData_Condition_DataFlowValueCompare) left unread, which skipped Roadhog's standing layer.
// The table is the client's.
func TestConditionCompareIsTheClientsTable(t *testing.T) {
	t.Parallel()
	set := &Set{Params: []uint32{7}}
	tree := &Tree{ParamSlots: []int{0}}
	for _, c := range []struct {
		compare     int
		param, than float64
		want        bool
	}{
		{0, 1, 1, true}, {0, 2, 1, false},
		{1, 1, 1, false}, {1, 2, 1, true},
		{2, 1, 1, false}, {2, 0, 1, true}, {2, 2, 1, false},
		{3, 1, 1, false}, {3, 2, 1, true},
		{4, 0, 1, true}, {4, 1, 1, true}, {4, 2, 1, false},
		{5, 1, 1, true}, {5, 2, 1, true}, {5, 0, 1, false},
	} {
		cond := &Condition{Kind: ConditionCompare, Slot: 1, Compare: c.compare, Threshold: float32(c.than)}
		in := func(uint32) float64 { return c.param }
		got, known := cond.holds(set, tree, 0, in, 0)
		if !known || got != c.want {
			t.Errorf("compare %d: %v against %v: %v (known %v), want %v", c.compare, c.param, c.than, got, known, c.want)
		}
	}
}

// Catches: a kind 25 expression read wrongly. (leaf 0 and not leaf 1) or leaf 2, as the client's walks it.
func TestConditionExprWalksItsNodes(t *testing.T) {
	t.Parallel()
	constant := func(v bool) *Condition { return &Condition{Kind: ConditionConstant, Constant: v} }
	expr := [][4]int{{1, 0, 2, ^2}, {0, 0, ^0, ^1}} // node 0: or(node 1, leaf 2); node 1: and(leaf 0, leaf 1)
	for _, c := range []struct {
		a, b, or, want bool
	}{
		{true, false, false, true},
		{true, true, false, false},
		{false, false, false, false},
		{false, true, true, true},
	} {
		cond := &Condition{Kind: ConditionExpr, Expr: expr, Leaves: []*Condition{constant(c.a), constant(c.b), constant(c.or)}, LeafNegate: 0b010}
		got, known := cond.holds(&Set{}, &Tree{}, 0, nil, 0)
		if !known || got != c.want {
			t.Errorf("%v: %v (known %v), want %v", c, got, known, c.want)
		}
	}
}

// Catches: a held category that counts as an entry not matching it. DATA: 0x17D lists 0x09; a word's high bit makes the entry exact.
func TestSelectorsTakeTheCategoriesAHeldOneCountsAs(t *testing.T) {
	t.Parallel()
	const sprint, standing = categoryType<<52 | 0x17D, categoryType<<52 | 0x09
	s := &Set{Parents: map[uint64][]uint64{sprint: {0x221, 0x09, 0x1ED}}} // the ids the record holds, no whole GUIDs
	loose := &Selector{Categories: []uint32{0x09, 0}, Children: []int{1, 2}}
	exact := &Selector{Categories: []uint32{0x80000009, 0}, Children: []int{1, 2}}
	if got := loose.pickHeld(s, sprint); got != 1 {
		t.Errorf("loose entry: child %d, want 1", got)
	}
	if got := exact.pickHeld(s, sprint); got != 2 {
		t.Errorf("exact entry: child %d, want 2", got)
	}
	if got := exact.pickHeld(s, standing); got != 1 {
		t.Errorf("exact entry on itself: child %d, want 1", got)
	}
}

// A layer whose way ends at an aim grid through a line blend gives the grid's clip and cells: Symmetra's alias 1 holds her grids in a line blend
// whose constant driver picks the first, and the client samples its centre cell (hitprobe's op list: pose 29 at cell 7 of 5x3).
func TestLayerAimsThroughLine(t *testing.T) {
	grid := func(clip uint64) *Aim { return &Aim{Columns: 5, Rows: 3, Clip: clip} }
	tree := &Tree{Nodes: []Node{
		{Clip: 0xB13, Layers: []Layer{{Node: 1, Weight: 1}}},
		{Class: stuname.STUAnimGameData_NodeBlend1d, Line: &Line{Points: []float32{0, 1}, Children: []int{2, 3}}},
		{Aim: grid(0xAED)},
		{Aim: grid(0xE3D)},
	}}
	s := &Set{Aliases: []uint64{1}, Items: []*Tree{tree}}
	got := s.LayerAims(1, 0, AimInputs(0))
	if len(got) != 1 || got[0].Clip != 0xAED || len(got[0].Cells) != 1 || got[0].Cells[0].Cell != 7 || got[0].Weight != 1 {
		t.Fatalf("layer aims %+v, want clip 0xAED cell 7 weight 1", got)
	}
}

// Catches (p110_hashsweep): a node whose right operand is 0 (none). The client's takes the right operand only when it
// is a node (> 0) or a leaf (< 0); with 0 it keeps the left's answer, where the
// left operand 0 answers false.
func TestConditionExprKeepsTheLeftWhenTheRightIsNone(t *testing.T) {
	t.Parallel()
	for _, held := range []bool{true, false} {
		cond := &Condition{Kind: ConditionExpr, Expr: [][4]int{{0, 0, ^0, 0}}, Leaves: []*Condition{{Kind: ConditionConstant, Constant: held}}}
		if got, known := cond.holds(&Set{}, &Tree{}, 0, nil, 0); !known || got != held {
			t.Errorf("and(leaf 0 = %v, none) = %v (known %v), want %v", held, got, known, held)
		}
	}
}

// The stride phase: moving, it grows by the speed, held to at most 1.5 times the tag and, when floored, at least 0.25
// times it, over the stride and wraps; standing, it eases to 0 the shorter way round by 8 times the seconds of the way.
func TestTheStridePhaseFollowsTheGroundSpeed(t *testing.T) {
	t.Parallel()
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }
	if got := StrideStep(0.9, 0.016, 5.5, 3.5, 5.5, true, true); !near(got, math.Mod(0.9+5.5*0.016/3.5, 1)) {
		t.Errorf("moving: %v", got)
	}
	if got := StrideStep(0.5, 1, 20, 4, 4, true, true); !near(got, math.Mod(0.5+6.0/4, 1)) {
		t.Errorf("a speed over 1.5 times the tag: %v, want it held", got)
	}
	if got := StrideStep(0.5, 1, 0, 4, 4, true, true); !near(got, 0.75) {
		t.Errorf("no speed, floored: %v, want the least, 0.25 times the tag", got)
	}
	// : the least is skipped while the last input is younger than the set's stop time (block +0xC8)
	if got := StrideStep(0.5, 1, 0.5, 4, 4, true, false); !near(got, 0.625) {
		t.Errorf("0.5 m/s, not floored: %v, want the speed itself", got)
	}
	if got := StrideStep(0.9, 0.016, 0, 3.5, 5.5, false, true); !near(got, 0.9+0.1*8*0.016) {
		t.Errorf("standing at 0.9: %v, want it eased up through 1 to 0", got)
	}
	if got := StrideStep(0.2, 1, 0, 3.5, 5.5, false, true); got != 0 {
		t.Errorf("standing a whole second: %v, want 0", got)
	}
}
