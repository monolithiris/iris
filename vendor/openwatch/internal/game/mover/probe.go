// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
)

// The ground probe.

// The ground disc and what the probe does with its hit.
const (
	raySin   float32 = 0.95105654    // sin of 72 degrees
	rayCos   float32 = 0.309016973   // cos of 72 degrees
	flatTiny float32 = 1.1754944e-36 // a horizontal direction this short squared has none
)

// discPoints is the probe's ground disc: count points round a circle of radius, 0.015 high, the
// first at +z, each next turned by the float32 sine and cosine of 2 pi / count (the client's sinf and cosf give
// the same, checked for 1..64), then the centre.
// The points are appended to out, which is empty: room on the caller's stack.
func (m *Mover) discPoints(out []contacts.V3, count int, radius float64) []contacts.V3 {
	step := f32(float64(twoPi) / f32(float64(count)))
	sine, cosine := f32(math.Sin(step)), f32(math.Cos(step))
	s, c := 0.0, 1.0
	if cap(out) < count+1 {
		out = make([]contacts.V3, 0, count+1)
	}
	for i := 0; i < count; i++ {
		out = append(out, contacts.V3{float32(f32(s * radius)), m.r.discRadius, float32(f32(c * radius))})
		s, c = f32(f32(c*sine)+f32(s*cosine)), f32(f32(c*cosine)-f32(s*sine))
	}
	return append(out, contacts.V3{})
}

// flatUnit is (x, z) of the horizontal vector (x, 0, z) made unit as does it (rsqrtps refined as (3
// - r r l) r / 2); ok is false when it is too short.
func flatUnit(x, z float64) (float64, float64, bool) {
	length := f32(f32(x*x) + f32(z*z))
	if !(length >= float64(flatTiny)) {
		return 0, 0, false
	}
	r := float64(contacts.RsqrtEstimate(float32(length)))
	k := f32(f32(3.0-f32(f32(r*r)*length)) * f32(0.5*r))
	return f32(x * k), f32(z * k), true
}

// dot3 is the engine's dot product of float64 vectors: the lane products round to float32, then (x + y) + z.
func dot3(a, b [3]float64) float64 {
	x, y, z := f32(a[0]*b[0]), f32(a[1]*b[1]), f32(a[2]*b[2])
	return f32(f32(x+y) + z)
}

func sub3(a, b [3]float64) [3]float64 {
	return [3]float64{f32(a[0] - b[0]), f32(a[1] - b[1]), f32(a[2] - b[2])}
}

// planeHeight is where the probe's segment meets the plane of its hit: the height
// at the fraction (n.start - n.point) / -n.dir, 1 / -n.dir from rcpss refined once; the hit's own
// height when the segment runs along the plane or meets it beyond its ends.
func (m *Mover) planeHeight(start, end, point, normal [3]float64) float64 {
	direction := sub3(end, start)
	across := -dot3(direction, normal)
	if across >= float64(m.r.planeSteep) {
		r := float64(contacts.RecipEstimate(float32(across)))
		inverse := f32(f32(r+r) - f32(f32(r*r)*across))
		t := f32(inverse * f32(dot3(normal, start)-dot3(point, normal)))
		if 0.0 <= t && t <= 1.0 {
			return f32(f32(t*direction[1]) + start[1])
		}
	}
	return point[1]
}

func wide(v contacts.V3) [3]float64 { return [3]float64{float64(v[0]), float64(v[1]), float64(v[2])} }

func narrow(v [3]float64) contacts.V3 {
	return contacts.V3{float32(v[0]), float32(v[1]), float32(v[2])}
}

// obstacleGround is where the vertical ray at (x, z) from top down to bottom meets the top of another character's body (its upper
// sphere), the highest of them: the ground a body stands on over another's head; an enemy's only (groundShapes: CODE, the
// probe's filter includes the other team's category alone, while the character collision is on). Playtest 20261107-1032
// frames 38975-38999 (Doomfist on an enemy bot at (1,269,283.5), floor 267.33; a replay without the bots lands on 267.33 at
// 38985): after five frames in the air (0x408, vy -0.2803) the stock client stood on the head too (from 38982 the flags agree),
// 0.1-0.3 m lower than the server with the spring's +0x34/+0x3C apart (gap-ground-on-body-height: the enemy's capsule height or
// place as the client has it, not the filter).
func (m *Mover) obstacleGround(x, z, top, bottom float64) (collision.Ground, bool) {
	var best collision.Ground
	found := false
	for _, s := range m.groundShapes() {
		c, ok := s.Geometry.(*contacts.Capsule)
		if !ok || s.Mask&m.category == 0 {
			continue
		}
		cx, cy, cz := float64(c.B[0]), float64(c.B[1]), float64(c.B[2])
		r := float64(c.Radius)
		dx, dz := x-cx, z-cz
		d2 := dx*dx + dz*dz
		if d2 >= r*r {
			continue
		}
		rise := math.Sqrt(r*r - d2)
		y := cy + rise
		if y > top || y < bottom || (found && y <= best.Y) {
			continue
		}
		best = collision.GroundAt([3]float64{x, y, z}, [3]float64{dx / r, rise / r, dz / r}, 0)
		found = true
	}
	return best, found
}

func (m *Mover) topSpeed() float64 {
	d := m.values
	if m.Crouched() {
		return math.Max(d.CrouchForward, math.Max(d.CrouchBackward, d.CrouchStrafe))
	}
	return math.Max(d.RunForward, math.Max(d.RunBackward, d.RunStrafe))
}

// probe is the ground the feet stand on or land on (ok false if none), and whether the probe met a surface that
// is not ground (flag 0x80000).
func (m *Mover) probe(dt float64) (ground collision.Ground, ok bool, under bool) {
	return m.probeFor(dt, true)
}

// probeFor is probe; with used false its ground goes unused and only what it met (met, Underfoot) counts, so it leaves out the
// disc, which only makes the ground, where the world says its rays only read (pureWorld: the disc's rays ask the made entities,
// and the ray before it posed the map's objects at this clock).
func (m *Mover) probeFor(dt float64, used bool) (ground collision.Ground, ok bool, under bool) {
	d := m.values
	// The probe stands at the body's place as its parent's frame holds it now (the place the carry record
	// also measures from): on a carrier that moved since the last tick that is the carried place, not where the body stood.
	// Its ray goes from there shifted by the parent velocity times the tick (the state's microseconds
	// +0xE0 times 1e-6), and its top is the lift and radius over that place plus the carry's vertical part (
	// : the body's height over the state's place, added to the capsule's when the body has a parent). The disc starts at the
	// carried place without the velocity. MEASURED (stock replay s35, Lijiang spawn door leaf 800008DD:137, frames 4196,
	// 4203, 4217, 4231, 4238, 4245 of run 20261107-171358): the swinging leaf took the body 0.46 m along on the tick the server probed
	// where the body had stood, met the sloped door step under it (world, 267.55) and left the feet 0.44 m under the step at the
	// carried place, where the client stood on the leaf (local y 0.427 against -0.111). The probe after the move (reparent) has no
	// carry left (move clears it).
	cx, cy, cz := m.carryShift[0], m.carryShift[1], m.carryShift[2]
	x, y, z := m.Position[0]+cx, m.Position[1]+cy, m.Position[2]+cz
	rx, rz := x, z
	switch {
	case m.leadOn: // the lead of a carrier the client places from its records (carrierLead), as it posed it at the last step's time
		rx, rz = x+m.lead[0], z+m.lead[2]
	case cx != 0 || cy != 0 || cz != 0:
		rx, rz = x+m.carrierVelocity[0]*dt, z+m.carrierVelocity[2]*dt
	}
	radius, _ := m.capsule(m.Crouched())
	top := y + m.pogoNow() + m.spring + radius + cy
	var reach float64
	if m.flags&m.r.inAir == 0 {
		vx, vy, vz := m.Velocity[0], m.Velocity[1], m.Velocity[2]
		speed := math.Min(math.Sqrt(vx*vx+vy*vy+vz*vz), m.topSpeed())
		reach = math.Max(d.StepDown, m.slopeTan*dt*speed*m.r.probeFactor)
	}
	bottom := y - reach
	hit, found := m.world.Ground(rx, rz, top, bottom, m.category)
	if og, ok := m.obstacleGround(rx, rz, top, bottom); ok && (!found || og.Y > hit.Y) { // another character's head is the ground
		hit, found = og, true
	}
	m.met, m.metFound = hit, found
	under = found && hit.Surface&collision.NotGround != 0
	if d.GravityScale <= 0 {
		return collision.Ground{}, false, under
	}
	// The disc is swept only where the ray found no ground, in the air too: a higher face under the disc's rim does not
	// replace the ray's. MEASURED,
	// client-game1-20261017-233336 8759: Valkyrie ended with her feet 16 cm into a slope; the ray's face, which she moved
	// away from, did not land her client for five frames, where the disc's, 2.4 cm higher and tilted toward her, landed
	// the server's at once and the held jump launched it, 0.44 m apart after.
	if found && hit.Normal[1] > m.slopeCos && hit.Surface&collision.NotGround == 0 {
		return hit, true, under
	}
	if d.GroundCircleRays <= 0 || !used && m.pureWorld != nil && m.pureWorld() {
		return collision.Ground{}, false, under
	}
	return m.discGround(x, y, z, radius+cy, reach, under) // the carry's vertical part over the start as over the ray's top
}

// discGround is the ground the swept disc finds when the probe's ray found none (under: the probe met a surface that is
// not ground); the same results as probe.
func (m *Mover) discGround(x, y, z, radius, reach float64, under bool) (collision.Ground, bool, bool) {
	d := m.values
	// The disc swept from the ray's start to its end, in float32 as the client: the start at the
	// capsule's lower sphere centre (the body's height over the feet + the radius).
	start := [3]float64{x, f32(y + f32(radius+f32(f32(y+m.lift())-y))), z}
	end := [3]float64{x, f32(y - f32(reach)), z}
	rim := f32(f32(max(1.0, m.r.circleScale)*f32(d.GroundCircleRadius)) - float64(m.r.discRadius))
	var room [17]contacts.V3 // a disc of up to 16 rays and its centre
	points := m.discPoints(room[:0], d.GroundCircleRays, rim)
	if m.discAround == nil {
		m.discAround = new(contacts.Around)
	}
	found2, hasHit := contacts.SceneSweepAround(m.world.Engine(), m.discAround, m.groundShapes(), narrow(start), narrow(end), points, m.r.discRadius, m.category)
	if !hasHit {
		return collision.Ground{}, false, under
	}
	point, normal := wide(found2.Point), wide(found2.Normal)
	shape := found2.Shape
	surface := 0
	if found2.Triangle >= 0 {
		surface = int(shape.Geometry.(*contacts.MeshShape).Records()[found2.Triangle].Surface)
	}
	switch shape.Kind {
	case contacts.KindMesh:
		n, s, ok := m.face(shape, found2.Point)
		if !ok {
			return collision.Ground{}, false, under
		}
		normal, surface = wide(n), s
	case contacts.KindHull:
		p, n, s, ok := m.rays(start, point, normal)
		if !ok {
			return collision.Ground{}, false, under
		}
		point, normal, surface = p, n, s
	}
	under = under || surface&collision.NotGround != 0
	if surface&collision.NotGround != 0 || !(normal[1] > m.slopeCos32) {
		return collision.Ground{}, false, under
	}
	height := m.planeHeight(start, end, point, normal)
	g := collision.GroundAt([3]float64{x, height, z}, normal, surface)
	g.Owner, g.Part = shape.Owner, int(shape.Node)
	return g, true, under
}

// face is the ground where the disc swept into a mesh: the mesh's triangles within 0.05 of the
// hit (a box query, then each one's nearest point), the nearest by squared distance with 1.19e-5 of slack toward
// ground: a later triangle takes over when it is no farther + the slack while the last one was no ground, or
// nearer - the slack while it was. It is the face normal and surface when that one is ground, else ok is false.
// The hit point stays (1 cm out of the surface: the cast's), and the face normal stays in the frame of the collision
// body the mesh belongs to (as the client: a turned prop's is not turned back). CODE: the test is the
// triangle's normal in the body's frame against the up turned into that frame (the body's rotation from
// ), and what it stores in the result (+0x10) is that normal as it is; only its debug draw turns it to the world.
// An object's part hung on a node is a body of its own at the node's matrix (contacts.StaticShape.Body): an open door
// leaf's normal is then the one of the leaf's own frame, whose up part is far under the slope's cosine where the clip has
// folded the leaf down (0.31 on the 29.5 degree face of Nepal's spawn door 0x1D0E), so the face is no ground (discGround's
// normal test) and the disc gives none. With the door entity's frame instead (yawed 180 degrees there, run 20261103-083550)
// the plane through the disc's hit tilted the other way and stood the body 0.6 m over the leaf. INFERRED that the client's
// body of a part is at the node's matrix (its shape points in the node's frame); the face code itself is read.
func (m *Mover) face(shape *contacts.StaticShape, point contacts.V3) (contacts.V3, int, bool) {
	mesh := shape.Geometry.(*contacts.MeshShape)
	local, up := point, contacts.V3{0, 1, 0}
	if shape.Frame != nil {
		local = contacts.Unrotate(shape.Frame.Q, contacts.Sub(point, shape.Frame.T))
		up = contacts.Unrotate(shape.Frame.Q, up)
	}
	r := m.r.faceReach
	low := contacts.V3{local[0] - r, local[1] - r, local[2] - r}
	high := contacts.V3{local[0] + r, local[1] + r, local[2] + r}
	limit := float32(float32(r*r) * 3.0)
	var found struct {
		n       contacts.V3
		surface int
		ok      bool
	}
	for _, number := range mesh.Query([3]float64{float64(low[0]), float64(low[1]), float64(low[2])},
		[3]float64{float64(high[0]), float64(high[1]), float64(high[2])}, m.category) {
		rec := mesh.Records()[number]
		if int(rec.Mask)&collision.Mover == 0 {
			continue
		}
		c := mesh.Triangle(number).Corners
		d := contacts.Sub(contacts.ClosestOnTriangle(c[0], c[1], c[2], local), local)
		distance := contacts.Dot(d, d)
		var bound float32
		if found.ok {
			bound = limit - m.r.faceSlack
		} else {
			bound = limit + m.r.faceSlack
		}
		if distance > bound {
			continue
		}
		limit = distance
		surface := int(rec.Surface)
		found.ok = false
		if surface&collision.NotGround == 0 {
			n := contacts.Cross(contacts.Sub(c[1], c[0]), contacts.Sub(c[2], c[0]))
			length := contacts.Dot(n, n)
			if float64(length) > contacts.Tiny {
				n = contacts.Scale(n, contacts.Rsqrt(length))
				if float64(contacts.Dot(n, up)) > m.slopeCos32 {
					found.n, found.surface, found.ok = n, surface, true
				}
			}
		}
	}
	if found.ok && shape.Body != nil {
		n := found.n
		if shape.Frame != nil {
			n = contacts.Rotate(shape.Frame.Q, n)
		}
		found.n = contacts.Unrotate(*shape.Body, n)
	}
	return found.n, found.surface, found.ok
}

// rays is the ground where the disc swept into a polytope: five vertical rays 0.02 m round the
// hit, 72 degrees apart starting from the hit's direction from the disc's centre, moved 5 mm in under the hit,
// from the disc's start height down to 0.04 below the hit; the first that finds ground, else the first that finds
// anything. Unverified: the rays are World.Ground's (the client casts them through the engine's shapes, like its
// centre ray).
func (m *Mover) rays(start, point, normal [3]float64) (p, n [3]float64, surface int, ok bool) {
	hx, hy, hz := point[0], point[1], point[2]
	dx, dz, has := flatUnit(f32(hx-start[0]), f32(hz-start[2]))
	if !has {
		dx, dz = 0.0, 1.0
	}
	nudgeX, nudgeZ, hasNudge := flatUnit(-normal[0], -normal[2])
	if !hasNudge {
		nudgeX, nudgeZ = dx, dz
	}
	nx, nz := f32(nudgeX*float64(m.r.rayNudge)), f32(nudgeZ*float64(m.r.rayNudge))
	sine, cosine := float64(raySin), float64(rayCos)
	bottom := f32(hy - float64(m.r.rayBelow))
	for i := 0; i < 5; i++ {
		x := f32(hx + f32(f32(dx*float64(m.r.rayDiscSpread))+nx))
		z := f32(hz + f32(f32(dz*float64(m.r.rayDiscSpread))+nz))
		if hit, hitOK := m.world.Ground(x, z, start[1], bottom, m.category); hitOK {
			ground := hit.Surface&collision.NotGround == 0 && hit.Normal[1] > m.slopeCos32
			if !ok || ground {
				p, n, surface, ok = [3]float64{x, hit.Y, z}, hit.Normal, hit.Surface, true
				if ground {
					break
				}
			}
		}
		dx, dz = f32(f32(dz*sine)+f32(dx*cosine)), f32(f32(dz*cosine)-f32(dx*sine))
	}
	return p, n, surface, ok
}

// The ray's normal is the world's, parented or not (the slope test of the probe's ray and of the disc's rays). CODE: the probe
// takes its ray from, which casts the static world (cached on +0x14C0 and the ray's ends) and the objects (filter
// 0xE) through the same engine query and keeps the nearer hit's record (+0x10 normal) as it is, with no frame turned on
// either; dots that normal with the constant world up +0xB0 against the slope's cosine. A static
// face has no frame but the world's, so both records are in it. The face code of the disc's sweep is another
// path and keeps its body frame. The stand-in this replaces (s40: the part's body frame while parented to that node, MEASURED
// against stock run 154741 before s47/s48/s52) made the server leave Lijiang's spawn-door leaf on the tick after boarding (its
// face 0.988 up in the world, under the cosine in the leaf's frame) where the stock client stayed on it (stock run 20261107-183310,
// frames 4249-4300 every 7th: probe met the door step, owner 0, want none).
