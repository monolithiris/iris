// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package expr evaluates statescript values and config vars as the client does.
//
// Every value a graph computes is one of these Go forms (the client's value has a type number):
//
//	null 255 nil
//	bool 1 bool
//	int 2 int 32-bit signed
//	float 3 float64 float32: every float result is rounded to float32, as the client computes in float32
//	id 4 Asset
//	vec3 6 Vec3
//	handle 7 Handle
//	half4 8 Half4
//	colour 9 Color
//	entity 10 Entity
//	array 12 Array
//	map 13 Map
//	string string
//
// Rules verified in client behavior: truthy (an array is its element 0; an entity is valid when it is not 0 and
// its low 29 bits are not all set), ToFloat and ToInt (null 0, bool 0/1, a float rounds
// half away from zero and is then truncated to 32-bit signed int, so a NaN or a number past 32 bits is INT32_MIN), an array as its element 0;
// equality (numbers within 1.1920929e-5 of each other are equal, a bool is compared
// against the other side's truthiness, null against a number: equal when the number is 0), the compares
// with the epsilon added on one side in float32 (a - eps <= b, a < b - eps and so on). Add is a vector sum only when both sides are
// vectors or entities, else a sum of floats.
//
// The arithmetic matches client float32 behavior: each float32 operation is one float64 step rounded by F32, in order, with
// matching constants, and floor, ceil, round and modulo go through 32-bit ints. The handlers are named in mathops.go and
// eval.go. Square roots alone can differ in the last bit: they are exact here, whereas client reciprocal-square-root
// approximations can vary across CPUs (docs/KNOWN-GAPS.md).
package expr

import (
	"math"
)

// Epsilon is the compares' and equality's tolerance.
const Epsilon = 1.1920928955078125e-05

// Variable scopes (STUConfigVarDynamic.m_global).
const (
	InstanceScope = 0
	EntityScope   = 1
)

// InvalidEntity is the entity id that names no entity.
const InvalidEntity = 0

// Value is a statescript value: see the package comment for the forms.
type Value = any

// Asset is a 64-bit id (type 4): an asset GUID, an identifier, a game message.
type Asset struct{ GUID uint64 }

// Entity is an entity id (type 10). Eye marks the value of STUConfigVarGetEntityHeadPos, "the eye of this entity": a number reads it as the
// entity itself, a position computation (a sum with a vector, a component) as the point of its eye where the context knows
// it (EyeContext), else as the entity's place.
type Entity struct {
	ID  uint32
	Eye bool
}

// Vec3 is a vector of three float32 values (type 6).
type Vec3 struct{ X, Y, Z float64 }

// Handle is a handle to a state of an instance (wire tag 14): kind, instance id, state, extra.
type Handle struct{ Kind, Instance, State, Extra int }

// Color is a colour (type 9): the four bytes R, G, B, A, R low, A high, as the client's colour evaluators make it (
// through the setter) and hold it; on the wire a composite, sub-tag 1, with the 32 bits (reader case
// ). It is no number: the client's truth, ToFloat and ToInt have no case for it
// and give their default; equality is the same colour only, and against a bool or none its truth is its word not 0.
type Color uint32

// ClientText is a Workshop text that each client formats itself: Text the server's own reading (what its values and graphs
// take, in English) and Value the Workshop value map the client resolves (graph 0x1B4A's Custom String formats its inputs
// with STUConfigVarGetCGLogicStringFromValue in the client's language). It stands only in an action's parameters
// (0x4933) and the copies its graph makes of them; a read through STUConfigVarGetCGLogicValue on the server answers Text.
type ClientText struct {
	Text  string
	Value Map
}

// Half4 is four half floats (type 8), as expression opcode 59 makes them: the setter stores the four 16-bit
// words in order. Like a colour it is no number: the truth, ToFloat and ToInt have no
// case 8 and give their default.
type Half4 [4]uint16

// halfBits is the client's float to half float, which neither rounds nor saturates: an exponent byte below 113
// (a magnitude under 2^-14, a zero of either sign) gives 0; else the exponent less 112 shifted into the 16-bit word
// (bits above it are lost: infinity gives 0x3C00), the sign, and the top ten bits of the mantissa.
func halfBits(f float64) uint16 {
	bits := math.Float32bits(float32(f))
	e := int(bits>>23) & 0xFF
	if e-112 < 1 {
		return 0
	}
	return uint16((e-112)<<10) | uint16(bits>>16)&0x8000 | uint16(bits>>13)&0x3FF
}

// Array is an array (type 12).
type Array []Value

// MapItem is a key and value of a Map.
type MapItem struct{ Key, Value Value }

// Map is a map (type 13): (key, value) pairs in order.
type Map struct{ Items []MapItem }

// Get is the value of the first item whose key equals key, nil when there is none.
func (m Map) Get(key Value) Value {
	for _, item := range m.Items {
		if Equal(item.Key, key) {
			return item.Value
		}
	}
	return nil
}

// F32 is a number rounded to float32.
func F32(v float64) float64 { return float64(float32(v)) }

// I32 wraps an integer to 32-bit signed.
func I32(v int64) int { return int(int32(uint32(v))) }

// RoundHalfAway converts a float to a 32-bit signed int (matching FloatRoundToInt and the round opcode): 0.5 added to a
// number from 0 up, subtracted from any other (a NaN too), in float32, then truncated. A NaN, an infinity or a number past 32 bits gives
// INT32_MIN.
func RoundHalfAway(v float64) int {
	v = F32(v)
	if v >= 0 {
		return int(cvtt(F32(v + 0.5)))
	}
	return int(cvtt(F32(v - 0.5)))
}

// ValidEntity reports whether an entity id names an entity: not 0 and not all of the low 29 bits set.
func ValidEntity(id uint32) bool {
	return id != InvalidEntity && id&0x1FFFFFFF != 0x1FFFFFFF
}

// Truthy is the client's truth of a value.
func Truthy(v Value) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int:
		return x != 0
	case float64:
		return x != 0 && !math.IsNaN(x)
	case Asset:
		return x.GUID != 0
	case Handle:
		return x.Instance != 0
	case Vec3:
		return x.X != 0 || x.Y != 0 || x.Z != 0
	case Entity:
		return ValidEntity(x.ID)
	case Array:
		if len(x) == 0 {
			return false
		}
		return Truthy(x[0])
	case Map:
		return len(x.Items) > 0
	case Color: // no case 9 in: the caller's default, false here as for every other value without one
		return false
	}
	return false
}

// ToFloat is ToFloat: the value as a float32 number, def for what has none.
func ToFloat(v Value, def float64) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case bool:
		if x {
			return 1
		}
		return 0
	case int:
		return F32(float64(x))
	case float64:
		return x
	case Array:
		if len(x) == 0 {
			return def
		}
		return ToFloat(x[0], def)
	}
	return def
}

// Float is ToFloat with 0 as the default.
func Float(v Value) float64 { return ToFloat(v, 0) }

// ToInt is ToInt, def for what has none.
func ToInt(v Value, def int) int {
	switch x := v.(type) {
	case nil:
		return 0
	case bool:
		if x {
			return 1
		}
		return 0
	case int:
		return x
	case float64:
		return RoundHalfAway(x)
	case Array:
		if len(x) == 0 {
			return def
		}
		return ToInt(x[0], def)
	}
	return def
}

// Int is ToInt with 0 as the default.
func Int(v Value) int { return ToInt(v, 0) }

// ToEntity is an entity id from a value; InvalidEntity for anything else.
func ToEntity(v Value) uint32 {
	switch x := v.(type) {
	case Entity:
		return x.ID
	case Array:
		if len(x) > 0 {
			return ToEntity(x[0])
		}
	}
	return InvalidEntity
}

// Entities are the valid entities a value holds: an entity, or the entities of an array (arrays of arrays too), in order.
func Entities(v Value) []uint32 {
	switch x := v.(type) {
	case Entity:
		if x.ID != InvalidEntity {
			return []uint32{x.ID}
		}
	case Array:
		var out []uint32
		for _, item := range x {
			if e, ok := item.(Entity); ok { // as below, with no list of one made for it
				if e.ID != InvalidEntity {
					out = append(out, e.ID)
				}
				continue
			}
			out = append(out, Entities(item)...)
		}
		return out
	}
	return nil
}

// far32 is EQ's vector component test: |a - b| > eps in float32 (ja: a NaN difference is not far).
func far32(a, b float64) bool { return math.Abs(F32(a-b)) > Epsilon }

func isNumber(v Value) bool {
	switch v.(type) {
	case int, float64:
		return true
	}
	return false
}

func asFloat(v Value) float64 {
	if i, ok := v.(int); ok {
		return float64(i)
	}
	return v.(float64)
}

// equalTruth is a value's truth as the equality reads it against a bool or none: ss_value_equal takes it from
// , whose float case (3) is abs(x) > epsilon, so a float of size at most 1.1920929e-5 is false; the rest as Truthy.
func equalTruth(v Value) bool {
	switch x := v.(type) {
	case float64:
		return math.Abs(x) > Epsilon
	case Color: // case 9 with the ints: the word not 0
		return x != 0
	}
	return Truthy(v)
}

// Equal is typed equality.
const (
	maxCompareDepth = 16
	maxCompareNodes = 4096
)

// Equal is the script's equality check (EQ), bounded against cyclic or exponential shared-slice DAGs.
func Equal(a, b Value) bool {
	budget := maxCompareNodes
	return equalBounded(a, b, 0, &budget)
}

func equalBounded(a, b Value, depth int, budget *int) bool {
	if depth > maxCompareDepth || *budget <= 0 {
		return false
	}
	*budget--
	if _, bArray := b.(Array); bArray {
		if _, aArray := a.(Array); !aArray {
			a, b = b, a
		}
	}
	if bb, ok := b.(bool); ok {
		return equalTruth(a) == bb
	}
	if ab, ok := a.(bool); ok {
		return ab == equalTruth(b)
	}
	// None is one-sided in EQ: none on the left equals any
	// false right side (case 255 -> !truthy(b)); none on the right only equals a false int or float (cases 2/3 test b==255),
	// an array of one through its element; an asset, entity, handle, vector, string or map against none is false.
	if a == nil {
		return !equalTruth(b)
	}
	if isNumber(a) {
		if b == nil {
			return !equalTruth(a)
		}
		if isNumber(b) {
			ai, aInt := a.(int)
			bi, bInt := b.(int)
			if aInt && bInt {
				return ai == bi
			}
			if aInt || bInt { // int against float: |float(int) - f| <= eps, setbe (a NaN difference is equal)
				return !(math.Abs(F32(asFloat(a)-asFloat(b))) > Epsilon)
			}
			// float against float: b - eps <= a <= b + eps in float32 (jb / ja: a NaN is not equal)
			fa, fb := asFloat(a), asFloat(b)
			return fa >= F32(fb-Epsilon) && !(fa > F32(fb+Epsilon))
		}
		return false
	}
	switch x := a.(type) {
	case Vec3:
		y, ok := b.(Vec3)
		return ok && !far32(x.X, y.X) && !far32(x.Y, y.Y) && !far32(x.Z, y.Z)
	case Array:
		if y, ok := b.(Array); ok {
			if len(x) != len(y) {
				return false
			}
			for i := range x {
				if !equalBounded(x[i], y[i], depth+1, budget) {
					return false
				}
			}
			return true
		}
		return len(x) == 1 && equalBounded(x[0], b, depth+1, budget)
	case Map:
		y, ok := b.(Map)
		if !ok || len(x.Items) != len(y.Items) {
			return false
		}
		for i := range x.Items {
			if !equalBounded(x.Items[i].Key, y.Items[i].Key, depth+1, budget) ||
				!equalBounded(x.Items[i].Value, y.Items[i].Value, depth+1, budget) {
				return false
			}
		}
		return true
	}
	return sameBounded(a, b, depth, budget)
}

// Same is exactly the same value and type: what makes a variable "changed" for the wire and watchers,
// bounded against cyclic or exponential shared-slice DAGs.
func Same(a, b Value) bool {
	budget := maxCompareNodes
	return sameBounded(a, b, 0, &budget)
}

func sameBounded(a, b Value, depth int, budget *int) bool {
	if depth > maxCompareDepth || *budget <= 0 {
		return false
	}
	*budget--
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case int:
		y, ok := b.(int)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y // the client's compare (case 3) is `==`: a NaN is never the same
	case string:
		y, ok := b.(string)
		return ok && x == y
	case Asset:
		y, ok := b.(Asset)
		return ok && x == y
	case Entity:
		y, ok := b.(Entity)
		return ok && x == y
	case Handle:
		y, ok := b.(Handle)
		return ok && x == y
	case Vec3:
		y, ok := b.(Vec3)
		return ok && x == y
	case Color: // the client's compare has no case 9: its default compares both words, the type with them
		y, ok := b.(Color)
		return ok && x == y
	case Half4: // no case 8 either
		y, ok := b.(Half4)
		return ok && x == y
	case Array:
		// the elements compare exactly too: the wire writes each with its type (the list's type key), so [1] and [1.0] are two
		// values to the client (Doomfist's #7457, n62's Previous, after a regrown shell: the frames kept [1] for the client's
		// [1.0], run 20261103-200714); it was Python's tuple ==
		y, ok := b.(Array)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameBounded(x[i], y[i], depth+1, budget) {
				return false
			}
		}
		return true
	case Map:
		y, ok := b.(Map)
		if !ok || len(x.Items) != len(y.Items) {
			return false
		}
		for i := range x.Items {
			if !sameBounded(x.Items[i].Key, y.Items[i].Key, depth+1, budget) ||
				!sameBounded(x.Items[i].Value, y.Items[i].Value, depth+1, budget) {
				return false
			}
		}
		return true
	case *ClientText: // a parameter copy holds one each tick: the same text is no change for the frames' diff
		y, ok := b.(*ClientText)
		return ok && (x == y || x != nil && y != nil && x.Text == y.Text && sameBounded(x.Value, y.Value, depth+1, budget))
	}
	return false
}
