// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Aimer is a world that knows where an entity looks: its eyes and the direction of its view, false when it does not know the entity.
type Aimer interface {
	Aim(entity uint32) (eye, direction expr.Vec3, ok bool)
}

func registerSpray(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &spray{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateSprayEffect)
}

// spray is STUStatescriptStateSprayEffect (0x2CF n2), the state that puts a spray on the map. Its enter casts one ray from the eyes
// along the view, m_sprayDistance long (4.5 in the data; HYPOTHESIS: metres), and what the ray meets is what the clients draw the
// decal from (Payload). A hit follows m_onSucceedPlug (the hit's effects, the message to the hero
// itself, the client-only rest), a miss m_onFailPlug.
type spray struct {
	runtime.Base
	hit    bool
	point  expr.Vec3
	normal expr.Vec3
	dir    expr.Vec3
}

func (s *spray) OnEnter() {
	reach := expr.Float(s.EvalField(stuname.M_sprayDistance, false))

	hit := false
	var pt, norm, dir expr.Vec3

	if aimer, ok := s.Inst.Comp.World.(Aimer); ok && reach > 0 {
		if eye, direction, ok := aimer.Aim(s.Inst.Comp.Entity); ok &&
			length3(direction) > 1e-9 {

			pt, norm, hit = s.Inst.Comp.World.Cast(eye, direction, reach, 0) // the class has no filter field (the schema's STUStatescriptStateSprayEffect)
			dir = direction

			if hit {
				nlen := length3(norm)
				if nlen > 1e-9 {
					// Normalize the surface normal.
					norm.X /= nlen
					norm.Y /= nlen
					norm.Z /= nlen

					// Make the normal face against the incoming ray.
					if norm.X*direction.X+
						norm.Y*direction.Y+
						norm.Z*direction.Z > 0 {
						norm.X = -norm.X
						norm.Y = -norm.Y
						norm.Z = -norm.Z
					}
				} else {
					// Invalid normal: don't generate bogus angles.
					hit = false
				}
			}
		}
	}

	// the owner's client does not run this enter for the server's record (HYPOTHESIS, 0x97F950: Component.ForOwner), so the
	// effects the plugs play (n8's hit sound, n3's miss sound) reach it only as run items of its own frames
	if hit {
		s.point, s.normal, s.dir, s.hit = pt, norm, dir, true
		s.Inst.Comp.ForOwner(func() { s.Inst.Follow(s.Node, stuname.M_onSucceedPlug, s.State) })
	} else {
		s.Inst.Comp.ForOwner(func() { s.Inst.Follow(s.Node, stuname.M_onFailPlug, s.State) })
		if !s.hit {
			s.RequestFinish(0)
		}
	}
}

func (s *spray) Reentry() {
	s.Counter = (s.Counter + 1) & 0xFFFF
	s.Inst.StateChanges++
	s.OnEnter()
}

// direction packs a direction as the client's payload does (0xDB1050; read back by 0xDB1360): its yaw atan2(x, z) and
// its pitch asin(y), each as round(angle * 65536 / range) + 0x8000 in 16 bits, the yaw over 2π, the pitch over π.
func direction(v expr.Vec3) (yaw, pitch int) {
	v = normalize(v)
	y, p := 0.0, 0.0
	if v.X != 0 || v.Z != 0 {
		y = math.Atan2(v.X, v.Z)
	}
	switch {
	case v.Y > 0.9998455:
		p = math.Pi / 2
	case v.Y < -0.9998455:
		p = -math.Pi / 2
	default:
		p = float64(clientmath.Asinf(float32(v.Y)))
	}
	return angle16(y * 32768 / math.Pi), angle16(p * 65536 / math.Pi)
}

func angle16(units float64) int {
	return min(max(int(math.Round(units))+0x8000, 0), 0xFFFF)
}

func normalize(v expr.Vec3) expr.Vec3 {
	l := length3(v)
	if l < 1e-9 {
		return v
	}
	return expr.Vec3{X: v.X / l, Y: v.Y / l, Z: v.Z / l}
}

// surfaceGap lifts the decal's position off the collision plane (metres), so the drawn wall does not hide it.
const surfaceGap = 0.05

// Payload is the hit as the client places the decal from it (0x98A070): v0/v1 the spray's aim, v2-v4 its position,
// v5/v6 the surface's normal, out of it. The client's decal frame (0x5F3BB0) takes the normal as its Y axis (a floor's
// decal in the identity frame) and Z = normalize(normalize(aim × Y) × normal), the image's down: a wall's spray stands
// upright and a floor's reads from where the sprayer stands. An inward normal turned the image upside down.
func (s *spray) Payload() runtime.Payload {
	if !s.hit {
		return runtime.Payload{"a": 0}
	}
	n := normalize(s.normal)
	pt := expr.Vec3{
		X: s.point.X + n.X*surfaceGap,
		Y: s.point.Y + n.Y*surfaceGap,
		Z: s.point.Z + n.Z*surfaceGap,
	}
	aimYaw, aimPitch := direction(s.dir)
	normalYaw, normalPitch := direction(n)
	return runtime.Payload{
		"a":          1,
		"v0":         aimYaw,
		"v1":         aimPitch,
		"v2":         int(math.Float32bits(float32(pt.X))),
		"v3":         int(math.Float32bits(float32(pt.Y))),
		"v4":         int(math.Float32bits(float32(pt.Z))),
		"v5":         normalYaw,
		"v6":         normalPitch,
		"has_entity": 0,
		"g":          0,
	}
}

func length3(v expr.Vec3) float64 { return math.Sqrt(v.X*v.X + v.Y*v.Y + v.Z*v.Z) }
