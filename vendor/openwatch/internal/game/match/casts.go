// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/game/query"
	"openwatch/internal/game/rayfilter"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// The cast filter's entity stage on a body script's casts (driver.EntityStage), after commit c6a7e5c6
// (match/physics.go castMeetsBodies, castMeetsHeroShapes, mapObjectRay; match/sight.go sightMeets; the client-constants entries
// match.body.*): a cast that names a filter asset meets the map's triangles of the asset's category, the intact breakable props
// and the standing hero bodies the asset counts, nearest first. The client's rule (rayfilter's package comment; the entity
// callback): the asset's entries decide on the entity's scene flags and component 0x8D word (Table.Decide), the
// entity's ray-cast receiver answers where they leave it undecided (Receivers.Result, by the caster's hostility), and the
// shapes the cast tests are the pair test's.

// CastNumbers are the client-constants table's words the entity stage tests an entity by.
type CastNumbers struct {
	// BodySceneFlags and BodyReceiverWord are a hero body's scene-flag word (component 1, +0x270) and its component 0x8D word:
	// match.body.scene_flags, bits 48 and 56 (CODE: the character mover's attach sets 56 in place of the scene
	// node's 57, and the cast's entity callback meets no entity without 48), and
	// match.body.receiver_word 0 (CODE: test B reads 0 for an entity without component 0x8D, and no hero body's
	// definition has one).
	BodySceneFlags, BodyReceiverWord uint64
	// BodyProxies are a hero body's physics proxies as the pair test takes them: its hit box (match.body.hit_box.*, MEASURED
	// live) and its mover capsule in either team's category with the mask mover.body.categories.
	BodyProxies []rayfilter.Proxy
	// PropSceneFlags are an intact breakable prop's scene flags (match.prop.scene_flags, bits 48 and 56: CODE, the breakable's
	// init sets 56 in place of 57).
	PropSceneFlags uint64
	// MadeSceneFlags and MadeReceiverWord are a made entity's scene flags and component 0x8D word (match.made.scene_flags,
	// bits 48 and 57, the scene node constructor's 57; match.made.receiver_word 0: HYPOTHESIS (gap-probe-filter), the made entity's
	// components are not read).
	MadeSceneFlags, MadeReceiverWord uint64
}

// ReadCastNumbers reads the entity stage's words from the client-constants table.
func ReadCastNumbers(t *clientconst.Table) CastNumbers {
	return CastNumbers{
		BodySceneFlags: t.Word("match.body.scene_flags"), BodyReceiverWord: t.Word("match.body.receiver_word"),
		BodyProxies: []rayfilter.Proxy{
			{Category: uint16(t.Word("match.body.hit_box.category")), Mask: uint16(t.Word("match.body.hit_box.mask"))},
			{Category: collision.Team0 | collision.Team1, Mask: uint16(t.Word("mover.body.categories"))},
		},
		PropSceneFlags: t.Word("match.prop.scene_flags"),
		MadeSceneFlags: t.Word("match.made.scene_flags"), MadeReceiverWord: t.Word("match.made.receiver_word"),
	}
}

var _ driver.EntityStage = driverCollision{}

// RayHitEntities implements driver.EntityStage: the map's triangles of the category (the map's own collision and its standing
// objects but for the intact breakable props), the props when the asset counts them (castCountsProps), and the standing hero
// bodies it counts and meets (castMeetsBody), in the shapes the asset tests (castBodyHit) widened by the cast's radius (a sphere's: after
// commit d938bc6c, match/physics.go castRay); the caster and ignore are left out. The Hit's Object
// is the map object, prop or body met; a body's hit has a normal off the capsule's axis (Hit.Surface). A cast a player's own body runs in
// his command tests the others where his client drew them (inCommandView). MEASURED: the client's own casts run outside any rewind
// scope (gap-seen-view), so its entities stand as it draws them; a retail server's casts have not been seen.
func (c driverCollision) RayHitEntities(origin, direction [3]float64, length, radius float64, category int, asset uint64, caster uint32,
	ignore []uint32, corpses bool) (hit driver.Hit, ok bool) {
	c.m.inCommandView(caster, func() {
		hit, ok = c.rayHitEntities(origin, direction, length, radius, category, asset, caster, ignore, corpses)
	})
	return hit, ok
}

// RayHitEntitiesNow implements driver.PresentStage: RayHitEntities on the present, for a TrackRay that is not run on its player's
// view (runtime.RayQuery.Present; rewindsTargets).
func (c driverCollision) RayHitEntitiesNow(origin, direction [3]float64, length, radius float64, category int, asset uint64, caster uint32,
	ignore []uint32, corpses bool) (driver.Hit, bool) {
	return c.rayHitEntities(origin, direction, length, radius, category, asset, caster, ignore, corpses)
}

func (c driverCollision) rayHitEntities(origin, direction [3]float64, length, radius float64, category int, asset uint64, caster uint32,
	ignore []uint32, corpses bool) (driver.Hit, bool) {
	if category == 0 {
		category = collision.Shots
	}
	m := c.m
	layer := objectLayer{m: m, skipProps: !m.castCountsProps(asset)}
	best := length
	hit := driver.Hit{}
	ok := false
	if radius > 0 {
		hit, ok = c.mapSweep(origin, direction, length, radius, category, layer.skipProps)
		if ok {
			best = hit.Distance
		}
	} else if distance, tri, met := c.w.WithOverlay(layer).RayHit(origin, direction, length, category, nil); met {
		best, ok = distance, true
		hit = driver.Hit{Distance: distance, A: tri.A, B: tri.B, C: tri.C, Object: tri.Object}
	}
	w := searchWorld{m}
	from, known := w.Facts(caster)
	if !known {
		from.Team = query.NoTeam
	}
	skip := func(e uint32) bool { return e == caster || slices.Contains(ignore, e) }
	if h, met := m.bodyHit(origin, direction, best, radius, category, asset, caster, from, corpses, skip); met {
		best, hit, ok = h.Distance, h, true
	}
	if h, met := m.madeHitSweep(origin, direction, best, radius, category, asset, from, skip); met {
		hit, ok = h, true
	}
	return hit, ok
}

// mapSweep is the map stage of a cast with a radius: the sphere swept from origin along direction for length through the map's
// triangles (CastEngine) and the standing map objects' shapes (sweepObjects; the breakable props left out when skipProps), a
// shape it starts in contact with met at 0. CODE: the cast's query takes
// the radius at +0x1A0 and hands it as a splat to, which builds the
// scene sweep's descriptor (: start, end, the points and count, rotation = (0,0,0,1), radius,
// 0.005) for, the broadphase the probe's sweep runs (contacts.SceneSweep), its
// boxes widened by the radius. The radius is not shrunk. INFERRED: +0x19A (1 for a cast, the
// descriptor's +0x68) is the cast's take-a-touching-shape flag (MEASURED, gap-thickcast-map: Meteor Strike's sphere
// 3e-5 m into the floor met it, at (x, 0.01, z), the triangle's 1 cm skin); the 0.005's role is not read.
func (c driverCollision) mapSweep(origin, direction [3]float64, length, radius float64, category int, skipProps bool) (driver.Hit, bool) {
	engine := c.w.CastEngine()
	if engine == nil {
		return driver.Hit{}, false
	}
	from := contacts.V3Of(origin[0], origin[1], origin[2])
	to := contacts.V3Of(origin[0]+direction[0]*length, origin[1]+direction[1]*length, origin[2]+direction[2]*length)
	point := []contacts.V3{{}}
	shapes, objects := c.m.sweepObjects(from, to, point, radius, false)
	if skipProps && len(shapes) > 0 {
		propOf := map[uint32]bool{}
		for i := range c.m.solids {
			if s := &c.m.solids[i]; s.prop {
				propOf[s.object.Entity()] = true
			}
		}
		shapes = slices.DeleteFunc(shapes, func(s *contacts.StaticShape) bool { return propOf[objects[s]] })
	}
	h, ok := contacts.SceneSweepWith(engine, shapes, from, to, point, float32(radius), category, contacts.CastOptions{HitTouching: true})
	if !ok {
		return driver.Hit{}, false
	}
	return driver.Hit{
		Distance: float64(h.Fraction) * length, Object: objects[h.Shape],
		Surface:   [3]float64{float64(h.Normal[0]), float64(h.Normal[1]), float64(h.Normal[2])},
		Contact:   [3]float64{float64(h.Point[0]), float64(h.Point[1]), float64(h.Point[2])},
		Contacted: true,
	}, true
}

// bodyHit is the nearest standing hero body within best along a cast with the filter asset, category and radius, cast by caster
// (whose facts are from), that the asset counts and meets (castMeetsBody, castBodyHit), the bodies skip names left out: the
// RayCast's entity stage (rayHitEntities) and a search's sight ray (searchWorld.Clear), which the client casts alike.
// A dead body (its word's dead bit) is met only with corpses (driver.CastCorpses: a RayCast whose node filter does not ask
// for the dead passes through it; a sight ray meets it, as before): before, a corpse stopped Sigma's barrier (its 0x1A2A n24
// ray, 0x...11D, ended its flight 0.9 m short of an enemy's corpse; F-2410).
func (m *Match) bodyHit(origin, direction [3]float64, best, radius float64, category int, asset uint64, caster uint32, from query.Facts,
	corpses bool, skip func(uint32) bool) (hit driver.Hit, ok bool) {
	for _, f := range m.castCandidates(caster) {
		if !f.Hero || f.Radius <= 0 || (!corpses && f.Word&query.DeadBit != 0) || f.Entity == caster || f.Entity == from.Entity ||
			skip(f.Entity) {
			continue
		}
		if !m.castMeetsBody(asset, category, from, f) {
			continue
		}
		low := [3]float64{f.Position[0], f.Position[1] + f.Radius, f.Position[2]}
		high := [3]float64{f.Position[0], f.Position[1] + math.Max(f.Height-f.Radius, f.Radius), f.Position[2]}
		if radius > 0 && combat.SegmentDistance(origin, low, high) <= f.Radius+radius {
			// STAND-IN, CONTRADICTED BY CODE as a collector rule: the client's thick cast (mode 0
			//) KEEPS a hit at fraction 0. Its query is made by, which writes dword +0x198 = 0x10000 (+0x19A 1,
			// +0x19B 0); then sets only the radius +0x1A0. The hit callback drops a start
			// hit only when the radius > 0, +0x19A, +0x19B and +0x1FC are all set
			// and the fraction is 0: then gives the start normal and the hit is dropped (return 2) when (end - start). n
			// > 0, the sphere moving out. +0x19B is written only by the mover (radius > world +0x120,
			//), so no ability cast drops a start hit. The skip stays because, MEASURED (playtest
			// 20261107-1032), Meteor Strike's landing cast (0xC51 n584, radius 0.7 from the feet + 0.7) beside an enemy moved
			// nothing on the stock client, where meeting the body at 0 m made Pos 0.7 m over the floor and n176 teleported the
			// server's body (TestMeteorStrikeBesideAnEnemyLandsOnTheFloor fails without it). Not the shape met: n584's filter
			// 0x0690000000000016 (shapes 0, category 0x1F9F, include 0x1FDF) fails the hit box (0x2000 not in 0x1FDF) and meets the
			// team box, the mover capsule (category 8/0x10 in the include; 0x1F9F shares bits with any body include gives,
			// 0x1081 / 0x1489 / 0x1499), whose lower sphere sits pogo + spring higher than this one's (Mover.Capsule): too little to
			// clear a 0.7 m sphere 0.8 m beside it. Nor the hit point: HitPointWS is now the contact point on the capsule
			// , level with the sphere's centre for a body beside it, and the
			// Meteor test still fails without this skip (Pos 0.7 m up). Left: the enemy's place at the client's time;
			// gap-thickcast-start
			continue
		}
		d, met := m.castBodyHit(origin, direction, best, radius, category, asset, f, low, high)
		if !met || d >= best {
			continue
		}
		// shortcut: the normal is off the body's axis, not off the hit volume met; upgrade when a graph is seen reading it on a limb.
		at := [3]float64{origin[0] + direction[0]*d, origin[1] + direction[1]*d, origin[2] + direction[2]*d}
		axis := [3]float64{f.Position[0], math.Min(math.Max(at[1], low[1]), high[1]), f.Position[2]}
		best, ok = d, true
		hit = driver.Hit{Distance: d, Object: f.Entity, Surface: [3]float64{at[0] - axis[0], at[1] - axis[1], at[2] - axis[2]}}
		if radius > 0 { // the contact point on the body's capsule, toward the sphere's centre (driver.Hit.Contact)
			if n := math.Sqrt(hit.Surface[0]*hit.Surface[0] + hit.Surface[1]*hit.Surface[1] + hit.Surface[2]*hit.Surface[2]); n > 0 {
				k := f.Radius / n
				hit.Contact = [3]float64{axis[0] + hit.Surface[0]*k, axis[1] + hit.Surface[1]*k, axis[2] + hit.Surface[2]*k}
				hit.Contacted = true
			}
		}
	}
	return hit, ok
}

// castCandidates are the bodies a cast by caster may meet, where the caster's client has them: a cast the player's own body runs
// in one of his commands sees the others as his client drew them for it (seenTime, Player.EvaluateAsSeen), else where they are.
// CODE: the client's RayCast action and state cast through, and neither opens the mover's rewind
// scope, so the cast meets the other
// characters where the physics world holds them between the scopes. INFERRED: that this pose is the client's view of them for
// the command (its interpolation time, the tick seenTime gives), not the server's newest place.
// The view is inCommandView's (a pet he drives too); RayHitEntities already runs in it, so this finds the view set (m.seenAt).
func (m *Match) castCandidates(caster uint32) (out []query.Facts) {
	w := searchWorld{m}
	if m.seenAt != nil {
		return w.heroCandidates()
	}
	m.inCommandView(caster, func() { out = w.heroCandidates() })
	return out
}

// castBodyHit is where a cast with the filter asset and category meets a hero body that stands at the facts' place, within reach.
// CODE: the client's cast tests a met body's animated hit volumes for a filter with ShapesHitVolumes, and its physics proxies by the
// pair test with or without it (rayfilter.ShapesHitVolumes). MEASURED (the install's filters): the ones that meet a body by its volumes
// (0x...01, 0x...110, 0x...129, of category 0x40) pair with neither of its proxies, so they test the volumes alone, and the capsule,
// which stands in for the proxies, is wider than a small hero's volumes and narrower than a tank's. The volumes are the pose the hit
// test keeps for the tick of the view the match evaluates in (Match.seenAt), else its newest; a body with none kept is its capsule.
func (m *Match) castBodyHit(origin, direction [3]float64, reach, radius float64, category int, asset uint64, f query.Facts, low, high [3]float64) (float64, bool) {
	filters := m.deps.RayFilters
	d, met := 0.0, false
	if filters.MeetsVolumes(asset) {
		viewTick, viewer := m.castView()
		if body, kept := m.combat.BodyAt(viewer, f.Entity, viewTick); kept && len(body.Volumes) > 0 {
			body.Feet = f.Position
			d, _, met = body.TraceGrown(origin, direction, reach, radius)
			if !filters.MeetsProxies(asset, uint16(category), m.deps.Casts.BodyProxies) {
				return d, met
			}
		}
	}
	if near, hit := combat.RayCapsule(origin, direction, low, high, f.Radius+radius); hit && (!met || near < d) {
		d, met = near, true
	}
	return d, met
}

// madeHit is the nearest made entity within length along a ray that a cast with the filter asset and category, cast by the
// entity of the facts from, counts and meets at its model's shapes where it stands and faces (madeBody), skip left out: the
// distance and the face met, its Object the entity. The asset's entries decide on the made entity's scene flags and 0x8D word
// (CastNumbers.MadeSceneFlags, MadeReceiverWord: HYPOTHESIS (gap-probe-filter), the made entity's components are not read), and the
// entity's receiver answers where they leave it undecided, hostile when the master's team or the caster's is not known:
// MEASURED (graph cache d32), a barrier's receiver 0x...2A answers 0 to a friend and 7 to a foe, and 0 to both for the sight
// filters 0x...2B and 0x...2C, so an enemy's barrier stops the default sight filter 0x...2D's rays and a friend's does not.
func (m *Match) madeHit(origin, direction [3]float64, length float64, category int, asset uint64, from query.Facts,
	skip func(uint32) bool) (float64, collision.TriInfo, bool) {
	h, ok := m.madeHitSweep(origin, direction, length, 0, category, asset, from, skip)
	if !ok {
		return 0, collision.TriInfo{}, false
	}
	return h.Distance, collision.TriInfo{A: h.A, B: h.B, C: h.C, Object: h.Object}, true
}

func (m *Match) madeHitSweep(origin, direction [3]float64, length, radius float64, category int, asset uint64, from query.Facts,
	skip func(uint32) bool) (driver.Hit, bool) {
	best, found, out := length, false, driver.Hit{}
	if m.made == nil || m.deps.Collision == nil {
		return out, false
	}
	w := searchWorld{m}
	for e := range m.made.Each() {
		if e.Gone() || e.Died() || skip(e.ID) || !madeMeetsCasts(e) {
			continue
		}
		body, ok := m.madeBody(e, e.HitRotation())
		if !ok {
			continue
		}
		m.seenMade(&body, e)
		d, h, met := m.madeCastHit(e, &body, origin, direction, best, radius, category)
		if !met || (best > 0 && d >= best) || (best == 0 && (d > 0 || found)) {
			continue
		}
		facts := m.castFacts(w, e)
		if !m.castCountsMade(asset, e.Definition, from, facts) {
			continue
		}
		h.Object = e.ID
		best, out, found = d, h, true
	}
	return out, found
}

// madeCastHit traces a ray (radius == 0) or sphere sweep (radius > 0) against a made entity's posed shapes.
// When radius == 0 and body.Ray misses (such as a ray originating inside a spherical barrier), it falls back to
// volumeHit so rays starting inside a closed hit volume still meet its exit face. When radius > 0, meshes/hulls/capsules
// are swept via contacts.SceneSweepWith (HitTouching: true) and spheres are swept against their shell (outside entry or
// touch, and inner shell exit without treating the sphere's interior as solid).
func (m *Match) madeCastHit(e *entities.Entity, body *collision.ObjectBody, origin, dir [3]float64, best, radius float64, category int) (float64, driver.Hit, bool) {
	if radius > 0 {
		return m.madeSweepHit(e, body, origin, dir, best, radius, category)
	}
	d, tri, met := body.Ray(origin, dir, best, category)
	if met {
		return d, driver.Hit{Distance: d, A: tri.A, B: tri.B, C: tri.C, Object: e.ID}, true
	}
	if !shapesMatchCategory(body.Shapes, category) {
		return 0, driver.Hit{}, false
	}
	volumes := m.madeHitVolumes(e.Definition)
	if len(volumes) == 0 {
		return 0, driver.Hit{}, false
	}
	target := combat.Target{
		Feet:    combat.Vec{float64(body.Translation[0]), float64(body.Translation[1]), float64(body.Translation[2])},
		Yaw:     hitYaw(e),
		Turn:    [4]float64{float64(body.Rotation[0]), float64(body.Rotation[1]), float64(body.Rotation[2]), float64(body.Rotation[3])},
		Volumes: volumes,
	}
	vd, vhit := volumeHit(target, origin, dir, best, 0)
	if !vhit {
		return 0, driver.Hit{}, false
	}
	pt := [3]float64{origin[0] + dir[0]*vd, origin[1] + dir[1]*vd, origin[2] + dir[2]*vd}
	normal := [3]float64{-dir[0], -dir[1], -dir[2]}
	a, b, c := planeTri(pt, normal)
	return vd, driver.Hit{Distance: vd, A: a, B: b, C: c, Object: e.ID, Surface: normal, Contact: pt, Contacted: true}, true
}

func (m *Match) madeSweepHit(e *entities.Entity, body *collision.ObjectBody, origin, dir [3]float64, best, radius float64, category int) (float64, driver.Hit, bool) {
	geoms := m.madeCastGeometries(e)
	if len(geoms) != len(body.Shapes) {
		return 0, driver.Hit{}, false
	}
	var extra []*contacts.StaticShape
	var frame *contacts.Body
	for k, s := range body.Shapes {
		if s.Mask&category == 0 || s.Kind == props.Sphere {
			continue
		}
		if frame == nil {
			frame = &contacts.Body{T: contacts.V3(body.Translation), Q: contacts.BodyTurn(contacts.Quat(body.Rotation))}
		}
		extra = append(extra, contacts.NewObstacleShape(geoms[k], frame, k))
	}
	found := false
	dist := best
	var out driver.Hit
	if len(extra) > 0 {
		from := contacts.V3Of(origin[0], origin[1], origin[2])
		to := contacts.V3Of(origin[0]+dir[0]*best, origin[1]+dir[1]*best, origin[2]+dir[2]*best)
		point := []contacts.V3{{}}
		if h, ok := contacts.SceneSweepWith(nil, extra, from, to, point, float32(radius), category, contacts.CastOptions{HitTouching: true}); ok {
			d := float64(h.Fraction) * best
			dist, found = d, true
			out = driver.Hit{
				Distance:  d,
				Object:    e.ID,
				Surface:   [3]float64{float64(h.Normal[0]), float64(h.Normal[1]), float64(h.Normal[2])},
				Contact:   [3]float64{float64(h.Point[0]), float64(h.Point[1]), float64(h.Point[2])},
				Contacted: true,
			}
		}
	}
	for _, s := range body.Shapes {
		if s.Mask&category == 0 || s.Kind != props.Sphere {
			continue
		}
		localC := [3]float64{float64(s.Centre[0]) * float64(body.Scale[0]), float64(s.Centre[1]) * float64(body.Scale[1]), float64(s.Centre[2]) * float64(body.Scale[2])}
		rotC := collision.Rotate(body.Rotation, localC, false)
		c := [3]float64{float64(body.Translation[0]) + rotC[0], float64(body.Translation[1]) + rotC[1], float64(body.Translation[2]) + rotC[2]}
		if d, normal, contact, ok := sweepSphereShell(origin, dir, dist, radius, c, float64(s.Radius)); ok && (!found || d < dist) {
			dist, found = d, true
			out = driver.Hit{Distance: d, Object: e.ID, Surface: normal, Contact: contact, Contacted: true}
		}
	}
	return dist, out, found
}

// sweepSphereShell sweeps a sphere of radius r along origin+dir*t (0 <= t <= maxDist) against a hollow spherical shell
// centered at c with radius R: outside starts hit on touch or entry (R+r); inside starts ignore the interior and hit only
// when touching/exiting the inner shell (R-r).
func sweepSphereShell(origin, dir [3]float64, maxDist, r float64, c [3]float64, R float64) (float64, [3]float64, [3]float64, bool) {
	mx, my, mz := origin[0]-c[0], origin[1]-c[1], origin[2]-c[2]
	distSq := mx*mx + my*my + mz*mz
	dist := math.Sqrt(distSq)
	qa := dir[0]*dir[0] + dir[1]*dir[1] + dir[2]*dir[2]
	qb := mx*dir[0] + my*dir[1] + mz*dir[2]
	if dist >= R {
		outer := R + r
		if dist <= outer {
			n := [3]float64{-dir[0], -dir[1], -dir[2]}
			if dist > 1e-9 {
				n = [3]float64{mx / dist, my / dist, mz / dist}
			}
			return 0, n, [3]float64{c[0] + n[0]*R, c[1] + n[1]*R, c[2] + n[2]*R}, true
		}
		if qa < 1e-12 || maxDist <= 0 {
			return 0, [3]float64{}, [3]float64{}, false
		}
		qc := distSq - outer*outer
		disc := qb*qb - qa*qc
		if disc < 0 {
			return 0, [3]float64{}, [3]float64{}, false
		}
		t := (-qb - math.Sqrt(disc)) / qa
		if t < 0 || t > maxDist {
			return 0, [3]float64{}, [3]float64{}, false
		}
		px, py, pz := mx+dir[0]*t, my+dir[1]*t, mz+dir[2]*t
		pn := math.Sqrt(px*px + py*py + pz*pz)
		n := [3]float64{-dir[0], -dir[1], -dir[2]}
		if pn > 1e-9 {
			n = [3]float64{px / pn, py / pn, pz / pn}
		}
		return t, n, [3]float64{c[0] + n[0]*R, c[1] + n[1]*R, c[2] + n[2]*R}, true
	}
	inner := R - r
	if inner <= 0 {
		return 0, [3]float64{}, [3]float64{}, false
	}
	if dist >= inner {
		if qb > 0 {
			n := [3]float64{-dir[0], -dir[1], -dir[2]}
			if dist > 1e-9 {
				n = [3]float64{-mx / dist, -my / dist, -mz / dist}
			}
			return 0, n, [3]float64{c[0] - n[0]*R, c[1] - n[1]*R, c[2] - n[2]*R}, true
		}
		return 0, [3]float64{}, [3]float64{}, false
	}
	if qa < 1e-12 || maxDist <= 0 {
		return 0, [3]float64{}, [3]float64{}, false
	}
	qc := distSq - inner*inner
	disc := qb*qb - qa*qc
	if disc < 0 {
		return 0, [3]float64{}, [3]float64{}, false
	}
	t := (-qb + math.Sqrt(disc)) / qa
	if t < 0 || t > maxDist {
		return 0, [3]float64{}, [3]float64{}, false
	}
	px, py, pz := mx+dir[0]*t, my+dir[1]*t, mz+dir[2]*t
	pn := math.Sqrt(px*px + py*py + pz*pz)
	n := [3]float64{-dir[0], -dir[1], -dir[2]}
	if pn > 1e-9 {
		n = [3]float64{-px / pn, -py / pn, -pz / pn}
	}
	return t, n, [3]float64{c[0] - n[0]*R, c[1] - n[1]*R, c[2] - n[2]*R}, true
}

func shapesMatchCategory(shapes []props.Shape, category int) bool {
	for _, s := range shapes {
		if s.Mask&category != 0 {
			return true
		}
	}
	return false
}

func planeTri(pt, normal [3]float64) (a, b, c [3]float64) {
	u := [3]float64{1, 0, 0}
	if math.Abs(normal[0]) > 0.9 {
		u = [3]float64{0, 1, 0}
	}
	// v = normal x u, w = normal x v so (v x w) aligns with normal
	vx, vy, vz := normal[1]*u[2]-normal[2]*u[1], normal[2]*u[0]-normal[0]*u[2], normal[0]*u[1]-normal[1]*u[0]
	wx, wy, wz := normal[1]*vz-normal[2]*vy, normal[2]*vx-normal[0]*vz, normal[0]*vy-normal[1]*vx
	return pt, [3]float64{pt[0] + vx, pt[1] + vy, pt[2] + vz}, [3]float64{pt[0] + wx, pt[1] + wy, pt[2] + wz}
}

var _ combat.MadeTargeter = arena{}

var _ combat.SweepCategorizer = arena{}

// SweepCategory implements combat.SweepCategorizer: the filter asset's sweep category (rayfilter.Table.SweepCategory).
func (a arena) SweepCategory(filter uint64) int {
	return int(a.m.deps.RayFilters.SweepCategory(filter))
}

// MadeTargets implements combat.MadeTargeter, after commit c6a7e5c6 (match/pettargets.go PetTargets):
// the made entities with health pools that stand with model shapes and that a cast with the filter asset, cast by the caster,
// counts (castCountsMade), each a pet target at its feet with its master's team (searchWorld.Facts) and, as its Hull, its
// shapes where it stands and faces, met in the filter's category. Its damage, health and death are its own (combat's pets). One
// whose shapes meet no cast now (madeMeetsCasts) is left out.
func (a arena) MadeTargets(filter uint64, caster uint32) []combat.Target {
	return a.AppendMadeTargets(nil, filter, caster)
}

// AppendMadeTargets is MadeTargets added to found.
func (a arena) AppendMadeTargets(found []combat.Target, filter uint64, caster uint32) []combat.Target {
	m := a.m
	if m.made == nil || m.deps.Collision == nil {
		return found
	}
	w := searchWorld{m}
	from, known := w.Facts(caster)
	if !known {
		from.Team = query.NoTeam
	}
	category := m.deps.castCategory(filter)
	if found == nil {
		found = make([]combat.Target, 0, m.lastMadeTargets) // a Target is large: grown from nothing the list was copied at each doubling
	}
	defer func() { m.lastMadeTargets = len(found) }()
	for e := range m.made.Each() {
		if e.ID == caster || !madeTargetable(e) || !madeMeetsCasts(e) {
			continue
		}
		shapes, posed := m.madeBody(e, e.HitRotation())
		volumes := m.madeHitVolumes(e.Definition)
		if !posed && len(volumes) == 0 {
			continue
		}
		facts := m.castFacts(w, e)
		result := m.castResultMade(filter, e.Definition, from, facts)
		if result == 0 {
			continue
		}
		// INFERRED: the volumes go with the shapes, the model holding both, so a barrier tilted up lets a stream under it as it does a shot.
		// One block for both funcs below, made only for an entity the cast takes.
		hits := &madeHits{body: shapes, posed: posed, category: category,
			feet: combat.Vec{e.Position.X, e.Position.Y, e.Position.Z}, yaw: e.Yaw, turn: hitTurn(e), volumes: volumes}
		found = append(found, combat.Target{
			Entity: e.ID, Team: facts.Team, Feet: hits.feet, Yaw: hitYaw(e), Turn: hits.turn, Pet: true, PetScript: e.Script, EndsPierce: result&2 == 0, Master: e.Master,
			Holder: madeHolder(e), Keeper: e.Keeper,
			// Hull: the nearer of the model's physics shapes in the filter's category and its hit volumes (what a shot meets
			// of a body, props.HitVolume); the Dynamite's model has the volumes alone.
			Hull: func(origin, direction combat.Vec, reach float64) (float64, bool) {
				best, met := 0.0, false
				if hits.posed {
					best, _, met = hits.body.Ray(origin, direction, reach, hits.category)
				}
				if d, hit := volumeHit(hits.target(), origin, direction, reach, 0); hit && (!met || d < best) {
					best, met = d, true
				}
				return best, met
			},
			// HullGrown: the hit volumes grown by a projectile's radius, as a body's are: the client's radius sweep
			// meets an entity's volumes grown, so a barrier's volume catches a stream a radius ahead of its
			// face, before its holder's arm behind it (Mei's stream, radius 0.5, at a Reinhardt's barrier).
			HullGrown: func(origin, direction combat.Vec, reach, grow float64) (float64, bool) {
				return volumeHit(hits.target(), origin, direction, reach, grow)
			},
		})
	}
	return found
}

// insideDepth is how far behind its origin a ray must still be inside a hit volume to start inside it (5 mm, combat's
// restBack): a blast point set on a volume's surface is outside it, so the dome stops a blast on its outer face.
const insideDepth = 0.005

// madeHits is what a made target's Hull and HullGrown read: its shapes and hit volumes where it stood.
type madeHits struct {
	body     collision.ObjectBody
	posed    bool
	category int
	feet     combat.Vec
	yaw      float64
	turn     [4]float64
	volumes  []combat.Volume
}

func (h *madeHits) target() combat.Target {
	return combat.Target{Feet: h.feet, Yaw: h.yaw, Turn: h.turn, Volumes: h.volumes}
}

// volumeHit is where a ray first meets a made entity's hit volumes, each grown by grow. A ray that starts inside a closed
// volume (a capsule or a hull; a triangle mesh has no inside) meets it where it leaves it, traced back from the ray's far end,
// so an enemy inside Winston's dome hits him while the enemy's fire at what is outside it stops at the dome, as fire from
// outside does.
func volumeHit(t combat.Target, origin, direction combat.Vec, reach, grow float64) (float64, bool) {
	behind := combat.Vec{origin[0] - direction[0]*insideDepth, origin[1] - direction[1]*insideDepth, origin[2] - direction[2]*insideDepth}
	one := t
	inside := func(i int) bool {
		one.Volumes = t.Volumes[i : i+1]
		return len(one.Volumes[0].Triangles) == 0 && one.Gap(origin) == 0 && one.Gap(behind) == 0
	}
	from := -1
	for i := range t.Volumes {
		if inside(i) {
			from = i
			break
		}
	}
	if from < 0 { // outside every volume: the plain trace
		d, _, hit := t.TraceGrown(origin, direction, reach, grow)
		return d, hit
	}
	best, met := 0.0, false
	for i := range t.Volumes {
		d, hit := 0.0, false
		if i >= from && inside(i) {
			d, hit = exitHit(one, origin, direction, reach, grow)
		} else {
			one.Volumes = t.Volumes[i : i+1]
			d, _, hit = one.TraceGrown(origin, direction, reach, grow)
		}
		if hit && (!met || d < best) {
			best, met = d, true
		}
	}
	return best, met
}

// exitHit is where a ray that starts inside a target of one closed volume leaves it, traced back from the ray's far end
// most 1 km off).
func exitHit(t combat.Target, origin, direction combat.Vec, reach, grow float64) (float64, bool) {
	far := min(reach, 1000)
	end := combat.Vec{origin[0] + direction[0]*far, origin[1] + direction[1]*far, origin[2] + direction[2]*far}
	if t.Gap(end) == 0 {
		return 0, false
	}
	d, _, hit := t.TraceGrown(end, combat.Vec{-direction[0], -direction[1], -direction[2]}, far, grow)
	if !hit {
		return 0, false
	}
	return far - d, true
}

// madeTargetable reports whether a made entity can be a cast's target (MadeTargets, MadePlaces): not a body, with pools,
// standing, not dead.
func madeTargetable(e *entities.Entity) bool { return !e.Body && e.HasPools && !e.Gone() && !e.Died() }

// MadePlaces implements combat.MadePlacer: the made entities MadeTargets can give, where they stand, kept also while they meet no
// cast (madeMeetsCasts): their movement records go to the clients then too (madeMovements skips no hidden one), so a client's ring
// of a barrier lowered or recalled between uses (Brigitte's 0x2284, Sigma's) has no gap, and the rewind of a free one blends no
// place of its last use with one of the next.
func (a arena) MadePlaces() []combat.Target {
	m := a.m
	if m.made == nil {
		return nil
	}
	places := m.placesRoom[:0] // combat reads them within its Update, once a tick
	for e := range m.made.Each() {
		if madeTargetable(e) {
			places = append(places, combat.Target{Entity: e.ID, Feet: combat.Vec{e.Position.X, e.Position.Y, e.Position.Z}, Yaw: hitYaw(e), Turn: hitTurn(e)})
		}
	}
	clear(places[len(places):cap(places)]) // holds none of a past tick's
	m.placesRoom = places
	return places
}

// madeHolder is the entity an active Attach holds a made entity on (combat.Target.Holder), 0 for a free one, as madeHeldRecord takes it.
func madeHolder(e *entities.Entity) uint32 {
	if script := e.Script(); script != nil {
		for _, a := range nodes.ActiveAttachments(script.Comp) {
			if a.Parent != e.ID {
				return a.Parent
			}
		}
	}
	return 0
}

// hitTurn is the whole rotation of a made entity's shapes as casts meet them (Entity.HitRotation).
func hitTurn(e *entities.Entity) [4]float64 {
	q := e.HitRotation()
	return [4]float64{float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])}
}

// hitYaw is the way a made entity's shapes face as casts meet them (Entity.HitRotation): the forward (sin, 0, cos) of its rotation.
func hitYaw(e *entities.Entity) float64 {
	q := e.HitRotation()
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	return math.Atan2(2*(x*z+w*y), 1-2*(x*x+y*y))
}

// seenMade moves a made entity's body to where the client of the view the match evaluates in (Match.seenAt) drew it, as
// searchWorld.asSeen places a body. One an Attach holds at its holder's bone (madeHolder) stands on its holder rewound and turned
// with him (combat.HeldSeen), as a hitscan shot meets it: the cast's candidate callback rewinds what it meets through the same routine
// which puts an attached entity's root parent in its place, whichever cast asks (combat.heldSeen). A free one
// is moved by its own kept places (SeenShift). shortcut: a free one keeps the rotation of now, a turning barrier's edge is off by
// its turn over the view delay; use combat's kept turn (Target.Turn) when a barrier's edge is seen to disagree.
func (m *Match) seenMade(body *collision.ObjectBody, e *entities.Entity) {
	s := m.seenAt
	if s == nil || e.ID == s.self {
		return
	}
	if holder := madeHolder(e); holder != 0 {
		held := combat.Target{Entity: e.ID, Holder: holder, Feet: combat.Vec{e.Position.X, e.Position.Y, e.Position.Z}, Yaw: hitYaw(e),
			Turn: hitTurn(e), Pet: true, PetScript: e.Script}
		if shown, ok := m.combat.HeldSeen(s.viewer, held, s.tick); ok {
			body.Translation = props.Vec{float32(shown.Feet[0]), float32(shown.Feet[1]), float32(shown.Feet[2])}
			if q := shown.Turn; q != ([4]float64{}) {
				body.Rotation = props.Quat{float32(q[0]), float32(q[1]), float32(q[2]), float32(q[3])}
			}
			return
		}
	}
	if shift, ok := m.combat.SeenShift(s.viewer, e.ID, s.tick); ok {
		body.Translation = props.Vec{body.Translation[0] + float32(shift[0]), body.Translation[1] + float32(shift[1]), body.Translation[2] + float32(shift[2])}
	}
}

// castFacts are a made entity's facts as a cast takes them: a pet's are its master's team; an entity without STUPetComponent has no
// master to take a team from and is hostile to every caster (rayfilter/receivers.go: the receiver rule for a caster hostile to
// it). HYPOTHESIS: Ashe's Dynamite 0x2533 has no pet component, and her own shot must meet it to start its explosion (graph
// 0x1502 n28, "blocked" by its owner); only the casts see this team, the entity keeps its master's team elsewhere.
func (m *Match) castFacts(w searchWorld, e *entities.Entity) query.Facts {
	facts, _ := w.Facts(e.ID)
	if def, ok := m.deps.Graphs.Definition(e.Definition); ok && !def.Has("STUPetComponent") {
		facts.Team = query.NoTeam
	}
	return facts
}

// madeHitVolumes are the hit volumes of a made entity's model in its frame (models.Library.HitVolumes, the bind pose): what a
// shot meets of it. None for a definition without a model or a model without volumes.
func (m *Match) madeHitVolumes(definition uint64) []combat.Volume {
	if m.deps.Models == nil || m.deps.Graphs == nil {
		return nil
	}
	if volumes, ok := m.madeVolumes[definition]; ok {
		return volumes
	}
	model, ok := m.deps.Graphs.ModelOf(definition)
	if !ok || model.GUID == 0 {
		return nil
	}
	volumes := combat.VolumesOf(m.deps.Models.HitVolumes(model.GUID, 0), nil)
	if m.madeVolumes == nil {
		m.madeVolumes = map[uint64][]combat.Volume{}
	}
	m.madeVolumes[definition] = volumes
	return volumes
}

// SweepMeetsBody implements combat.BodySweeper: the filter's pair test of its sweep category against a body's proxies.
func (a arena) SweepMeetsBody(filter uint64) bool {
	d := a.m.deps
	return d.RayFilters.MeetsShapes(filter, d.RayFilters.SweepCategory(filter), d.Casts.BodyProxies)
}

// SweepMeetsVolumes implements combat.BodySweeper: whether the filter tests an entity's hit volumes.
func (a arena) SweepMeetsVolumes(filter uint64) bool { return a.m.deps.RayFilters.MeetsVolumes(filter) }

// castCountsMade reports whether a cast with the filter asset counts a made entity of the definition (madeHit).
func (m *Match) castCountsMade(asset, definition uint64, from, f query.Facts) bool {
	return m.castResultMade(asset, definition, from, f) != 0
}

// castResultMade is the value a cast with the filter asset stores for a made entity of the definition it meets (the client's
// q+0x1F8, which the projectile sweep returns): 0 when the asset's entries ignore it; when they count it, 13 for a
// hostile (or absent) caster and 0 for a friend (barriers.md 5, step 2); else the entity's receiver's answer.
func (m *Match) castResultMade(asset, definition uint64, from, f query.Facts) int {
	hostile := m.castHostile(from, f)
	switch m.deps.RayFilters.Decide(asset, m.deps.Casts.MadeSceneFlags, m.deps.Casts.MadeReceiverWord) {
	case rayfilter.Ignores:
		return 0
	case rayfilter.Counts:
		if hostile {
			return 13
		}
		return 0
	}
	return m.deps.RayReceivers.Result(definition, asset, hostile)
}

// castHostile is whether a caster is hostile to a made entity for a cast: always when either has no team; in a free-for-all
// when they have different owners, since lobby teams mean nothing there; else when their teams differ.
func (m *Match) castHostile(from, f query.Facts) bool {
	if from.Team == query.NoTeam || f.Team == query.NoTeam {
		return true
	}
	if m.maps.FreeForAll {
		w := searchWorld{m}
		return w.OwnerEntity(from.Entity) != w.OwnerEntity(f.Entity)
	}
	return from.Team != f.Team
}

// madeMeetsCasts says a made entity's model shapes meet casts now: not while a Set Invisible state of its script makes it not solid
// (compNotSolid, the client's entity byte +0x24e bit 0) nor while its graphs pose it by an animation category and none is on
// (nodes.PoseCategoryOff: Brigitte's lowered barrier 0x2284).
func madeMeetsCasts(e *entities.Entity) bool {
	comp := e.Component()
	return !compNotSolid(comp) && !nodes.PoseCategoryOff(comp)
}

// madeBody is a made entity's model shapes (collision.Library.EntityShapes) where it stands and turned as it is (its rotation
// x, y, z, w: entities.Entity.HitRotation, about +Y by its yaw unless an Attach holds it at a bone), after commit c6a7e5c6 (match/pettargets.go madeBody); false for one whose model has none.
func (m *Match) madeBody(e *entities.Entity, rotation [4]float32) (collision.ObjectBody, bool) {
	x, y, z := e.Position.X, e.Position.Y, e.Position.Z
	shapes := m.madeCastShapes(e)
	if len(shapes) == 0 {
		return collision.ObjectBody{}, false
	}
	return collision.ObjectBody{
		Shapes: shapes, Translation: props.Vec{float32(x), float32(y), float32(z)}, Scale: props.Vec{1, 1, 1},
		Rotation: props.Quat(rotation),
	}, true
}

// castCountsProps reports whether a cast with the filter asset counts the intact breakable props: the asset's entries decide
// on the props' scene flags (bits 48 and 56, CODE) with no component 0x8D word (HYPOTHESIS, gap-probe-filter: a prop's word is not read), and a
// prop they leave undecided is counted, its definition having no receiver and the prop no team, which the client takes as a
// hostile caster's 13. An asset the table does not hold counts them, as every cast did before. MEASURED in the d34
// cache: 61 of the 66 filter assets carry bit 48 or 56; 0x...65 (bit 53), 0x...119 (17, 52) and the three of no word leave
// the props out, and the line-of-sight 0x...2B, 0x...2C and 0x...2D count them (their entries ignore only a word of bit 16).
func (m *Match) castCountsProps(asset uint64) bool {
	return m.deps.RayFilters.Decide(asset, m.deps.Casts.PropSceneFlags, 0) != rayfilter.Ignores
}

// castMeetsBody reports whether a cast with the filter asset and category, cast by the entity of the facts from, meets a hero
// body: the asset's entries decide on the body's scene flags and component 0x8D word, the body's receiver answers where they
// leave it undecided (castHostile: hostile when either team is not known, as the client takes an absent caster), and one of its proxies
// passes the pair test. MEASURED: the grapples' 0x.18 and 0x.12E,
// of category 0x40, meet none of a body's proxies, so their casts pass through every hero body; the line-of-sight filters'
// entries ignore a body by its word.
func (m *Match) castMeetsBody(asset uint64, category int, from, f query.Facts) bool {
	n := m.deps.Casts
	switch m.deps.RayFilters.Decide(asset, n.BodySceneFlags, n.BodyReceiverWord) {
	case rayfilter.Ignores:
		return false
	case rayfilter.Next:
		hostile := m.castHostile(from, f)
		definition, _ := m.definitionOf(f.Entity) // a driven pet (D.Va's mech) is a hero body made from its own definition
		if m.deps.RayReceivers.Result(definition, asset, hostile) == 0 {
			return false
		}
	}
	return m.deps.RayFilters.MeetsShapes(asset, uint16(category), n.BodyProxies)
}

// definitionOf is the definition an entity was made from: a hero body's (bodyDefinition), else a made entity's.
func (m *Match) definitionOf(entity uint32) (uint64, bool) {
	if d := m.bodyDefinition(entity); d != 0 {
		return d, true
	}
	if m.made != nil {
		if e := m.made.Get(entity); e != nil {
			return e.Definition, true
		}
	}
	return 0, false
}

// componentsOf are the component classes of the definition an entity was made from (definitionOf), as the data holds them.
func (m *Match) componentsOf(entity uint32) ([]string, bool) {
	guid, ok := m.definitionOf(entity)
	if !ok || m.deps.Graphs == nil {
		return nil, false
	}
	def, ok := m.deps.Graphs.Definition(guid)
	if !ok {
		return nil, false
	}
	classes := def.Components
	if len(classes) == 0 {
		classes = def.Body.ComponentClasses() // a hero or bot body's definition: its componentFields' classes
	}
	if len(classes) == 0 {
		return nil, false
	}
	return classes, true
}

// ComponentsOf implements entities.ComponentsHost: the component classes of a body's, a bot's or a made entity's definition.
func (h madeHost) ComponentsOf(entity uint32) ([]string, bool) { return h.m.componentsOf(entity) }

// bodyDefinition is the definition of a hero body: a player's body's, a training bot's; 0 for another entity.
func (m *Match) bodyDefinition(entity uint32) uint64 {
	for _, p := range m.players {
		if !p.gone && p.hasBody && p.body == entity {
			return p.ownBodyGUID()
		}
	}
	for _, b := range m.bots {
		if b.Entity == entity {
			return b.Body
		}
	}
	return 0
}

// A ray whose filter asks no relation goes through the caster's side, its bodies and what they made: the beams of Symmetra
// (0x157C n202, n203), Zarya (0x241 n81, n175) and Echo (0x1FBD n14, n105) name any kind and no relation, and what reads their
// entity tests no team: Symmetra's ModifyHealth n170 on #536 takes it as it stands, and her level (n48: kind 64, Team(its #8117) !=
// Team(self), which an ally's body passes, its #8117 unset) charges on it. As a teammate's shot never stops on an ally
// (combat.meetsAlly), they do not. HYPOTHESIS: those rays are server-only nodes, so no client code runs them, and the client's
// prefilter has no such test for its own copies (n205, n206); refuted by a retail beam that stops on or hurts an ally.
//
// rayEntities is the first body or made entity within limit metres along a TrackRay's ray that the node's own filter takes
// (nodes.FilteredRayWorld): character capsules widened by the ray's radius and other entities' model shapes,
// each tested by the filter as a search's candidate is (query.Passes, the state asking), nearest first, the caster and the
// ray's ignored entities left out. It is the entity stage of a ray that names no filter asset (RayHitEntities needs one). A made
// entity's receiver then answers as it does a cast with an asset (castCountsMade; CODE: a met shape asks the entity decision
// , whose receiver answers a filter no override names with the asset's own pair): MEASURED, a barrier's 0x.2A
// answers 0 to a friend, so the Shield Bash's TrackRay 0xEE3 n134 (all of tag 0x3A, the barrier's, and no relation mask: an
// enemy's barrier ends the bash, n132 hurts it, n141 sets #488) goes through her own. Without it her raised barrier, whose shapes
// the ray met as soon as she dropped a little (a ramp), took the bash's 5 and ended the bash after one frame (live, bb1). A ray a
// player's own body runs in his command tests the others where his client drew them (RayHitEntities).
func (m *Match) rayEntities(s *runtime.State, q nodes.RayQuery, limit float64) (found uint32, best float64, ok bool) {
	run := func() { found, best, ok = m.rayEntitiesNow(s, q, limit) }
	if p, tick, seen := m.searchView(s); seen {
		p.EvaluateAsSeen(tick, run)
		return found, best, ok
	}
	run()
	return found, best, ok
}

// solidRay is where a ray first meets a standing map object's own shapes: what a unit's beam burns (0xD7E's TrackRay at the payload).
func (m *Match) solidRay(entity uint32, origin, direction [3]float64, reach float64) (float64, bool) {
	for i := range m.solids {
		s := &m.solids[i]
		if s.object.Entity() != entity || !s.standing() {
			continue
		}
		m.refresh(s, i)
		if !s.mayHit(origin, direction, reach) {
			return 0, false
		}
		at, _, met := s.body.Ray(origin, direction, reach, collision.Shots)
		return at, met
	}
	return 0, false
}

func (m *Match) rayEntitiesNow(s *runtime.State, q nodes.RayQuery, limit float64) (uint32, float64, bool) {
	o := [3]float64{q.Origin.X, q.Origin.Y, q.Origin.Z}
	d := [3]float64{q.End.X - q.Origin.X, q.End.Y - q.Origin.Y, q.End.Z - q.Origin.Z}
	size := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	if size <= 0 {
		return 0, 0, false
	}
	dir := [3]float64{d[0] / size, d[1] / size, d[2] / size}
	w := searchWorld{m}
	asker := query.InstanceAsker(w, s.Inst)
	from, known := w.Facts(q.Caster)
	if !known {
		from.Team = query.NoTeam
	}
	masks, _, _, _ := runtime.FilterParts(q.Filter)
	relationAsked := masks[3]|masks[4]|masks[5] != 0
	var found uint32
	best := limit
	clientRun := s != nil && s.Node != nil && !s.Node.ServerOnly // the server-only beams (Symmetra, Zarya, Echo) keep the capsule
	candidates := w.BorrowCandidates()
	defer func() { w.ReturnCandidates(candidates) }()
	for _, f := range candidates {
		if f.Entity == q.Caster || slices.Contains(q.Ignore, f.Entity) {
			continue
		}
		// shortcut: a force-included entity (q.Include) skips the relation and filter tests by its name alone; read the
		// client's use of the query's second list when an included entity the filter refuses shows up.
		included := slices.Contains(q.Include, f.Entity)
		if !included && !relationAsked && query.RelationOf(w, from, known, f) == query.Allies {
			continue
		}
		// An NPC's controller hides its server model (0xE5E n14).
		// The client still sees the character that combat targets.
		body := f.Hero
		if !body && m.made != nil {
			if e := m.made.Get(f.Entity); e != nil && e.Body && e.HasPools && m.deps.Graphs.Bodies()[e.Definition].NPC {
				_, _, _, body = e.PetBody()
			}
		}
		var at float64
		var met bool
		switch {
		case body && f.Radius > 0 && clientRun:
			// A ray the client runs too meets a hero by its posed hit volumes and gives the contact, the sphere's radius past its
			// centre. MEASURED (rayprobe 2026-11-18, Moira's 0xF76 n69 at a bot): capsule 0.32 m off the client's point, volumes
			// 0.12 m; INFERRED: the contact (the 0.1 m sphere) takes most of the rest. A body with no volumes kept is its capsule.
			at, met = m.rayHeroVolumes(o, dir, best, q.Radius, f)
		case body && f.Radius > 0:
			low := [3]float64{f.Position[0], f.Position[1] + f.Radius, f.Position[2]}
			high := [3]float64{f.Position[0], f.Position[1] + math.Max(f.Height-f.Radius, f.Radius), f.Position[2]}
			at, met = combat.RayCapsule(o, dir, low, high, f.Radius+q.Radius)
		case m.made != nil && m.made.Get(f.Entity) != nil && m.deps.Collision != nil:
			e := m.made.Get(f.Entity)
			if !madeMeetsCasts(e) || !m.castCountsMade(q.Asset, e.Definition, from, m.castFacts(w, e)) {
				continue
			}
			if body, ok := m.madeBody(e, e.HitRotation()); ok {
				m.seenMade(&body, e)
				at, _, met = m.madeCastHit(e, &body, o, dir, best, q.Radius, collision.Shots)
			}
		default:
			at, met = m.solidRay(f.Entity, o, dir, best)
		}
		if !met || (best > 0 && at >= best) || (best == 0 && (at > 0 || found != 0)) || (!included && !query.Passes(w, q.Filter, f, asker)) {
			continue
		}
		found, best = f.Entity, at
	}
	return found, best, found != 0
}

// castView is the view tick and the viewer a cast's body tests read in: the view the match evaluates in (EvaluateAsSeen), else the
// newest kept place with no viewer.
func (m *Match) castView() (float64, combat.Combatant) {
	if s := m.seenAt; s != nil && s.viewer != nil {
		return s.tick, s.viewer
	} else if s != nil {
		return s.tick, nil
	}
	return math.Inf(1), nil
}

// rayHeroVolumes is where a ray of the given radius first touches a hero within reach: by the posed hit volumes the hit test
// keeps for the tick of the view the match evaluates in (castBodyHit's), the distance to the contact (centre + radius);
// the standing capsule, also to the contact, for a body with none kept.
func (m *Match) rayHeroVolumes(o, dir [3]float64, reach, radius float64, f query.Facts) (float64, bool) {
	if m.combat != nil {
		viewTick, viewer := m.castView()
		if body, kept := m.combat.BodyAt(viewer, f.Entity, viewTick); kept && len(body.Volumes) > 0 {
			body.Feet = f.Position
			if d, _, met := body.TraceGrown(o, dir, reach, radius); met {
				return d + radius, true
			}
			return 0, false
		}
	}
	low := [3]float64{f.Position[0], f.Position[1] + f.Radius, f.Position[2]}
	high := [3]float64{f.Position[0], f.Position[1] + math.Max(f.Height-f.Radius, f.Radius), f.Position[2]}
	d, met := combat.RayCapsule(o, dir, low, high, f.Radius+radius)
	return d + radius, met
}

// notDeadPools is the negation of the client's over a component 51's totals: dead is a most that is not 0 with a
// current within 2^-23 of 0; an entity whose pools have no most is never dead.
func notDeadPools(now, most float64) bool {
	return float32(most) == 0 || math.Abs(float64(float32(now))) > 1.0/(1<<23)
}

// ownedOfDefinition is how many made entities of a definition an entity has (driver.BodyWorld.Owned, STUConfigVarGetNumPets): those it
// made or masters, or that a body it controls made or masters (Symmetra's HUD asks it of her player entity for her turrets).
// Unknown with no made entities kept.
func (m *Match) ownedOfDefinition(entity uint32, definition uint64) (int, bool) {
	if m.made == nil {
		return 0, false
	}
	// walks the entity's component 73 id list, counts
	// the ids whose definition is the asked one and skips those whose component 51 answers
	// true: dead, its most health (vt+0x78) not 0 and its current (vt+0x70) within 2^-23 of 0; a pool
	// with no most counts. HYPOTHESIS: comp 73 holds what Maker/Master give (its list's writer is not read).
	alive := func(e uint32) bool {
		if m.combat == nil {
			return true
		}
		v := m.combat.Vitals(e)
		if v == nil {
			return true
		}
		return notDeadPools(v.Now[0]+v.Now[1]+v.Now[2], v.Most[0]+v.Most[1]+v.Most[2])
	}
	n := 0
	for e := range m.made.Each() {
		if e.Definition == definition && m.petOf(e, entity) && alive(e.ID) {
			n++
		}
	}
	return n, true
}

const petComponent = "STUPetComponent"

// petsOf are an entity's pets (driver.BodyWorld.Pets, STUStatescriptActionGetAllPets): the made entities ownedOfDefinition counts
// whose definition holds a STUPetComponent, of every definition, dying ones too. Unknown with no made entities kept. The pet
// component is what puts an entity in its master's pet list: 52
// definitions hold one (records-pc3), Torbjörn's turret 28B7 and the Sentry Turret 2658 among them; a made entity without one,
// as Echo's Sticky Bomb 2CBA, is no pet, and Duplicate's end (0x19EB n45 -> n46 -> n48 DestroyEntity) does not take it.
func (m *Match) petsOf(entity uint32) ([]uint32, bool) {
	if m.made == nil {
		return nil, false
	}
	var pets []uint32
	for e := range m.made.Each() {
		if e.Record.Has(petComponent) && m.petOf(e, entity) {
			pets = append(pets, e.ID)
		}
	}
	return pets, true
}

// petOf reports whether a made entity is the entity's pet: the entity made or masters it, or a body it controls did.
func (m *Match) petOf(e *entities.Entity, entity uint32) bool {
	has := func(of uint32) bool {
		if of == 0 {
			return false
		}
		if of == entity {
			return true
		}
		if controller, known := m.controlOf(of); known {
			return controller == entity
		}
		for _, p := range m.players { // a player's own body: its player entity controls it (also answered by controlOf)
			if !p.gone && p.hasBody && p.body == of {
				return p.entity == entity
			}
		}
		return false
	}
	return has(e.Maker) || has(e.Master)
}

var _ combat.PassArena = arena{}

// PassedThrough implements combat.PassArena: the made entities standing with model shapes that a shooter's stretch of flight from
// origin along direction for length metres crosses, that the pass filter counts (castResultMade) and that are of the shooter's
// side (combat.PassArena's HYPOTHESIS), nearest first. The shapes are met in the shots' category, else by the model's hit volumes.
func (a arena) PassedThrough(origin, direction combat.Vec, length float64, shooter uint32) []uint32 {
	m := a.m
	if m.made == nil || m.deps.Collision == nil || length <= 0 {
		return nil
	}
	w := searchWorld{m}
	from, known := w.Facts(shooter)
	if !known || from.Team == query.NoTeam {
		return nil
	}
	type crossing struct {
		entity uint32
		at     float64
	}
	var found []crossing
	// an entity of the shooter's side is no hostile one, so the pass filter's answer for it is its definition's alone, asked
	// before its facts: most made entities answer it 0
	friend := query.Facts{Entity: shooter, Team: from.Team}
	hostile := m.castHostile(from, friend) // a shooter of no team is hostile even to itself
	for e := range m.made.Each() {
		if e.Gone() || e.Died() || e.ID == shooter {
			continue
		}
		key := passKey{e.Definition, hostile}
		counts, known := m.passCounts[key]
		if !known {
			counts = m.castResultMade(guidname.FilterPass, e.Definition, from, friend) != 0
			if m.passCounts == nil {
				m.passCounts = map[passKey]bool{}
			}
			m.passCounts[key] = counts
		}
		if !counts || !madeMeetsCasts(e) || m.castHostile(from, m.castFacts(w, e)) {
			continue
		}
		at, met := 0.0, false
		if body, ok := m.madeBody(e, e.HitRotation()); ok {
			at, _, met = body.Ray(origin, direction, length, collision.Shots)
		}
		if !met {
			volumes := combat.Target{Feet: combat.Vec{e.Position.X, e.Position.Y, e.Position.Z}, Yaw: e.Yaw, Volumes: m.madeHitVolumes(e.Definition)}
			if len(volumes.Volumes) > 0 {
				at, _, met = volumes.Trace(origin, direction, length)
			}
		}
		if met && at < length {
			found = append(found, crossing{e.ID, at})
		}
	}
	slices.SortFunc(found, func(x, y crossing) int {
		switch {
		case x.at < y.at:
			return -1
		case x.at > y.at:
			return 1
		}
		return 0
	})
	out := make([]uint32, len(found))
	for i, c := range found {
		out[i] = c.entity
	}
	return out
}

// PassComponent implements combat.PassArena: a made entity's statescript component.
func (a arena) PassComponent(entity uint32) *runtime.Component {
	if a.m.made == nil {
		return nil
	}
	e := a.m.made.Get(entity)
	if e == nil || e.Gone() {
		return nil
	}
	return e.Component()
}
