// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

// The long functions of this file follow the client's own functions step by step.

// A mesh contact's manifolds: the triangles' manifolds clustered by normal.

const (
	clusterCos            = faceCos // a normal more than 5 degrees from every cluster starts a new one
	clusters              = 3
	clusterRounds         = 4
	keep          float32 = 0.99000001    // a later candidate point must be 1 % better
	spread        float32 = 0.00039999999 // 2 cm squared / an area of 4 cm2
)

// pick is points[i], where a negative index counts from the end as Python's does.
func pick(points []Point, i int) Point {
	if i < 0 {
		i += len(points)
	}
	return points[i]
}

// ReducePoints is at most four of a cluster's points: the one farthest along a tangent, the one
// farthest from it, the one making the largest area with those two, the one farthest outside their triangle; a
// candidate must beat the last best by 1 %.
func ReducePoints(normal V3, points []Point) []Point {
	if len(points) == 0 {
		return nil
	}
	nx, ny, nz := normal[0], normal[1], normal[2]
	minusX := zeroMinus(nx)
	var tangent V3
	if maxps(zeroMinus(ny), ny) > 0.5 {
		tangent = V3{ny, minusX, 0}
	} else {
		tangent = V3{nz, 0, minusX}
	}
	tangent = normalize(tangent)
	best, first := float32(-fltMax), -1
	for k, p := range points {
		value := dotYX(tangent, p.Position)
		if float32(value*keep) > best {
			best, first = value, k
		}
	}
	out := make([]Point, 1, 4) // at most four: one list, not one for each point added
	out[0] = pick(points, first)
	p1 := pick(points, first).Position
	best, second := float32(-fltMax), -1
	for k, p := range points {
		d := sub(p.Position, p1)
		value := dotYX(d, d)
		if float32(value*keep) > best {
			best, second = value, k
		}
	}
	if !(best >= spread) {
		return out
	}
	out = append(out, pick(points, second))
	p2 := pick(points, second).Position
	e := sub(p2, p1)
	best, third := float32(-fltMax), -1
	for k, p := range points {
		value := abs32(dotYX(cross(e, sub(p.Position, p1)), normal))
		if float32(value*keep) > best {
			best, third = value, k
		}
	}
	if !(best >= spread) {
		return out
	}
	out = append(out, pick(points, third))
	p3 := pick(points, third).Position
	area := dotYX(cross(e, sub(p3, p1)), normal)
	inverse := 1.0 / area
	e32, e13 := sub(p3, p2), sub(p1, p3)
	best, fourth := float32(fltMax), -1
	for k, point := range points {
		p := point.Position
		a := dotYX(cross(e32, sub(p, p2)), normal)
		b := dotYX(cross(e13, sub(p, p3)), normal)
		c := dotYX(cross(e, sub(p, p1)), normal)
		value := minps(float32(a*inverse), minps(float32(b*inverse), float32(c*inverse)))
		if float32(value*keep) < best {
			best, fourth = value, k
		}
	}
	if best > 0 || !(abs32(float32(area*best)) >= spread) {
		return out
	}
	return append(out, pick(points, fourth))
}

// ClusterManifolds is the mesh contact's manifolds from its triangles': up to three normals (k-means on the
// sphere, at most four rounds), each with the reduced points of the triangles nearest to it.
func ClusterManifolds(manifolds []Manifold) []Manifold {
	count := len(manifolds)
	if count == 0 {
		return nil
	}
	var repRoom, sumRoom [clusters]V3 // reps and sums: no more than clusters normals, on the stack
	reps := append(repRoom[:0], manifolds[0].Normal)
	for _, m := range manifolds[1:] {
		if len(reps) >= clusters {
			break
		}
		best := float32(-fltMax)
		for _, rep := range reps {
			best = maxps(best, dotYX(m.Normal, rep))
		}
		if !(best >= clusterCos) {
			reps = append(reps, m.Normal)
		}
	}
	var assignedRoom [32]int
	var assigned []int
	if count <= len(assignedRoom) {
		assigned = assignedRoom[:count]
	} else {
		assigned = make([]int, count)
	}
	for i := range assigned {
		assigned[i] = -1
	}
	for round := 0; round < clusterRounds; round++ {
		sums := sumRoom[:len(reps)]
		clear(sums)
		changed := false
		for i, m := range manifolds {
			best, nearest := float32(-fltMax), 0
			for j, rep := range reps {
				length := dot(rep, rep)
				if length == 0 || length != length {
					continue
				}
				value := dotYX(m.Normal, rep)
				if value > best {
					best, nearest = value, j
				}
			}
			sums[nearest] = add(m.Normal, sums[nearest])
			if assigned[i] != nearest {
				assigned[i] = nearest
				changed = true
			}
		}
		if !changed {
			break
		}
		for j, s := range sums { // the new normals in place of the old, which sums no longer needs
			reps[j] = V3{}
			if float64(dot(s, s)) > tiny {
				reps[j] = normalize(s)
			}
		}
	}
	var groupRoom [clusters][]Point
	groups := groupRoom[:len(reps)]
	for i, m := range manifolds {
		groups[assigned[i]] = append(groups[assigned[i]], m.Points...)
	}
	out := make([]Manifold, 0, len(groups))
	for j, group := range groups {
		if len(group) > 0 {
			out = append(out, Manifold{Normal: reps[j], Points: ReducePoints(reps[j], group)})
		}
	}
	return out
}
