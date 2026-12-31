// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"

	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// An entity's frame, and the config var that turns a point of it into the world's (STUConfigVarGetWorldSpacePosition, the roles table's
// local_to_world, Names).

// Frame is where an entity stands and how it is turned: a point of its space is Rotation (a quaternion x, y, z, w) turned and
// moved to Origin. Rows, when set, is the client's matrix of the entity from its movement record (world.Movement.Rows): ToWorld
// turns a point out of the frame by it in float32 as does, and ToLocal into it by its inverse, as the client's finder
// makes a found point local; Origin and Rotation are then the object's own pose. After glorp-doom's. MEASURED there
// (check 21, run 2026-11-03 02:54, FINDORIG at the press): the client's #431 of the air slams onto Dorado's cart is its search's
// point made local by the inverse of that matrix (3E0D8A40 404C623B 3AAED000 to the bit).
type Frame struct {
	Origin   Vec3
	Rotation [4]float64
	Rows     *[4][4]float32
}

// YawFrame is the frame of an entity that is turned about +Y only, by yaw radians (its forward (sin, 0, cos)).
func YawFrame(origin Vec3, yaw float64) Frame {
	s, c := math.Sincos(yaw / 2)
	return Frame{Origin: origin, Rotation: [4]float64{0, s, 0, c}}
}

// ToWorld is a point of the frame's space in the world.
func (f Frame) ToWorld(p Vec3) Vec3 {
	if m := f.Rows; m != nil {
		x, y, z := float32(p.X), float32(p.Y), float32(p.Z)
		var out [3]float64
		for i := range out {
			out[i] = float64(float32(float32(float32(y*m[1][i])+float32(x*m[0][i]))+float32(z*m[2][i])) + m[3][i])
		}
		return Vec3{out[0], out[1], out[2]}
	}
	r := f.turn(p, false)
	return Vec3{F32(r.X + f.Origin.X), F32(r.Y + f.Origin.Y), F32(r.Z + f.Origin.Z)}
}

// TurnToWorld is a direction of the frame's space in the world: turned, not moved (the client's, the matrix's three rows
// without the fourth; after commit c6a7e5c6, expr/frame.go).
func (f Frame) TurnToWorld(v Vec3) Vec3 {
	r := f.turn(v, false)
	return Vec3{F32(r.X), F32(r.Y), F32(r.Z)}
}

// ToLocal is a point of the world in the frame's space: by the inverse of Rows when it is set (rowsInverse), else by Origin
// and Rotation.
func (f Frame) ToLocal(p Vec3) Vec3 {
	if f.Rows != nil {
		n := rowsInverse(f.Rows)
		x, y, z := float32(p.X), float32(p.Y), float32(p.Z)
		var out [3]float64
		for i := range out {
			out[i] = float64(float32(float32(float32(y*n[1][i])+float32(x*n[0][i]))+float32(z*n[2][i])) + n[3][i])
		}
		return Vec3{out[0], out[1], out[2]}
	}
	r := f.turn(Vec3{p.X - f.Origin.X, p.Y - f.Origin.Y, p.Z - f.Origin.Z}, true)
	return Vec3{F32(r.X), F32(r.Y), F32(r.Z)}
}

// TurnToLocal is a direction of the world in the frame's space: turned back, not moved (the grapple's end puts a caught normal in
// the caught entity's space so).
func (f Frame) TurnToLocal(v Vec3) Vec3 {
	r := f.turn(v, true)
	return Vec3{F32(r.X), F32(r.Y), F32(r.Z)}
}

// rowsInverse is the inverse of an entity's matrix as the client's finder makes it before it turns a found point into the
// entity's frame (calls, then -: ((y row1 + x row0) + z row2) + row3 of the result):
// inverts the turn by its cofactors over the determinant (rcpps refined once, (2 - d r) r), transposes
// that and moves row 3 to -(((t.y row1) + (t.x row0)) + t.z row2), all lane by lane in float32. After glorp-doom's, on the
// CPU's own estimate (contacts.RecipEstimate) where it took the correctly rounded 1/d.
func rowsInverse(m *[4][4]float32) [4][3]float32 {
	r0, r1, r2, t := m[0], m[1], m[2], m[3]
	c0 := [3]float32{float32(r2[2]*r1[1]) - float32(r2[1]*r1[2]), float32(r2[0]*r1[2]) - float32(r2[2]*r1[0]), float32(r2[1]*r1[0]) - float32(r2[0]*r1[1])}
	c1 := [3]float32{float32(r2[1]*r0[2]) - float32(r2[2]*r0[1]), float32(r2[2]*r0[0]) - float32(r2[0]*r0[2]), float32(r2[0]*r0[1]) - float32(r2[1]*r0[0])}
	c2 := [3]float32{float32(r1[2]*r0[1]) - float32(r1[1]*r0[2]), float32(r1[0]*r0[2]) - float32(r1[2]*r0[0]), float32(r1[1]*r0[0]) - float32(r1[0]*r0[1])}
	det := float32(float32(r0[1]*c0[1])+float32(r0[0]*c0[0])) + float32(r0[2]*c0[2])
	e := contacts.RecipEstimate(det)
	k := float32(float32(2-float32(det*e)) * e)
	var n [4][3]float32
	for i := range 3 {
		n[i] = [3]float32{float32(k * c0[i]), float32(c1[i] * k), float32(c2[i] * k)}
	}
	for i := range 3 {
		n[3][i] = -float32(float32(float32(t[1]*n[1][i])+float32(t[0]*n[0][i])) + float32(t[2]*n[2][i]))
	}
	return n
}

// turn turns v by the frame's rotation (inverse: the other way): v + 2w (u x v) + 2 u x (u x v), u = (x, y, z).
func (f Frame) turn(v Vec3, inverse bool) Vec3 {
	x, y, z, w := f.Rotation[0], f.Rotation[1], f.Rotation[2], f.Rotation[3]
	if x == 0 && y == 0 && z == 0 && w == 0 {
		w = 1
	}
	if inverse {
		x, y, z = -x, -y, -z
	}
	cx, cy, cz := y*v.Z-z*v.Y, z*v.X-x*v.Z, x*v.Y-y*v.X
	dx, dy, dz := y*cz-z*cy, z*cx-x*cz, x*cy-y*cx
	return Vec3{v.X + 2*(w*cx+dx), v.Y + 2*(w*cy+dy), v.Z + 2*(w*cz+dz)}
}

// EntityFramer is a context whose world knows where its entities stand and how they are turned: false for one it does not
// know.
type EntityFramer interface {
	EntityFrame(entity uint32) (Frame, bool)
}

// localToWorld is STUConfigVarGetWorldSpacePosition: the point m_offset of the space of the entity m_entity, in the world. CODE, the class's
// evaluator: it evaluates the
// point (+0x18, the zero vector by default), the entity (+0x10, the invalid entity by default) and the bone (+0x20, an
// asset), asks for the entity's (bone's) matrix in the world and answers point.x*row0 + point.y*row1 + point.z*row2
// + row3; where the entity is not found gives the identity, so the point comes back as it is. A context
// that does not know the frames leaves the class to Native, as before. HYPOTHESIS: the matrix is the entity's place and turn
// , and a bone is not read (every use in the install
// has none: 0xF2 n75, 0x622 n27..n32 and n69, 0x156B n15 and n81, 0x1571 n3, 0x1902 n50, 0x1E41 n67).
func localToWorld(o Config, ctx Context) (Value, bool) {
	framer, ok := ctx.(EntityFramer)
	if !ok {
		return nil, false
	}
	n := names(ctx)
	point, _ := Evaluate(o[n.framePoint], ctx).(Vec3)
	entity := ToEntity(Evaluate(o[n.frameEntity], ctx))

	if !ValidEntity(entity) {
		return point, true
	}
	frame, known := framer.EntityFrame(entity)
	if !known {
		return point, true
	}
	return frame.ToWorld(point), true
}

// EntityDirectionClass is STUConfigVarGetVectorRelativeToEntity {m_convertToWorldSpace, m_vectorSource, m_entity, m_hardPoint, m_transformType}: a vector through an entity's
// frame. CODE, the client's evaluator: it evaluates the vector m_vectorSource (+0x18) with (0, 0, 1) for none (
// default), the entity m_entity (+0x20) and the hard point m_hardPoint (+0x28), takes the hard point's matrix
// or else the entity's, inverts it unless the bool m_convertToWorldSpace (+0x10,
// with false for none) is set, and answers v.x*row0 + v.y*row1 + v.z*row2, plus row3 when the plain int m_transformType
// (+0x30) is not 0. So unset m_convertToWorldSpace puts a world direction into the entity's own space (Roadhog's hook pull, 0x1C9 n0,
// takes the clamped aim of the hooker #40 so). The matrix is 's, the one the axis classes read (STUConfigVarGetEntityForwardVector,
// STUConfigVarGetEntityUpVector), which stand level whatever the aim (driver.bodyPoseNative). A hard point is not read (0x1C9 n0 names none).
const EntityDirectionClass = stuname.STUConfigVarGetVectorRelativeToEntity

// WorldToLocalClass is STUConfigVarGetPositionRelativeToEntity {m_vec +0x10, m_entity +0x18}: a point of the world in an entity's space. CODE, the
// class's evaluator: no world (ctx vt+0x30) gives no value; it evaluates the point m_vec with (0, 0, 1) for none
// or a value that is not a vector, then the entity m_entity to an id. The invalid id,
// an id with its low 29 bits all set, or an entity with no matrix gives no value. Otherwise it inverts the matrix
// and writes p.x*row0 + p.y*row1 + p.z*row2 + row3:
// Frame.ToLocal.
const WorldToLocalClass = "STUConfigVarGetPositionRelativeToEntity"

// worldToLocal is WorldToLocalClass's value; a context that does not know the frames leaves the class to Native.
func worldToLocal(o Config, ctx Context) (Value, bool) {
	framer, ok := ctx.(EntityFramer)
	if !ok {
		return nil, false
	}
	p, isVec := Evaluate(o["m_vec"], ctx).(Vec3)
	if !isVec {
		p = Vec3{Z: 1}
	}
	entity := ToEntity(Evaluate(o["m_entity"], ctx))
	if !ValidEntity(entity) {
		return nil, true
	}
	frame, known := framer.EntityFrame(entity)
	if !known {
		return nil, true
	}
	return frame.ToLocal(p), true
}

// entityDirection is EntityDirectionClass's value; a context that does not know the frames leaves the class to Native.
func entityDirection(o Config, ctx Context) (Value, bool) {
	framer, ok := ctx.(EntityFramer)
	if !ok {
		return nil, false
	}
	v, isVec := Evaluate(o[stuname.M_vectorSource], ctx).(Vec3)
	if !isVec {
		v = Vec3{Z: 1}
	}
	entity := ToEntity(Evaluate(o["m_entity"], ctx))
	if !ValidEntity(entity) {
		return nil, true
	}
	frame, known := framer.EntityFrame(entity)
	if !known {
		return nil, true
	}
	toWorld := Truthy(Evaluate(o[stuname.M_convertToWorldSpace], ctx))
	moved := data.Int(o[stuname.M_transformType]) != 0
	switch {
	case toWorld && moved:
		return frame.ToWorld(v), true
	case toWorld:
		return frame.TurnToWorld(v), true
	case moved:
		return frame.ToLocal(v), true
	}
	return frame.TurnToLocal(v), true
}
