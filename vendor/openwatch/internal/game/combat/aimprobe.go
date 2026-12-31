// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"sort"

	"openwatch/internal/game/aimstat"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/vec"
)

// Aim statistics (package aimstat): every command of a player with a client is turned into a frame of what its aim sees (the
// angle to each enemy's nearest aim point, whether the ray is inside its hit shape, whether the enemy is in view), and the
// player's collector gathers them. It only observes: nothing here changes a shot or a body.

// aimViewHalf is the half angle of the screen in which an enemy counts as in view (the widest horizontal field of view the
// client allows is 103 degrees at 16:9; 55 degrees covers its half with a margin for the sideways look of the head).
const aimViewHalf = 55 * math.Pi / 180

// aimOnReach is how far the aim ray reaches for the "on target" test, metres.
const aimOnReach = 200.0

// aimNear is the angle under which the ray is traced against an enemy's hit shape (a mesh trace costs more than an angle).
const aimNear = 15 * math.Pi / 180

// aimCosSlack is how far under the largest cosine so far an aim point's cosine may be and still have its angle taken (aimOffset).
// The angle falls at least as fast as the cosine rises, and math.Acos is within about 2.3e-13 of the true angle on [-1, 1] (its
// largest error comes from 1 - x*x near +-1; CHECKED against 2 atan2(sqrt(1-x), sqrt(1+x)) on 2e8 inputs), so the computed
// angle of a point further under is larger than the largest cosine's, whether or not math.Acos falls at every step.
const aimCosSlack = 1e-9

// aimScopeState is the state that scales the client's sensitivity while it is on: a scope (nodes' presentation states, AimSpeed).
const aimScopeState = "STUStatescriptStateAimSpeed"

type aimPlayer struct {
	collector *aimstat.Collector
	name      string
	hero      string
	// mapOnly is the map of mapOf, the collision the last command's rays were cast in, without its objects (aimSee).
	mapOf, mapOnly *collision.World
	// walls are the map's triangles that last hid the enemies, by their place in the frame (aimSee): a hint, right or not.
	walls [aimstat.MaxTargets]collision.Wall
}

// NoteClick counts a click for the player's statistics: how many degrees it lay off the crosshair's way, and whether its shot was put
// back on it (commands.Command.HoldClick). A player's first command has made no collector yet and is not counted.
func (c *Combat) NoteClick(p Combatant, off float64, held bool) {
	if ap := c.aim[p.Slot()]; ap != nil {
		ap.collector.Click(off, held)
	}
}

// probeAim feeds one command of a player to its collector.
func (c *Combat) probeAim(p Combatant, command commands.Command) {
	if sideOf(p) != "client" {
		return
	}
	slot := p.Slot()
	ap := c.aim[slot]
	if ap == nil {
		cfg := aimstat.Config{}
		if q := p.Quanta(); q > 0 {
			cfg.Dt = float64(q) / 1e6
		}
		if c.aim == nil {
			c.aim = map[int]*aimPlayer{}
		}
		ap = &aimPlayer{collector: aimstat.New(cfg)}
		c.aim[slot] = ap
	}
	ap.name = p.Name()
	if !p.HasBody() || c.IsDead(p) {
		ap.collector.Break()
		return
	}
	if c.aimTick != c.tick || c.aimTargets == nil {
		c.aimTick, c.aimTargets = c.tick, c.appendTargets(c.aimTargets[:0]) // read here alone
	}
	aimYaw, aimPitch := command.Aim()
	f := &c.aimFrame
	f.Number, f.Yaw, f.Pitch, f.Fire, f.N = command.Frame, aimYaw, aimPitch, command.Buttons&commands.Fire != 0, 0
	f.HasClick, f.ViewYaw, f.ViewPitch = command.HasClick, command.Yaw, command.Pitch
	f.Scoped = false
	if script := steeredScript(p); script != nil {
		_, f.Scoped = script.ActiveState(aimScopeState)
	}
	eye := c.EyeOf(p)
	aim := Aim(aimYaw, aimPitch)
	view := c.viewTick(p, command)
	ffa := c.cfg.Arena.FreeForAll()
	world := c.cfg.Arena.Collision()
	if w, _ := world.(*collision.World); ap.mapOf != w {
		ap.mapOf, ap.mapOnly = w, w.WithOverlay(nil)
	}
	for i := range c.aimTargets {
		t := &c.aimTargets[i]
		if f.N == aimstat.MaxTargets {
			break
		}
		if sameShooter(*t, p) || (!ffa && t.Team == p.Team()) || c.vitalsOf(*t).Dead() {
			continue
		}
		seen := c.aimSee(p, t, eye, aim, view, world, ap.mapOnly, &ap.walls[f.N])
		f.Targets[f.N] = seen
		f.N++
	}
	ap.collector.Add(f)
}

// aimToward is the unit direction from the eye to the middle of a target's capsule and the distance.
func aimToward(t *Target, eye Vec) (Vec, float64) {
	a, b := t.Segment()
	mid := Vec{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2}
	d := vec.Sub(mid, eye)
	length := vec.Length(d)
	if length < 1e-6 {
		return Vec{}, 0
	}
	return Vec{d[0] / length, d[1] / length, d[2] / length}, length
}

// aimOffset is the smallest angle from the aim to one of the target's aim points: the middle of its capsule, its head and the
// middle of each capsule hit volume. The angle is taken only of a point whose cosine is within aimCosSlack of the largest so far:
// the others cannot be the nearest.
func aimOffset(t *Target, eye, aim Vec) float64 {
	best, most := math.Inf(1), math.Inf(-1)
	try := func(p Vec) {
		d := vec.Sub(p, eye)
		length := vec.Length(d)
		if length < 1e-6 {
			best, most = 0, math.Inf(1) // no angle is under 0; a NaN still passes the test below, as it spoiled the minimum
			return
		}
		cos := (d[0]*aim[0] + d[1]*aim[1] + d[2]*aim[2]) / length
		cos = math.Max(-1, math.Min(1, cos))
		if cos < most-aimCosSlack {
			return
		}
		most = math.Max(most, cos)
		best = math.Min(best, math.Acos(cos))
	}
	a, b := t.Segment()
	try(Vec{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2})
	try(Vec{t.Feet[0], t.Feet[1] + t.Eye - 0.1, t.Feet[2]})
	// toWorld, with the yaw's sine and cosine taken once for the body rather than twice for each volume
	turned := t.Turn != ([4]float64{})
	var s, c float64
	if !turned && len(t.Volumes) > 0 {
		s, c = math.Sin(t.Yaw), math.Cos(t.Yaw)
	}
	toWorld := func(m Vec) Vec {
		if turned {
			return t.fromFeet(rotated(t.Turn, m))
		}
		return t.fromFeet(yawed(s, c, m))
	}
	for i := range t.Volumes {
		v := &t.Volumes[i]
		if len(v.Planes) > 0 || len(v.Triangles) > 0 {
			continue
		}
		wa, wb := toWorld(v.A), toWorld(v.B)
		try(Vec{(wa[0] + wb[0]) / 2, (wa[1] + wb[1]) / 2, (wa[2] + wb[2]) / 2})
	}
	return best
}

// aimNotTaken is the offset of an enemy aimBeyond puts out of view: above aimViewHalf, as its angle is.
const aimNotTaken = float32(math.Pi)

// aimBeyond reports whether every aim point of the target (aimOffset's) is surely more than aimViewHalf from the aim. They all lie
// within r of the middle of its capsule, and the angle from the aim to a point of that ball is at least the angle to its centre less
// the ball's half angle seen from the eye, asin(r / distance). That is above A = aimViewHalf + 1e-6 when the angle to the centre is
// above A + asin(x), x = r / distance, an angle under pi: when its cosine is under cos(A) sqrt(1 - x*x) - sin(A) x. It answers false
// whenever it cannot say: the centre within A of the aim (then no ball around it is past A), the eye in the ball, a rotation that is
// not a unit one (rotated turns and scales then), a NaN in a place or the aim. The margins (r a little larger, A 1e-6 rad past) are far above the
// rounding of aimOffset's angles, so an enemy it answers true for has an aimOffset above aimViewHalf too.
func aimBeyond(t *Target, eye, aim Vec) bool {
	up := (t.Radius + max(t.Radius, t.Height-t.Radius)) / 2 // the middle's height over the feet (Segment's, which copies t)
	d := Vec{t.Feet[0] - eye[0], t.Feet[1] + up - eye[1], t.Feet[2] - eye[2]}
	l2, dot := d[0]*d[0]+d[1]*d[1]+d[2]*d[2], d[0]*aim[0]+d[1]*aim[1]+d[2]*aim[2]
	if dot >= 0 && dot*dot >= aimBeyondCos*aimBeyondCos*l2 {
		return false // the centre within A of the aim (most enemies on screen), told with no root: the test below would say no
	}
	length := math.Sqrt(l2)
	cos := math.Max(-1, math.Min(1, dot/length))
	if !(cos < aimBeyondCos) {
		return false
	}
	head := t.Eye - 0.1 - up
	r2 := head * head
	turned := t.Turn != ([4]float64{})
	if q := t.Turn; turned && math.Abs(q[0]*q[0]+q[1]*q[1]+q[2]*q[2]+q[3]*q[3]-1) > 1e-9 {
		return false
	}
	for i := range t.Volumes {
		v := &t.Volumes[i]
		if len(v.Planes) > 0 || len(v.Triangles) > 0 {
			continue
		}
		m := Vec{(v.A[0] + v.B[0]) / 2, (v.A[1] + v.B[1]) / 2, (v.A[2] + v.B[2]) / 2} // from the feet, before the body's turn
		if turned {
			d := vec.Length(m) + math.Abs(up)
			r2 = max(r2, d*d)
		} else { // a yaw keeps a point's height and its distance across
			r2 = max(r2, m[0]*m[0]+m[2]*m[2]+(m[1]-up)*(m[1]-up))
		}
	}
	r := math.Sqrt(r2)*(1+1e-9) + 1e-9
	if !(length > r+1e-5) { // and no aim point within aimOffset's 1e-6 of the eye, whose angle it takes as 0
		return false
	}
	x := r / length
	return cos < aimBeyondCos*math.Sqrt(1-x*x)-aimBeyondSin*x
}

// aimBeyondCos and aimBeyondSin are aimBeyond's cos(A) and sin(A).
var aimBeyondCos, aimBeyondSin = math.Cos(aimViewHalf + 1e-6), math.Sin(aimViewHalf + 1e-6)

// AimSummaries are the players' aim statistics so far, in slot order.
func (c *Combat) AimSummaries() []aimstat.Summary {
	slots := make([]int, 0, len(c.aim))
	for s := range c.aim {
		slots = append(slots, s)
	}
	sort.Ints(slots)
	out := make([]aimstat.Summary, 0, len(slots))
	for _, s := range slots {
		ap := c.aim[s]
		if ap.collector.Frames() > 0 {
			out = append(out, ap.collector.Summary(ap.name, ap.hero))
		}
	}
	return out
}

// aimSee is what the aim sees of one enemy: the target as the shooter's client drew it at view. mapOnly is world's map without its
// objects (nil: none apart), wall what of it hid this enemy last. An enemy whose aim points are all further from the aim than
// aimViewHalf (aimBeyond) is out of view and not on target, and its offset is not taken: aimstat reads the offset of an enemy in view only (nearest, Collector.targets).
func (c *Combat) aimSee(viewer Combatant, t *Target, eye, aim Vec, view float64, world Collision, mapOnly *collision.World, wall *collision.Wall) aimstat.Seen {
	s := c.seenBy(viewer, *t, view)
	if aimBeyond(&s, eye, aim) {
		return aimstat.Seen{ID: t.Entity, Offset: aimNotTaken}
	}
	offset := aimOffset(&s, eye, aim)
	seen := aimstat.Seen{ID: t.Entity, Offset: float32(offset)}
	if offset < aimViewHalf {
		if toward, length := aimToward(&s, eye); length > 0 {
			// the map alone first: a wall of it short of the enemy hides him whatever the objects hold (RayHit answers the nearer
			// of the two), and their walk costs more than the map's
			hidden := mapOnly.Blocked(eye, toward, length-s.Radius, collision.Shots, wall)
			if w, ok := world.(*collision.World); ok && w != nil && mapOnly != nil && !hidden {
				// world is mapOnly's map with the objects: its ray answers an object's face when it is nearer than the map's wall, else
				// the wall, which is at the enemy's radius short of him or past. So the objects alone decide, and the map is not walked
				// again.
				wall, _, hit := w.OverlayRay(eye, toward, length, collision.Shots)
				seen.InView = !hit || wall >= length-s.Radius
			} else if !hidden && world != nil {
				wall, hit := RayWorldIn(world, eye, toward, length, collision.Shots)
				seen.InView = !hit || wall >= length-s.Radius
			} else {
				seen.InView = !hidden
			}
		}
	}
	if offset < aimNear {
		_, _, seen.On = s.Trace(eye, aim, aimOnReach)
	}
	return seen
}
