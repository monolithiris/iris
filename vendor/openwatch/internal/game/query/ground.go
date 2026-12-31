// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import "math"

// A Shockwave state that is not ticked (m_useNewShockwave false) runs along the ground: after the sight test each candidate the
// search found is kept only when the ground from the wave's origin to it climbs no more than m_maxStepUpHeight and drops no more
// than m_maxStepDownHeight, both counted over the steep stretches (reads +0x158, +0x150, +0x148 and, for
// a wave whose +0x190 is false, passes them per candidate to the ground walk after the sight test
// ; a ticked wave tests a band instead, not modelled here). The fields are the wave's own: a
// TrackTargets search has none of them, so its own searches never walk.
const (
	walkRiseField   = "m_maxStepUpHeight"          // +0x150, the walk's xmm12: the most the ground may climb
	walkDropField   = "m_maxStepDownHeight"        // +0x158, xmm13: the most it may drop
	walkHeightField = "m_targetMaxHeightOffGround" // +0x148: how far below the origin the start's ground may lie, and the probe's extra depth
	waveTickedField = "m_useNewShockwave"          // +0x190: a ticked wave tests its band, not the ground
	walkDrop        = 2.0                          // : how far below each step the walk looks for the ground beyond the height
	walkUp          = 1.0                          // /: the target's ground cast starts this far over its feet, and reaches this far past the height
	walkSphere      = 0.45                         // : the radius of the sphere the first and last casts sweep
)

// Grounder is a world that finds the ground below a point: the height of the first map collision the segment meets going
// from its first point to its second; hit false when it meets none, known false when the world has no map to cast in (the
// walk then holds, as a sight ray is clear while the map loads).
type Grounder interface {
	Ground(from, to [3]float64) (height float64, hit, known bool)
}

// walks is the ground walk, from a target the sight test saw back to the wave's sight point (s120):
// the target's ground is a 0.45 m sphere cast from its transform's origin (:
// its feet) plus (0, 1, 0) down to its feet less height+1, the hit centre less
// the radius. The way is the sight state's +0x1D0 (the sight point) less its +0x1E0,
// cut into ceil(length) equal steps; step k at seen + k x way/steps is cast down
// 2 + height, a ray but for the last step, which sweeps the
// sphere; a miss fails. Each step's rise over the ground before adds to the climb; on a step
// whose |rise| is under its level length (the level distance from 1 m over the target's feet for the first,
// else 1) the climb first eases back towards zero by that length. A climb above rise or below -drop
// fails. The walk never casts from the feet themselves: walked from the sight point to the feet (before
// s120), its last cast started on the floor's surface and missed, and the slam's wave hit no one on flat ground.
// HYPOTHESIS/left out: the sphere casts are rays (the last one reaches 0.45 m further, as the sphere's bottom does), and a
// ground tagged 0x2A0 is not known.
func walks(g Grounder, feet, seen, sight [3]float64, rise, drop, height float64) bool {
	up := [3]float64{feet[0], feet[1] + walkUp, feet[2]}
	prev, ok, known := g.Ground(up, [3]float64{feet[0], feet[1] - height - walkUp - walkSphere, feet[2]})
	if !known {
		return true
	}
	if !ok {
		return false
	}
	way := sub(sight, seen)
	size := length(way)
	steps := int(size)
	if size > float64(steps) {
		steps++
	}
	climb := 0.0
	for k := 1; k <= steps; k++ {
		share := float64(k) / float64(steps)
		p := [3]float64{seen[0] + way[0]*share, seen[1] + way[1]*share, seen[2] + way[2]*share}
		reach := walkDrop + height
		if k == steps {
			reach += walkSphere
		}
		ground, ok, _ := g.Ground(p, [3]float64{p[0], p[1] - reach, p[2]})
		if !ok {
			return false
		}
		change := ground - prev
		level := 1.0
		if k == 1 {
			level = math.Hypot(up[0]-p[0], up[2]-p[2])
		}
		if math.Abs(change) < level {
			if climb > 0 {
				climb = math.Max(climb-level, 0)
			} else {
				climb = math.Min(climb+level, 0)
			}
		}
		climb += change
		if climb > rise || climb < -drop {
			return false
		}
		prev = ground
	}
	return true
}

// The ticked wave's band (m_useNewShockwave true: Reinhardt's Earthshatter, 01B:BE n1). At its begin the wave lays a
// list of segments at the state's +0x2C8: the half spread
// h = min(m_coneWidthInDegrees (+0x120, default 360) / 2 degrees, 0.5672 rad) about the wave's yaw m_coneYawInDegrees (+0x118,
// ), cut into segments h wide (each entry's +0x10 angle = start + h/2 + k*h, +0x14 half width h/2), every height
// (+0x18..+0x2C) the origin m_posOffset's y plus bandLift, +0x38 the ground tag 0x2A0 at the
// origin. A candidate is in the band when its level angle from the
// origin is within a segment's half width plus its radius over its level distance, its height is no lower than the
// segment's less drop (m_maxStepDownHeight, +0x158) + bandLift + 1 and no higher than the segment's less bandLift plus rise
// (m_maxStepUpHeight, the call's xmm3) + 4, and it stands no more than rise above the ground: so a wave misses whoever jumps
// over it. The ground ray starts a metre above the feet (adds (0,1,0) of: a ray
// from the feet themselves starts inside a flat floor and finds nothing, fx13). On a hit the height is over the ground
// found; on a miss it is over the matched segment's height less bandLift, the origin's
// , and passes when no more than
// rise.
// PROVEN (q9): the begin makes exactly two segments: r14 = 2 counts down the
// allocate-and-link loop (dec/jne), each entry +0x10 = the running angle, pushed on +0x2D0 (count +0x2D8).
// HYPOTHESIS/left out: the per-tick slot that moves the heights and
// drops segments is not read (the heights stay the origin's), a body with a multi-point component is tested at its origin
// rather than at its five points, the ground ray's filter (+0x130) and length and
// the 0x2A0 tag are not modelled (stock fails a hit on ground without the tag, every hit here
// counts as tagged).
const (
	bandLift    = 0.5
	bandMaxHalf = 0.5672 // , rad
	bandAbove   = 4.0    // the window's head room over the rise
	bandProbe   = 1.0    // how far below the rise the band's ground ray looks
	bandRayUp   = 1.0    // (0,1,0): the ray starts this far above the feet
)

// inBand is the band test for a body at feet with the given radius. axis is the wave's level direction (unit),
// (zero when the wave has none: the angle is not tested), cone its m_coneWidthInDegrees in degrees.
func inBand(g Grounder, origin, axis, feet [3]float64, radius, cone, rise, drop float64) bool {
	half := math.Min(cone/2*degree, bandMaxHalf)
	dx, dz := feet[0]-origin[0], feet[2]-origin[2]
	dist := math.Hypot(dx, dz)
	if dist > tiny && (axis[0] != 0 || axis[2] != 0) {
		off := math.Abs(math.Atan2(dx*axis[2]-dz*axis[0], dx*axis[0]+dz*axis[2]))
		if off > half+radius/dist {
			return false
		}
	}
	level := origin[1] + bandLift
	if feet[1] < level-(drop+bandLift+1) || feet[1] > level-bandLift+rise+bandAbove {
		return false
	}
	if g == nil {
		return true
	}
	ground, hit, known := g.Ground([3]float64{feet[0], feet[1] + bandRayUp, feet[2]}, [3]float64{feet[0], feet[1] - rise - bandProbe, feet[2]})
	if !known {
		return true
	}
	if !hit {
		ground = origin[1]
	}
	return feet[1]-ground <= rise
}
