// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"math"

	"openwatch/internal/vec"
)

// Triangle is a ground-probe triangle in float64, as the probe's grid keeps it, with the mask of the shape it
// comes from.
type Triangle struct {
	A, B, C [3]float64
	Mask    int
}

func wide(v Vec) [3]float64 { return [3]float64{float64(v[0]), float64(v[1]), float64(v[2])} }

// ShapeTriangles is a shape as model-space triangles for the ground probe; polytopes as the fans of their faces,
// capsules and spheres as prisms.
func ShapeTriangles(s Shape) []Triangle {
	switch s.Kind {
	case Mesh:
		out := make([]Triangle, len(s.Records))
		for i, r := range s.Records {
			out[i] = Triangle{wide(s.Vertices[r.A]), wide(s.Vertices[r.B]), wide(s.Vertices[r.C]), int(r.Mask)}
		}
		return out
	case Hull:
		var out []Triangle
		for _, first := range s.Faces {
			var loop []Vec
			edge := first
			for range s.Half {
				e := s.Half[edge]
				loop = append(loop, s.Vertices[e.Origin])
				edge = e.Next
				if edge == first {
					break
				}
			}
			for k := 1; k+1 < len(loop); k++ {
				out = append(out, Triangle{wide(loop[0]), wide(loop[k]), wide(loop[k+1]), s.Mask})
			}
		}
		return out
	case Capsule:
		return withMask(Prism(wide(s.A), wide(s.B), float64(s.Radius), Sides), s.Mask)
	}
	c := wide(s.Centre)
	return withMask(Prism(c, c, float64(s.Radius), Sides), s.Mask)
}

func withMask(tris [][3][3]float64, mask int) []Triangle {
	out := make([]Triangle, len(tris))
	for i, t := range tris {
		out[i] = Triangle{t[0], t[1], t[2], mask}
	}
	return out
}

// Prism is a capsule (or a sphere, a == b) as a closed prism around its segment that its round parts touch: the
// ends pushed out by the radius, the sides tangent to the radius.
func Prism(a, b [3]float64, radius float64, sides int) [][3][3]float64 {
	axis := [3]float64{b[0] - a[0], b[1] - a[1], b[2] - a[2]}
	length := vec.Length(axis)
	if length > 1e-6 {
		axis = [3]float64{axis[0] / length, axis[1] / length, axis[2] / length}
	} else {
		axis = [3]float64{0, 1, 0}
	}
	for i := 0; i < 3; i++ {
		a[i] = a[i] - axis[i]*radius
		b[i] = b[i] + axis[i]*radius
	}
	u := [3]float64{1, 0, 0}
	if !(math.Abs(axis[0]) < 0.9) {
		u = [3]float64{0, 1, 0}
	}
	dot := u[0]*axis[0] + u[1]*axis[1] + u[2]*axis[2]
	for i := 0; i < 3; i++ {
		u[i] = u[i] - axis[i]*dot
	}
	norm := vec.Length(u)
	for i := 0; i < 3; i++ {
		u[i] /= norm
	}
	v := [3]float64{axis[1]*u[2] - axis[2]*u[1], axis[2]*u[0] - axis[0]*u[2], axis[0]*u[1] - axis[1]*u[0]}
	reach := radius / math.Cos(math.Pi/float64(sides))
	ringA := make([][3]float64, sides)
	ringB := make([][3]float64, sides)
	for k := 0; k < sides; k++ {
		angle := 2 * math.Pi * float64(k) / float64(sides)
		for i := 0; i < 3; i++ {
			offset := reach * (math.Cos(angle)*u[i] + math.Sin(angle)*v[i])
			ringA[k][i] = a[i] + offset
			ringB[k][i] = b[i] + offset
		}
	}
	var out [][3][3]float64
	for k := 0; k < sides; k++ {
		j := (k + 1) % sides
		out = append(out, [3][3]float64{ringA[k], ringA[j], ringB[j]}, [3][3]float64{ringA[k], ringB[j], ringB[k]})
	}
	for k := 1; k < sides-1; k++ {
		out = append(out, [3][3]float64{ringA[0], ringA[k], ringA[k+1]}, [3][3]float64{ringB[0], ringB[k+1], ringB[k]})
	}
	return out
}

// rotate is a vector turned by a quaternion in double precision (the placeable's frame as the probe sees it).
func rotate(q Quat, v [3]float64) [3]float64 {
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	vx, vy, vz := v[0], v[1], v[2]
	tx, ty, tz := 2*(float64(y*vz)-float64(z*vy)), 2*(float64(z*vx)-float64(x*vz)), 2*(float64(x*vy)-float64(y*vx))
	return [3]float64{
		vx + float64(w*tx) + (float64(y*tz) - float64(z*ty)),
		vy + float64(w*ty) + (float64(z*tx) - float64(x*tz)),
		vz + float64(w*tz) + (float64(x*ty) - float64(y*tx)),
	}
}

// Place is a model-space point in the world: times the placeable's scale, turned by its rotation, moved by its
// translation (all in double precision).
func Place(p [3]float64, translation, scale Vec, rotation Quat) [3]float64 {
	scaled := [3]float64{p[0] * float64(scale[0]), p[1] * float64(scale[1]), p[2] * float64(scale[2])}
	r := rotate(rotation, scaled)
	return [3]float64{r[0] + float64(translation[0]), r[1] + float64(translation[1]), r[2] + float64(translation[2])}
}
