// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

// The long functions of this file follow the client's own functions step by step.

import "math"

// The sweep when the engine moves a body.

const (
	castTolerance  float32 = 0.00124999997
	castSlop               = touch // the target distance shrinks to 5 mm under an initial overlap
	castDeep       float32 = 9.99999975e-05
	castIterations         = 20
)

// CastResult is what a full shape cast writes: the fraction, the point and the
// normal.
type CastResult struct {
	Fraction float32
	Point    V3
	Normal   V3
}

// CastOptions are the cast's flags. HitTouching and Shrink are the input's +0xA0 / +0xA1 (the mover's sweeps: 0 /
// 1).
type CastOptions struct {
	HitTouching bool
	Shrink      bool
}

// castClosest is the simplex's closest point as the cast sums it: w2 a2 + a1 w1, then + w3 a3, + w4 a4.
func castClosest(s *simplex) V3 {
	if s.n == 1 {
		return s.v[0].w
	}
	if s.n < 2 || s.n > 4 {
		return V3{}
	}
	p := add(scale(s.v[1].w, s.v[1].a), scale(s.v[0].w, s.v[0].a))
	for k := 2; k < s.n; k++ {
		p = add(p, scale(s.v[k].w, s.v[k].a))
	}
	return p
}

// castPoints is how many points of a shape ShapeCast keeps on the stack (a triangle's three, a sweep's one or two, the ground
// probe's disc: mover.discPoints).
const castPoints = 16

// ShapeCast is the fraction of translation B can move before it comes within the target distance of A (the
// radii, each at least 1 cm, less 1 cm), or ok false when it does not within tMax (GJK ray cast). Each point set
// goes through its body's frame (nil: the identity), as the cast's input +0x40..+0x70. With full, the result
// also has the point and normal: the normal is the last search direction normalised (from A toward B; minus the
// translation's direction when that is 0), the point A's witness pushed out by A's radius along it (on A's surface
// with its 1 cm). Checked against the client's own function: 6000 casts, fraction, point and normal bit for bit.
func ShapeCast(pointsA []V3, radiusA float32, pointsB []V3, radiusB float32, translation V3, tMax float32,
	opts CastOptions, frameA, frameB *Frame, full bool) (CastResult, bool) {
	placeA := func(p V3) V3 { return identityPoint(p) }
	if frameA != nil {
		placeA = func(p V3) V3 { return transform(p, *frameA) }
	}
	placeB := func(p V3) V3 { return identityPoint(p) }
	if frameB != nil {
		placeB = func(p V3) V3 { return transform(p, *frameB) }
	}
	origin := placeB(pointsB[0])
	var aOwn, bOwn, spreadOwn [castPoints]V3 // the triangles' and the sweeps' points without an allocation
	a, b, spreadA := aOwn[:0], bOwn[:0], spreadOwn[:0]
	if len(pointsA) > castPoints {
		a, spreadA = make([]V3, 0, len(pointsA)), make([]V3, 0, len(pointsA))
	}
	if len(pointsB) > castPoints {
		b = make([]V3, 0, len(pointsB))
	}
	for _, p := range pointsA {
		a = append(a, sub(placeA(p), origin))
	}
	b = append(b, V3{})
	for i := 1; i < len(pointsB); i++ {
		b = append(b, sub(placeB(pointsB[i]), origin))
	}
	a0 := a[0]
	for _, p := range a[1:] {
		spreadA = append(spreadA, sub(p, a0))
	}
	ra := maxps(radiusA, skin)
	sigma := float32(maxps(radiusB, skin)+ra) - skin
	target := castTolerance + sigma
	targetSq := float32(target * target)
	r := translation
	var lam float32
	previous := float32(fltMax)
	stuck := false
	v := sub(b[0], a[0])
	search := v
	var s simplex
	iterations := 0
loop:
	for {
		distanceSq := dot(v, v)
		if distanceSq < targetSq {
			if lam != 0 {
				break
			}
			if !opts.Shrink {
				if opts.HitTouching {
					break
				}
				return CastResult{}, false
			}
			if !(previous <= distanceSq) { // still getting closer: refine the distance first
				stuck = true
				previous = distanceSq
			} else if !(distanceSq > castDeep) {
				return CastResult{}, false
			} else { // overlapping: aim 5 mm closer than now
				stuck = false
				sigma = float32(math.Sqrt(float64(distanceSq))) - castSlop
				target = castTolerance + sigma
				targetSq = float32(target * target)
			}
		}
		var best float32
		indexA := 0
		for k, spread := range spreadA {
			value := dot(spread, search)
			if best < value {
				best, indexA = value, k+1
			}
		}
		best = 0
		indexB := 0
		away := neg(search)
		for k := 1; k < len(b); k++ {
			value := dot(b[k], away)
			if best < value {
				best, indexB = value, k
			}
		}
		wa, wb := a[indexA], b[indexB]
		vn := normalize(search)
		shift := scale(r, lam)
		p := sub(sub(wa, wb), shift)
		vp := -dot(p, vn)
		moved := false
		if target < vp && !stuck {
			vr := -dot(vn, r)
			if float64(vr) < epsilon {
				return CastResult{}, false
			}
			advanced := float32(float32(vp-sigma)/vr) + lam
			if tMax <= advanced {
				return CastResult{}, false
			}
			moved = advanced != lam
			lam = advanced
			if moved {
				shift = scale(r, lam)
			}
		}
		duplicate := false
		for k := 0; k < s.n; k++ {
			vx := &s.v[k]
			if moved { // the B points go along with lam; unchanged lam leaves them as they are
				vx.wb = add(b[vx.ib], shift)
				vx.w = sub(vx.wb, vx.wa)
			}
			if vx.ia == indexA && vx.ib == indexB {
				duplicate = true
			}
		}
		if !duplicate {
			wbShifted := add(shift, wb)
			s.v[s.n] = vertex{w: sub(wbShifted, wa), wa: wa, wb: wbShifted, a: 1, ia: indexA, ib: indexB}
			s.n++
		}
		if s.n == 1 {
			search = s.v[0].w
		} else {
			ok, has, d := solve(&s)
			if has {
				if ok {
					search = neg(d)
				} else {
					return CastResult{}, false
				}
			}
			if s.n == 4 {
				if !opts.HitTouching {
					return CastResult{}, false
				}
				break loop
			}
		}
		v = castClosest(&s)
		iterations++
		if iterations >= castIterations {
			break
		}
	}
	if !full {
		return CastResult{Fraction: lam}, true
	}
	witness := a[0] // no simplex yet (a touch at the start)
	if s.n > 0 {
		witness = scale(s.v[0].wa, s.v[0].a)
		for k := 1; k < s.n; k++ {
			witness = add(witness, scale(s.v[k].wa, s.v[k].a))
		}
	}
	var normal V3
	switch {
	case float64(dot(search, search)) > tiny:
		normal = scale(search, rsqrt(dot(search, search)))
	case float64(dot(r, r)) > tiny:
		normal = neg(scale(r, rsqrt(dot(r, r))))
	}
	return CastResult{Fraction: lam, Point: add(add(witness, origin), scale(normal, ra)), Normal: normal}, true
}
