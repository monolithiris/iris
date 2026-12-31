// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package placement

import (
	"math"

	"openwatch/internal/game/clientmath"
)

// AimQuery is the question of the placement aim (the client's state class STUStatescriptStateFindGround, whose update 0x8e8b40 calls the
// finder 0xc8eb30 while the state's done byte is 0): the eye and the view of the entity that aims, then the state's fields. A field the
// state leaves out is 0, but for RaiseStep, which the finder itself takes as 1 (0xc8faec); the six graphs whose aim is confirmed set every
// other field it reads.
type AimQuery struct {
	Eye, View Vec
	// FromDrawn asks the world for the eye where the owner's client draws the body, not where it stands (the finder's begin
	// search; nodes' placementAim). Read by the world that fills Eye, not by FindAim.
	FromDrawn bool

	Reach       float32 // m_searchDistMax: how far along the view the first sphere is cast
	MinDistance float32 // m_searchDistMin: a point nearer the eye than this retries with the view raised
	RaiseStep   float32 // m_searchRetryAngleStep: the degrees of each raise (default 1)
	Radius      float32 // m_fattenMainCastRadius: the first sphere's radius, less the skin
	Lift        float32 // m_worldCollisionNormalPullout: how far a hit is raised off its surface, pulled back along the view, added to the depth
	Spacing     float32 // m_walkbackDelta: the spacing of the samples back from the second candidate
	DepthCone   float32 // m_verticalHalfFOV: the angle that bounds how far below a sample a floor may be (radians)
	FitHeight   float32 // m_skirtLength: the capsule's height over the floor; half of it and 0.1 m is the line of sight's
	SightLow    float32 // m_reciprocalLOSPullUpHeight: the second line of sight's height over the floor (HasSightLow: the field is set)
	HasSightLow bool
	FitWidth    float32 // m_skirtWidth: the capsule's diameter
	AnySurface  bool    // m_allowSlippery: a floor whose surface is not ground counts too
	// Ceiling (m_rejectPointsAboveWorldY, read when HasCeiling: m_useAltitudeFilter) refuses a floor whose lifted point is above it (0xC9E800 returns
	// 1), after glorp-doom's targetFinder.sample; graph B27 n15 sets it to the owner's head y.
	Ceiling    float32
	HasCeiling bool

	// Barred is the client's query 0xC1F280 without its cast (barred.Query): the finder's first segment stops where it is barred
	// (0xC8FD1A) and a floor in a barred place is none (0xC9ECB1). Nil: nothing is barred.
	Barred func(from, to [3]float64) ([3]float64, bool)
}

// AimAnswer is what the finder found: the floor point and whether there is one, and the entity whose shape the floor is on
// when it carries what stands on it (Hit.Entity of the floor's sweep: a moving platform; 0 for the map and for an object that
// carries nothing), after LeSqueed's vm-casc-parser commit 58b6b68a.
type AimAnswer struct {
	Point   Vec
	Found   bool
	Carrier uint32
}

// The finder's constants, as read in the client.
const (
	aimFloorY     = 0.71934    // 0x265f940: a normal whose y is over it is a floor's
	aimSkin       = 0.015      // 0x265a104: the first sphere's skin; the later spheres are thinner by it and start this far before the hit
	aimSightOver  = 0.1        // 0x25f6020: added to half the height for the sight point, and to the radius for the capsule's start
	aimNoHeight   = 0.004      // 0x25f9d70: half a height up to it is none
	aimMaxRaises  = 10         // 0xc8fb2d
	aimNearPoints = 2          // 0xca0e50: the most samples from the first candidate
	aimFaceReach  = 0.05       // 0x3D4CCCCD, the sample 0xC9E800's argument: the floor test's query radius about the sample's point
	aimFaceUp     = 1.19209e-5 // 0x25FB054 (0x37480000): a face whose y is under it is passed over by the floor test
)

// FindAim finds the floor a slam aims at, the client's 0xc8eb30 after LeSqueed's transcription of it (branch vm-casc-parser, 73394e58):
//
//  1. a sphere of Radius + skin is cast from the eye along the view for Reach (or to where the way is barred);
//  2. where it ends there are two candidates: A, raised by Lift (straight up from a floor, along the normal from a wall), and B, pulled
//     back by Lift toward the eye. A sphere thinner by the skin tests the way to each from just before the hit: with one way blocked the
//     other candidate serves as both, with both blocked the search is over;
//  3. samples are taken on the way from A and from B to the eye (0xca0e50). Each drops by a depth that the view's pitch and DepthCone
//     bound (0xc9c760) plus Lift, and B's sweep the segment to the next sample on their way down. A floor must face up (0xca5550), be
//     seen from the eye (0xc9da00) and have room for a capsule (0xc9e210);
//  4. of the floors found the one nearest the crosshair of a camera in the eye that looks at A wins;
//  5. a point nearer the eye than MinDistance, or a search that finds nothing, retries with the view turned down by
//     RaiseStep, at most ten times; candidates walled in on both sides end it.
//
// The standing breakable props (passProps): the view sweep, the candidates' sweeps, the sight rays and the fit pass them; the
// samples' drops pass only those that are not of the scene category (railings, fences), so a floor on a planter's top counts and
// a railing's top edge does not.
//
// What it leaves out is in docs/KNOWN-GAPS.md, gap-placement-aim: the floor test of a hit on an
// entity (a floor on a map object is tested as the map's, and the floor's carrier is the answer's), the query bits and the
// per-floor condition.
func FindAim(scene Scene, q AimQuery) AimAnswer {
	eye, reach := v3of(q.Eye), float64(q.Reach)
	view, ok := v3of(q.View).unit()
	if !ok || reach <= 0 {
		return AimAnswer{}
	}
	f := &aimFinder{scene: scene, q: q, eye: eye, radius: float64(q.Radius) + aimSkin, lift: float64(q.Lift)}
	end := eye.add(view.scale(reach))
	if q.Barred != nil { // 0xC8FD1A, before the first sphere: the way and its length stop there (0xC8FD34, 0xC8FD49)
		if at, stop := q.Barred([3]float64{eye.x, eye.y, eye.z}, [3]float64{end.x, end.y, end.z}); stop {
			end = v3{at[0], at[1], at[2]}
			reach = end.sub(eye).length()
		}
	}
	// CODE: no sphere is cast before the tries (0xC8FD5B..0xC8FDD8 is the debug draw only): the reach every later step uses
	// (the depth cap of 0xC9C760, the 11th argument of 0xCA0E50, and the raised ends 0xC903E2) is the field's, or the length
	// to where the way is barred (xmm15, 0xC8F715 / 0xC8FD4E), not the distance to what the try's sphere meets.
	f.reach = reach
	// The client's arcsine 0x5C7970 (0xC8FADC) less from its float32 pi/2, the view's angle from up: the turns' grid starts
	// from this.
	polar := float64(float32(float32(math.Pi/2) - clientmath.AsinPoly(float32(view.y))))
	step := float64(q.RaiseStep) * math.Pi / 180
	if step <= 0 {
		step = polar
	}
	steps, turn := 0, 0.0
	if step > 0 {
		steps = int(min(math.Abs(polar/step), aimMaxRaises))
		// CODE (0xC8EB30, v249): the first turn is the step less the angle past the grid, so it puts the view on the steps' grid
		// below; the later ones a step each.
		turn = step - (polar - math.Trunc(polar/step)*step)
	}
	flat, flatOK := (v3{view.x, 0, view.z}).unit()
	// CODE (0xC8EB30's loop, the do-while after the view cast): a try whose point is too near (2) or whose search finds nothing (1) turns
	// the view down and tries again, at most aimMaxRaises times; a try walled in on both sides ends the loop. After
	// glorp-doom's targetFinder.look, which turns toward straight down (LeSqueed's reading raised the view and retried
	// only a near point: Dorado's door edge found nothing where the client's turned search found the door's top).
	for try := 0; ; try++ {
		f.view = view
		floor, verdict := f.aim(end)
		if verdict == aimFound {
			return AimAnswer{Point: floor.at.vec(), Found: true, Carrier: floor.carrier}
		}
		if verdict == aimWalled || try >= steps || !flatOK {
			return AimAnswer{}
		}
		polar += turn
		turn = step
		view = flat.scale(math.Sin(polar)).add(v3{0, math.Cos(polar), 0})
		end = eye.add(view.scale(reach))
	}
}

// aimVerdict is how a try for one end point, or one sample of it, came out.
type aimVerdict int

const (
	aimFound   aimVerdict = iota
	aimTooNear            // nearer the eye than MinDistance
	aimNone               // no floor
	aimWalled             // both candidates blocked: the loop ends
)

// aimFinder is one run of FindAim. It is a reading of the client's steps, not of its instructions' order.
type aimFinder struct {
	scene Scene
	q     AimQuery
	eye   v3
	view  v3 // the try's
	// radius is the first sphere's, the skin included; reach how far a try looks.
	radius, lift, reach float64
}

// aimHit is a Hit in the finder's numbers.
type aimHit struct {
	point, normal v3
	fraction      float64
	notGround     bool
	entity        uint32
	object        bool // a map object that carries no one (Hit.Object)
}

// aimFloor is a floor a sample found: its point and the entity whose shape it is on (Hit.Entity, 0 for the map).
type aimFloor struct {
	at      v3
	carrier uint32
}

// sweep sweeps a sphere, or with seg the capsule along it, from one point to another.
func (f *aimFinder) sweep(from, to v3, radius float64, seg v3) (aimHit, bool) {
	return f.sweepAs(from, to, radius, seg, false)
}

// clear says a sphere swept from one point to another meets nothing but the standing breakable props, which it passes: the
// candidates' sweeps and the fit (passProps).
func (f *aimFinder) clear(from, to v3, radius float64) bool {
	_, met := f.sweepAs(from, to, radius, v3{}, true)
	return !met
}

// sweepAs is sweep, passing the standing breakable props with pass.
func (f *aimFinder) sweepAs(from, to v3, radius float64, seg v3, pass bool) (aimHit, bool) {
	h, met := f.scene.Sphere(Cast{Start: from.vec(), End: to.vec(), Radius: float32(radius), Segment: seg.vec(), PassProps: pass, PassUnscened: true})
	if !met {
		return aimHit{}, false
	}
	return aimHit{point: v3of(h.Point), normal: v3of(h.Normal), fraction: float64(h.Fraction), notGround: h.NotWalkable, entity: h.Entity, object: h.Object}, true
}

// passProps: the finder's casts that rule a floor out (the view sweep, the candidates' sweeps, the sight rays and the fit) pass
// the standing breakable props; the samples' drops meet them. MEASURED: run 20261207-120859-sf5 (OW174_CASTPROBE) found no
// entity decision on Rialto's railing 0x1F31 in any of the finder's casts and its point past it; run 20261208-174848-sl2 (r2)
// aimed at the top of railing 0x1F2F (bit 43): the client found the balcony floor at its foot and dived (its rows 5388..5390
// carry the pull block) where the server's sight rays and candidates met the railing and the release cancelled the slam; the
// client's marker took the top of Dorado's planter 0x1233 (dz9 a1), so a drop meets that prop. What tells the two apart in the data:
// both railings' shapes leave the scene category (0x01) out of their mask (0x175A), the planter's have it (0x1FDF). INFERRED that this
// is the rule, not read in the client: refuted by a client slam onto the top edge of such a railing. HYPOTHESIS which filter bit drops
// the props (gap-placement-aim): refuted by a client that refuses a floor behind a standing prop the server takes.

// viewSweep is the first sphere, from the eye to end, which passes the standing breakable props.
func (f *aimFinder) viewSweep(end v3) (aimHit, bool) {
	h, met := f.scene.Sphere(Cast{Start: f.eye.vec(), End: end.vec(), Radius: float32(f.radius), PassProps: true})
	if !met {
		return aimHit{}, false
	}
	return aimHit{point: v3of(h.Point), normal: v3of(h.Normal), fraction: float64(h.Fraction), notGround: h.NotWalkable, entity: h.Entity, object: h.Object}, true
}

// onObject is the view's hit on a map object that carries no one (the view sweep's hit, with the objects where the map places
// them: Hit.Object), as glorp-doom's targetFinder.viewHit has it: a ray along the view to the sweep's depth + the radius + the
// skin that falls short of the object ends the hit there, with the sweep's normal; one that meets something takes the contact of
// the sweep with the objects where the client's step poses them when that meets such an object (StepSweeper), else the ray's
// hit. The depth (the fraction) stays the placed sweep's. MEASURED by
// glorp-doom (check 21 and the door heights, 2026-11-02 23:16 and 2026-11-03 01:39, FINDORIG at the press against the Dorado
// bench): bit for bit at door 986 from 18.85 m, where the ray falls short of the face, and at its face, where the ray's hit was
// 12 mm off. INFERRED from the fits only: why the ray's end fits the door at the map's place and the face's contact the posed
// door is not known (the query's entity pass 0xBF0C50 is not read).
func (f *aimFinder) onObject(hit aimHit, end v3) aimHit {
	way := end.sub(f.eye)
	direction, ok := way.unit()
	if !ok {
		return hit
	}
	depth := hit.fraction*way.length() + f.radius + aimSkin
	ray, met := f.ray(f.eye, f.eye.add(direction.scale(depth)))
	if !met {
		hit.point = f.eye.add(direction.scale(depth))
		return hit
	}
	hit.point, hit.normal = ray.point, ray.normal
	if stepper, ok := f.scene.(StepSweeper); ok {
		if h, met := stepper.SteppedSphere(Cast{Start: f.eye.vec(), End: end.vec(), Radius: float32(f.radius), PassProps: true}); met && h.Object {
			hit.point, hit.normal = v3of(h.Point), v3of(h.Normal)
		}
	}
	return hit
}

// ray is a ray cast from one point to another.
func (f *aimFinder) ray(from, to v3) (aimHit, bool) {
	h, met := f.scene.Ray(Cast{Start: from.vec(), End: to.vec(), PassUnscened: true})
	if !met {
		return aimHit{}, false
	}
	return aimHit{point: v3of(h.Point), normal: v3of(h.Normal), fraction: float64(h.Fraction), notGround: h.NotWalkable, entity: h.Entity}, true
}

// blocked says the line from one point to the other meets something but the standing breakable props (passProps).
func (f *aimFinder) blocked(from, to v3) bool {
	_, met := f.scene.Ray(Cast{Start: from.vec(), End: to.vec(), PassProps: true})
	return met
}

// aim is one try, for one end point of the view: the candidates, the check that they are far enough, the samples.
func (f *aimFinder) aim(end v3) (aimFloor, aimVerdict) {
	chosen, other := end, end
	if hit, met := f.viewSweep(end); met {
		if hit.object {
			hit = f.onObject(hit, end)
		}
		a := hit.point.add(hit.normal.scale(f.lift))
		if hit.normal.y > aimFloorY {
			a = hit.point.add(v3{0, f.lift, 0})
		}
		b := hit.point.sub(f.view.scale(f.lift))
		start := f.eye.add(end.sub(f.eye).scale(hit.fraction))
		if back := f.eye.sub(start); back.length2() >= aimSkin*aimSkin {
			direction, _ := back.unit()
			start = start.add(direction.scale(aimSkin))
		}
		aBlocked, bBlocked := !f.clear(start, a, f.radius-aimSkin), !f.clear(start, b, f.radius-aimSkin)
		switch {
		case aBlocked && bBlocked:
			return aimFloor{}, aimWalled
		case !aBlocked && !bBlocked:
			chosen, other = a, b
		case !aBlocked:
			chosen, other = a, a
		default:
			chosen, other = b, b
		}
	}
	near := square32(f.q.MinDistance)
	if chosen.sub(f.eye).length2() < near {
		chosen = other
	} else if other.sub(f.eye).length2() < near {
		other = chosen
	}
	if chosen.sub(f.eye).length2() < near {
		return aimFloor{}, aimTooNear
	}
	return f.samples(chosen, other)
}

// square32 is a square taken in float32, as the client takes a distance it compares squares with.
func square32(x float32) float64 { return float64(float32(x * x)) }

// samples looks for floors below the ways from the two candidates to the eye and takes the one nearest the crosshair (0xca0e50).
func (f *aimFinder) samples(a, b v3) (aimFloor, aimVerdict) {
	spacing := math.Abs(float64(f.q.Spacing))
	if spacing <= float64(tinySpacing) {
		return aimFloor{}, aimNone
	}
	way := f.eye.sub(a)
	nearA := way.length()
	dirA, ok := way.unit()
	if !ok {
		return aimFloor{}, aimNone
	}
	way = f.eye.sub(b)
	nearB := way.length()
	dirB, ok := way.unit()
	if !ok {
		return aimFloor{}, aimNone
	}
	farCount := int(nearB/spacing + 0.5)
	farStep := spacing
	if farCount > 0 {
		farStep = nearB / float64(farCount)
	}
	nearCount := 0
	if f.lift > 0 {
		nearCount = int(min(nearA/f.lift+0.5, aimNearPoints))
	}
	// The first row keeps only the first floor it finds (0xCA1A0D, phase 0); the second ends at most 3 samples after each
	// floor found (0xCA1BF8, phase 1). After glorp-doom's targetFinder.search.
	var found []aimFloor
	for i := 0; i < nearCount; i++ {
		if p, verdict := f.sample(i, a, dirA, nearA, f.lift, false); verdict == aimFound {
			found = append(found, p)
			break
		}
	}
	for i, end := 0, farCount; i < end; i++ {
		if p, verdict := f.sample(i, b, dirB, nearB, farStep, true); verdict == aimFound {
			found = append(found, p)
			end = min(end, i+3)
		}
	}
	if len(found) == 0 {
		return aimFloor{}, aimNone
	}
	forward := dirA.scale(-1)
	right, ok := forward.cross(v3{0, 1, 0}).unit()
	if !ok {
		return found[0], aimFound // straight up or down there is no crosshair to go by: the first
	}
	up := right.cross(forward)
	best, bestOff := -1, math.MaxFloat32
	for i, p := range found {
		rel := p.at.sub(f.eye)
		depth := rel.dot(forward)
		if math.Abs(depth) < float64(zeroLength2) {
			continue
		}
		off := math.Abs(rel.dot(up) / depth)
		if off < bestOff {
			best, bestOff = i, off
		}
	}
	if best < 0 {
		return aimFloor{}, aimNone
	}
	return found[best], aimFound
}

// sample is 0xc9e800: the floor under point i of a line (where the line starts, the direction to the eye, how far its start is from the
// eye, the spacing), swept toward the next point when sweep. With no next point (the first row, phase 0, and the first sample
// of a second row that falls) the drop is a ray (glorp-doom's targetFinder.drop): the sphere's contact on a floor is a
// centimetre over it, the client's dive point the floor itself (TestDoomfistsSlamAfterAnUppercutFindsTheClientsPoint).
func (f *aimFinder) sample(i int, start, dir v3, fromEye, spacing float64, sweep bool) (aimFloor, aimVerdict) {
	p := start.add(dir.scale(float64(i) * spacing))
	toward := 1
	if dir.y < 0 { // the line falls toward the eye
		toward = -1
	}
	var seg v3
	if sweep && !(toward < 0 && i == 0) {
		seg = start.add(dir.scale(float64(i+toward) * spacing)).sub(p)
	}
	down := f.depth(fromEye-float64(i)*spacing) + f.lift
	var hit aimHit
	var met bool
	if seg == (v3{}) {
		hit, met = f.ray(p, p.sub(v3{0, down, 0}))
	} else {
		hit, met = f.sweep(p, p.sub(v3{0, down, 0}), f.radius, seg)
	}
	if !met || !f.isFloor(hit) {
		return aimFloor{}, aimNone
	}
	floor := hit.point
	if f.q.Barred != nil { // 0xC9ECB1, the point alone: a floor there is none (0xC9EDBB)
		if _, stop := f.q.Barred([3]float64{floor.x, floor.y, floor.z}, [3]float64{floor.x, floor.y, floor.z}); stop {
			return aimFloor{}, aimNone
		}
	}
	if floor.sub(f.eye).length2() < square32(f.q.MinDistance) {
		return aimFloor{}, aimTooNear
	}
	lifted := floor.add(v3{0, min(down*hit.fraction, aimSkin), 0})
	if f.q.HasCeiling && lifted.y > float64(f.q.Ceiling) {
		return aimFloor{}, aimNone
	}
	if !f.seen(lifted) || !f.fits(lifted) {
		return aimFloor{}, aimNone
	}
	return aimFloor{at: floor, carrier: hit.entity}, aimFound
}

// isFloor is 0xCA5550, the sample's floor test at the point its sweep met (s171): not the sweep's contact normal but the
// faces of the triangles within aimFaceReach of the point (its query 0xDE3900; the sample 0xC9E800 passes 0.05). With none it
// is the hit's own normal and surface (0xCA5A83..0xCA5A99: the surface bits, then [hit+0x14] > 0.71934). With some, the
// nearest decides (glorp-doom's collision.World.Standable, decompiled 2026-10-14; the closest point on each triangle,
// client routine): a face whose y is under aimFaceUp (0x25FB054, 1.19e-5: walls and faces turned down) is passed over
// (0xCA6073); the others give their verdict (y over 0.71934 and their surface, 0xCA6069..0xCA6089) when no nearer face has
// given one, and only a face up moves the nearest distance on. A tie (within aimFaceUp of it, squared) overturns a refusal
// but not a floor: at a roof's edge the contact is as near the wall under the edge as the roof, and the roof stands
// (Hanamura's eave, 2026-10-14: the client's point was the edge where the server's last face, the eave's slope, refused it).
// A sphere that meets a ledge on its edge has a contact normal halfway to the wall (y 0.48 on the s168 run's Hanamura ledge
// at frame 3486), which the contact test refused, while the face it touches is the ledge's top: the client's Seismic Slam
// found that floor and dashed a frame before the server (the move rows 3487/3488). A scene that cannot list faces (no map,
// or a hit on a map object's shape, which the map's list does not hold) keeps the contact test.
// shortcut: the faces are those within aimFaceReach (collision.World.FacesNear), glorp-doom's every triangle whose bounds
// meet the box; widen FacesNear to the box if a sample whose nearest face is past 0.05 m is ever judged wrongly.
func (f *aimFinder) isFloor(hit aimHit) bool {
	walkable := func(notGround bool) bool { return !notGround || f.q.AnySurface }
	prober, ok := f.scene.(FaceProber)
	if !ok || hit.entity != 0 {
		return hit.normal.y > aimFloorY && walkable(hit.notGround)
	}
	faces, ok := prober.FacesNear(hit.point.vec(), aimFaceReach)
	if !ok || len(faces) == 0 {
		return hit.normal.y > aimFloorY && walkable(hit.notGround)
	}
	floor, best := false, 1000.0
	for _, face := range faces {
		limit := best + aimFaceUp
		if floor {
			limit = best - aimFaceUp
		}
		if face.Distance2 > limit || face.UpY < aimFaceUp {
			continue
		}
		up := face.UpY > aimFloorY
		floor = up && walkable(face.NotWalkable)
		if up {
			best = face.Distance2
		}
	}
	return floor
}

// depth is how far under a sample a floor may lie, by the sample's distance from the eye (0xc9c760): the side of a triangle by the law of
// sines, at most the reach. The view's angle from straight down is taken as pi/2 times one plus the dot of down and the view, which is
// linear and no arccosine.
func (f *aimFinder) depth(fromEye float64) float64 {
	cone := float64(f.q.DepthCone)
	angle := (math.Pi - cone) - (1-f.view.y)*(math.Pi/2)
	if angle <= 0 {
		return f.reach
	}
	return min(fromEye*math.Sin(cone)/math.Sin(angle), f.reach)
}

// seen says the eye and a point over the floor see each other (0xc9da00): half of FitHeight and 0.1 m over it, or SightLow with no height.
// With both, the point SightLow over the floor must be free from the eye as well.
func (f *aimFinder) seen(floor v3) bool {
	half := float64(f.q.FitHeight) / 2
	high := math.Abs(half) > aimNoHeight
	low := floor.add(v3{0, float64(f.q.SightLow), 0})
	top := low
	if high {
		top = floor.add(v3{0, half + aimSightOver, 0})
	}
	if f.blocked(top, f.eye) || f.blocked(f.eye, top) {
		return false
	}
	return !(high && f.q.HasSightLow && f.blocked(f.eye, low))
}

// fits says a capsule FitWidth wide and FitHeight high has room over the floor (0xc9e210).
func (f *aimFinder) fits(floor v3) bool {
	r := float64(f.q.FitWidth) / 2
	rise := float64(f.q.FitHeight) - r
	if rise <= 0 {
		return true
	}
	from := floor.add(v3{0, r + aimSightOver, 0})
	return f.clear(from, from.add(v3{0, rise, 0}), r)
}

// v3 is a Vec in float64.
type v3 struct{ x, y, z float64 }

func v3of(v Vec) v3 { return v3{float64(v[0]), float64(v[1]), float64(v[2])} }

func (v v3) vec() Vec { return Vec{float32(v.x), float32(v.y), float32(v.z)} }

func (v v3) add(w v3) v3        { return v3{v.x + w.x, v.y + w.y, v.z + w.z} }
func (v v3) sub(w v3) v3        { return v3{v.x - w.x, v.y - w.y, v.z - w.z} }
func (v v3) scale(s float64) v3 { return v3{v.x * s, v.y * s, v.z * s} }
func (v v3) dot(w v3) float64   { return v.x*w.x + v.y*w.y + v.z*w.z }
func (v v3) length2() float64   { return v.dot(v) }
func (v v3) length() float64    { return math.Sqrt(v.length2()) }

func (v v3) cross(w v3) v3 {
	return v3{v.y*w.z - v.z*w.y, v.z*w.x - v.x*w.z, v.x*w.y - v.y*w.x}
}

// unit is v at length 1; v itself and false when it has no length.
func (v v3) unit() (v3, bool) {
	length := v.length()
	if !(length > 0) {
		return v, false
	}
	return v.scale(1 / length), true
}
