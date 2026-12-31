// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package placement

import (
	"openwatch/internal/game/guidname"
)

// Compute runs the client's search (0xcb65e0) for a query. Up to five samples spread over the cast are tried until one is valid: its centre
// ray and side rays (0xca6560), its footing (0xcb7fb0) with the snap (0xca2460), the body's room (0xcb3d20) and the line of sight
// (0xcb45c0).
//
// The place, normal, tangent and entity are those of the last sample whose centre ray passed, valid or not: the client does not clear its
// block from one sample to the next. First is the first sample's always, and the verdict comes last. Not done: entities as targets and the
// filter assets (Scene), and the state's optional condition, which the state does not evaluate.
func Compute(scene Scene, q Query, sight Sight) Answer {
	ignoreSelf := append(append(make([]uint32, 0, len(q.Ignore)+1), q.Ignore...), q.Self)
	s := search{scene: scene, q: q, sight: sight, ignoreSelf: ignoreSelf}
	s.run()
	if q.HasPreview {
		s.preview()
	}
	return s.out
}

// preview is the state update's second cast (0x8e9a10, after the search 0xcb65e0): the centre ray 0xca6560 (first sample,
// with the search's slope and side rays) from the preview's origin along its direction for its length, into a zeroed block.
// When it passes, its position, normal, tangent and entity replace the search's (+0x250/+0x260/+0x270/+0x290); its first
// point (the hit, or the ray's end) always replaces the search's (+0x280); its ray meeting something sets the hit byte
// (+0x295) and never clears it. The verdict (+0x294) stays the search's.
func (s *search) preview() {
	q := s.q
	p := search{scene: s.scene, q: q, sight: s.sight, ignoreSelf: s.ignoreSelf}
	ok, flag := p.centre(q.PreviewOrigin, madd(q.PreviewLength, q.PreviewDir, q.PreviewOrigin), true)
	if ok {
		s.out.Position, s.out.Normal, s.out.Tangent, s.out.Entity = p.out.Position, p.out.Normal, p.out.Tangent, p.out.Entity
	}
	s.out.First = p.out.First
	if flag {
		s.out.Hit = true
	}
}

// search is one run of Compute.
type search struct {
	scene      Scene
	q          Query
	sight      Sight
	ignoreSelf []uint32 // the query's list and the asking entity
	out        Answer
}

// crossOf is the pattern of the samples and of the footing: the middle and four points r away from it, in the client's order.
func crossOf(r float32) [5][2]float32 { return [5][2]float32{{0, 0}, {r, 0}, {0, r}, {-r, 0}, {0, -r}} }

// spread is the offset of a point of the pattern along two axes; the second axis's product goes first into the sum, as in the client.
func spread(at [2]float32, first, second Vec) Vec { return madd(at[1], second, scale(first, at[0])) }

func (s *search) run() Answer {
	first, second, ok := patternBasis(s.q.Dir, s.q.Ref)
	if !ok {
		return s.out
	}
	pattern := crossOf(s.q.SampleSpacing)
	samples := pattern[:]
	if abs(s.q.SampleSpacing) <= tinySpacing {
		samples = samples[:1]
	}
	valid := false
	for i, at := range samples {
		offset := spread(at, first, second)
		if i > 0 && isZero(offset) {
			continue
		}
		start := add(offset, s.q.Origin)
		passed, met := s.centre(start, madd(s.q.Length, s.q.Dir, start), i == 0)
		if i == 0 && met {
			s.out.Hit = true
		}
		valid = passed && s.footing() && s.body() && s.seen(Filter{Asset: s.q.SightFilter}) && s.seen(s.secondFilter())
		if valid {
			s.out.Hit = true
			break
		}
	}
	s.out.Valid = valid
	return s.out
}

func (s *search) ray(start, end Vec, filter Filter, ignore []uint32) (Hit, bool) {
	return s.scene.Ray(Cast{Start: start, End: end, Filter: filter, Ignore: ignore})
}

// centre casts a sample's ray and the four side rays about its hit (0xca6560). ok says the surface will do, and then the answer's place,
// normal, tangent and entity are set; flag says the ray met something. first: the ray also gives the answer's First.
func (s *search) centre(start, end Vec, first bool) (ok, flag bool) {
	filter := Filter{Asset: s.q.CastFilter}
	hit, met := s.ray(start, end, filter, s.ignoreSelf)
	if !met {
		if first {
			s.out.First = end
		}
		return false, false
	}
	if first {
		s.out.First = hit.Point
	}
	n := hit.Normal
	// not >=, here and below, in place of <: a NaN fails
	if !isZero(s.q.Up) && !(abs(dot(n, normalise(s.q.Up))) >= cosDegrees(s.q.SlopeDegrees)) {
		return false, true
	}
	u, v, ok := surfaceBasis(s.q.Facing, n)
	if !ok {
		if u, v, ok = surfaceBasis(s.q.Ref, n); !ok {
			return false, true
		}
	}
	beyond := madd(sideStretch, sub(hit.Point, start), start)
	pattern, sideCos := crossOf(s.q.SideSpacing), cosDegrees(s.q.SideDegrees)
	for _, at := range pattern[1:] {
		side, met := s.ray(start, add(beyond, spread(at, u, v)), filter, s.ignoreSelf)
		if !met {
			return false, true
		}
		if abs(dot(side.Normal, n)) >= sideCos {
			continue
		}
		if height := float32(-dot(n, hit.Point) + dot(n, side.Point)); height > s.q.StepHeight {
			return false, true
		}
	}
	s.out.Position, s.out.Normal, s.out.Tangent, s.out.Entity = hit.Point, normalise(n), normalise(v), hit.Entity
	return true, true
}

// footing asks for ground under the place and four points about it (0xcb7fb0), then snaps the place (0xca2460).
func (s *search) footing() bool {
	if isZero(s.out.Normal) || isZero(s.out.Tangent) {
		return false
	}
	n, t := normalise(s.out.Normal), normalise(s.out.Tangent)
	c := cross(n, t)
	if isZero(c) {
		return false
	}
	c = normalise(c)
	if !(abs(s.q.FootingSpacing) > tinySpacing) {
		return false
	}
	for _, at := range crossOf(s.q.FootingSpacing) {
		start := madd(s.q.FootingUp, n, add(spread(at, c, t), s.out.Position))
		hit, met := s.scene.Sphere(Cast{Start: start, End: sub(start, scale(n, s.q.FootingDown)), Radius: float32(s.q.FootingDiameter * 0.5),
			Filter: Filter{Asset: s.q.QueryFilter}, Ignore: s.ignoreSelf})
		if !met || hit.NotWalkable && !s.q.AnyFooting {
			return false
		}
	}
	if s.q.Snap {
		raised := madd(snapReach, s.out.Normal, s.out.Position)
		down := sub(raised, scale(s.out.Normal, snapReach))
		if hit, met := s.ray(raised, down, Filter{Asset: guidname.FilterSnap}, s.ignoreSelf); met {
			s.out.Position = hit.Point
		}
	}
	return true
}

// body asks for room for the capsule that stands on the place (0xcb3d20).
func (s *search) body() bool {
	axis := float32(s.q.BodyHeight - float32(2*s.q.BodyRadius))
	if !(axis > 0) { // a NaN too
		axis = 0
	}
	n := s.out.Normal
	low := madd(surfaceLift, n, madd(s.q.BodyRadius, n, s.out.Position))
	return !s.scene.Capsule(Cast{Start: low, End: madd(axis, n, low), Radius: s.q.BodyRadius,
		Filter: Filter{Asset: s.q.QueryFilter}, Ignore: s.ignoreSelf})
}

// secondFilter is the filter of the second line of sight.
func (s *search) secondFilter() Filter {
	if s.q.Fallback {
		return Filter{ByTeam: true, Team: s.sight.Team}
	}
	return Filter{Asset: guidname.FilterStrictSight}
}

// seen asks for a free line from the place to the sight's target and back (0xcb45c0). The line may meet the entity itself, which stays in
// the query on the way there and is passed on the way back once it was met. The asking entity is not passed.
func (s *search) seen(filter Filter) bool {
	switch s.sight.State {
	case NoSight:
		return true
	case MissingSight:
		return false
	}
	from, ignore := madd(surfaceLift, s.out.Normal, s.out.Position), s.q.Ignore
	if hit, met := s.ray(from, s.sight.Target, filter, ignore); met {
		if hit.Entity == 0 || hit.Entity != s.sight.Entity {
			return false
		}
		ignore = append(append(make([]uint32, 0, len(ignore)+1), ignore...), s.sight.Entity)
	}
	_, met := s.ray(s.sight.Target, from, filter, ignore)
	return !met
}
