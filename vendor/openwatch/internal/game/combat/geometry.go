// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"

	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/rayfilter"
	"openwatch/internal/vec"
)

// Vec is a point or direction.
type Vec = [3]float64

const epsilon = 1e-9

// Collision is the part of a map's collision combat asks: the first triangle along a ray. *collision.World is one
// (and a nil one finds nothing).
type Collision interface {
	RayHit(origin, direction [3]float64, length float64, category int, ignore func(collision.TriInfo) bool) (float64, collision.TriInfo, bool)
}

// Aim is the unit vector a command looks along: forward is (sin yaw, 0, cos yaw), the pitch is positive looking down.
func Aim(yaw, pitch int) Vec {
	y := float64(yaw) * 2 * math.Pi / 65536
	p := float64(pitch) * 2 * math.Pi / 65536
	return Vec{math.Sin(y) * math.Cos(p), -math.Sin(p), math.Cos(y) * math.Cos(p)}
}

// SpawnAim is the direction a projectile of a shot along aim (unit) leaves in, before its muzzle's spread, after
// commit b8be366c: the client's projectile aim solver (called per projectile of the shot record by
// ) turns the aim into a 16-bit yaw and pitch and back before the spread model's
// slot 6. CODE: the yaw is atan2(x, z) (0 when x and z are both 0), the pitch asin(y), but pi/2
// above y = 0.9998455 and -pi/2 below -0.9998455: an aim steeper
// than 88.993 degrees leaves straight up or down; the yaw is rounded to 65536/2pi (10430.378) steps and the pitch to 65536/pi
// (20860.756), each offset by 0x8000 and clamped to 0..0xFFFF; gives (sin yaw cos pitch, sin pitch, cos yaw cos
// pitch) back, in float32 (so a vertical shot keeps the yaw's 4e-8 of cos(float32(pi/2)) sideways). MEASURED (vm, the
// session of 2026-10-18 21:04, the recorder's X rows): two rockets fired at command pitch 16202 (89.000 degrees; the aim
// record's direction (-0.014013, -0.999848, -0.010395)) flew (0.000001, -35, 0.000001); seven fired below the limit flew
// their aim record's direction to 1e-6.
func SpawnAim(aim Vec) Vec {
	x, y, z := float32(aim[0]), float32(aim[1]), float32(aim[2])
	var yaw, pitch float64
	if x != 0 || z != 0 {
		yaw = float64(float32(math.Atan2(float64(x), float64(z))))
	}
	switch {
	case y > float32(0.9998455):
		pitch = float64(float32(math.Pi / 2))
	case y < float32(-0.9998455):
		pitch = float64(float32(-math.Pi / 2))
	default:
		pitch = float64(clientmath.Asinf(y))
	}
	short := func(angle float64, steps float32) float64 {
		v := float32(angle) * steps
		if v >= 0 {
			v += 0.5
		} else {
			v -= 0.5
		}
		return float64(min(0xFFFF, max(0, int(v)+0x8000)) - 0x8000)
	}
	yaw = float64(float32(short(yaw, 10430.378)) * float32(0.000095873802))
	pitch = float64(float32(short(pitch, 20860.756)) * float32(0.000047936901))
	cos := float64(float32(math.Cos(pitch)))
	return Vec{float64(float32(math.Sin(yaw)) * float32(cos)), float64(float32(math.Sin(pitch))), float64(float32(math.Cos(yaw)) * float32(cos))}
}

// Along is the point t along a ray.
func Along(origin, direction Vec, t float64) Vec {
	return Vec{origin[0] + direction[0]*t, origin[1] + direction[1]*t, origin[2] + direction[2]*t}
}

// RayCapsule is where a ray (unit direction) first meets the capsule around segment a-b: its distance, 0 from inside;
// ok is false when it misses.
func RayCapsule(origin, direction, a, b Vec, radius float64) (distance float64, ok bool) {
	ba, oa := vec.Sub(b, a), vec.Sub(origin, a)
	baba, bard, baoa := vec.Dot(ba, ba), vec.Dot(ba, direction), vec.Dot(ba, oa)
	if SegmentDistance(origin, a, b) <= radius {
		return 0, true
	}
	rdoa, oaoa := vec.Dot(direction, oa), vec.Dot(oa, oa)
	k2 := baba - bard*bard
	k1 := baba*rdoa - baoa*bard
	k0 := baba*oaoa - baoa*baoa - radius*radius*baba
	if math.Abs(k2) > epsilon {
		h := k1*k1 - k2*k0
		if h < 0 {
			return 0, false
		}
		t := (-k1 - math.Sqrt(h)) / k2
		y := baoa + t*bard
		if 0 < y && y < baba && t >= 0 {
			return t, true
		}
	}
	best, found := 0.0, false
	for _, centre := range [2]Vec{a, b} { // the end spheres
		oc := vec.Sub(origin, centre)
		half := vec.Dot(direction, oc)
		h := half*half - (vec.Dot(oc, oc) - radius*radius)
		if h >= 0 {
			t := -half - math.Sqrt(h)
			if t >= 0 && (!found || t < best) {
				best, found = t, true
			}
		}
	}
	return best, found
}

// SegmentDistance is the distance from a point to the segment a-b.
func SegmentDistance(point, a, b Vec) float64 {
	ab, ap := vec.Sub(b, a), vec.Sub(point, a)
	length := vec.Dot(ab, ab)
	t := 0.0
	if length > epsilon {
		t = max(0, min(1, vec.Dot(ap, ab)/length))
	}
	d := vec.Sub(point, Along(a, ab, t))
	return vec.Length(d)
}

// InSearchCone is the client's TrackTargets test of one body for a search with one
// cone of angle degrees (whole) along axis from origin, reach long:
// - the body's segment runs from its feet + min(radius, height/2) to its feet + max(height - radius, height/2); its
// point at the origin's height (clamped to it) is within reach + radius of the origin;
// - the point of the segment nearest the cone's axis (from origin - axis x reach to origin + axis x reach) is within
// angle/2 of the axis seen from the origin; a segment the axis passes through counts when it is ahead.
func InSearchCone(origin, axis Vec, reach, angle float64, t Target) bool {
	low := t.Feet[1] + min(t.Radius, t.Height/2)
	high := t.Feet[1] + max(t.Height-t.Radius, t.Height/2)
	level := vec.Sub(Vec{t.Feet[0], max(min(origin[1], high), low), t.Feet[2]}, origin)
	if vec.Dot(level, level) > (reach+t.Radius)*(reach+t.Radius) {
		return false
	}
	half := angle / 2 * math.Pi / 180
	if half >= math.Pi {
		return true
	}
	near, gap := segmentsClosest(Vec{t.Feet[0], low, t.Feet[2]}, Vec{t.Feet[0], high, t.Feet[2]},
		Along(origin, axis, -reach), Along(origin, axis, reach))
	to := vec.Sub(near, origin)
	ahead := vec.Dot(to, axis)
	if gap == 0 && ahead > 0 {
		return true
	}
	n := vec.Length(to)
	if n < 1e-9 {
		return true
	}
	return ahead/n >= math.Cos(half)
}

// segmentsClosest is the point of segment a0-a1 nearest segment b0-b1, and the distance between them.
func segmentsClosest(a0, a1, b0, b1 Vec) (Vec, float64) {
	d1, d2, r := vec.Sub(a1, a0), vec.Sub(b1, b0), vec.Sub(a0, b0)
	a, e, f := vec.Dot(d1, d1), vec.Dot(d2, d2), vec.Dot(d2, r)
	clamp := func(x float64) float64 { return max(0, min(1, x)) }
	var s, t float64
	switch {
	case a <= 1e-12 && e <= 1e-12:
	case a <= 1e-12:
		t = clamp(f / e)
	default:
		c := vec.Dot(d1, r)
		if e <= 1e-12 {
			s = clamp(-c / a)
		} else {
			b := vec.Dot(d1, d2)
			if denom := a*e - b*b; denom > 1e-12 {
				s = clamp((b*f - c*e) / denom)
			}
			t = (b*s + f) / e
			if t < 0 {
				t, s = 0, clamp(-c/a)
			} else if t > 1 {
				t, s = 1, clamp((b-c)/a)
			}
		}
	}
	p, q := Along(a0, d1, s), Along(b0, d2, t)
	return p, vec.Length(vec.Sub(p, q))
}

// RayWorld is the distance along a ray to the first triangle of the map's collision within length, ok false when
// nothing is in the way (or there is no collision yet).
func RayWorld(c Collision, origin, direction Vec, length float64) (float64, bool) {
	return RayWorldIn(c, origin, direction, length, collision.Shots)
}

// rayWorldFace is RayWorld with the face it met.
func rayWorldFace(c Collision, origin, direction Vec, length float64) (float64, collision.TriInfo, bool) {
	if c == nil || length <= 0 {
		return 0, collision.TriInfo{}, false
	}
	return c.RayHit(origin, direction, length, collision.Shots, nil)
}

// RayWorldIn is RayWorld against the triangles of a category (a cast filter asset's: match castCategory).
func RayWorldIn(c Collision, origin, direction Vec, length float64, category int) (float64, bool) {
	if c == nil || length <= 0 {
		return 0, false
	}
	distance, _, ok := c.RayHit(origin, direction, length, category, nil)
	return distance, ok
}

// PropBreaker is an arena whose map has props that break under fire (package breakables): a shot takes its damage off the first
// prop it reaches along its ray, a blast off every prop within its reach. The damage is a function of the distance.
type PropBreaker interface {
	BreakAlong(origin, direction Vec, reach float64, damageAt func(distance float64) float64)
	BreakAround(centre Vec, reach float64, damageAt func(distance float64) float64)
	// BreakAroundAt is BreakAround on the zones whose damage level is at most level (an explosion's PropBlast).
	BreakAroundAt(centre Vec, reach float64, level int, damageAt func(distance float64) float64)
	// BreakAlongAt is BreakAlong on the zones whose damage level is at most level (an impact's PropImpulse).
	BreakAlongAt(origin, direction Vec, reach float64, level int, damageAt func(distance float64) float64)
}

// breakImpactProps is a weapon hit's physics push on the props (PropImpulse): the first prop along its ray takes the impact's
// strength, flat, when its zone's level is at most the impact's; an impact without a strength pushes nothing. Without
// push the props only break (the blast pushes the body the projectile landed on: rocketDamage).
func breakImpactProps(b PropBreaker, origin, direction Vec, reach float64, h *HitDef, push bool) {
	if b == nil || h == nil {
		return
	}
	if p, ok := b.(PropPusher); ok && push && h.Impulse.Strength != 0 {
		p.PushAlong(origin, direction, reach, h.Impulse)
	}
	damage := h.Impulse.PropHealth()
	if damage <= 0 {
		return
	}
	b.BreakAlongAt(origin, direction, reach, h.Impulse.Level, func(float64) float64 { return damage })
}

// breakBlastProps is an explosion's physics blast on the props (PropBlast): its prop health, flat within its last ring, on the
// zones of its level or below.
func breakBlastProps(b PropBreaker, point Vec, h *HitDef) {
	if b == nil || h == nil {
		return
	}
	if p, ok := b.(PropPusher); ok && h.Props.Strength != 0 {
		p.PushAround(point, h.outerRadius(), h.Props.Strength)
	}
	damage := h.Props.PropHealth()
	if damage <= 0 {
		return
	}
	b.BreakAroundAt(point, h.outerRadius(), h.Props.Level, func(float64) float64 { return damage })
}

// PropPusher is a PropBreaker that also moves the map's physics props (definitions with STURigidBodyMoverComponent, flag R): the client's
// impact flush pushes the hit body (PropImpulse) and PhysicsExplosion pushes the bodies around it (PropBlast's
// strength), on every dynamic body whether a zone of it breaks or not. The server simulates the props it creates (match.physProp).
type PropPusher interface {
	PushAlong(origin, direction Vec, reach float64, impulse PropImpulse)
	PushAround(centre Vec, reach float64, strength float64)
}

// PropStopper is an Arena whose physics props stop a hitscan ray where they stand now: the client's trace meets a prop's entity by
// the shot-candidate word its create carries (match.shotCandidate), so a body behind the prop takes nothing on the shooter's client.
type PropStopper interface {
	PropAlong(origin, direction Vec, reach float64) (distance float64, hit bool)
}

// PropLander is an Arena whose made rigid bodies (the spawn room's balls) stop a projectile: it lands on the body's surface
// (normal: the surface's there) and its impact pushes it once (rocketDamage). A static physics prop does not stop one.
type PropLander interface {
	LandAlong(origin, direction Vec, reach float64) (distance float64, normal Vec, hit bool)
}

// ScriptedPropBreaker is a PropBreaker that also knows the props whose death a graph of their own waits for.
type ScriptedPropBreaker interface {
	BreakScriptedAround(centre Vec, reach float64, damageAt func(distance float64) float64)
}

// breakScriptedProps is an explosion's damage on the props a graph of their own watches (from main, combat.blast: damage times
// splash within the last ring at any zone level). Helix Rockets name no prop damage and level 0 for their blast and level 2 for their
// impact, and the Tutorial's 27 target blocks have health 1 at level 3: by the physics blast alone no rocket breaks one, and the
// ability step stands on its 0xB5C's 0x5A3 for ever. HYPOTHESIS: the client's path to such a prop's dead bit (component 57,
// ) is not read; main's rule is kept for them and the physics blast for every other prop.
func breakScriptedProps(b PropBreaker, point Vec, h *HitDef) {
	s, ok := b.(ScriptedPropBreaker)
	if !ok || h == nil || h.Amount <= 0 {
		return
	}
	s.BreakScriptedAround(point, h.outerRadius(), func(d float64) float64 { return h.Amount * h.Splash(d) })
}

func (c *Combat) breaker() PropBreaker {
	b, _ := c.cfg.Arena.(PropBreaker)
	return b
}

// outerRadius is the radius of the last ring of an explosion.
func (h *HitDef) outerRadius() float64 {
	if len(h.Rings) == 0 {
		return 0
	}
	return h.Rings[len(h.Rings)-1].Radius
}

// SweepCategorizer is an arena that knows the map category a projectile's world sweep meets for its volley's cast filter
// asset (rayfilter.Table.SweepCategory): per projectile, from data.
type SweepCategorizer interface {
	SweepCategory(filter uint64) int
}

// sweepCategory is the map category of the projectile's world sweep: the arena's for its cast filter, else the STUDominoFlags
// class default (rayfilter.DefaultFlags, the category of the shots' default filter 0x...02, which leaves m_category out).
// MEASURED (sb8, Practice Range, run 20261101-020522-sb6_tl_wall): Sombra's Translocator copy turned back at the team proxy
// face z 13.861 (x 50.37, y 2.43), which the old Shots-only sweep flew through.
func (c *Combat) sweepCategory(filter uint64) int {
	if s, ok := c.cfg.Arena.(SweepCategorizer); ok {
		return s.SweepCategory(filter)
	}
	return rayfilter.DefaultFlags
}

// RayWorldHit is the projectile's world sweep in the category (sweepCategory) with the unit normal of the triangle it met, on the side
// the ray came from.
func RayWorldHit(c Collision, origin, direction Vec, length float64, category int) (distance float64, normal Vec, ok bool) {
	distance, normal, _, ok = rayWorldHitOn(c, origin, direction, length, category)
	return distance, normal, ok
}

// rayWorldHitOn is RayWorldHit with the map object whose face the sweep met (0: the map's own face). The client's world hit keeps
// it: the cast's hit record names the entity of the body met, and the world-hit handler
// hands that entity to AttachAtHit, which keeps a stuck point in its frame.
func rayWorldHitOn(c Collision, origin, direction Vec, length float64, category int) (distance float64, normal Vec, object uint32, ok bool) {
	if c == nil || length <= 0 {
		return 0, Vec{}, 0, false
	}
	distance, tri, ok := c.RayHit(origin, direction, length, category, nil)
	if !ok {
		return 0, Vec{}, 0, false
	}
	return distance, collision.TriangleNormal(tri, direction), tri.Object, true
}
