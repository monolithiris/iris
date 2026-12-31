// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"math"
	"slices"
)

// The character's contacts: one per shape it is near, each with its narrow phase and its sweep.

// contact is the character's contact with one shape.
type contact interface {
	shape() *StaticShape
	// signOf is 1 when the shape is A (its normals point at the capsule), -1 when the capsule is.
	signOf() float32
	manifolds(b *CharacterBody) []Manifold
	// cast is the sweep's fraction against this shape, ok false when it does not hit.
	cast(b *CharacterBody, swept [2]V3, translation, start V3) (float32, bool)
	// copied is the contact with its caches copied (CharacterBody.Keep): what is written in place, not what is replaced.
	copied() contact
}

// bodyKey is the capsule a contact's last call was made for.
type bodyKey struct {
	position V3
	radius   float32
	top      float32
}

// castSafe is the metres a shape this much past the cast's target distance cannot reach it by float noise.
const castSafe = 0.01

// farDistance is the core distance from which a sweep of the capsule (radius r, moving by translation) against a
// triangle or a polytope (radius 0.01) returns no hit: the cast hits only where the distance
// comes down to its target r + 0.00125, which a shape farther than the target + the move's length + castSafe never
// does; its first conservative advance then goes past t_max = 1. The round's manifolds just measured that
// distance at the very place the sweep starts from.
func farDistance(radius float32, t V3) float64 {
	tx, ty, tz := float64(t[0]), float64(t[1]), float64(t[2])
	return float64(radius) + float64(castTolerance) + castSafe + math.Sqrt(tx*tx+ty*ty+tz*tz)
}

// candidate is a triangle near the capsule with its GJK cache and its last call's result: the same capsule and a
// cache that came back unchanged give the same manifold and cache again (a body at rest).
type candidate struct {
	number   int
	cache    Cache
	memoed   bool
	key      bodyKey
	cacheIn  Cache
	manifold Manifold
}

// MeshContact is the character's contact with one mesh: the triangles near the capsule
// (re-queried only when the capsule leaves a box 0.1 m larger than it, or that box gets 0.4 m too loose), each
// with its GJK cache. A prop's mesh works in its own frame: the capsule goes in by unrotate, the normals come
// back by rotate.
type MeshContact struct {
	s            *StaticShape
	mesh         *MeshShape
	category     int
	boxed        bool
	boxLo, boxHi V3
	candidates   []candidate
	// spare is the room of the list before candidates, which gather fills next: each contact's own (copied gives the copy none,
	// so a copy and its original never fill one list)
	spare []candidate
}

// NewMeshContact makes the contact of a mesh shape.
func NewMeshContact(s *StaticShape, category int) *MeshContact {
	return &MeshContact{s: s, mesh: s.Geometry.(*MeshShape), category: category}
}

func (c *MeshContact) shape() *StaticShape { return c.s }

// copied clones the candidates, which manifolds writes in place; gather replaces the list, never its manifolds' points.
func (c *MeshContact) copied() contact {
	v := *c
	v.candidates, v.spare = slices.Clone(c.candidates), nil
	return &v
}
func (c *MeshContact) signOf() float32 { return 1 }

func (c *MeshContact) local(low, high V3) (V3, V3) {
	if c.s.Frame == nil {
		return localBoxIdentity(low, high)
	}
	return localBox(low, high, c.s.inverseT, c.s.inverseQ, c.s.absolute)
}

// gather is, with the capsule shape's current AABB.
func (c *MeshContact) gather(low, high V3) {
	lo, hi := c.local(low, high)
	if c.boxed {
		blo, bhi := c.boxLo, c.boxHi
		inside := blo[0] <= lo[0] && blo[1] <= lo[1] && blo[2] <= lo[2]
		if inside && hi[0] <= bhi[0] && hi[1] <= bhi[1] && hi[2] <= bhi[2] {
			farLo := V3{lo[0] - loose, lo[1] - loose, lo[2] - loose}
			farHi := V3{hi[0] + loose, hi[1] + loose, hi[2] + loose}
			tight := farLo[0] <= blo[0] && farLo[1] <= blo[1] && farLo[2] <= blo[2]
			if tight && bhi[0] <= farHi[0] && bhi[1] <= farHi[1] && bhi[2] <= farHi[2] {
				return
			}
		}
	}
	half := add(scale(sub(hi, lo), 0.5), V3{margin, margin, margin})
	centre := scale(add(hi, lo), 0.5)
	c.boxLo, c.boxHi, c.boxed = sub(centre, half), add(half, centre), true
	// the old and the new candidates are both in increasing number, each triangle once (Query's order), so each new one finds
	// its old cache by walking the old list alongside, with no map made for every gather
	old := c.candidates
	numbers := c.mesh.Query(to64(c.boxLo), to64(c.boxHi), c.category)
	fresh := c.spare[:0]
	if cap(fresh) < len(numbers) {
		fresh = make([]candidate, 0, len(numbers))
	}
	fresh = fresh[:len(numbers)]
	j := 0
	for i, n := range numbers {
		for j < len(old) && old[j].number < n {
			j++
		}
		cache := NoCache
		if j < len(old) && old[j].number == n {
			cache = old[j].cache
		}
		fresh[i] = candidate{number: n, cache: cache}
	}
	c.candidates, c.spare = fresh, old
}

// manifolds is the contact's manifolds for the capsule where the body is.
func (c *MeshContact) manifolds(b *CharacterBody) []Manifold {
	c.gather(b.aabbLow, b.aabbHigh)
	p0, p1 := b.points(b.position)
	frame := c.s.Frame
	if frame != nil {
		p0, p1 = unrotate(frame.Q, sub(p0, frame.T)), unrotate(frame.Q, sub(p1, frame.T))
	}
	radius := b.radius
	var found []Manifold
	key := bodyKey{b.position, radius, b.top}
	for i := range c.candidates {
		e := &c.candidates[i]
		var m Manifold
		if e.memoed && e.key == key && e.cacheIn == e.cache {
			m = e.manifold
		} else {
			cacheIn := e.cache
			m, e.cache = CapsuleTriangle(c.mesh.Triangle(e.number), p0, p1, radius, cacheIn)
			e.memoed, e.key, e.cacheIn, e.manifold = true, key, cacheIn, m
		}
		if len(m.Points) > 0 {
			found = append(found, m)
		}
	}
	out := ClusterManifolds(found)
	if frame != nil {
		for i := range out {
			out[i].Normal = rotate(frame.Q, out[i].Normal) // the points stay local: the solver reads none
		}
	}
	return out
}

// cast is the sweep's fraction against this mesh: the triangles whose AABB meets the swept box
// (and the box moved by the translation, in the mesh's frame), each cast.
func (c *MeshContact) cast(b *CharacterBody, swept [2]V3, translation, start V3) (float32, bool) {
	c.gather(swept[0], swept[1])
	lo, hi := c.local(swept[0], swept[1])
	frame := c.s.Frame
	var moved, p0, p1 V3
	var frameA, frameB *Frame
	if frame == nil {
		moved = translation
		p0, p1 = b.points(start)
	} else {
		moved = unrotate(frame.Q, translation)
		p0, p1 = b.capsule.A, b.capsule.B
		a := c.s.matrix
		s := Matrix(start, Identity)
		frameA, frameB = &a, &s
	}
	for k := 0; k < 3; k++ {
		lo[k] = minps(lo[k], lo[k]+moved[k])
		hi[k] = maxps(hi[k], hi[k]+moved[k])
	}
	var best float32
	found := false
	tMax := float32(1.0)
	radius := b.radius
	segment := []V3{p0, p1}
	here, far := bodyKey{start, radius, b.top}, farDistance(radius, translation)
	for i := range c.candidates {
		e := &c.candidates[i]
		tri := c.mesh.Triangle(e.number)
		if !overlaps(to64(lo), to64(hi), to64(tri.Bottom), to64(tri.Top)) { // the sign bits of (top - lo) | (hi - bottom)
			continue
		}
		if e.memoed && e.key == here && e.manifold.HasGap && e.manifold.Gap > far {
			continue // too far to come within reach this move: its cast returns no hit (see farDistance)
		}
		r, ok := ShapeCast(tri.Corners[:], skin, segment, radius, translation, tMax, CastOptions{Shrink: true}, frameA, frameB, false)
		if ok && r.Fraction < tMax {
			best, found = r.Fraction, true
			tMax = r.Fraction
		}
	}
	return best, found
}

// ConvexContact is the character's contact with a polytope, a capsule or a sphere: the pair's GJK
// cache, its manifold and its sweep. A polytope is shape A (types in descending order,
// ); against a sphere or a capsule the character is A (unverified for capsules: equal types keep
// the pair order, and the character's proxy is taken to be the smaller).
type ConvexContact struct {
	s     *StaticShape
	cache Cache
	first bool

	memoed  bool
	memoKey bodyKey
	memoIn  Cache
	memoOut []Manifold
	memoGap float64
	memoHas bool
}

// NewConvexContact makes the contact of a convex shape.
func NewConvexContact(s *StaticShape) *ConvexContact {
	return &ConvexContact{s: s, cache: NoCache, first: s.Kind == KindHull}
}

func (c *ConvexContact) shape() *StaticShape { return c.s }

// copied is the contact by value: manifolds replaces memoOut, never writes it, and the move only reads it.
func (c *ConvexContact) copied() contact {
	v := *c
	return &v
}

func (c *ConvexContact) signOf() float32 {
	if c.first {
		return 1
	}
	return -1
}

func (c *ConvexContact) manifolds(b *CharacterBody) []Manifold {
	key := bodyKey{b.position, b.radius, b.top}
	if c.memoed && c.memoKey == key && c.memoIn == c.cache {
		return c.memoOut // the same capsule and an unchanged cache: the same result
	}
	cacheIn := c.cache
	m := c.compute(b)
	var out []Manifold
	if len(m.Points) > 0 {
		out = []Manifold{m}
	}
	c.memoed, c.memoKey, c.memoIn, c.memoOut, c.memoGap, c.memoHas = true, key, cacheIn, out, m.Gap, m.HasGap
	return out
}

func (c *ConvexContact) compute(b *CharacterBody) Manifold {
	geometry := c.s.Geometry
	var m Manifold
	if c.s.Frame == nil && c.first {
		p0, p1 := b.points(b.position)
		m, c.cache = CapsuleHull(geometry.(*Hull), p0, p1, b.radius, c.cache)
		return m
	}
	frame := Body{Q: Identity}
	if c.s.Frame != nil {
		frame = *c.s.Frame
	}
	mine := Body{T: b.position, Q: Identity}
	if c.first {
		m, c.cache = ConvexManifold(geometry, frame, &b.capsule, mine, c.cache)
	} else {
		m, c.cache = ConvexManifold(&b.capsule, mine, geometry, frame, c.cache)
	}
	return m
}

func (c *ConvexContact) cast(b *CharacterBody, _ [2]V3, translation, start V3) (float32, bool) {
	radius := b.radius
	here := bodyKey{start, radius, b.top}
	if c.first && c.memoed && c.memoHas && c.memoKey == here && c.memoGap > farDistance(radius, translation) {
		return 0, false // too far to come within reach this move (see farDistance)
	}
	var points []V3
	var frames [2]*Frame
	if c.s.Frame == nil {
		p0, p1 := b.points(start)
		points = []V3{p0, p1}
	} else {
		points = []V3{b.capsule.A, b.capsule.B}
		a := c.s.matrix
		s := Matrix(start, Identity)
		frames = [2]*Frame{&a, &s}
	}
	opts := CastOptions{Shrink: true}
	if c.first {
		r, ok := ShapeCast(c.s.Geometry.(*Hull).Vertices, skin, points, radius, translation, 1.0, opts, frames[0], frames[1], false)
		return r.Fraction, ok
	}
	var other []V3
	var otherRadius float32
	switch g := c.s.Geometry.(type) {
	case *Sphere:
		other, otherRadius = []V3{g.Centre}, g.Radius
	case *Capsule:
		other, otherRadius = []V3{g.A, g.B}, g.Radius
	}
	r, ok := ShapeCast(points, radius, other, otherRadius, neg(translation), 1.0, opts, frames[1], frames[0], false)
	return r.Fraction, ok
}

// makeContact is the contact of a shape.
func makeContact(s *StaticShape, category int) contact {
	if s.Kind == KindMesh {
		return NewMeshContact(s, category)
	}
	return NewConvexContact(s)
}
