// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import "math"

// Face is a map triangle near a point: its unit normal (by its winding, a degenerate one's zero), its surface bits and
// the squared distance from the point to its nearest point.
type Face struct {
	Normal    [3]float64
	Surface   uint16
	Distance2 float64
}

// FacesNear are the map's triangles of the category within radius of the point, in the grid's order (the columns the
// point's box covers, then the big triangles), each once. The placement aim's floor test reads them ('s query of
// the triangles within 0.05 m of the sample's floor point, placement.FaceProber).
func (w *World) FacesNear(at [3]float64, radius float64, category int) []Face {
	if w == nil {
		return nil
	}
	low := [3]float64{at[0] - radius, at[1] - radius, at[2] - radius}
	high := [3]float64{at[0] + radius, at[1] + radius, at[2] + radius}
	var out []Face
	seen := map[int32]bool{}
	take := func(t *triangle) {
		if !t.inBox(low, high, category) || seen[t.number] {
			return
		}
		seen[t.number] = true
		d2 := t.distance2(at)
		if d2 > radius*radius {
			return
		}
		nx, ny, nz, _ := t.plane()
		out = append(out, Face{Normal: [3]float64{nx, ny, nz}, Surface: t.surface, Distance2: d2})
	}
	for i := int(math.Floor(low[0] / cell)); i <= int(math.Floor(high[0]/cell)); i++ {
		for j := int(math.Floor(low[2] / cell)); j <= int(math.Floor(high[2]/cell)); j++ {
			for _, n := range w.grid[columnKey{i, j}] {
				take(&w.tris[n])
			}
		}
	}
	for _, t := range w.bigTri {
		take(t)
	}
	return out
}

// distance2 is the squared distance from the point to the triangle (its nearest point, Ericson's region test).
func (t *triangle) distance2(p [3]float64) float64 {
	a, b, c := [3]float64{t.ax, t.ay, t.az}, [3]float64{t.bx, t.by, t.bz}, [3]float64{t.cx, t.cy, t.cz}
	sub := func(u, v [3]float64) [3]float64 { return [3]float64{u[0] - v[0], u[1] - v[1], u[2] - v[2]} }
	dot := func(u, v [3]float64) float64 { return u[0]*v[0] + u[1]*v[1] + u[2]*v[2] }
	along := func(o, d [3]float64, s float64) [3]float64 {
		return [3]float64{o[0] + d[0]*s, o[1] + d[1]*s, o[2] + d[2]*s}
	}
	ab, ac, ap := sub(b, a), sub(c, a), sub(p, a)
	near := func() [3]float64 {
		d1, d2 := dot(ab, ap), dot(ac, ap)
		if d1 <= 0 && d2 <= 0 {
			return a
		}
		bp := sub(p, b)
		d3, d4 := dot(ab, bp), dot(ac, bp)
		if d3 >= 0 && d4 <= d3 {
			return b
		}
		if vc := d1*d4 - d3*d2; vc <= 0 && d1 >= 0 && d3 <= 0 {
			return along(a, ab, d1/(d1-d3))
		}
		cp := sub(p, c)
		d5, d6 := dot(ab, cp), dot(ac, cp)
		if d6 >= 0 && d5 <= d6 {
			return c
		}
		if vb := d5*d2 - d1*d6; vb <= 0 && d2 >= 0 && d6 <= 0 {
			return along(a, ac, d2/(d2-d6))
		}
		if va := d3*d6 - d5*d4; va <= 0 && d4-d3 >= 0 && d5-d6 >= 0 {
			return along(b, sub(c, b), (d4-d3)/((d4-d3)+(d5-d6)))
		}
		va, vb, vc := d3*d6-d5*d4, d5*d2-d1*d6, d1*d4-d3*d2
		denom := 1 / (va + vb + vc)
		v, w := vb*denom, vc*denom
		return [3]float64{a[0] + ab[0]*v + ac[0]*w, a[1] + ab[1]*v + ac[1]*w, a[2] + ab[2]*v + ac[2]*w}
	}()
	d := sub(p, near)
	return dot(d, d)
}
