// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"

	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/vec"
)

// DeflectBoxAt is the nearest of a deflector's boxes the segment from-to meets whose state's filter takes a projectile whose
// definition carries the target tags (nodes.DeflectFilter), and the share of the segment (0 to 1) where it enters it. The boxes
// are in the body's own space (x right, y up, z where it looks) at its eye; the space follows the aim. After
// commit c6a7e5c6 (combat/deflect.go).
func DeflectBoxAt(eye, forward Vec, boxes []nodes.DeflectBox, tags []uint64, from, to Vec) (nodes.DeflectBox, float64, bool) {
	return DeflectBoxInSight(eye, forward, boxes, tags, from, to, DeflectSight{})
}

// DeflectSight is the map a deflection's sight cast meets (DeflectBoxInSight): the world and the category a cast filter asset
// meets in it. The zero value casts nothing.
type DeflectSight struct {
	World    Collision
	Category func(filter uint64) int
}

// blocked reports whether the map stands between the box space's origin and the take point, for a box whose state casts.
//
// PROVEN (df1) stock commit check, which the projectile sweep calls after the take test
// and the distance test, and which skips the deflector when it returns false: no cast (true) when the
// state's +0xF8 m_lineOfSightFilter (STUConfigVarFilter) is null; else +0x118 m_deflectorEntity is evaluated as an entity id and looked
// up, as is the sweep's 4th argument (an id the sweep takes from the
// projectile); both go into the cast's ignore list, the filter into the query, the
// segment is arg2 -> arg3 = the deflector record +0x120 -> the take point (the sweep's [rbp-0x10]: start + dir * (amount - the
// projectile's +0x120)), and the cast must meet nothing. MEASURED (gdump): all four
// DeflectProjectiles nodes (0x2CC n9, 0x3A3 n18, 0x1D02 n7, 0x22F0 n14) set m_lineOfSightFilter to filter asset 0x0690000000000002 (the
// shots' default filter) and m_deflectorEntity to GetOwner (STUConfigVarGetOwner): the deflector's own body is ignored. HYPOTHESIS: record +0x120
// is the box space's origin (the eye here); the cast meets only the map (made entities the filter counts, e.g. barriers, are not
// cast against).
func (s DeflectSight) blocked(box nodes.DeflectBox, eye, take Vec) bool {
	if !box.Sight || s.World == nil {
		return false
	}
	d := Vec{take[0] - eye[0], take[1] - eye[1], take[2] - eye[2]}
	length := vec.Length(d)
	if length < 1e-6 {
		return false
	}
	category := collision.Shots
	if s.Category != nil {
		category = s.Category(box.SightFilter)
	}
	_, hit := RayWorldIn(s.World, eye, Vec{d[0] / length, d[1] / length, d[2] / length}, length, category)
	return hit
}

// DeflectBoxInSight is DeflectBoxAt with the stock sight cast before a box takes the shot (DeflectSight.blocked): a box whose
// take point the map hides from the box space's origin does not take it (a farther box may).
func DeflectBoxInSight(eye, forward Vec, boxes []nodes.DeflectBox, tags []uint64, from, to Vec, sight DeflectSight) (nodes.DeflectBox, float64, bool) {
	right := vec.Cross(Vec{0, 1, 0}, forward)
	if size := vec.Length(right); size > 1e-9 {
		right = Vec{right[0] / size, right[1] / size, right[2] / size}
	} else {
		right = Vec{1, 0, 0}
	}
	up := vec.Cross(forward, right)
	local := func(point Vec) [3]float64 {
		d := Vec{point[0] - eye[0], point[1] - eye[1], point[2] - eye[2]}
		return [3]float64{vec.Dot(d, right), vec.Dot(d, up), vec.Dot(d, forward)}
	}
	a, b := local(from), local(to)
	// The take test (nodes.DeflectBox.Cone): the shot is refused unless -dot(dir, forward) >= cos(cone); dir and
	// forward (the met box's z axis, hit record +0x20) PROVEN cv3.
	toward := 1.0
	if dir := (Vec{to[0] - from[0], to[1] - from[1], to[2] - from[2]}); vec.Length(dir) > 1e-9 {
		toward = -vec.Dot(dir, forward) / (vec.Length(dir) * math.Max(vec.Length(forward), 1e-9))
	}
	var met nodes.DeflectBox
	nearest, found := 0.0, false
	for _, box := range boxes {
		if clientmath.CosPoly(float32(float32(box.Cone)*float32(0.017453292))) > float32(toward) || !box.Filter.Admits(tags) {
			continue
		}
		lo := [3]float64{math.Min(box.Min.X, box.Max.X), math.Min(box.Min.Y, box.Max.Y), math.Min(box.Min.Z, box.Max.Z)}
		hi := [3]float64{math.Max(box.Min.X, box.Max.X), math.Max(box.Min.Y, box.Max.Y), math.Max(box.Min.Z, box.Max.Z)}
		if enter, ok := segmentEntersBox(a, b, lo, hi); ok && (!found || enter < nearest) &&
			!sight.blocked(box, eye, Along(from, Vec{to[0] - from[0], to[1] - from[1], to[2] - from[2]}, enter)) {
			met, nearest, found = box, enter, true
		}
	}
	return met, nearest, found
}

// segmentEntersBox is the slab test of the segment a-b against the box lo-hi, with the share of the segment where it enters
// the box (0 when it starts inside).
func segmentEntersBox(a, b, lo, hi [3]float64) (float64, bool) {
	enter, leave := 0.0, 1.0
	for axis := 0; axis < 3; axis++ {
		d := b[axis] - a[axis]
		if math.Abs(d) < 1e-12 {
			if a[axis] < lo[axis] || a[axis] > hi[axis] {
				return 0, false
			}
			continue
		}
		t0, t1 := (lo[axis]-a[axis])/d, (hi[axis]-a[axis])/d
		if t0 > t1 {
			t0, t1 = t1, t0
		}
		enter, leave = math.Max(enter, t0), math.Min(leave, t1)
		if enter > leave {
			return 0, false
		}
	}
	return enter, true
}
