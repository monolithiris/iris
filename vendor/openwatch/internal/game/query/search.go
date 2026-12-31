// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"cmp"
	"math"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The STUStatescriptStateTrackTargets fields (offsets from the client's type object), read from the data (unverified
// where the client's search calls obfuscated code).
const (
	// centreField is the search's centre: a position, or an offset from aroundField's entity that its yaw turns.
	centreField = "m_posOffset"
	// sweepFromField is the other end of a swing: with it the search is the capsule from it to the centre, as far across as
	// the radius, both ends in the asking entity's frame (a hammer's or a fist's arc, 2 m either side and 3 ahead; its
	// m_moveDuration, 0.1 s, is the time the swing takes to go from one end to the other, which the capsule covers whole).
	sweepFromField = "m_posOffsetPostMove"
	aroundField    = "m_posEntity" // the entity the search is around
	// aroundPointField (m_posHardPoint, config +0x138) is the hard point of that entity the search is around, instead of its feet: the shape
	// builder reads +0x130 as the entity and +0x138 as its hard point, looked up in the entity's table (CODE 0xC9A53C, 0xC9A68F). Valkyrie's
	// chain (0x79 n39) searches from hard point 1 of the beamed ally; from a Friendly Bot's feet, on the floor, its sight rays met the floor.
	aroundPointField = "m_posHardPoint"
	radiusField      = "m_radius"
	// radiusEndField (+0x160; null: no growth) is the radius the search grows to from m_radius (+0x150) in the m_moveDuration (+0x120)
	// seconds after the state's begin, a straight line (growthOf). Only Hanzo's Sonic Arrow 0x00C3 n11 names it (radius 0 to #422 = 9 m in 0.75 s).
	radiusEndField = "m_radiusPostMove"
	growthField    = "m_moveDuration"
	// coneYawField and coneUpField are the yaw and elevation of a cone in degrees, coneField its angle (360: all around).
	coneYawField = "m_coneYawInDegrees"
	coneUpField  = "m_conePitchInDegrees"
	coneField    = "m_coneWidthInDegrees"
	// aimPitchConeField (m_conePitchUsesAimPitch, config +0x218) lowers the cone's elevation by the aim pitch of the entity the search
	// is around, the asking entity's when it names none. CODE, the shape 0xC9A430: the pitch 0xC61F70 of that entity is kept at
	// [rbp+0x438] (0xC9A8F6 for +0x130's entity, 0xC9B202 for the state's own entity 0xCC6EF0; 0 when neither resolves, 0xC9A63E);
	// with +0x218 set it is loaded at 0xC9B8E0 and subtracted from m_conePitchInDegrees x deg-to-rad (0xC9B92B) before the axis is built.
	// 213 nodes set it, Nano Boost 0B9E n14, Repair Pack 0EDD n28 and Duplicate 19EB n27 among them (s157): without it their
	// cone lay level, so an ally the client found looking up or down at him was missed on the server, and one level ahead
	// that the client's raised cone left out was found.
	aimPitchConeField = "m_conePitchUsesAimPitch"
	// secondAngleField is the shape's second angle (config +0x128; shape.touches).
	secondAngleField = "m_negativeConeWidthInDegrees"
	// sightField (+0x21a, read in 0xcae3b0) has the search want free sight from its centre, or from sightFromField. It is not
	// m_allowTargetsToBeRemoved (+0x21d), which the node reads.
	sightField     = "m_lineOfSightRequired"
	sightFromField = "m_lineOfSightOverrideStartPos"
	// slabField makes the cone a band along the axis (config +0x168, the shape's +0x4C): see slab. slabNearField and
	// slabFarField (+0x110 and +0x108, 1 when unset) scale its width level with the axis and a metre above or below it.
	slabField     = "m_useAsCylinder"
	slabNearField = "m_coneHorizontalScale"
	slabFarField  = "m_coneVerticalScale"
	mostField     = "m_maxNumberOfTargets" // at most this many
	orderField    = "m_sortTargetsBy"      // byAngle: nearest the cone's axis first, else nearest first
	// The sight test's fields (0xca3570), whose expressions are evaluated for each candidate as runtime.EntityParam. pointField is where
	// a ray ends when pointFlagField is true; else it ends at the candidate's body. raysField are rays to try first, of which one clear
	// ray is enough; with raysOnlyField true there are no more than these, else the ray to the point is still tried when all are blocked.
	pointField     = "m_lineOfSightOverrideEndPos"
	pointFlagField = "m_useLineOfSightOverrideEndPos"
	raysField      = "m_secondaryLosChecks"
	raysOnlyField  = "m_requireSecondaryLosCheckSuccess"
	// shiftReachField (m_secondaryOffsetLOS, the config's +0x1A8; Orisa and Sigma 01B:CCC = 1) true: a ray with a shift first
	// casts from the sight origin to its shifted start, and a blocked one skips the ray (0xCAF5A1 passes it to the sight
	// test 0xCA3570, which hands it to the ray loop 0xCA4450: evaluated at 0xCA45CE, the reach ray 0xCA4631 before the
	// ray 0xCA46CE, a hit jumps to the next ray 0xCA46D7).
	shiftReachField = "m_secondaryOffsetLOS"
	// The parts of a ray of raysField: its start, or its shift, which puts the start at the sight origin plus it, and its end.
	rayStart = "m_start"
	rayShift = "m_startOffset"
	rayEnd   = "m_end"
	// The entity filter the candidates pass (+0x1F0). The other filter of the config, m_lineOfSightFilter (+0x188), is the sight rays'
	// and no candidate's, after LeSqueed's vm-casc-parser commit 354504ce (CODE in its reading: the scan 0xCAE3B0 reads +0x1F0
	// into the query and +0x188 only for the rays: the ray type at its +0x70, m_rayCastType, else the raycast filter, and the
	// filter itself to the visibility calls with +0x21B and +0x21C). Its m_rayCastType (a config var whose own m_rayCastType is the
	// asset) names the filter asset the sight rays cast with (the sight test 0xCA3570 evaluates it with the default at
	// 0xCA3A15).
	filterField      = "m_filter"
	otherFilterField = "m_lineOfSightFilter"
	rayAssetField    = "m_rayCastType"
	// pitchedField turns the centre about the eyes by the pitch of the entity the search is around, before its yaw (CODE: the
	// 1.74 PC client's TrackTargets +0x219, after upstream's pull request #79: Xref's reading).
	pitchedField = "m_posOffsetUsesAimPitch"
	// thickField (m_extraEntityRadius, TrackTargets config +0x158, kept at the shape's +0x48 by 0xC9BA37) widens every candidate's
	// body for the test of whether it touches the axis (0xC8E798 adds it to the body radius before the capsule test
	// 0xDC8720); a body that touches the axis and lies ahead is in before any cone or band test (0xC8E8EB..0xC8E937, block 2,
	// ahead of the band flag +0x4C at 0xC8E93F). Brigitte's Rocket Flail (01B:1248 n125/n126) has the cone 0 and the
	// thickness 0.5 x #154: a line as thick as its head, not a cone.
	thickField = "m_extraEntityRadius"
)

// byAngle is the order value (m_sortTargetsBy, the TrackTargets config's +0x210) that sorts the targets by how far off the view's
// axis they are: the client-constants table's query.order_by_angle (CODE: the client's sort 0xCA9570, mode 3 at 0xCA96C1,
// projects each candidate onto a 90 by 90 degree view from the source and sorts by the squared distance from the projected
// look point, so by the angle off the axis alone; the distance has no weight in it), after LeSqueed's vm-casc-parser commit
// d177c1da. Mode 1 sorts by the distance; mode 2 is not read yet (junk code) and keeps the nearest first. A ranking
// (m_sortTargetsRule) replaces the order's key (rankKey). The enum's value is the table's; it stays a constant here because the search's
// callers without an instance (the vectors' asker) hold no table.
const byAngle = 3

// allAround is the cone angle in degrees that leaves out nothing.
const allAround = 360.0

// found is a target the search found and its sort key.
type found struct {
	key    float64
	entity uint32
}

// A borrowed snapshot belongs to one search, even if its filters start another search.
type candidateBuffer interface {
	BorrowCandidates() []Facts
	ReturnCandidates([]Facts)
}

// Search is the entities a TrackTargets state finds now, best first. fields are the state's node fields; a is the
// state's instance.
func Search(w World, fields data.Object, a Asker) []uint32 {
	value := valueOf(fields, a)
	shape, ok := shapeOf(w, fields, a)
	if !ok {
		return nil
	}
	centre, radius, cone, axis, hasAxis, band := shape.centre, shape.radius, shape.cone, shape.axis, shape.hasAxis, shape.band
	sweeps, sweepFrom, sight, sightFrom, thick := shape.sweeps, shape.sweepFrom, shape.sight, shape.sightFrom, shape.thick
	ordered := fields[orderField] != nil && data.Int(fields[orderField]) == byAngle
	ranking := data.Obj(fields[rankingField])
	filter := data.Obj(fields[filterField])
	deadEligible := asksDead(filter)
	ground, walk := w.(Grounder)
	wave := fields[walkHeightField] != nil
	ticked := wave && expr.Truthy(value(waveTickedField))
	walk = walk && wave && !ticked
	level := fields[ShockwaveField] != nil
	var rise, drop, height float64
	if wave {
		rise, drop, height = expr.Float(value(walkRiseField)), expr.Float(value(walkDropField)), expr.Float(value(walkHeightField))
	}
	var bandAxis [3]float64
	bandOrigin := centre
	if ticked && hasAxis {
		bandAxis = normal([3]float64{axis[0], 0, axis[2]})
	}
	if at, ok := vectorOf(value(WaveBandOriginField)); ticked && ok {
		bandOrigin = at
	}
	var targets []found
	note := func(Facts, float64, string) {}
	if n, ok := w.(SearchNoter); ok {
		if f := n.SearchNotes(centre, radius); f != nil {
			note = f
		}
	}
	var candidates []Facts
	buffer, reuse := w.(candidateBuffer)
	if reuse {
		candidates = buffer.BorrowCandidates()
	} else {
		candidates = w.Candidates()
	}
	candidates = append(candidates, markersFor(w, fields, a)...)
	if reuse {
		defer buffer.ReturnCandidates(candidates)
	}
	for _, c := range candidates {
		a0, b0 := c.segment()
		point := closest(centre, a0, b0)
		if level {
			// a one-shot wave's shape tests the body level at the centre's height (levelPoint); the sight and walk below
			// still look at the body itself
			a0 = [3]float64{a0[0], centre[1], a0[2]}
			b0 = a0
		}
		gap := length(sub(closest(centre, a0, b0), centre))
		if gap < shape.inner-larger(c.Radius, c.Height/2) {
			note(c, gap, "behind the front")
			continue // behind the front's width (ShockwaveField)
		}
		distance := larger(0, gap-c.Radius)
		if sweeps {
			distance = larger(0, SegmentGap(a0, b0, sweepFrom, centre)-c.Radius)
		}
		if distance > radius {
			note(c, distance, "too far")
			continue
		}
		offAxis := 0.0
		if hasAxis {
			aimed := closest(along(centre, axis, dot(sub(point, centre), axis)), a0, b0)
			offAxis = angle(axis, normal(sub(aimed, centre)))
			// in at once (0xC8E932), whatever the cone's angle where the shape has no second angle (shape.touches).
			if shape.touches && touchesAhead(centre, axis, radius, a0, b0, c.Radius+thick) {
			} else if band != nil {
				if !band.holds(centre, axis, radius, a0, b0, c.Radius) {
					note(c, distance, "out of the band")
					continue
				}
			} else if off := coneAngle(centre, axis, radius, a0, b0, c.Radius+thick); off > cone/2 {
				note(c, distance, "out of the cone")
				continue
			}
		}
		if c.Word&DeadBit != 0 && !deadEligible {
			note(c, distance, "dead")
			continue
		}
		if c.Phased && phasedFrom(w, c, a) {
			note(c, distance, "phased")
			continue
		}
		if !Passes(w, filter, c, a) {
			note(c, distance, "filtered out")
			continue
		}
		seen := point
		if c.Marker { // stop short of a marker: it lies on the ground, the tutorial's sprint area 2.5 cm under its floor (from main)
			seen = along(point, normal(sub(sightFrom, point)), min(markerSightSlack, length(sub(sightFrom, point))))
		}
		if sight {
			at, ok := visibleAt(w, fields, a, c, sightFrom, seen)
			if !ok {
				note(c, distance, "not in sight")
				continue
			}
			seen = at
		}
		if walk && !walks(ground, c.Position, seen, sightFrom, rise, drop, height) {
			note(c, distance, "no ground walk")
			continue
		}
		if ticked && !inBand(ground, bandOrigin, bandAxis, c.Position, c.Radius, cone, rise, drop) {
			note(c, distance, "out of the wave's band")
			continue
		}
		note(c, distance, "found")
		key := distance
		if ordered {
			key = offAxis
		}
		if ranking != nil {
			if ranked, scored := rankKey(w, ranking, a, centre, c); scored {
				key = ranked
			}
		}
		targets = append(targets, found{key, c.Entity})
	}
	slices.SortFunc(targets, func(x, y found) int {
		if c := cmp.Compare(x.key, y.key); c != 0 {
			return c
		}
		return cmp.Compare(x.entity, y.entity)
	})
	limit := len(targets)
	if most := value(mostField); most != nil {
		limit = min(max(expr.Int(most), 0), len(targets))
	}
	out := make([]uint32, limit)
	for k := range out {
		out[k] = targets[k].entity
	}
	return out
}

// SearchNoter is a world that wants the verdict of each candidate of a search (the match's search log, OW174_SHOT_LOG):
// SearchNotes is called once a search with its shape's centre and radius, and answers nil to note nothing.
type SearchNoter interface {
	SearchNotes(centre [3]float64, radius float64) func(c Facts, distance float64, verdict string)
}

// ShockwaveField marks the search fields of a Shockwave state (nodes.shockwave's search shadow): its shape is the client's
// 0xC99A80, not the TrackTargets builder 0xC9A430. CODE: 0xC99A80 sets the shape's +0x4D (0xC9A26E), its second angle's
// cosines +0x38/+0x3C to 1 (0xC9A30D: none), its band +0x4C to 0 and its thickness +0x48 to 0. In the candidate test 0xC8E660
// a shape with +0x4D replaces the body's centre line by the one point at the shape centre's height (+0x4 into both ends,
// 0xC8E6B1..0xC8E6C7; without it the line runs from feet + min(r, h/2) to feet + max(h - r, h/2), 0xC8E6CC..0xC8E73C). Every
// later test runs on that point, in the client's order: the distance (0xC8E7D2..0xC8E87D, so a level one), the touch of the
// axis ahead with the body's radius (0xC8E848 capsule distance, 0xC8E8EB..0xC8E937: in, as there is no second angle), then the
// cone by the angle from the centre to the point's surface (0xC8EAAB..0xC8EB14, coneAngle; the point is level, so |dir.y| = 0
// takes the cosine +0x20). So the level test comes after the touch, not instead of it (s125). Every Shockwave builds this
// shape, ticked or not (s125b): its update 0xCAD0E0 calls 0xC99A80 at 0xCAD902 before it tests +0x190 (m_useNewShockwave, the byte
// [rbp-0x80] from 0xCAD3AC); the ticked gather 0xC9D810 (0xCAD9D7) and the unticked one 0xCAACF0 (0xCAD9DE) both query a box
// about the shape's centre with the one callback 0xCAB8A0 (0xC9D914, 0xCAADC6), which runs 0xCABB20 and so 0xC8E660 on every
// body (0xCABC0C). A ticked front's band test 0xCA4760 (0xCADBDD, inBand) comes after, on the bodies the shape kept.
// The front's width waveWidthField (config +0x1A0, STUStatescriptStateShockwave 01D67FA0's m_thickness by its field table)
// makes the shape's inner radius +0x44 = max(0, R - width) when the width is above 0 (0xC9A33D..0xC9A3CB; else +0x44 = 0 at
// 0xC9A3D2), R the front's radius +0x40 (the state's +0x294, 0xC9A333). 0xC8E660 drops a body whose point lies nearer the
// centre than +0x44 less max(r, h/2) (0xC8E7D2..0xC8E81F, the compare 0xC8E870..0xC8E87D): only the band behind the front
// finds. Of the install's four waves only Earthshatter (01B:BE n1, 1 x its scale STUConfigVarGetEntityScale, which the search answers 1) has a width.
const ShockwaveField = "$shockwave"

// WaveBandOriginField is a ticked Shockwave's band origin, its own m_posOffset (#431, the slammer's feet for Earthshatter), kept
// beside the search's centre, which the wave's search shadow swaps for the sight origin m_lineOfSightOverrideStartPos (2 m
// over the feet). The band's heights are the origin's y plus bandLift (0xC93125, nodes.shockwave.beginBand), so the band test
// (inBand) measures from it: measured from the sight origin, the window's floor sat 2 m too high and a victim standing more
// than 0.75 m below the slammer was out of the band (MEASURED on Ilios: a Roadhog 0.87 m down a street step 9 m ahead).
const WaveBandOriginField = "$waveBandOrigin"

// waveWidthField is a Shockwave's front width (ShockwaveField).
const waveWidthField = "m_thickness"

// shape is the volume a TrackTargets state searches, as the client's shape builder 0xC9A430 keeps it: a sphere about its centre,
// or the capsule from sweepFrom to the centre, cut by a cone or a band about its axis.
type shape struct {
	centre, sweepFrom, axis, sightFrom [3]float64
	radius, cone, thick                float64
	sweeps, hasAxis, sight             bool
	// touches says a body that touches the axis and lies ahead of the centre is in before the cone and band tests (touchesAhead).
	// CODE, the candidate test 0xC8E798: cl (0xC8E8B0..0xC8E8C0) is set when the cone's cosines (shape +0x20/+0x24, from the
	// angle +0x100 m_coneWidthInDegrees) leave something out, al (0xC8E8C2..0xC8E8DA) when the cosines +0x38/+0x3C of the second angle
	// (config +0x128 m_negativeConeWidthInDegrees, radians, 0 when unset: the builder 0xC9B9EB..0xC9BBE0) are below 1; with neither the body is in
	// (0xC8E8E4); a touch ahead with cl set returns al ^ 1 (0xC8E928..0xC8E937): in for every cone without a second angle. The
	// touch was taken before only for cone 0 or a thick line, so a 20 degree cone (Torbjörn's hammer's repair search, 0x168C
	// n33, its centre 1 m over his feet and 0.6 m under his eye) missed the turret he aimed at in its middle (s109). A shape with a
	// second angle (Reinhardt's and the Heavy Assault's, 4 nodes) keeps the old rule: its touch returns out on the client
	// (al ^ 1 = 0), not read further here (OPEN).
	touches bool
	// inner is a Shockwave front's inner radius (ShockwaveField): a body nearer the centre than it less max(r, h/2) is out.
	inner float64
	band  *slab
}

// shapeOf reads the volume of a state's search; false when it names neither a centre nor an asking entity the world knows.
func shapeOf(w World, fields data.Object, a Asker) (shape, bool) {
	value := valueOf(fields, a)
	centre, aroundFacts, hasAround, ok := originOf(w, value, a)
	if !ok {
		return shape{}, false
	}
	s := shape{centre: centre, radius: expr.Float(value(radiusField)), cone: allAround}
	if end := value(radiusEndField); end != nil {
		s.radius += (expr.Float(end) - s.radius) * growthOf(expr.Float(value(growthField)), a)
	}
	if from, ok := vectorOf(value(sweepFromField)); ok {
		s.sweeps = true
		s.sweepFrom = from
		if hasAround {
			s.sweepFrom = add(aroundFacts.Position, turn(from, aroundFacts.Yaw))
		}
	}
	if v := value(coneField); v != nil {
		s.cone = expr.Float(v)
	}
	s.hasAxis = s.cone < allAround && fields[coneYawField] != nil
	if s.hasAxis {
		// The axis's yaw and pitch turn the frame of the entity the search is around, the world's when it names none (CODE,
		// the shape 0xC9A430: the entity of +0x130 resolved, its transform's rows go to xmm13..xmm11 at 0xC9AE2C, else the
		// identity at 0xC9B889; the direction of +0x118 and +0xF8 in degrees, 0xC9B8E8..0xC9B9A6, is multiplied by those rows;
		// after LeSqueed's vm-casc-parser commit f89a2ae1). MEASURED there over the install's 79 nodes with the yaw field:
		// every one whose yaw is an entity's own aim (STUConfigVarGetEntityYaw of self) names no entity to search around, and every one
		// that names one (the charge graph 0x7D n117 and n155, 0x1203 n58, 0x1537 n16 and n58) gives a yaw relative to it: the
		// Charge's catch is #85 x 180/pi x 0.125, an eighth of its steering. Taken as the world's yaw, the catch's 30 degrees
		// always looked along +z, so a run any other way caught nothing.
		up := expr.Float(value(coneUpField))
		if data.Truthy(fields[aimPitchConeField]) {
			aimer, known := aroundFacts, hasAround
			if !known {
				aimer, known = w.Facts(a.Entity())
			}
			if known {
				up -= aimer.Pitch * 360 / s16Turn
			}
		}
		s.axis = direction(expr.Float(value(coneYawField)), up)
		if hasAround {
			s.axis = turn(s.axis, aroundFacts.Yaw)
		}
	} else if s.cone < allAround {
		// A cone with no axis of its own (a swing's 90 degrees) is around the way the entity it searches around faces: the
		// asking entity when the state names none. Without this a swing finds what stands behind the swinger.
		facing, known := aroundFacts, hasAround
		if !known {
			facing, known = w.Facts(a.Entity())
		}
		if known {
			s.axis = direction(facing.Yaw*360/s16Turn, -facing.Pitch*360/s16Turn)
			s.hasAxis = true
		}
	}
	if s.hasAxis && expr.Truthy(value(slabField)) {
		s.band = newSlab(s.cone, value(slabNearField), value(slabFarField))
	}
	s.sight = data.Truthy(fields[sightField])
	if s.sightFrom, ok = vectorOf(value(sightFromField)); !ok {
		s.sightFrom = centre
	}
	if v := value(thickField); v != nil {
		s.thick = larger(0, expr.Float(v))
	}
	s.touches = s.cone <= 0 || s.thick > 0 || expr.Float(value(secondAngleField)) == 0
	if fields[ShockwaveField] != nil { // 0xC99A80: no second angle, no thickness (ShockwaveField)
		s.touches, s.thick = true, 0
		if width := expr.Float(value(waveWidthField)); width > 0 && !math.IsInf(s.radius, 0) {
			s.inner = larger(0, s.radius-width)
		}
	}
	return s, true
}

// growthOf is how far a growing search has come: CODE, the shape 0xC9A430: elapsed ms (0x1B71D10: now - the state's begin, state +0x48) x 0.001
// / the time (+0x120), clamped to 0..1 (0xC9A525..0xC9A55F), 0 for no time above 0 (0xC9A538); radius = start + (end - start) x that
// (0xC9BA41..0xC9BA83; a null end reads as the start). 0 too for an asker that is no running state.
func growthOf(seconds float64, a Asker) float64 {
	clock, ok := a.(stateClock)
	if !ok || seconds <= 0 {
		return 0
	}
	return larger(0, min(float64(clock.stateMS())*0.001/seconds, 1))
}

// Reach is the volume of a TrackTargets state's search, for what is no candidate of it: a breakable prop, which the search's
// filter does not list (the client's melee list #375 stayed empty with a fence in front of the player, the C++ server's docs/
// breakable-props section 2, live session 15).
type Reach struct{ shape shape }

// ReachOf is the volume a state searches now; false when it has none.
func ReachOf(w World, s *runtime.State) (Reach, bool) {
	shape, ok := shapeOf(w, s.Node.Fields, InstanceAsker(w, s.Inst))
	return Reach{shape}, ok
}

// Holds reports whether a box touches the volume, as Search tests a body, the box in place of its capsule; point is the box's
// part nearest the volume.
func (r Reach) Holds(low, high [3]float64) (point [3]float64, in bool) {
	s := r.shape
	clamp := func(p [3]float64) [3]float64 {
		for k := range p {
			p[k] = larger(low[k], smaller(p[k], high[k]))
		}
		return p
	}
	point = clamp(s.centre)
	distance := length(sub(point, s.centre))
	if s.sweeps {
		// the nearest point of a box and a segment: a few turns of each nearest the other's settle on it
		for range 4 {
			point = clamp(closest(point, s.sweepFrom, s.centre))
		}
		distance = length(sub(point, closest(point, s.sweepFrom, s.centre)))
	}
	if distance > s.radius {
		return point, false
	}
	if !s.hasAxis || distance <= tiny {
		return point, true
	}
	aimed := clamp(along(s.centre, s.axis, dot(sub(point, s.centre), s.axis)))
	switch {
	case s.touches && touchesAhead(s.centre, s.axis, s.radius, aimed, aimed, s.thick):
		return point, true
	case s.band != nil:
		return point, s.band.holds(s.centre, s.axis, s.radius, aimed, aimed, 0)
	}
	return point, angle(s.axis, normal(sub(aimed, s.centre))) <= s.cone/2
}

// Sees is where the state's sight ray starts; false when it asks for no sight.
func (r Reach) Sees() ([3]float64, bool) { return r.shape.sightFrom, r.shape.sight }

// valueOf reads the state's fields by name; nil for one that is not set.
func valueOf(fields data.Object, a Asker) func(name string) expr.Value {
	return func(name string) expr.Value {
		cfg := fields[name]
		if cfg == nil {
			return nil
		}
		return a.Evaluate(cfg)
	}
}

// originOf is the search's centre and the entity it lies around, when it lies around one; ok is false when the state names no centre and
// the world does not know the asker.
func originOf(w World, value func(string) expr.Value, a Asker) (centre [3]float64, around Facts, hasAround, ok bool) {
	if v := value(aroundField); v != nil {
		around, hasAround = w.Facts(expr.ToEntity(v))
	}
	centre, hasCentre := vectorOf(value(centreField))
	if hasAround {
		var offset [3]float64
		if hasCentre {
			if expr.Truthy(value(pitchedField)) { // turned about the eyes by the pitch first
				sp, cp := math.Sincos(around.Pitch * 2 * math.Pi / s16Turn)
				y := centre[1] - around.Eye
				centre[1], centre[2] = around.Eye+y*cp-centre[2]*sp, y*sp+centre[2]*cp
			}
			offset = turn(centre, around.Yaw)
		}
		base := around.Position
		if points, named := w.(HardPoints); named {
			if hp, isAsset := value(aroundPointField).(expr.Asset); isAsset {
				if at, found := points.HardPoint(around.Entity, hp.GUID); found {
					base = at
				}
			}
		}
		return add(base, offset), around, true, true
	}
	if hasCentre {
		return centre, around, false, true
	}
	asker, ok := w.Facts(a.Entity())
	return asker.eyePosition(), around, false, ok
}

// Distances are the distances of the entities from a TrackTargets state's centre, one for each, measured as the search measures: from
// the centre to the nearest part of its body, so 0 inside it. The client's list (+0x1d0) takes them from its search's
// candidate pairs (0xCAFE68: the pair's +4), which its candidate test 0xC8E660 writes (called from 0xCABC0C). An entity the
// world does not know is 0.
// All are 0 when the search has no centre.
func Distances(w World, fields data.Object, a Asker, entities []uint32) []float64 {
	out := make([]float64, len(entities))
	centre, _, _, ok := originOf(w, valueOf(fields, a), a)
	if !ok {
		return out
	}
	for i, entity := range entities {
		if c, known := w.Facts(entity); known {
			out[i] = float64(gapOf(c, centre))
		}
	}
	return out
}

// gapOf is the client's distance of a candidate from a TrackTargets centre, all in float32 (0xC8E660; its +0x4D level flag
// is clear in this builder, 0xC9A430): the centre's height clamped into the body's line, low min(r, h*0.5) and high
// max(h-r, h*0.5) over its base (0xC8E6CC..0xC8E73C), then (dy*dy + dx*dx) + dz*dz (0xC8E80A..0xC8E83F), its root
// (root32, 0xC8E882), less the radius, at least 0 (0xC8E887..0xC8E8AC).
func gapOf(c Facts, centre [3]float64) float32 {
	base := c.base()
	r, h := float32(c.Radius), float32(c.Height)
	half := float32(h * 0.5)
	low, high := float32(min(r, half)+float32(base[1])), float32(max(float32(h-r), half)+float32(base[1]))
	cy := float32(centre[1])
	dx, dy := float32(float32(base[0])-float32(centre[0])), float32(max(min(cy, high), low)-cy)
	dz := float32(float32(base[2]) - float32(centre[2]))
	d2 := float32(float32(float32(dy*dy)+float32(dx*dx)) + float32(dz*dz))
	return max(float32(root32(d2)-r), 0)
}

// visible reports whether a candidate is in sight of from, as the client's 0xca3570 decides it: one clear ray is enough. It tries the rays
// of raysField first, then, where pointFlagField is true, the ray to the point pointField gives, else the rays to the
// candidate's own points (seesPoints: its hard points and the shares of its height), with an asker that knows the names;
// one that does not casts to the candidate's body (point, its nearest part). Every expression it evaluates reads the
// candidate as runtime.EntityParam, which the scan sets (0xcaf510 to 0xcaf685). A ray whose start or end
// reads nothing is not clear. A shifted start is the sight origin plus the shift (0xCA4588..0xCA4593 adds the shift to
// the float4 the scan evaluated from the config's +0x170 at 0xCAF240 and passed down), and with shiftReachField set a ray
// whose shifted start the origin does not reach is skipped.
func visible(w World, fields data.Object, a Asker, c Facts, from, point [3]float64) bool {
	_, ok := visibleAt(w, fields, a, c, from, point)
	return ok
}

// visibleAt is visible with the end of the ray that saw the candidate: the point the client's sight test 0xCA3570 keeps at its
// state's +0x1E0, where a ground wave's walk starts (walks).
func visibleAt(w World, fields data.Object, a Asker, c Facts, from, point [3]float64) (seen [3]float64, ok bool) {
	candidate := c.Entity
	value := func(cfg any) expr.Value { return a.EvaluateForTarget(cfg, candidate) }
	filter := data.GUID(data.Obj(data.Obj(fields[otherFilterField])[rayAssetField])[rayAssetField])
	tags, _ := driver.FilterTagLists(data.Obj(fields[otherFilterField]), a.Evaluate)
	clear := func(from, to [3]float64) bool {
		if w.Clear(SightRay{From: from, To: to, Filter: filter, Caster: a.Entity(), Target: candidate, Tags: tags}) {
			seen = to
			return true
		}
		return false
	}
	if rays, _ := fields[raysField].([]any); len(rays) > 0 {
		for _, item := range rays {
			ray := data.Obj(item)
			start, ok := [3]float64{}, true // the client's default
			if ray[rayStart] != nil {
				start, ok = vectorOf(value(ray[rayStart]))
			}
			if ray[rayShift] != nil {
				var shift [3]float64
				shift, ok = vectorOf(value(ray[rayShift]))
				start = add(from, shift)
				if ok && fields[shiftReachField] != nil && expr.Truthy(value(fields[shiftReachField])) && !clear(from, start) {
					continue
				}
			}
			end, found := vectorOf(value(ray[rayEnd]))
			if ok && found && clear(start, end) {
				return seen, true
			}
		}
		if fields[raysOnlyField] != nil && expr.Truthy(value(fields[raysOnlyField])) {
			return seen, false
		}
	}
	if fields[pointFlagField] != nil && expr.Truthy(value(fields[pointFlagField])) {
		if end, ok := vectorOf(value(fields[pointField])); ok {
			ok = clear(from, end)
			return seen, ok
		}
		return seen, false
	}
	if named, ok := a.(namedAsker); ok && named.Names() != nil {
		ok := seesPoints(w, fields, a, c, from, named.Names().Sight(), func(to [3]float64) bool { return clear(from, to) })
		return seen, ok
	}
	ok = clear(from, point)
	return seen, ok
}

// vectorOf is a Vec3's parts; false for any other value.
func vectorOf(v expr.Value) ([3]float64, bool) {
	vec, ok := v.(expr.Vec3)
	if !ok {
		return [3]float64{}, false
	}
	return [3]float64{vec.X, vec.Y, vec.Z}, true
}

// slab is the shape of a search whose m_useAsCylinder is set (after LeSqueed's vm-casc-parser commit 54b439cd; CODE: the shape 0xC9A430 keeps the flag at +0x4C, 0xC9BA89, and
// the test 0xC8E660 takes its branch at 0xC8E93F): a candidate within the radius of the centre (the test before it, the
// same as every search's) is in when it is not behind the centre along the axis and the gap between its body (the
// upright capsule of its radius) and the segment of the axis from the centre less the radius to the centre plus the
// radius is at most the band's half width there, tan(half the cone) x radius x the width factor; the factor goes from
// m_coneHorizontalScale with the body level with the axis to m_coneVerticalScale a metre or more above or below it. A body that touches the
// axis and lies ahead is in at once (0xC8E932). The width is the shape's +0x28/+0x2C (0xC9BAD2..0xC9BB1B: tanf of the
// half angle times the radius, times each factor); the gap and the two nearest points are the capsule test 0xDC8720 /
// 0xDC8B30. MEASURED, the data's own numbers: the Charge's catch (0x7D n117) has the cone 2 atan(#11861 / #9149) and the
// factor 2 at a metre, so its band is #11861 = 0.536 m either side of the run's line level with it, as wide as the cone is
// at the radius; and with its cone 0 (the first frame, #10764 still 0 at the run's begin) a bot whose body the line
// touches is caught at once, as the client caught the training bot of 2026-10-15 06:05 at 4485 (1.46 m off, 16 degrees
// aside of the run); the server, with a cone, brushed it off and caught it in the air three frames later.
type slab struct {
	tanHalf, near, far float64
}

// newSlab is the band of a cone in degrees and its two width factors (nil values: 1).
func newSlab(cone float64, near, far expr.Value) *slab {
	b := &slab{tanHalf: math.Tan(cone * 0.5 * degree), near: 1, far: 1}
	if near != nil {
		b.near = expr.Float(near)
	}
	if far != nil {
		b.far = expr.Float(far)
	}
	return b
}

// touchesAhead reports whether the body a0-b0 of the given radius touches the axis segment from the centre less the
// radius to the centre plus the radius at a point ahead of the centre (0xC8E8EB: the capsule gap is 0 and the body's
// point lies ahead along the axis).
func touchesAhead(centre, axis [3]float64, radius float64, a0, b0 [3]float64, bodyRadius float64) bool {
	onBody, onAxis := closestPair(a0, b0, along(centre, axis, -radius), along(centre, axis, radius))
	apart := sub(onAxis, onBody)
	if length(apart) > bodyRadius {
		return false
	}
	return dot(sub(onBody, centre), axis) > 0
}

// coneAngle is the angle between the axis and the point of the body a0-b0 of the given radius nearest the axis segment from the
// centre less the radius to the centre plus the radius: the client's cone test (0xC8E660) takes its closest points from 0xDC8720
// with each segment's radius (the body's, plus m_extraEntityRadius at the shape's +0x48; the axis's 0), so it measures to the
// body's surface, not its centre line. Overlapping the axis, the body is at 0xDC8B30's point between the two. Zarya's Projected Barrier (0x25C
// n18, a 10 degree cone): an ally 7.7 degrees off by the centre line and 4.3 by the surface was in on the client and out here
// (autotest probe of 0xC8E660, 2026-12-07; the user: "press bubble and nothing happened"). A one-shot wave (level, s125) has
// the allowance too, on its level point: the same probe on Doomfist's Seismic Slam (0B27 n95, 60 degrees) kept two Anas 33.2
// and 34.0 degrees off by their centres, 27.2 and 25.9 by their surfaces.
func coneAngle(centre, axis [3]float64, radius float64, a0, b0 [3]float64, bodyRadius float64) float64 {
	onBody, onAxis := closestPair(a0, b0, along(centre, axis, -radius), along(centre, axis, radius))
	apart := sub(onAxis, onBody)
	surface := along(onBody, normal(apart), bodyRadius)
	if length(apart) <= bodyRadius { // overlapping: 0xDC8B30's point between them, (p1 + p2 + dir (r1 - r2)) / 2
		surface = along(along(onBody, apart, 0.5), normal(apart), bodyRadius/2)
	}
	return angle(axis, normal(sub(surface, centre)))
}

// holds reports whether the body a0-b0 of the given radius lies in the band around the axis from the centre.
func (b *slab) holds(centre, axis [3]float64, radius float64, a0, b0 [3]float64, bodyRadius float64) bool {
	onBody, onAxis := closestPair(a0, b0, along(centre, axis, -radius), along(centre, axis, radius))
	apart := sub(onAxis, onBody)
	gap := length(apart) - bodyRadius
	surface := onBody
	if gap > 0 {
		surface = along(onBody, normal(apart), bodyRadius)
	} else {
		gap = 0
	}
	ahead := dot(sub(surface, centre), axis)
	if gap == 0 && ahead > 0 {
		return true
	}
	if ahead < 0 {
		return false
	}
	level := larger(0, smaller(1, math.Abs(surface[1]-onAxis[1])))
	width := b.tanHalf * radius
	return gap <= width*b.near+(width*b.far-width*b.near)*level
}

// phasedFrom says a phased candidate is out of the asker's search: the asker is an enemy of it (hk25). A phased body refuses
// another's strikes and packages (combat.phasedFrom) and is out of an enemy's blast (combat/allies.go); a search of an enemy
// found it all the same, and the scripts the search's list fed were launched on it: Rocket Punch's impact 0xD07 (n67's
// TrackTargets) and Earthshatter's knock-down 0x224E (0xBE n114 #468 -> n116 PlayScript) ended Wraith Form in the tick after
// (IsPhased off at tick 1328 / 1317 against its clock's 1466). Neither launched graph reads IsPhased, so the data does not refuse
// it there. HYPOTHESIS (gap-graph-damage, as combat/status.go): the client's search code was not read; an ally's or its own search
// still finds it (the healing dart's aura 0x0B95 checks phased only on its enemy branch).
func phasedFrom(w World, c Facts, a Asker) bool {
	asker, has := w.Facts(a.Entity())
	return has && asker.Entity != c.Entity && (c.PhasedFromAllies || RelationOf(w, asker, true, c) == Enemies)
}

// markerSightSlack is how far short of a marker's point (m) the sight line stops, so that the ground the marker stands in does
// not hide it (from main, INFERRED there: its search finds the tutorial's sprint area from the floor).
const markerSightSlack = 0.25

// markersFor are the markers a search's filter names a tag of (Markers); none when the world has none or the filter names no tag
// (from main).
func markersFor(w World, fields data.Object, a Asker) []Facts {
	m, ok := w.(Markers)
	if !ok {
		return nil
	}
	tags, ok := driver.FilterTags(data.Obj(fields[filterField]), a.EvaluateRef)
	if !ok {
		return nil
	}
	return m.MarkersTagged(tags)
}
