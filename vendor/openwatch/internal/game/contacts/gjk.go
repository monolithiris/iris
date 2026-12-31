// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

// The long functions of this file follow the client's own functions step by step.

import "math"

// The GJK distance and the simplex solvers it shares with the shape cast.

// Cache is the simplex a GJK call ends with, to warm start the next call for the same pair: the metric of the
// simplex and the vertex indexes in A and B (255: none).
type Cache struct {
	Metric float32
	A, B   [4]int
}

// NoCache starts a search from scratch.
var NoCache = Cache{A: [4]int{255, 255, 255, 255}}

// Exit codes of the search.
const (
	exitNoProgress = 5
	exitDuplicate  = 2
	exitLimit      = 0
	exitTiny       = 3
	exitInside     = 4
	exitSolve      = 6
)

// vertex is a simplex vertex: w = wB - wA, the witnesses on A and B, the barycentric weight a and the indexes.
type vertex struct {
	w, wa, wb V3
	a         float32
	ia, ib    int
}

// simplex has up to four vertices.
type simplex struct {
	v [4]vertex
	n int
}

// solve2 is the segment simplex: ok and the search direction.
func solve2(s *simplex) (bool, V3) {
	v1, v2 := &s.v[0], &s.v[1]
	w1, w2 := v1.w, v2.w
	e12 := sub(w2, w1)
	d12_2 := -dot(e12, w1)
	if d12_2 <= 0 {
		v1.a = 1
		s.n = 1
		return true, neg(w1)
	}
	d12_1 := dot(e12, w2)
	if d12_1 <= 0 {
		v2.a = 1
		s.v[0] = *v2
		s.n = 1
		return true, neg(w2)
	}
	total := d12_1 + d12_2
	if total <= 0 {
		return false, V3{}
	}
	r := recipEstimate(total)
	var inverse float32
	if float64(maxps(-total, total)) > tiny {
		inverse = float32(float32(2.0-float32(r*total)) * r)
	}
	s.n = 2
	v1.a = float32(inverse * d12_1)
	v2.a = float32(inverse * d12_2)
	return true, cross(cross(add(w2, w1), e12), e12)
}

// recip3 is 1/total as Solve3 refines rcpps: (r + r) - (r * r) * total.
func recip3(total float32) float32 {
	r := recipEstimate(total)
	return float32(r+r) - float32(float32(r*r)*total)
}

// solve3 is the triangle simplex.
func solve3(s *simplex) (bool, V3) {
	v1, v2, v3 := &s.v[0], &s.v[1], &s.v[2]
	w1, w2, w3 := v1.w, v2.w, v3.w
	e12 := sub(w2, w1)
	e13 := sub(w3, w1)
	d12_2 := -dot(e12, w1)
	d12_1 := dot(e12, w2)
	d13_2 := -dot(e13, w1)
	d13_1 := dot(e13, w3)
	e23 := sub(w3, w2)
	d23_2 := -dot(e23, w2)
	d23_1 := dot(e23, w3)
	n123 := cross(e12, e13)
	d123_1 := dot(cross(w2, w3), n123)
	d123_2 := dot(cross(w3, w1), n123)
	d123_3 := dot(cross(w1, w2), n123)
	if d12_2 <= 0 && d13_2 <= 0 {
		v1.a = 1
		s.n = 1
		return true, neg(w1)
	}
	if d12_1 <= 0 && d23_2 <= 0 {
		v2.a = 1
		s.v[0] = *v2
		s.n = 1
		return true, neg(w2)
	}
	if d13_1 <= 0 && d23_1 <= 0 {
		v3.a = 1
		s.v[0] = *v3
		s.n = 1
		return true, neg(w3)
	}
	if d12_1 > 0 && d12_2 > 0 && d123_3 <= 0 {
		s.n = 2
		inverse := recip3(d12_2 + d12_1)
		v2.a = float32(inverse * d12_2)
		v1.a = float32(inverse * d12_1)
		return true, cross(cross(add(w2, w1), e12), e12)
	}
	if d13_1 > 0 && d13_2 > 0 && d123_2 <= 0 {
		s.n = 2
		inverse := recip3(d13_2 + d13_1)
		v3.a = float32(inverse * d13_2)
		v1.a = float32(inverse * d13_1)
		s.v[1] = *v3
		return true, cross(cross(add(w3, w1), e13), e13)
	}
	if d23_1 > 0 && d23_2 > 0 && d123_1 <= 0 {
		s.n = 2
		inverse := recip3(d23_2 + d23_1)
		v3.a = float32(inverse * d23_2)
		v2.a = float32(inverse * d23_1)
		s.v[0] = *v3
		return true, cross(cross(add(w3, w2), e23), e23)
	}
	total := float32(d123_2+d123_1) + d123_3
	if total <= 0 {
		return false, V3{}
	}
	s.n = 3
	inverse := recip3(total)
	v1.a = float32(inverse * d123_1)
	v2.a = float32(inverse * d123_2)
	v3.a = float32(inverse * d123_3)
	n := n123
	t := -dot(add(add(w2, w1), w3), n)
	if t > 0 {
		return true, n
	}
	return true, neg(n)
}

// solve4 is the tetrahedron simplex.
func solve4(s *simplex) (bool, V3) {
	w1, w2, w3, w4 := s.v[0].w, s.v[1].w, s.v[2].w, s.v[3].w
	if dot(cross(sub(w2, w1), sub(w3, w1)), sub(w1, w4)) < 0 {
		s.v[1], s.v[2] = s.v[2], s.v[1]
		w2, w3 = w3, w2
	}
	v1, v2, v3, v4 := &s.v[0], &s.v[1], &s.v[2], &s.v[3]
	e12 := sub(w2, w1)
	e23 := sub(w3, w2)
	d12_2 := -dot(e12, w1)
	d12_1 := dot(e12, w2)
	e13 := sub(w3, w1)
	d13_2 := -dot(e13, w1)
	d13_1 := dot(e13, w3)
	e14 := sub(w4, w1)
	d14_2 := -dot(e14, w1)
	d14_1 := dot(e14, w4)
	d23_2 := -dot(e23, w2)
	e24 := sub(w4, w2)
	e34 := sub(w4, w3)
	d23_1 := dot(e23, w3)
	d24_2 := -dot(e24, w2)
	d24_1 := dot(e24, w4)
	d34_2 := -dot(e34, w3)
	d34_1 := dot(e34, w4)
	n234 := cross(e24, e23)
	f234_2 := dot(cross(w4, w3), n234)
	f234_4 := dot(cross(w3, w2), n234)
	f234_3 := dot(cross(w2, w4), n234)
	n134 := cross(e13, e14)
	f134_1 := dot(cross(w3, w4), n134)
	f134_3 := dot(cross(w4, w1), n134)
	f134_4 := dot(cross(w1, w3), n134)
	n124 := cross(e14, e12)
	f124_1 := dot(cross(w4, w2), n124)
	f124_4 := dot(cross(w2, w1), n124)
	f124_2 := dot(cross(w1, w4), n124)
	n123 := cross(e12, e13)
	f123_1 := dot(cross(w2, w3), n123)
	f123_2 := dot(cross(w3, w1), n123)
	f123_3 := dot(cross(w1, w2), n123)
	s234 := add(add(w3, w2), w4)
	v234 := dot(s234, n234)
	s134 := add(add(w3, w1), w4)
	v134 := dot(s134, n134)
	v124 := dot(add(add(w4, w1), w2), n124)
	s123 := add(add(w2, w1), w3)
	v123 := dot(s123, n123)
	if d12_2 <= 0 && d13_2 <= 0 && d14_2 <= 0 {
		v1.a = 1
		s.n = 1
		return true, neg(w1)
	}
	if d12_1 <= 0 && d23_2 <= 0 && d24_2 <= 0 {
		v2.a = 1
		s.v[0] = *v2
		s.n = 1
		return true, neg(w2)
	}
	if d13_1 <= 0 && d23_1 <= 0 && d34_2 <= 0 {
		v3.a = 1
		s.v[0] = *v3
		s.n = 1
		return true, neg(w3)
	}
	if d14_1 <= 0 && d24_1 <= 0 && d34_1 <= 0 {
		v4.a = 1
		s.v[0] = *v4
		s.n = 1
		return true, neg(w4)
	}
	if d12_1 > 0 && d12_2 > 0 && f123_3 <= 0 && f124_4 <= 0 {
		s.n = 2
		inverse := 1.0 / float32(d12_2+d12_1)
		v2.a = float32(inverse * d12_2)
		v1.a = float32(inverse * d12_1)
		return true, cross(cross(add(w2, w1), e12), e12)
	}
	if d13_1 > 0 && d13_2 > 0 && f123_2 <= 0 && f134_4 <= 0 {
		s.n = 2
		inverse := 1.0 / float32(d13_2+d13_1)
		v3.a = float32(inverse * d13_2)
		v1.a = float32(inverse * d13_1)
		s.v[1] = *v3
		return true, cross(cross(add(w3, w1), e13), e13)
	}
	if d14_1 > 0 && d14_2 > 0 && f134_3 <= 0 && f124_2 <= 0 {
		s.n = 2
		inverse := 1.0 / float32(d14_2+d14_1)
		v4.a = float32(inverse * d14_2)
		v1.a = float32(inverse * d14_1)
		s.v[1] = *v4
		return true, cross(cross(add(w4, w1), e14), e14)
	}
	if d23_1 > 0 && d23_2 > 0 && f123_1 <= 0 && f234_4 <= 0 {
		s.n = 2
		inverse := 1.0 / float32(d23_2+d23_1)
		v3.a = float32(inverse * d23_2)
		v2.a = float32(inverse * d23_1)
		s.v[0] = *v3
		return true, cross(cross(add(w3, w2), e23), e23)
	}
	if d24_1 > 0 && d24_2 > 0 && f124_1 <= 0 && f234_3 <= 0 {
		s.n = 2
		inverse := 1.0 / float32(d24_2+d24_1)
		v4.a = float32(inverse * d24_2)
		v2.a = float32(inverse * d24_1)
		s.v[0] = *v4
		return true, cross(cross(add(w4, w2), e24), e24)
	}
	if d34_1 > 0 && d34_2 > 0 && f134_1 <= 0 && f234_2 <= 0 {
		s.n = 2
		inverse := 1.0 / float32(d34_2+d34_1)
		v4.a = float32(inverse * d34_2)
		v3.a = float32(inverse * d34_1)
		a, b := *v3, *v4
		s.v[0], s.v[1] = a, b
		return true, cross(cross(add(w4, w3), e34), e34)
	}
	if v234 <= 0 && f234_2 > 0 && f234_4 > 0 && f234_3 > 0 {
		s.n = 3
		inverse := 1.0 / float32(float32(f234_4+f234_2)+f234_3)
		v4.a = float32(inverse * f234_4)
		v2.a = float32(inverse * f234_2)
		v3.a = float32(inverse * f234_3)
		s.v[0] = *v4
		n := cross(e23, e34)
		if -dot(s234, n) > 0 {
			return true, n
		}
		return true, neg(n)
	}
	if v134 <= 0 && f134_1 > 0 && f134_3 > 0 && f134_4 > 0 {
		s.n = 3
		inverse := 1.0 / float32(float32(f134_3+f134_1)+f134_4)
		v1.a = float32(inverse * f134_1)
		v4.a = float32(inverse * f134_4)
		v3.a = float32(inverse * f134_3)
		s.v[1] = *v4
		n := cross(e13, e34)
		if -dot(s134, n) > 0 {
			return true, n
		}
		return true, neg(n)
	}
	if v124 <= 0 && f124_1 > 0 && f124_4 > 0 && f124_2 > 0 {
		s.n = 3
		inverse := 1.0 / float32(float32(f124_4+f124_1)+f124_2)
		v1.a = float32(inverse * f124_1)
		v4.a = float32(inverse * f124_4)
		v2.a = float32(inverse * f124_2)
		s.v[2] = *v4
		n := cross(e12, e14)
		if -dot(add(add(w2, w1), w4), n) > 0 {
			return true, n
		}
		return true, neg(n)
	}
	if v123 <= 0 && f123_1 > 0 && f123_2 > 0 && f123_3 > 0 {
		s.n = 3
		inverse := 1.0 / float32(float32(f123_2+f123_1)+f123_3)
		v1.a = float32(inverse * f123_1)
		v2.a = float32(inverse * f123_2)
		v3.a = float32(inverse * f123_3)
		n := cross(e12, e13)
		if -dot(s123, n) > 0 {
			return true, n
		}
		return true, neg(n)
	}
	total := float32(float32(v134+v234)+v124) + v123
	if total <= 0 {
		return false, V3{}
	}
	inverse := 1.0 / total
	s.n = 4
	v1.a = float32(inverse * v234)
	v2.a = float32(inverse * v134)
	v3.a = float32(inverse * v124)
	v4.a = float32(inverse * v123)
	return true, V3{}
}

// solve runs the solver of the simplex's size; sizes without one are ok with no direction.
func solve(s *simplex) (ok, has bool, d V3) {
	switch s.n {
	case 2:
		ok, d = solve2(s)
		return ok, true, d
	case 3:
		ok, d = solve3(s)
		return ok, true, d
	case 4:
		ok, d = solve4(s)
		return ok, true, d
	}
	return true, false, V3{}
}

func (s *simplex) closest() V3 {
	if s.n == 1 {
		return s.v[0].w
	}
	p := add(scale(s.v[0].w, s.v[0].a), scale(s.v[1].w, s.v[1].a))
	if s.n >= 3 {
		p = add(p, scale(s.v[2].w, s.v[2].a))
	}
	if s.n == 4 {
		p = add(p, scale(s.v[3].w, s.v[3].a))
	}
	return p
}

// witness is the closest points on A and B.
func (s *simplex) witness() (V3, V3) {
	if s.n == 1 {
		return s.v[0].wa, s.v[0].wb
	}
	if s.n < 2 || s.n > 4 {
		return V3{}, V3{}
	}
	pa := add(scale(s.v[0].wa, s.v[0].a), scale(s.v[1].wa, s.v[1].a))
	pb := add(scale(s.v[0].wb, s.v[0].a), scale(s.v[1].wb, s.v[1].a))
	for k := 2; k < s.n; k++ {
		pa = add(pa, scale(s.v[k].wa, s.v[k].a))
		pb = add(pb, scale(s.v[k].wb, s.v[k].a))
	}
	return pa, pb
}

func (s *simplex) metric() float32 {
	switch s.n {
	case 2:
		e := sub(s.v[1].w, s.v[0].w)
		return dot(e, e)
	case 3:
		c := cross(sub(s.v[2].w, s.v[0].w), sub(s.v[1].w, s.v[0].w))
		return dot(c, c)
	case 4:
		c := cross(sub(s.v[2].w, s.v[0].w), sub(s.v[1].w, s.v[0].w))
		return dot(c, sub(s.v[3].w, s.v[0].w))
	}
	return 0
}

func (s *simplex) cache() Cache {
	c := Cache{Metric: s.metric()}
	for k := 0; k < 4; k++ {
		if k < s.n {
			c.A[k], c.B[k] = s.v[k].ia, s.v[k].ib
		} else {
			c.A[k], c.B[k] = 255, 0
		}
	}
	return c
}

// Distance is what GJK returns: the closest points on A and B, the unit normal from A to B (of the last search),
// the distance between the points, the cache to start from next time and how it ended.
type Distance struct {
	Cache      Cache
	Distance   float32 // +Inf when the result is beyond the reach
	Lower      float64 // a lower bound of the distance
	Normal     V3
	PointA     V3
	PointB     V3
	Iterations int
	Exit       int
}

// farSlack is the metres a distance over the reach is over it whatever the last bits.
const farSlack = 1e-3

// gjkRoom is how many points of a shape gjk keeps in arrays of its own rather than on the heap.
const gjkRoom = 16

// pointsIn is n zeroed points: room's when they fit (room is zero), else made.
func pointsIn(room []V3, n int) []V3 {
	if n <= len(room) {
		return room[:n]
	}
	return make([]V3, n)
}

// gjk is the distance between the convex hulls of two point sets, both given in one frame (the engine's identity
// transforms). cache is from the last call for this pair. With a reach (hasReach), a result clearly beyond it
// skips the witness points and the normal (the caller reads only the cache): distance infinity.
func gjk(pointsA []V3, pointsB []V3, cache Cache, reach float32, hasReach bool) Distance {
	origin := identityPoint(pointsB[0])
	var roomA, roomB, roomSpread [gjkRoom]V3 // on the stack for the shapes that fit (a triangle, a capsule, a small hull)
	a := pointsIn(roomA[:], len(pointsA))
	for i, p := range pointsA {
		a[i] = sub(identityPoint(p), origin)
	}
	b := pointsIn(roomB[:], len(pointsB))
	for i := 1; i < len(pointsB); i++ {
		b[i] = sub(identityPoint(pointsB[i]), origin)
	}
	a0 := a[0]
	spreadA := pointsIn(roomSpread[:], len(a))[:0]
	for _, p := range a[1:] {
		spreadA = append(spreadA, sub(p, a0))
	}
	var s simplex
	for k := 0; k < 4; k++ {
		if cache.A[k] == 255 {
			break
		}
		s.n++
	}
	for k := 0; k < s.n; k++ {
		wa, wb := a[cache.A[k]], b[cache.B[k]]
		s.v[k] = vertex{w: sub(wb, wa), wa: wa, wb: wb, ia: cache.A[k], ib: cache.B[k]}
	}
	keep := s.n == 1
	if s.n > 1 {
		now := s.metric()
		keep = now >= float32(cache.Metric*0.25) && float32(cache.Metric*4.0) >= now && float64(now) >= epsilon
	}
	if !keep {
		s = simplex{n: 1}
		s.v[0] = vertex{w: sub(b[0], a[0]), wa: a[0], wb: b[0]}
	}
	var normal V3
	backup := s
	previous := float32(fltMax)
	iterations := 0
	exit := 0
	for {
		var saved [4][2]int
		for k := 0; k < s.n; k++ {
			saved[k] = [2]int{s.v[k].ia, s.v[k].ib}
		}
		savedN := s.n
		var d V3
		if s.n == 1 {
			d = neg(s.v[0].w)
		} else {
			ok, has, dir := solve(&s)
			if !ok {
				exit = exitSolve
				s = backup
				break
			}
			if has {
				d = dir
			}
		}
		p := s.closest()
		distanceSq := dot(p, p)
		if previous <= distanceSq {
			exit = exitNoProgress
			s = backup
			break
		}
		if s.n == 4 {
			normal = V3{}
			exit = exitInside
			break
		}
		if !(float64(dot(d, d)) > tiny) {
			exit = exitTiny
			s = backup
			break
		}
		normal = neg(d)
		var best float32
		indexA := 0
		for k, spread := range spreadA {
			value := dot(spread, normal)
			if best < value {
				best, indexA = value, k+1
			}
		}
		best = 0
		indexB := 0
		for k := 1; k < len(b); k++ {
			value := dot(b[k], d)
			if best < value {
				best, indexB = value, k
			}
		}
		wa, wb := a[indexA], b[indexB]
		s.v[s.n] = vertex{w: sub(wb, wa), wa: wa, wb: wb, ia: indexA, ib: indexB}
		iterations++
		dup := false
		for k := 0; k < savedN; k++ {
			if saved[k] == [2]int{indexA, indexB} {
				dup = true
			}
		}
		if dup {
			exit = exitDuplicate
			break
		}
		if iterations == 20 {
			normal = neg(d)
			exit = exitLimit
			break
		}
		backup = s
		s.n++
		previous = distanceSq
	}
	var out Distance
	out.Iterations, out.Exit = iterations, exit
	if hasReach {
		p := s.closest()
		far := dot(p, p)
		limit := float64(reach) + farSlack
		if float64(far) > limit*limit {
			out.Distance = float32(math.Inf(1))
			out.Lower = math.Sqrt(float64(far))
			out.Cache = s.cache()
			return out
		}
	}
	pa, pb := s.witness()
	gap := sub(pb, pa)
	out.Distance = float32(math.Sqrt(float64(dot(gap, gap))))
	out.Lower = float64(out.Distance)
	out.PointA = add(pa, origin)
	out.PointB = add(pb, origin)
	out.Cache = s.cache()
	if float64(dot(normal, normal)) > tiny {
		out.Normal = normalize(normal)
	}
	return out
}
