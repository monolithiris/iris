// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"fmt"
	"math"

	"openwatch/internal/game/stu/stuname"
)

// The gp9 classes: a vector flattened onto a plane (STUConfigVarProjectVectorToPlane), a colour as text (STUConfigVarGetColorCodeString), the PvP entity stub
// (STUConfigVarGetPvPEntity) and a Workshop scope over one value (STUConfigVarClientScoped), each as its stock evaluator answers.

const (
	// tinySquared is the squared length under which the client's vector code calls a vector zero.
	tinySquared = 1.1754943508222875e-36
	// unitSlack is how far a squared length may lie from 1 before normalises the plane's normal.
	unitSlack = 1.1920928955078125e-07
)

// vecOrForward is a config value read as a vector the way reads it with the default: (0, 0, 1) when it is
// no vector.
func vecOrForward(cfg any, ctx Context) Vec3 {
	if v, ok := Evaluate(cfg, ctx).(Vec3); ok {
		return v
	}
	return Vec3{Z: 1}
}

func dot(a, b Vec3) float64 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }

// planeProjection is STUConfigVarProjectVectorToPlane {m_vecToProject: a vector, m_planeNormal: the plane's normal}. CODE evaluator: both
// are read as vectors (default (0, 0, 1)) and gives the vector less its part along the normal; the
// answer is that vector when its squared length is at least 1.1754944e-36, else no value.
// : a normal whose squared length is more than FLT_EPSILON from 1 is normalised for the dot, or gives the zero vector
// when its squared length is under 1.1754944e-36; the projection v - (v.n^) n, with the normal as given, is kept unnormalised; when it is about zero (v
// along n) the result is a unit vector across v: (-y, x, 0) when |x| > FLT_EPSILON, else (0, -z, y) when |y| > FLT_EPSILON,
// else (z, 0, x) (left unnormalised when it is about zero, which the evaluator then leaves unanswered).
func planeProjection(o Config, ctx Context) Value {
	v := vecOrForward(o[stuname.M_vecToProject], ctx)
	n := vecOrForward(o[stuname.M_planeNormal], ctx)
	unit := n
	if squared := dot(n, n); math.Abs(squared-1) > unitSlack {
		if squared < tinySquared {
			return nil
		}
		l := math.Sqrt(squared)
		unit = Vec3{n.X / l, n.Y / l, n.Z / l}
	}
	// the dot is taken with the normalised normal and the normal as given is subtracted
	along := dot(v, unit)
	p := Vec3{v.X - along*n.X, v.Y - along*n.Y, v.Z - along*n.Z}
	if dot(p, p) < tinySquared {
		switch {
		case math.Abs(v.X) > unitSlack:
			p = Vec3{-v.Y, v.X, 0}
		case math.Abs(v.Y) > unitSlack:
			p = Vec3{0, -v.Z, v.Y}
		default:
			p = Vec3{v.Z, 0, v.X}
		}
		squared := dot(p, p)
		if squared < tinySquared {
			return nil
		}
		l := math.Sqrt(squared)
		p = Vec3{p.X / l, p.Y / l, p.Z / l}
	}
	return Vec3{F32(p.X), F32(p.Y), F32(p.Z)}
}

// colorWord is a value read as a colour as reads it: a colour's word, a list's first item's, else 0xFFFFFFFF.
func colorWord(v Value) uint32 {
	switch x := v.(type) {
	case Color:
		return uint32(x)
	case Array:
		if len(x) > 0 {
			return colorWord(x[0])
		}
	}
	return 0xFFFFFFFF
}

// colorText is STUConfigVarGetColorCodeString {m_color}, the text of a colour. CODE evaluator: the result starts as the empty text
// ; a colour that evaluates (field +0x10 through its vt+0x20) is read as a packed colour with 0xFFFFFFFF for none
// and formatted with the string kept xor-encoded at
// : "%02x%02x%02x%02x" over its bytes in memory order, R G B A (R low, as
// STUConfigVarColor packs). Always answered (al=1).
func colorText(o Config, ctx Context) Value {
	cfg := o["m_color"]
	if cfg == nil {
		return ""
	}
	v := Evaluate(cfg, ctx)
	if v == nil {
		return ""
	}
	c := colorWord(v)
	return fmt.Sprintf("%02x%02x%02x%02x", c&0xFF, c>>8&0xFF, c>>16&0xFF, c>>24)
}
