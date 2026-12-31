// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// program is an expression of the given float literals and opcodes (each with its operands).
func program(floats []any, opcodes ...any) expr.Config {
	return expr.Config{"$": stuname.STUConfigVarExpressionTyped, "m_expression": map[string]any{
		"$": "STUConfigVarExpressionData", "m_floatLiterals": floats, "m_opcodes": opcodes,
	}}
}

// The normalize opcode (57) of a vector whose squares sum below the smallest normal float (the zero vector) or that holds
// a NaN gives (1, 0, 0): the client's case takes the default when the sum is below or the length is not
// >= 0.
func TestTheNormalOfTheZeroVectorIsX(t *testing.T) {
	c := newClassCtx()
	for _, lane := range []float64{0, math.NaN()} {
		got := expr.Evaluate(program([]any{lane}, 6, 0, 6, 0, 6, 0, 58, 57), c)
		if !expr.Same(got, expr.Vec3{X: 1}) {
			t.Errorf("normalize of (%v, %v, %v) = %#v, want (1, 0, 0)", lane, lane, lane, got)
		}
	}
}

// Equality against a bool or none reads a float's truth as abs(x) > epsilon (ss_value_equal through, case
// 3): 1e-6 equals false and none, in either order.
func TestANearZeroFloatEqualsFalseAndNone(t *testing.T) {
	for _, tc := range []struct{ a, b expr.Value }{{1e-6, false}, {false, 1e-6}, {1e-6, nil}, {nil, 1e-6}} {
		if !expr.Equal(tc.a, tc.b) {
			t.Errorf("%#v == %#v is false, want true", tc.a, tc.b)
		}
	}
	if expr.Equal(1e-4, false) {
		t.Errorf("1e-4 == false is true, want false")
	}
}

// ClampDirectionVectorToAngles of a zero direction or reference has no value: writes (0, 0, 0) and returns false.
func TestClampingAZeroDirectionHasNoValue(t *testing.T) {
	c := newClassCtx()
	zero := program([]any{0.0}, 6, 0, 6, 0, 6, 0, 58)
	for _, fields := range []expr.Config{{"m_vecToClamp": zero}, {"m_vecClampDirection": zero}} {
		fields["$"] = "STUConfigVarClampDirectionVectorToAngles"
		if got := expr.Evaluate(fields, c); got != nil {
			t.Errorf("%v: %#v, want no value", fields, got)
		}
	}
}

// vec3Of is an expression giving the vector (x, y, z).
func vec3Of(x, y, z float64) expr.Config { return program([]any{x, y, z}, 6, 0, 6, 1, 6, 2, 58) }

// ProjectVectorToPlane with a normal not of unit length dots with the normalised normal and subtracts along the normal as
// given: 's `*a2 - dot * *a3`. (1, 1, 0) on the normal (0, 2, 0): dot 1 with (0, 1, 0), less 1 * (0, 2, 0): (1, -1, 0).
func TestProjectingOnAPlaneSubtractsAlongTheNormalAsGiven(t *testing.T) {
	c := newClassCtx()
	cfg := expr.Config{"$": "STUConfigVarProjectVectorToPlane", "m_vecToProject": vec3Of(1, 1, 0), "m_planeNormal": vec3Of(0, 2, 0)}
	if got := expr.Evaluate(cfg, c); !expr.Same(got, expr.Vec3{X: 1, Y: -1}) {
		t.Errorf("projection %#v, want (1, -1, 0)", got)
	}
}

// GetVec2AnglesBetweenVec3s reads an absent or non-vector child as (0, 0, 1): from none to
// (1, 0, 0) is a yaw of 90 degrees.
func TestTheAnglesFromAnAbsentVectorStartForward(t *testing.T) {
	c := newClassCtx()
	for _, from := range []any{nil, expr.Config{"$": "STUConfigVarInt", "m_value": 3}} {
		cfg := expr.Config{"$": expr.AngleDeltaClass, "m_vecTo": vec3Of(1, 0, 0)}
		if from != nil {
			cfg["m_vecFrom"] = from
		}
		if got := expr.Evaluate(cfg, c); !expr.Same(got, expr.Vec3{X: 90}) {
			t.Errorf("from %v: %#v, want (90, 0, 0)", from, got)
		}
	}
}

// VecFromYawPitch works in float32: the angle times 0.017453292 in float32, then float32 sine and cosine, so the cosine of a
// yaw of 90 is -4.371139e-8 (the float64 path gives +4.679490e-8).
func TestAVectorFromAYawOf90HasTheFloat32Cosine(t *testing.T) {
	c := newClassCtx()
	cfg := expr.Config{"$": "STUConfigVarVecFromYawPitch", "m_yawDegrees": expr.Config{"$": "STUConfigVarFloat", "m_value": 90.0}}
	got, ok := expr.Evaluate(cfg, c).(expr.Vec3)
	if !ok || float32(got.Z) != float32(-4.371139e-8) || got.X != 1 {
		t.Errorf("yaw 90: %#v, want (1, -0, -4.371139e-8)", got)
	}
}

// The array opcode (20) of no items pushes the int 0, not an empty list: its case starts the value as int 0 and
// appends nothing.
func TestAnArrayOfNoItemsIsTheIntZero(t *testing.T) {
	if got := expr.Evaluate(program(nil, 20, 0), newClassCtx()); !expr.Same(got, 0) {
		t.Errorf("array of 0 items: %#v, want the int 0", got)
	}
}

// withConfigs is the program p with its config var children.
func withConfigs(p expr.Config, children ...any) expr.Config {
	p["m_configVars"] = children
	return p
}

// listVarCtx is a class context whose variable 5 holds the list [7, 2.5] and every other is unset.
type listVarCtx struct{ *classCtx }

func (listVarCtx) Var(_, id int) expr.Value {
	if id == 5 {
		return expr.Array{7, 2.5}
	}
	return nil
}

// The config opcode (14) reads its child by reference, the child's slot 5: a list child
// stays the whole list, so count(config(list)) is its length and index 1 its second item. The client's answers are the
// study's runs of (test tables Expr_cvarraycount, Expr_cvarrayindex1).
func TestTheConfigOpcodeReadsAListChildWhole(t *testing.T) {
	intVar := func(v int) expr.Config { return expr.Config{"$": "STUConfigVarInt", "m_value": v} }
	floatVar := func(v float64) expr.Config { return expr.Config{"$": "STUConfigVarFloat", "m_value": v} }
	fail := expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 0x7FFE, "m_global": 0}
	list := func(items ...any) expr.Config { return expr.Config{"$": "STUConfigVarArray", "m_configVars": items} }
	three := list(intVar(7), floatVar(2.5), expr.Config{"$": "STUConfigVarVec3", "m_value": map[string]any{"x": 1.0, "y": 0.0, "z": 0.0}})
	c := listVarCtx{newClassCtx()}
	for _, tc := range []struct {
		name string
		cfg  expr.Config
		want expr.Value
	}{
		{"count of three", withConfigs(program(nil, 14, 0, 18, 0), three), 3},
		{"count with a null item", withConfigs(program(nil, 14, 0, 18, 0), list(intVar(7), nil, floatVar(2.5))), 2},
		{"count with a failing item", withConfigs(program(nil, 14, 0, 18, 0), list(fail, intVar(7))), 1},
		{"index 1 of two", withConfigs(program([]any{1.0}, 14, 0, 6, 0, 17, 0), list(intVar(7), floatVar(2.5))), 2.5},
		{"index 1 of one", withConfigs(program([]any{1.0}, 14, 0, 6, 0, 17, 0), list(intVar(7))), nil},
	} {
		if got := expr.Evaluate(tc.cfg, c); !expr.Same(got, tc.want) {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}
	}
	// a variable holding a list is read whole too (STUConfigVarDynamic's slot 5)
	dynamic := expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 5, "m_global": 0}
	if got := expr.Evaluate(withConfigs(program(nil, 14, 0, 18, 0), dynamic), c); !expr.Same(got, 2) {
		t.Errorf("count of a list variable: %#v, want 2", got)
	}
}

// The concat opcode (22) keeps a null as an element (makes the left value a list, its one element when it is none,
// and appends the right one): concat(1, null) is [1, null], concat(null, null) [null, null] (test tables Expr_concat,
// Expr_concatarray).
func TestConcatKeepsANullElement(t *testing.T) {
	// a config of a null child pushes null
	for _, tc := range []struct {
		name string
		cfg  expr.Config
		want expr.Value
	}{
		{"concat(1, null)", withConfigs(program([]any{1.0}, 6, 0, 14, 0, 22, 18), nil), 2},
		{"concat(null, 1)", withConfigs(program([]any{1.0}, 14, 0, 6, 0, 22, 18), nil), 2},
		{"concat(null, null)", withConfigs(program(nil, 14, 0, 14, 0, 22, 18), nil), 2},
		{"concat([1], null)", withConfigs(program([]any{1.0}, 6, 0, 20, 1, 14, 0, 22, 18), nil), 2},
		{"concat(null, 1)[1]", withConfigs(program([]any{1.0}, 14, 0, 6, 0, 22, 6, 0, 17), nil), 1.0},
	} {
		if got := expr.Evaluate(tc.cfg, newClassCtx()); !expr.Same(got, tc.want) {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

// The collection walk of ArrayContains and GetIndexInArray takes a value that is not a list
// as a one-element collection, and nothing as none; ArrayChoose and ArraySort start m_array as
// the int 0 when it is absent or gives nothing, then make a value that is not a list its one element (test tables
// STUConfigVarArrayContains, STUConfigVarGetIndexInArray, STUConfigVarArrayChoose, STUConfigVarArraySort).
func TestACollectionWalkTakesAValueThatIsNoListAsOneItem(t *testing.T) {
	seven := expr.Config{"$": "STUConfigVarInt", "m_value": 7}
	yes := expr.Config{"$": "STUConfigVarBool", "m_value": 1}
	c := newClassCtx()
	for _, tc := range []struct {
		name string
		cfg  expr.Config
		want expr.Value
	}{
		{"ArrayContains(7, true)", expr.Config{"$": "STUConfigVarArrayContains", "m_array": seven, "m_value": yes}, true},
		{"ArrayContains(7, 3)", expr.Config{"$": "STUConfigVarArrayContains", "m_array": seven,
			"m_value": expr.Config{"$": "STUConfigVarInt", "m_value": 3}}, false},
		{"ArrayContains(absent, 0)", expr.Config{"$": "STUConfigVarArrayContains",
			"m_value": expr.Config{"$": "STUConfigVarInt", "m_value": 0}}, false},
		{"ArrayChoose(9, true)", expr.Config{"$": "STUConfigVarArrayChoose", "m_array": expr.Config{"$": "STUConfigVarInt", "m_value": 9},
			"m_condition": yes}, expr.Array{9}},
		{"ArrayChoose(absent, true)", expr.Config{"$": "STUConfigVarArrayChoose", "m_condition": yes}, expr.Array{0}},
		{"ArraySort(absent)", expr.Config{"$": "STUConfigVarArraySort"}, expr.Array{0}},
		{"ArraySort(9)", expr.Config{"$": "STUConfigVarArraySort", "m_array": expr.Config{"$": "STUConfigVarInt", "m_value": 9}}, expr.Array{9}},
	} {
		if got := expr.EvaluateRef(tc.cfg, c); !expr.Same(got, tc.want) {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

// The list classes build their lists as their slot 5 does (ArrayLeft, ArrayMid, ArrayPopulate,
// ArrayMap; test tables of the same names), and the UI and hero-select classes answer an unset input as the client
func TestTheListBuildersAndUnsetUIInputsAnswerAsTheClient(t *testing.T) {
	intVar := func(v int) expr.Config { return expr.Config{"$": "STUConfigVarInt", "m_value": v} }
	list := func(items ...any) expr.Config { return expr.Config{"$": "STUConfigVarArray", "m_configVars": items} }
	fail := expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 0x7FFE, "m_global": 0}
	five := list(intVar(5), intVar(4), intVar(3), intVar(2), intVar(1))
	c := listVarCtx{newClassCtx()}
	for _, tc := range []struct {
		name string
		cfg  expr.Config
		want expr.Value
	}{
		{"ArrayLeft(absent, 1)", expr.Config{"$": "STUConfigVarArrayLeft", "m_count": intVar(1)}, expr.Array{0}},
		{"ArrayLeft(five, 2)", expr.Config{"$": "STUConfigVarArrayLeft", "m_array": five, "m_count": intVar(2)}, expr.Array{5, 4}},
		{"ArrayLeft(five, absent)", expr.Config{"$": "STUConfigVarArrayLeft", "m_array": five}, expr.Array{}},
		{"ArrayMid(absent, absent, 1)", expr.Config{"$": "STUConfigVarArrayMid", "m_count": intVar(1)}, expr.Array{0}},
		{"ArrayMid(five, 1, 2)", expr.Config{"$": "STUConfigVarArrayMid", "m_array": five, "m_startIndex": intVar(1),
			"m_count": intVar(2)}, expr.Array{4, 3}},
		{"ArrayMid(five, -1, 2)", expr.Config{"$": "STUConfigVarArrayMid", "m_array": five, "m_startIndex": intVar(-1),
			"m_count": intVar(2)}, expr.Array{5}},
		{"ArrayPopulate(2, absent)", expr.Config{"$": "STUConfigVarArrayPopulate", "m_count": intVar(2)}, expr.Array{0, 0}},
		{"ArrayPopulate(2, 3)", expr.Config{"$": "STUConfigVarArrayPopulate", "m_count": intVar(2), "m_eachValue": intVar(3)}, expr.Array{3, 3}},
		{"ArrayPopulate(absent)", expr.Config{"$": "STUConfigVarArrayPopulate"}, nil},
		{"ArrayMap(five, fail)", expr.Config{"$": expr.MapListClass, "m_array": list(intVar(7)), "m_eachValue": fail}, expr.Array{0}},
		{"IsLogicalButtonInCategory(absent)", expr.Config{"$": "STUConfigVarIsLogicalButtonInCategory"}, false},
		{"GetEmoteSlotfromLogicalButton(fail)", expr.Config{"$": "STUConfigVarGetEmoteSlotfromLogicalButton",
			"m_inputLogicalButton": fail}, -1},
		{"GetSpraySlotfromLogicalButton(absent)", expr.Config{"$": "STUConfigVarGetSpraySlotfromLogicalButton"}, -1},
		{"GetHeroSelectCanSelectHero(absent)", expr.Config{"$": "STUConfigVarGetHeroSelectCanSelectHero"}, false},
	} {
		if got := expr.EvaluateRef(tc.cfg, c); !expr.Same(got, tc.want) {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

// The square root opcode (39) of +Inf is NaN: the client takes the root as x times its reciprocal root, and the reciprocal
// root of +Inf is 0 (test table Expr_sqrt, case f7f800000: 0xFFC00000); of -Inf it is 0.
func TestTheRootOfInfinityIsNaN(t *testing.T) {
	got := expr.Evaluate(program([]any{math.Inf(1)}, 6, 0, 39), newClassCtx())
	if f, ok := got.(float64); !ok || math.Float32bits(float32(f)) != 0xFFC00000 {
		t.Errorf("sqrt(+Inf) = %#v, want the NaN 0xFFC00000", got)
	}
	if got := expr.Evaluate(program([]any{math.Inf(-1)}, 6, 0, 39), newClassCtx()); !expr.Same(got, 0.0) {
		t.Errorf("sqrt(-Inf) = %#v, want 0", got)
	}
}

// ArrayDeep repeats the element before a null child (test table STUConfigVarArrayDeep, case withnull).
func TestADeepArrayRepeatsTheElementBeforeANullChild(t *testing.T) {
	intVar := func(v int) expr.Config { return expr.Config{"$": "STUConfigVarInt", "m_value": v} }
	cfg := expr.Config{"$": "STUConfigVarArrayDeep", "m_configVars": []any{intVar(5), nil, intVar(2)}}
	if got := expr.EvaluateRef(cfg, newClassCtx()); !expr.Same(got, expr.Array{5, 5, 2}) {
		t.Errorf("[5, null, 2] = %#v, want [5, 5, 2]", got)
	}
}

// A colour literal is a colour, type 9 (STUConfigVarColor's evaluator sets it through, `
// ; test table STUConfigVarColor), not the int of the same word. A colour is no number: equality holds it
// equal to the same colour only, a bool or none on the left read its word's truth, none on its right is
// never equal (the default case compares the type too); its truth, float and int are the readers' defaults (
// , have no case 9). GetColorCodeString reads only a colour: an int there is "ffffffff".
func TestAColourIsItsOwnType(t *testing.T) {
	c := newClassCtx()
	rgba := func(r, g, b, a float64) expr.Config {
		return expr.Config{"$": "STUConfigVarColor", "m_value": map[string]any{"R": r, "G": g, "B": b, "A": a}}
	}
	got := expr.Evaluate(rgba(1, 0.5, 0, 1), c)
	if got != expr.Color(0xFF007FFF) {
		t.Fatalf("colour (1, 0.5, 0, 1) = %#v, want the colour 0xFF007FFF", got)
	}
	for _, tc := range []struct {
		a, b expr.Value
		want bool
	}{
		{expr.Color(5), expr.Color(5), true}, {expr.Color(5), 5, false}, {5, expr.Color(5), false},
		{nil, expr.Color(0), true}, {expr.Color(0), nil, false}, {true, expr.Color(5), true}, {expr.Color(0), false, true},
	} {
		if expr.Equal(tc.a, tc.b) != tc.want {
			t.Errorf("%#v == %#v: want %v", tc.a, tc.b, tc.want)
		}
	}
	if expr.Truthy(expr.Color(5)) || expr.ToFloat(expr.Color(5), 7) != 7 || expr.ToInt(expr.Color(5), -1) != -1 {
		t.Errorf("a colour's truth, float or int is not the default")
	}
	text := func(color expr.Config) expr.Value {
		return expr.Evaluate(expr.Config{"$": "STUConfigVarGetColorCodeString", "m_color": color}, c)
	}
	if got := text(rgba(1, 0.5, 0, 1)); got != "ff7f00ff" {
		t.Errorf("text of the colour: %#v, want ff7f00ff", got)
	}
	if got := text(expr.Config{"$": "STUConfigVarInt", "m_value": 5}); got != "ffffffff" {
		t.Errorf("text of an int: %#v, want ffffffff", got)
	}
}

// Catches: a colour channel multiplied by 255 in float64. The client multiplies the float32 by 255 in float32 (
// -) before it truncates; two of the authored colours differ: 0xB7C n114's B = 0.7490196 and 0.6862745.
func TestAColourChannelIsMultipliedInFloat32(t *testing.T) {
	c := newClassCtx()
	for _, tc := range []struct {
		b    float64
		want expr.Color
	}{{0.7490196, 0xFFBF0000}, {0.6862745, 0xFFAF0000}} {
		got := expr.Evaluate(expr.Config{"$": "STUConfigVarColor", "m_value": map[string]any{"R": 0.0, "G": 0.0, "B": tc.b, "A": 1.0}}, c)
		if got != tc.want {
			t.Errorf("colour (0, 0, %v, 1) = %#v, want %#x", tc.b, got, uint32(tc.want))
		}
	}
}

// frameCtx is a context whose update lasts ms milliseconds.
type frameCtx struct {
	*classCtx
	ms int
}

func (c frameCtx) FrameMS() int { return c.ms }

// Catches: the command frame's length divided in float64 and narrowed. The client converts the millisecond count to float32
// and multiplies by the float32 0.001: 5 ms is 0x3BA3D70B and 20 ms 0x3CA3D70B, one unit above the
// narrowed quotient; 16 ms is 0x3C83126F either way.
func TestTheCommandFrameDurationIsComputedInFloat32(t *testing.T) {
	for _, tc := range []struct {
		ms   int
		want uint32
	}{{5, 0x3BA3D70B}, {16, 0x3C83126F}, {20, 0x3CA3D70B}} {
		got, ok := expr.Evaluate(expr.Config{"$": "STUConfigVarGetCommandFrameDuration"}, frameCtx{newClassCtx(), tc.ms}).(float64)
		if !ok || math.Float32bits(float32(got)) != tc.want || float64(float32(got)) != got {
			t.Errorf("%d ms: %#v, want the float32 %#x", tc.ms, got, tc.want)
		}
	}
}

// Catches: expression opcode 59 answered null. The client pops four floats and packs each with, a
// half float with no rounding and no saturation, into a type-8 value whose first lane is the first pushed. The pairs are
// the client's own answers: a zero of either sign and a magnitude
// under 2^-14 give 0, infinity 0x3C00, a NaN 0x3E00, 65520 0x7BFF, 1e10 0xC0A8.
func TestOpcode59PacksFourHalfFloats(t *testing.T) {
	c := newClassCtx()
	for _, tc := range []struct {
		f    float64
		want uint16
	}{
		{0, 0}, {math.Copysign(0, -1), 0}, {1, 0x3C00}, {-1, 0xBC00}, {0.5, 0x3800}, {0.25, 0x3400}, {1.5, 0x3E00},
		{65504, 0x7BFF}, {65520, 0x7BFF}, {1e10, 0xC0A8}, {5.99999978589949e-08, 0}, {1.000000013351432e-10, 0},
		{0.10000000149011612, 0x2E66}, {math.Inf(1), 0x3C00}, {math.Inf(-1), 0xBC00}, {math.NaN(), 0x3E00},
	} {
		for lane := range 4 {
			floats := []any{0.0, 0.0, 0.0, 0.0}
			floats[lane] = tc.f
			got := expr.Evaluate(program(floats, expr.OpFloat, 0, expr.OpFloat, 1, expr.OpFloat, 2, expr.OpFloat, 3, expr.OpHalf4, 0, 0), c)
			want := expr.Half4{}
			want[lane] = tc.want
			if got != want {
				t.Errorf("op59 with %v in lane %d: %#v, want %#v", tc.f, lane, got, want)
			}
		}
	}
	got := expr.Evaluate(program([]any{0.0, 0.0, 0.0}, expr.OpConfig, 0, expr.OpFloat, 0, expr.OpFloat, 1, expr.OpFloat, 2, expr.OpHalf4, 0, 0), c)
	if got != (expr.Half4{}) {
		t.Errorf("op59 with no config var in lane 0: %#v, want zeros", got)
	}
}

// Catches: the four UI classes given an operand of another type answered null. The client reads a button as an id
// and a possessor as an entity, so an int, a
// float or a vector is the null button or possessor: the slot -1 or false, as
// the saved client vectors of the four classes give for int 0, int 1, float 1.5 and (1, 2, 3).
func TestTheUIClassesReadTheirInputAsTheClientDoes(t *testing.T) {
	c := newClassCtx()
	inputs := []expr.Config{
		{"$": "STUConfigVarInt", "m_value": 0.0}, {"$": "STUConfigVarInt", "m_value": 1.0}, {"$": "STUConfigVarFloat", "m_value": 1.5},
		{"$": "STUConfigVarVec3", "m_value": map[string]any{"x": 1.0, "y": 2.0, "z": 3.0}},
	}
	for class, want := range map[string]expr.Value{
		"STUConfigVarGetEmoteSlotfromLogicalButton": -1, "STUConfigVarGetSpraySlotfromLogicalButton": -1,
		"STUConfigVarIsLogicalButtonInCategory": false, "STUConfigVarGetHeroSelectCanSelectHero": false,
	} {
		field := "m_inputLogicalButton"
		if class == "STUConfigVarGetHeroSelectCanSelectHero" {
			field = "m_possessor"
		}
		for _, in := range inputs {
			if got := expr.Evaluate(expr.Config{"$": class, field: in}, c); got != want {
				t.Errorf("%s of %v: %#v, want %#v", class, in, got, want)
			}
		}
	}
}
