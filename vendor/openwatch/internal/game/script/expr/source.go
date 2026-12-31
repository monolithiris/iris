// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

func itoa(n int) string { return strconv.Itoa(n) }

// PyFloat writes a float as Python's repr does: the shortest text that reads back as the same number.
func PyFloat(x float64) string {
	switch {
	case math.IsNaN(x):
		return "nan"
	case math.IsInf(x, 1):
		return "inf"
	case math.IsInf(x, -1):
		return "-inf"
	}
	text := strconv.FormatFloat(x, 'e', -1, 64) // d.ddde+XX
	mantissa, exp, _ := strings.Cut(text, "e")
	exponent, _ := strconv.Atoi(exp)
	if exponent < -4 || exponent >= 16 {
		sign := "+"
		if exponent < 0 {
			sign, exponent = "-", -exponent
		}
		return fmt.Sprintf("%se%s%02d", mantissa, sign, exponent)
	}
	fixed := strconv.FormatFloat(x, 'f', -1, 64)
	if !strings.Contains(fixed, ".") {
		fixed += ".0"
	}
	return fixed
}

func repr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case int:
		return strconv.Itoa(x)
	case float64:
		return PyFloat(x)
	case string:
		return "'" + x + "'"
	}
	if n, ok := v.(interface{ String() string }); ok {
		return n.String()
	}
	return fmt.Sprint(v)
}

// binary and function names of the decompiler.
var binarySymbols = map[int]string{
	OpIndex: "[]", OpConcat: "++", OpAdd: "+", OpSub: "-", OpMul: "*", OpDiv: "/", OpMod: "%", OpLessEqual: "<=", OpLess: "<", OpGreaterEqual: ">=", OpGreater: ">",
	OpEqual: "==", OpNotEqual: "!=",
}

var functionNames = map[int]string{
	OpCount: "count", OpPow: "pow", OpNeg: "-", OpNot: "!", OpSqrt: "sqrt", OpRadians: "rad", OpDegrees: "deg", OpSinRadians: "sinr", OpCosRadians: "cosr",
	OpTanRadians: "tanr", OpAtan2Radians: "atan2r", OpSin: "sin", OpCos: "cos", OpTan: "tan", OpAtan2: "atan2", OpAbs: "abs", OpMagnitude: "mag",
	OpMagnitudeXZ: "magxz", OpDistance: "dist", OpDistanceXZ: "distxz", OpDot: "dot", OpCross: "cross", OpNormalize: "norm", OpVec3: "vec3", OpX: "x",
	OpY: "y", OpZ: "z", OpMin: "min", OpMax: "max", OpClamp: "clamp", OpFloor: "floor", OpCeil: "ceil", OpRound: "round", OpRandom: "random",
	OpRandomInt: "randomInt", OpLerp: "lerp",
}

func arity(op int) int {
	switch op {
	case OpPow, OpAtan2Radians, OpAtan2, OpDistance, OpDistanceXZ, OpDot, OpCross, OpMin, OpMax, OpRandom, OpRandomInt:
		return 2
	case OpVec3, OpClamp, OpLerp:
		return 3
	}
	return 1
}

func varText(cfg any) string {
	found, ok := Dynamic(cfg)
	if !ok {
		return "?"
	}
	text := "#" + strconv.Itoa(found.ID)
	if found.Scope == EntityScope {
		text += "e"
	}
	return text
}

// Source is a config var as text, for logs and dumps: #53 (instance var), #31e (entity var), param(12), x.#5918,
// a[i], (c ? t : f). The names give the classes of the version's tables it spells.
func (n *Names) Source(cfg any, depth int) string {
	if cfg == nil {
		return "null"
	}
	o, ok := cfg.(Config)
	if !ok {
		return repr(cfg)
	}
	class, _ := o["$"].(string)
	if class == "" {
		class = "?"
	}
	if class == classDynamic {
		return varText(o)
	}
	if v, ok := constantValue(class, o); ok {
		if class == "STUConfigVarLogicalButton" {
			return fmt.Sprintf("button(%s)", repr(v))
		}
		return repr(v)
	}
	if field, ok := resourceFields[class]; ok {
		return fmt.Sprintf("%s(%X)", strings.ReplaceAll(class, "STUConfigVar", ""), data.GUID(o[field]))
	}
	switch class {
	case stuname.STUConfigVarEnumeration:
		return fmt.Sprintf("Enumeration(%X)", EnumerationWord(data.GUID(o["m_type"]), data.GUID(o["m_id"])))
	case stuname.STUConfigVarGetOwner:
		return "owner()"
	case stuname.STUConfigVarGetGameRulesetValue:
		return fmt.Sprintf("ruleset(%s)", n.Source(o["m_value"], depth+1))
	case stuname.STUConfigVarValueOrDefault:
		return fmt.Sprintf("valueOr(%s, %s)", n.Source(o["m_value"], depth+1), n.Source(o["m_default"], depth+1))
	case n.wouldStackToTop:
		return fmt.Sprintf("wouldStackToTop(%s)", n.Source(o[n.stackVar], depth+1))
	case stuname.STUConfigVarAbilityCooldownDuration:
		return fmt.Sprintf("cooldown(%s, %s, %s)", n.Source(o[stuname.M_baseDuration], depth+1), n.Source(o[stuname.M_minDuration], depth+1),
			n.Source(o[stuname.M_scalar], depth+1))
	}
	if !isExpression(class) {
		return class + "()"
	}
	if depth > 6 {
		return "expr(...)"
	}
	code, dynamics, floats := parts(o)
	text, ok := n.decompile(code, dynamics, floats, data.Lst(o["m_configVars"]), depth)
	if !ok {
		return fmt.Sprintf("expr%v", code)
	}
	return text
}
