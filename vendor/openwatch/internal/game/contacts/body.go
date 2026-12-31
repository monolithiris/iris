// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

// The long functions of this file follow the client's own functions step by step.

import (
	"math"
	"slices"
)

// The character's body and its move.

const (
	slop              = touch // contacts are solved to 5 mm of overlap of the skins (xmmword_7FF78B585950)
	gsPasses          = 200
	roundsMax         = 20
	fitShrink float32 = 0.0199999996 // the stance fit test's capsule is this much thinner (xmmword_7FF78B523558)
	// worldCap is how far a hard contact may push the capsule in one solve: the other shape's +0x84 (shape def
	// +0x44); the world's shapes are made with the default def, FLT_MAX (xmmword_7FF78B566EA0).
	worldCap float32 = fltMax
)

type constraint struct {
	normal  V3
	offset  float32
	cap     float32
	impulse float32
	soft    bool
	dynamic bool // a plane of a shape put in by SetObstacles
	// character is a plane of another character's body (StaticShape.Character)
	character bool
}

// Plane is a contact plane the move leaves: a normal and an offset.
type Plane struct {
	Dynamic bool // a plane of a shape put in by SetObstacles: another character's body or a map object's shape
	// Character is the plane's byte +29: the shape met is another character's body (StaticShape.Character).
	Character bool
	Normal    V3
	Offset    float32
}

// CharacterBody is the character's physics body: a capsule standing on Position (its lowest point), the segment
// from (0, r, 0) to (0, top, 0) in its frame (no rotation), its broadphase proxy (fat AABB) and its contacts with
// the map's shapes, newest first, as the engine keeps them: a contact is made when the proxy's fat AABB starts to
// meet a shape's (in proxy order, each put at the head of the list) and dropped by the move when they no longer
// meet.
type CharacterBody struct {
	radius, top float32
	capsule     Capsule
	world       *StaticWorld
	category    int
	position    V3
	hasAABB     bool
	aabbLow     V3
	aabbHigh    V3
	hasFat      bool
	fatLow      V3
	fatHigh     V3
	moved       bool // the proxy is in the broadphase's move buffer
	contacts    []contact
	obstacles   []*StaticShape
	// Budget is mover +0x14E4: the rounds the next move may take (cvar on: adapted).
	Budget int
}

// NewCharacterBody makes a body with this capsule. world may be nil (no shapes). category is the body's category
// bits (0x18: the team proxies).
func NewCharacterBody(radius, top float32, world *StaticWorld, category int) *CharacterBody {
	b := &CharacterBody{radius: radius, top: top, world: world, category: category, Budget: roundsMax}
	b.capsule = Capsule{A: V3{0, radius, 0}, B: V3{0, top, 0}, Radius: radius}
	return b
}

// Obstacle is another character's body as this one meets it: its capsule where it stands (world space) and the categories
// it stops. Another character's body is the same kind of capsule (a mover's own: radius, from its pogo height up) in the
// physics world, in the team's category (0x8, 0x10), and a body of either team stops a body of either (filters 0x1498).
type Obstacle struct {
	A, B   V3
	Radius float32
	Mask   int
	// Friendly is a body in the same physics soft-collision group as this one (the team, in a team mode): the two separate
	// by a bounded push and neither stops the other's move or clips its velocity (CODE, after upstream's pull request #79,
	// Xref's reading of the 1.74 PC client: the sweep leaves out the shapes of an equal soft group, 6261202D0; the character
	// solve gives them the cap dt * 1.0 of the soft speed 628036AE8, 625EDF7BD and 6260D9320, and their planes never clip).
	Friendly bool
	// Shape is a shape of the map that is not always there (a wall that a mode switches on and off), made with
	// NewObstacleShape: when it is set the capsule is not read.
	Shape *StaticShape
	// Priority is the character's priority word on its physics body (mover.Priority: the last of a Set priority action and a
	// change of its mod 37 rank, both through). A body skips its contacts with characters of a lower one.
	Priority int16
	// Entity is the character's entity (0: unknown), by which its contact keeps its place from one SetObstacles to the next.
	Entity uint32
}

// NewObstacleShape is a shape of the map as an obstacle: it is met like a character, since it can go away between two moves.
func NewObstacleShape(g Geometry, frame *Body, order int) *StaticShape {
	s := NewStaticShape(g, frame, order)
	s.Dynamic = true
	return s
}

// SetObstacles replaces the other characters this body meets: their contacts are made when its proxy meets theirs, as for
// a shape of the map, each at the head of the list. A contact with a character (by its Entity) or a map object's shape that is
// in the list again keeps its place, as the engine keeps a pair: its broadphase makes a contact only for a pair that has none
// , puts a new one at the head of both shapes' lists (
// shape +0x40), and the move solves the contacts in that order. The others' contacts are dropped. Call it each tick
// before the move.
// shortcut: a character left out of one list (outranked) loses its contact and meets the body again at the head.
func (b *CharacterBody) SetObstacles(list []Obstacle) {
	if len(b.obstacles) == 0 && len(list) == 0 {
		return
	}
	// AppendObstacleShapes's shapes, a character's put on the heap only when no shape of the last list takes it: the slots not
	// made yet are nil, which no shape of the last list is, as the new shapes they stood for were not
	fresh := make([]*StaticShape, len(list))
	for i, o := range list {
		fresh[i] = o.Shape
	}
	var movedRoom [16]*StaticShape // moved is only looked in, below
	moved := movedRoom[:0]
	for i, o := range list {
		if o.Shape != nil {
			continue
		}
		for _, s := range b.obstacles {
			if o.Entity != 0 && s.Character && s.Entity == o.Entity && s.Kind == KindCapsule && !slices.Contains(fresh, s) {
				// a character's shape is the only holder of its capsule (obstacleShape), which is filled again in place
				f := obstacleShapeOn(s.Geometry.(*Capsule), o, i)
				s.Geometry, s.Order, s.Mask, s.Friendly, s.FatLow, s.FatHigh = f.Geometry, f.Order, f.Mask, f.Friendly, f.FatLow, f.FatHigh
				fresh[i] = s
				moved = append(moved, s)
				break
			}
		}
		if fresh[i] == nil {
			p := new(StaticShape) // not &f, which would put every f on the heap
			*p = obstacleShape(o, i)
			fresh[i] = p
		}
	}
	kept := b.contacts[:0]
	for _, c := range b.contacts {
		if !c.shape().Dynamic || slices.Contains(fresh, c.shape()) {
			if cc, ok := c.(*ConvexContact); ok && slices.Contains(moved, c.shape()) {
				cc.memoed = false // the shape moved under the kept pair
			}
			kept = append(kept, c)
		}
	}
	b.contacts = kept
	b.obstacles = fresh
	b.moved = len(b.obstacles) > 0 || b.moved
}

// AppendObstacleShapes appends the shapes of the obstacles, as SetObstacles makes them (a character's capsule ordered by its
// place in the list), to dst.
func AppendObstacleShapes(dst []*StaticShape, list []Obstacle) []*StaticShape {
	for i, o := range list {
		if o.Shape != nil {
			dst = append(dst, o.Shape)
			continue
		}
		s := obstacleShape(o, i)
		dst = append(dst, &s)
	}
	return dst
}

// obstacleShape is the shape of a character obstacle at place i of its list, by value.
func obstacleShape(o Obstacle, i int) StaticShape { return obstacleShapeOn(new(Capsule), o, i) }

// obstacleShapeOn is obstacleShape on the capsule c, which it fills.
func obstacleShapeOn(c *Capsule, o Obstacle, i int) StaticShape {
	*c = Capsule{A: o.A, B: o.B, Radius: o.Radius, Mask: o.Mask}
	s := staticShapeOf(c, nil, 1<<30+i)
	s.Dynamic, s.Character, s.Friendly, s.Entity = true, true, o.Friendly, o.Entity
	return s
}

// Obstacles are the other characters' shapes of the last SetObstacles.
func (b *CharacterBody) Obstacles() []*StaticShape { return b.obstacles }

// Position is where the body stands.
func (b *CharacterBody) Position() V3 { return b.position }

// Radius is the capsule's radius.
func (b *CharacterBody) Radius() float32 { return b.radius }

// Top is the height of the capsule's upper centre.
func (b *CharacterBody) Top() float32 { return b.top }

// points is the capsule's segment in the world (rotation identity: the engine's quaternion product).
func (b *CharacterBody) points(p V3) (V3, V3) {
	x, y, z := p[0], p[1], p[2]
	return V3{x, b.radius + y, z}, V3{x, b.top + y, z}
}

// Points is the capsule's segment where the body is.
func (b *CharacterBody) Points() (V3, V3) { return b.points(b.position) }

// single is the shape's AABB at a position.
func (b *CharacterBody) single(p V3) (V3, V3) {
	a, c := b.points(p)
	r := b.radius
	high := V3{maxps(a[0], c[0]) + r, maxps(a[1], c[1]) + r, maxps(a[2], c[2]) + r}
	low := V3{minps(a[0], c[0]) - r, minps(a[1], c[1]) - r, minps(a[2], c[2]) - r}
	return low, high
}

// swept is the shape's AABB over a move.
func (b *CharacterBody) swept(start, end V3) (V3, V3) {
	a0, b0 := b.points(start)
	a1, b1 := b.points(end)
	r := b.radius
	var low, high V3
	for k := 0; k < 3; k++ {
		high[k] = maxps(maxps(a0[k], b0[k]), maxps(a1[k], b1[k])) + r
		low[k] = minps(minps(a0[k], b0[k]), minps(a1[k], b1[k])) - r
	}
	return low, high
}

// proxyMove makes the proxy's fat AABB follow the shape's AABB when it leaves it or gets four margins too loose
func (b *CharacterBody) proxyMove(low, high V3) {
	if b.hasFat {
		fl, fh := b.fatLow, b.fatHigh
		inside := fl[0] <= low[0] && high[0] <= fh[0] && fl[1] <= low[1] && high[1] <= fh[1]
		if inside && fl[2] <= low[2] && high[2] <= fh[2] {
			farLo := V3{low[0] - loose, low[1] - loose, low[2] - loose}
			farHi := V3{high[0] + loose, high[1] + loose, high[2] + loose}
			tight := farLo[0] <= fl[0] && farLo[1] <= fl[1] && farLo[2] <= fl[2]
			if tight && fh[0] <= farHi[0] && fh[1] <= farHi[1] && fh[2] <= farHi[2] {
				return
			}
		}
	}
	b.fatLow = V3{low[0] - margin, low[1] - margin, low[2] - margin}
	b.fatHigh = V3{high[0] + margin, high[1] + margin, high[2] + margin}
	b.hasFat = true
	b.moved = true
}

// updatePairs makes the new contacts for the shapes the moved proxy now meets, in proxy order,
// each at the head of the list. The pair filter wants the body's category in the shape's mask
// (and the shape's category in the body's mask, unverified: always so for map shapes).
func (b *CharacterBody) updatePairs() {
	if !b.moved {
		return
	}
	b.moved = false
	have := map[*StaticShape]bool{}
	for _, c := range b.contacts {
		have[c.shape()] = true
	}
	if b.world != nil {
		for _, s := range b.world.Query(to64(b.fatLow), to64(b.fatHigh)) {
			if !have[s] && s.Mask&b.category != 0 {
				b.contacts = append([]contact{makeContact(s, b.category)}, b.contacts...)
			}
		}
	}
	for _, s := range b.obstacles { // the other characters' proxies are newer than the map's
		if !have[s] && s.Mask&b.category != 0 && overlaps(to64(b.fatLow), to64(b.fatHigh), to64(s.FatLow), to64(s.FatHigh)) {
			b.contacts = append([]contact{makeContact(s, b.category)}, b.contacts...)
		}
	}
}

// Teleport sets the body where the mover puts it: nothing when it is there
// already, else its AABB and its proxy follow and the pairs wait for the next update.
func (b *CharacterBody) Teleport(p V3) {
	if b.hasAABB && p == b.position {
		return
	}
	b.position = p
	b.aabbLow, b.aabbHigh = b.single(p)
	b.hasAABB = true
	b.proxyMove(b.aabbLow, b.aabbHigh)
}

// Kept is a body as Keep took it: its capsule, place, proxy, rounds, obstacles and contacts with their caches.
type Kept struct{ b CharacterBody }

// Keep takes the body as it is, for Put after steps that must leave no trace on it (the mover's fall look-ahead, which the
// client never steps). The body goes on with copies of its contacts, so the ones Put hands back are untouched.
func (b *CharacterBody) Keep() Kept {
	k := Kept{*b}
	b.contacts = make([]contact, len(k.b.contacts))
	for i, c := range k.b.contacts {
		b.contacts[i] = c.copied()
	}
	return k
}

// Put puts the body back as Keep took it.
func (b *CharacterBody) Put(k Kept) { *b = k.b }

// SetCapsule is a new stance's capsule: its AABB, the proxy and the pairs at
// once; the contacts stay.
func (b *CharacterBody) SetCapsule(radius, top float32) {
	b.radius, b.top = radius, top
	b.capsule = Capsule{A: V3{0, radius, 0}, B: V3{0, top, 0}, Radius: radius}
	b.aabbLow, b.aabbHigh = b.single(b.position)
	b.hasAABB = true
	b.proxyMove(b.aabbLow, b.aabbHigh)
	b.updatePairs()
}

// Fits reports whether a capsule (0, r, 0)..(0, top, 0) fits where the body is (
// overlap query with the body's filter): no shape within max(0.005, r - 0.02) of its segment.
func (b *CharacterBody) Fits(radius, top float32) bool {
	if !(radius >= skin) {
		return false
	}
	reach := maxps(touch, radius-fitShrink)
	x, y, z := b.position[0], b.position[1], b.position[2]
	p0, p1 := V3{x, radius + y, z}, V3{x, top + y, z}
	if b.world == nil {
		return true
	}
	low := V3{minps(p0[0], p1[0]) - reach, minps(p0[1], p1[1]) - reach, minps(p0[2], p1[2]) - reach}
	high := V3{maxps(p0[0], p1[0]) + reach, maxps(p0[1], p1[1]) + reach, maxps(p0[2], p1[2]) + reach}
	for _, s := range b.world.Query(to64(low), to64(high)) {
		if s.Mask&b.category != 0 && overlap(s, p0, p1, reach, b.category) {
			return false
		}
	}
	return true
}

// setPosition moves toward a target: the proxy takes the swept AABB and the pairs update; the
// sweep stops the move at the first contact; contacts whose fat AABBs no longer meet are dropped.
func (b *CharacterBody) setPosition(target V3) V3 {
	start := b.position
	sl, sh := b.swept(start, target)
	b.proxyMove(sl, sh)
	b.updatePairs()
	translation := sub(target, start)
	still := translation[0] == 0 && translation[1] == 0 && translation[2] == 0
	fraction := float32(1.0)
	var dead []contact
	for _, c := range b.contacts {
		s := c.shape()
		if !overlaps(to64(b.fatLow), to64(b.fatHigh), to64(s.FatLow), to64(s.FatHigh)) {
			dead = append(dead, c)
			continue
		}
		if still || s.Friendly { // no translation: the body stays where it is whatever the casts say; a friendly body is no sweep's stop
			continue
		}
		if t, ok := c.cast(b, [2]V3{sl, sh}, translation, start); ok {
			fraction = minps(fraction, t)
		}
	}
	for _, d := range dead {
		for i, c := range b.contacts {
			if c == d {
				b.contacts = append(b.contacts[:i:i], b.contacts[i+1:]...)
				break
			}
		}
	}
	moved := add(scale(translation, fraction), start)
	if finite(moved[0]) && finite(moved[1]) && finite(moved[2]) {
		b.Teleport(moved)
	}
	return b.position
}

func finite(x float32) bool { return !math.IsInf(float64(x), 0) && !math.IsNaN(float64(x)) }

// MoveResult is what the engine's character move gives back.
type MoveResult struct {
	Position V3
	Planes   []Plane
	Touching bool
	// Adapted is a move that adapted the round budget; Over that its Gauss-Seidel passes went over the limit (Budget halved).
	Adapted, Over bool
}

// Move is the engine's character move: the final position, clip planes and whether it touches anything. Each
// round updates the contacts at the current position, turns every manifold into a plane through its deepest
// point, projects the target out of the planes (Gauss-Seidel, 5 mm slop, 5 mm tolerance) and moves the body
// there; it stops when a round moves less than 5 mm.
func (b *CharacterBody) Move(displacement V3, dt float64, rounds int, adaptive bool) MoveResult {
	if adaptive {
		rounds = min(b.Budget, rounds)
	}
	start := b.position
	zero := V3{float32(0 * dt), float32(0 * dt), float32(0 * dt)}
	target := add(add(zero, start), displacement)
	current := start
	var room [16]constraint // a round's constraints, by value: the rounds and passes write their impulses in place
	constraints := room[:0]
	passesTotal := 0
	tolerance := touch
	toleranceSq := float32(tolerance * tolerance)
	for round := 0; round < max(0, rounds); round++ {
		b.updatePairs()
		constraints = constraints[:0]
		for _, c := range b.contacts {
			sign := c.signOf()
			for _, m := range c.manifolds(b) {
				n := m.Normal
				if !(sign > 0) {
					n = neg(m.Normal)
				}
				deepest := m.Points[0].Separation
				for _, p := range m.Points[1:] {
					deepest = minps(deepest, p.Separation)
				}
				shape := c.shape()
				limit := worldCap
				if shape.Friendly {
					// The soft speed (CODE, 628036AE8, as 625EDF7BD hands it on): a friendly overlap is pushed apart by at most
					// dt * 1.0 a round, and its plane is never one that clips the velocity (soft).
					limit = float32(dt) * 1.0
				}
				constraints = append(constraints, constraint{normal: n, offset: dot(n, current) - deepest, cap: limit, soft: shape.Friendly,
					dynamic: shape.Dynamic, character: shape.Character})
			}
		}
		p := target
		passes := 0
		if len(constraints) > 0 {
			for {
				var worst float32
				for i := range constraints {
					c := &constraints[i]
					n := c.normal
					gap := dot(n, p) - c.offset
					value := minps(-(gap+slop)+c.impulse, c.cap)
					impulse := maxps(0, value)
					delta := impulse - c.impulse
					c.impulse = impulse
					p = add(p, scale(n, delta))
					worst = maxps(worst, maxps(zeroMinus(delta), delta))
				}
				if worst < tolerance {
					break
				}
				passes++
				if passes >= gsPasses {
					break
				}
			}
		}
		passesTotal += passes
		moved := b.setPosition(p)
		step := sub(moved, current)
		current = moved
		if dot(step, step) < toleranceSq {
			break
		}
	}
	over := false
	if adaptive {
		over = passesTotal > min(rounds*100, 500)
		b.Adapt(over)
	}
	var planes []Plane
	touching := false
	for _, c := range constraints {
		if c.impulse > 0 {
			touching = true
			if !c.soft && c.impulse < c.cap {
				planes = append(planes, Plane{Dynamic: c.dynamic, Character: c.character, Normal: c.normal, Offset: c.offset})
			}
		}
	}
	return MoveResult{Position: current, Planes: planes, Touching: touching, Adapted: adaptive, Over: over}
}

// Adapt is the round budget's step after an adaptive move (the only writer of mover +0x14E4 after the
// init's 20): halved to at least 1 when the move's passes went over min(rounds * 100, 500), else doubled up to 20.
func (b *CharacterBody) Adapt(over bool) {
	if over {
		b.Budget = max(b.Budget/2, 1)
	} else {
		b.Budget = min(b.Budget*2, roundsMax)
	}
}

// Gap is the distance from the point to the closest point of the shape, by the measures overlap uses, and whether it is within
// reach: 0 inside a hull, a capsule or a sphere; a mesh is its triangles alone, so a point inside a closed mesh measures to its
// nearest face. A mesh is searched only within reach of the point.
func Gap(s *StaticShape, p V3, reach float32) (float32, bool) {
	if s.Frame != nil {
		p = unrotate(s.Frame.Q, sub(p, s.Frame.T))
	}
	gap := float32(math.Inf(1))
	switch g := s.Geometry.(type) {
	case *MeshShape:
		low, high := V3{p[0] - reach, p[1] - reach, p[2] - reach}, V3{p[0] + reach, p[1] + reach, p[2] + reach}
		for _, number := range g.Query(to64(low), to64(high), -1) {
			gap = min(gap, gjk(g.Triangle(number).Corners[:], []V3{p}, NoCache, 0, false).Distance)
		}
	case *Hull:
		gap = gjk(g.Vertices, []V3{p}, NoCache, 0, false).Distance
	case *Capsule:
		on, _ := closestParameters(g.A, g.B, p, p)
		d := sub(p, on)
		gap = max(float32(math.Sqrt(float64(dot(d, d))))-g.Radius, 0)
	case *Sphere:
		d := sub(p, g.Centre)
		gap = max(float32(math.Sqrt(float64(dot(d, d))))-g.Radius, 0)
	}
	return gap, gap <= reach
}

// overlap is the stance fit test against one shape, the segment in the shape's frame: mesh
// triangles and polytopes by GJK distance < reach, capsules
// and spheres by the squared distance.
func overlap(s *StaticShape, p0, p1 V3, reach float32, category int) bool {
	if s.Frame != nil {
		p0, p1 = unrotate(s.Frame.Q, sub(p0, s.Frame.T)), unrotate(s.Frame.Q, sub(p1, s.Frame.T))
	}
	switch g := s.Geometry.(type) {
	case *MeshShape:
		low := V3{minps(p0[0], p1[0]) - reach, minps(p0[1], p1[1]) - reach, minps(p0[2], p1[2]) - reach}
		high := V3{maxps(p0[0], p1[0]) + reach, maxps(p0[1], p1[1]) + reach, maxps(p0[2], p1[2]) + reach}
		for _, number := range g.Query(to64(low), to64(high), category) {
			if gjk(g.Triangle(number).Corners[:], []V3{p0, p1}, NoCache, 0, false).Distance < reach {
				return true
			}
		}
		return false
	case *Hull:
		return gjk(g.Vertices, []V3{p0, p1}, NoCache, 0, false).Distance < reach
	case *Capsule:
		total := g.Radius + reach
		a0, a1 := g.A, g.B
		if !splatTiny(dot(sub(a1, a0), sub(a1, a0))) && !splatTiny(dot(sub(p1, p0), sub(p1, p0))) {
			r := sub(a0, p0)
			return dot(r, r) < total
		}
		pa, pb := closestParameters(a0, a1, p0, p1)
		d := sub(pb, pa)
		return dot(d, d) < float32(total*total)
	case *Sphere:
		e := sub(p1, p0)
		along := dot(sub(g.Centre, p0), e)
		length := dot(e, e)
		var nearest V3
		switch {
		case along <= 0 || !(float64(length) > tiny):
			nearest = p0
		case length <= along:
			nearest = p1
		default:
			nearest = add(scale(e, along/length), p0)
		}
		d := sub(g.Centre, nearest)
		total := reach + g.Radius
		return dot(d, d) < float32(total*total)
	}
	return false
}

// closestParameters is the closest points of two segments, the first part of (closestSegments
// without its final normalisation).
func closestParameters(a0, a1, b0, b1 V3) (V3, V3) {
	d1 := sub(a1, a0)
	d2 := sub(b1, b0)
	r := sub(a0, b0)
	a := dot(d1, d1)
	e := dot(d2, d2)
	nz1, nz2 := splatTiny(a), splatTiny(e)
	if !nz1 && !nz2 {
		return a0, b0
	}
	f := dot(r, d2)
	var s, t float32
	if !nz1 {
		s, t = 0, clamp01(f/e)
	} else {
		c := dot(r, d1)
		if !nz2 {
			t, s = 0, clamp01(-c/a)
		} else {
			b := dot(d2, d1)
			denominator := float32(e*a) - float32(b*b)
			if splatTiny(denominator) {
				s = clamp01((float32(b*f) - float32(c*e)) / denominator)
			}
			t = (float32(b*s) + f) / e
			if t < 0 {
				t, s = 0, clamp01(-c/a)
			} else if t > 1 {
				t, s = 1, clamp01((b-c)/a)
			}
		}
	}
	return add(scale(d1, s), a0), add(scale(d2, t), b0)
}
