// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"
)

func vec(v Value) Vec3 {
	if x, ok := v.(Vec3); ok {
		return x
	}
	return Vec3{}
}

func vecOp(a, b Vec3, op func(x, y float64) float64) Vec3 {
	return Vec3{F32(op(a.X, b.X)), F32(op(a.Y, b.Y)), F32(op(a.Z, b.Z))}
}

// squares is the sum of three squares in the order of the client's Vector3_Length (0x5e3520), Vector3_Distance (0x5e2610), dot and
// normalize: y first, then x, then z.
func squares(x, y, z float64) float64 {
	return F32(F32(F32(y*y)+F32(x*x)) + F32(z*z))
}

// root is the length of a sum of squares, 0 for one that is not above the smallest. HYPOTHESIS: the client takes rsqrtss and a Newton
// step, which differ between CPUs, so this may be one float32 step off a given client; no data or key can show it.
func root(sum float64) float64 {
	if !(sum > tiny) {
		return 0
	}
	return F32(math.Sqrt(sum))
}

func length(v Vec3) float64 { return root(squares(v.X, v.Y, v.Z)) }

func isVecOrEntity(v Value) bool {
	switch v.(type) {
	case Vec3, Entity:
		return true
	}
	return false
}

// listEntity is a list of entities as the entity it starts with, as an entity read takes it (ToEntity, GetEntityPosition): a search's
// output list measured by dist. The search writes a list whatever its m_maxNumberOfTargets (the client's scan writes the array type
// 0xc into m_out_Targets, nodes trackTargets.holdsList), so a one-ball search still hands dist a list. The spawn-room table button
// 0x23B0 n12 measures dist(#8153, #1629), #8153 its n1 search's list (m_maxNumberOfTargets 1) and #1629 the ball's place n2 took
// through GetEntityPosition of that list: read as a float the ball stood 0 m from its spot for ever and the button never armed,
// which is the only reading of the data in which the button works. Client evidence for dist itself (0x1b83f71) is not read: this is
// the data's reading. MEASURED reach: of the 232 dist expressions in all graph data, 0x23B0 n12 is the only one with an operand
// that holds a list unindexed (every other list is indexed before dist), so no other graph's dist changes. Any other value is itself.
func listEntity(v Value) Value {
	if list, ok := v.(Array); ok && len(list) > 0 {
		if e, ok := list[0].(Entity); ok {
			return e
		}
	}
	return v
}

// EyeContext is a context that knows where an entity's eye is.
type EyeContext interface {
	// EyePosition is the point of the entity's eye; false when the context does not know it.
	EyePosition(entity uint32) (Vec3, bool)
}

// placeOf is the point an entity value stands for: its eye for an eye value the context knows, else its place.
func placeOf(e Entity, ctx Context) Vec3 {
	if e.Eye {
		if c, ok := ctx.(EyeContext); ok {
			if at, known := c.EyePosition(e.ID); known {
				return at
			}
		}
	}
	return ctx.Position(e.ID)
}

func positionOf(v Value, ctx Context) Vec3 {
	if e, ok := v.(Entity); ok {
		return placeOf(e, ctx)
	}
	return v.(Vec3)
}

func lookupPosition(v Value, ctx Context) Vec3 {
	if e, ok := v.(Entity); ok {
		return placeOf(e, ctx)
	}
	return vec(v)
}
