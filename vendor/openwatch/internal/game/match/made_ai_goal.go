// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"cmp"
	"math"
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// madeGoal is a pawn's solved destination, the tick it was solved at and the move desire it was solved for; ok false when none
// could be found.
type madeGoal struct {
	point [3]float64
	tick  int
	move  [3]int
	// repaths is the desire's m_findNewPath count it was solved at (driver.AIIntent.Repaths).
	repaths int
	ok      bool
}

// placedEnvelope is a distance envelope with its centre resolved to a point.
type placedEnvelope struct {
	center [3]float64
	driver.PathEnvelope
}

// envelopeScore is what a point earns from the envelopes; false when a rejecting envelope refuses it. The shape inside an envelope is
// the data's m_featherPreferenceType (nodes.EnvelopePreference).
func envelopeScore(point [3]float64, envelopes []placedEnvelope) (float64, bool) {
	score := 0.0
	for _, env := range envelopes {
		d := flat(env.center, point)
		if env.Reject && (d < env.Min || d > env.Max) {
			return 0, false
		}
		score += nodes.EnvelopePreference(d, env.Min, env.Max, env.MinPref, env.MaxPref, env.Feather, env.FeatherKind)
	}
	return score, true
}

// goalStillValid is m_updateDestValid's test of a held destination: the envelopes marked m_skipForDestinationValidation take no part.
func goalStillValid(point [3]float64, envelopes []placedEnvelope) bool {
	for _, env := range envelopes {
		if !env.SkipValid {
			if d := flat(env.center, point); env.Reject && (d < env.Min || d > env.Max) {
				return false
			}
		}
	}
	return true
}

// sampleBox is the part of the ground plane a solve samples.
type sampleBox struct{ minX, maxX, minZ, maxZ float64 }

// samplingBox is where a point a solve may take can lie at all: on the map (nil: its extent is not known) and within the outer radius of
// every envelope that rejects what is outside it. What a solve samples is bounded by the data so, with no count of its own: the path
// goals have none (m_maxSearchCount is the point finder's).
func samplingBox(envelopes []placedEnvelope, grid *nav.Grid) sampleBox {
	box := sampleBox{math.Inf(-1), math.Inf(1), math.Inf(-1), math.Inf(1)}
	if grid != nil {
		low, high := grid.Extent()
		box = sampleBox{low[0], high[0], low[1], high[1]}
	}
	for _, env := range envelopes {
		if env.Reject {
			box.minX, box.maxX = max(box.minX, env.center[0]-env.Max), min(box.maxX, env.center[0]+env.Max)
			box.minZ, box.maxZ = max(box.minZ, env.center[2]-env.Max), min(box.maxZ, env.center[2]+env.Max)
		}
	}
	return box
}

// goalCandidates are the points tried: the place the pawn stands at, then each envelope's samples: its radial sampling where it names
// one, else the walkable set's sample lattice at its frequency. An envelope's samples lie at its centre's height (actorGoalPoint
// falls back to the pawn's where the centre's level has no floor): sampled at the pawn's, the roof squad of Storm Rising's
// distillery (0x1B31 n60, on the roof at 10 m) found no floor round its drop points (0x19BD n8: 0 to 10 m round points tagged 0x701
// at 6 and 12.1 m, rejecting outside), the floor being more than the three voxels Locate reaches away, though its way down is
// there (MovementAspect_JumpDown 0x11E3 n31, 10 m). INFERRED: the envelope's m_envelopeMainAxisHeightDown / Up are unset on these
// nodes, so it bounds no height, and the point sampler is the 's path service, not read.
func goalCandidates(at [3]float64, envelopes []placedEnvelope, box sampleBox, add func([3]float64)) {
	add(at)
	for _, env := range envelopes {
		if env.Radial != nil {
			radialSamples(env, add)
		} else if env.Max > 0 {
			latticeSamples(env, box, add)
		}
	}
}

// radialSamples are the points of an envelope's STURadialSamplerParameters around its centre.
func radialSamples(env placedEnvelope, add func([3]float64)) {
	if env.Radial.Centre {
		add(env.center)
	}
	for ring := 1; ring <= env.Radial.Rings; ring++ {
		r := env.Radial.MaxRadius * float64(ring) / float64(env.Radial.Rings)
		count := max(1, int(math.Round(2*math.Pi*r/env.Radial.ArcLength)))
		for i := range count {
			a := 2 * math.Pi * float64(i) / float64(count)
			add([3]float64{env.center[0] + r*math.Sin(a), env.center[1], env.center[2] + r*math.Cos(a)})
		}
	}
}

// latticeSamples are the points of the sample lattice inside an envelope's outer radius and the box.
func latticeSamples(env placedEnvelope, box sampleBox, add func([3]float64)) {
	frequency := env.Frequency
	if frequency == 0 {
		frequency = nodes.SampleRegion
	}
	spacing := nodes.SampleSpacing(frequency)
	firstX := math.Ceil(max(box.minX, env.center[0]-env.Max)/spacing) * spacing
	firstZ := math.Ceil(max(box.minZ, env.center[2]-env.Max)/spacing) * spacing
	lastX, lastZ := min(box.maxX, env.center[0]+env.Max), min(box.maxZ, env.center[2]+env.Max)
	for x := firstX; x <= lastX; x += spacing {
		for z := firstZ; z <= lastZ; z += spacing {
			add([3]float64{x, env.center[1], z})
		}
	}
}

// goalSample is a point a solve may take, its score and its distance from the pawn.
type goalSample struct {
	point           [3]float64
	score, distance float64
}

// goalSamples are the points the envelopes allow, best first and of equals the nearest to the pawn: the search spreads out from the pawn,
// so two units sent at the same ring take the part of it on their own side. A place the move only heads for (PathConstraint_TowardTarget)
// leaves the points on the near side of it. A place its path ends at (PathGoal_AtTarget, driver.AIIntent.TargetEnds) is the one point
// tried, kept only where the envelopes allow it: 0x193E n3 sends a Trooper to its point #1629 (n4) unless that is within 3 m of its
// target (n20, a child of n4, rejecting), and as one more envelope sample the point lost to the pawn's own place, which scores the
// same (0.1 everywhere), so it stood 2 to 2.6 m short of its point and never walked. INFERRED: the class's one field and its name; it has
// no runtime class on either build, and the 's path
// service, whose per-class policies enter through a dispatch, is not read.
func goalSamples(at [3]float64, in driver.AIIntent, envelopes []placedEnvelope, box sampleBox, capture ...capturePointGoal) []goalSample {
	target := [3]float64{in.Target.X, in.Target.Y, in.Target.Z}
	toward := flat(at, target)
	var out []goalSample
	add := func(point [3]float64) {
		score, allowed := envelopeScore(point, envelopes)
		if !allowed {
			return
		}
		distance := flat(at, point)
		if !in.HasTarget || distance <= toward {
			out = append(out, goalSample{point, score, distance})
		}
	}
	if in.HasTarget && in.TargetEnds {
		add(target)
		return out
	}
	goalCandidates(at, envelopes, box, add)
	for _, goal := range capture {
		for _, shape := range goal.area {
			feet := shape.Centre
			feet[1] -= zoneHeight
			add(feet)
		}
	}
	slices.SortStableFunc(out, func(a, b goalSample) int {
		if score := cmp.Compare(b.score, a.score); score != 0 {
			return score
		}
		return cmp.Compare(a.distance, b.distance)
	})
	return out
}

// spatialFit is what a place earns from the spatial registry's goals; false when one refuses it. A place counts as inside when the goal's
// fit sphere there touches a sphere reserved in the goal's channel by anyone but the owner it ignores. RECONSTRUCTION of the sphere test:
// the class has no client code, the shapes and the switches are the data's (0xD8F n63, n64, n41).
func spatialFit(point [3]float64, goals []driver.SpatialGoal, reserved []driver.Reservation) (float64, bool) {
	score := 0.0
	for _, goal := range goals {
		inside := slices.ContainsFunc(reserved, func(r driver.Reservation) bool {
			return r.Channel == goal.Channel && r.Owner != goal.Ignore &&
				math.Hypot(flat(point, [3]float64{r.At.X, r.At.Y, r.At.Z}), point[1]-r.At.Y) < r.Radius+goal.FitRadius
		})
		switch {
		case inside != goal.PreferOutside:
			score += goal.MaxPref
		case goal.Reject:
			return 0, false
		}
	}
	return score, true
}

// resolveCenter is the point an envelope's centre names; the entity too when it is one: a player, bot, made entity or map object
// with shapes (madeHost.Place), else a map object off a route, a map point of the mode or a static object (objectHost.PlaceOf).
// Storm Rising's roof squad of 0x1B31 n60 is sent by its controller script 0x19BD to one of the drop points tagged 0x701 (n8: 0
// to 10 m round #13669, the point 0xC69 hands in as .4E7, rejecting outside): a map point madeHost.Place does not know, so the
// envelope was skipped, the goal was the unit's own place and the script ended at once (n7 arrived -> n9 StopScript).
func (m *Match) resolveCenter(value expr.Value) ([3]float64, uint32, bool) {
	switch v := value.(type) {
	case expr.Vec3:
		return [3]float64{v.X, v.Y, v.Z}, 0, true
	case expr.Entity:
		if !expr.ValidEntity(v.ID) {
			return [3]float64{}, 0, false
		}
		if place, _, ok := (madeHost{m}).Place(v.ID); ok {
			return [3]float64{place.X, place.Y, place.Z}, v.ID, true
		}
		if place, ok := (objectHost{m}).PlaceOf(v.ID); ok {
			return place, v.ID, true
		}
	}
	return [3]float64{}, 0, false
}

// goalDue reports whether a held destination is to be solved again: a new move desire always; else at each m_secondsPerUpdate (never
// under the client's 0.2 s: driver.AIIntent.GoalSeconds) when none was found, or when m_updateDestValid has its validity checked and it fails. A valid
// destination is walked to: solved anew at every update the unit turned for another place each time and shook on the spot.
func goalDue(held *madeGoal, in driver.AIIntent, tick int, valid func([3]float64) bool) bool {
	if held == nil || held.move != in.MoveKey || held.repaths != in.Repaths {
		return true
	}
	interval := in.GoalSeconds
	if !held.ok && in.GoalRetrySeconds > 0 {
		interval = in.GoalRetrySeconds
	}
	if interval <= 0 || float64(tick-held.tick)*world.TickSeconds < interval {
		return false
	}
	return !held.ok || in.GoalRefresh && !valid(held.point)
}

// goalHeld reports that goalDue keeps the held destination without asking its validity and leaves its tick alone, so its
// envelopes need not be gathered.
func goalHeld(held *madeGoal, in driver.AIIntent, tick int) bool {
	if held == nil || held.move != in.MoveKey || held.repaths != in.Repaths {
		return false
	}
	interval := in.GoalSeconds
	if !held.ok && in.GoalRetrySeconds > 0 {
		interval = in.GoalRetrySeconds
	}
	age := float64(tick-held.tick) * world.TickSeconds
	return (interval <= 0 || age < interval) && (in.GoalSeconds <= 0 || age < in.GoalSeconds)
}

// StopPathing implements entities.PathStopHost: the walk ends and its destination stops being good until the move desire solves again.
func (h madeHost) StopPathing(pawn uint32) {
	delete(h.m.madeAIWalks, pawn)
	if goal := h.m.madeGoals[pawn]; goal != nil {
		goal.ok = false
	}
}

// goalFloor is where a walk to a candidate ends on the walkable set. direct says the floor walk gets there in a line from at;
// false when the point is not on the set or too near its edge for a body.
func goalFloor(grid *nav.Grid, at, candidate [3]float64) (ground [3]float64, direct, ok bool) {
	to := f32x3(candidate)
	voxel, located := grid.Locate(to)
	if !located || !grid.Roomy(voxel, searchClearance) {
		return candidate, false, false
	}
	point := voxel.Point()
	ground = [3]float64{float64(point[0]), float64(point[1]), float64(point[2])}
	walk := grid.WalkFloor(f32x3(at), point)
	return ground, walk.T >= 1, true
}

// goalGround is where a walk to a candidate ends: on the walkable set (direct: the floor walk gets there in a line from at), or with no
// navigation on the map's ground near the pawn's height; false when no body can stand there.
func (m *Match) goalGround(grid *nav.Grid, at, candidate [3]float64) (ground [3]float64, direct, ok bool) {
	if grid != nil {
		return goalFloor(grid, at, candidate)
	}
	ground, ok = m.groundUnder([3]float64{candidate[0], at[1] + 2, candidate[2]})
	return ground, false, ok && math.Abs(ground[1]-at[1]) <= 4
}

// madeGoalPoint is where a made pawn's path goals send it now: of the points the envelopes allow, the best the floor walk reaches in
// a line, else the best on the walkable set at all. Nil means the move has no envelope.
func (m *Match) madeGoalPoint(e *entities.Entity, in driver.AIIntent, held *madeGoal) *madeGoal {
	raw, losPreference, known := m.made.PathGoals(e.ID)
	if !known || len(raw) == 0 {
		return nil
	}
	if goalHeld(held, in, m.tick) {
		return held
	}
	random, traveled, zones := m.made.PathScorers(e.ID)
	scorers := pathScorers{random: random, traveled: traveled, zones: zones}
	if grid := m.navigation(); grid != nil && grid.HasTactical() {
		volumes := driver.Volumes{Grid: grid}
		scorers.volumeOf = func(p [3]float64) (int, bool) { return volumes.TacticalVolumeID(expr.Vec3{X: p[0], Y: p[1], Z: p[2]}) }
	}
	var sights []driver.SightGoal
	if engine, _, ok := m.made.AIOf(e.ID); ok {
		scorers.volumes, sights = engine.VolumeGoals(), engine.SightGoals()
	}
	spatial := m.made.SpatialGoals(e.ID)
	var reservations []driver.Reservation
	if len(spatial) > 0 {
		reservations = m.made.Reservations()
	}
	goal := m.solveActorGoal(e.ID, e.Mover().Position, in, actorGoals{
		envelopes: raw, lineOfSight: losPreference, sights: sights, spatial: spatial, reservations: reservations, scorers: scorers,
	}, held)
	if m.madeGoals == nil {
		m.madeGoals = map[uint32]*madeGoal{}
	}
	m.madeGoals[e.ID] = goal
	return goal
}

// actorGoals is the graph's request to the shared destination solver. Both
// made pawns and command-driven mission characters use the same scoring.
type actorGoals struct {
	envelopes    []driver.PathEnvelope
	lineOfSight  float64
	sights       []driver.SightGoal // the line of sight goals' other fields (nil: the line is the target's from 1 m up, never required)
	spatial      []driver.SpatialGoal
	reservations []driver.Reservation
	scorers      pathScorers
	capture      []capturePointGoal
	neighbours   [][3]float64
	separation   float64
	objective    *[3]float64 // the objective at its floor, for a filler
}

func (g actorGoals) hasRoom(point [3]float64) bool {
	for _, other := range g.neighbours {
		if unitDist(point, other) < g.separation {
			return false
		}
	}
	return true
}

func (m *Match) solveActorGoal(pawn uint32, at [3]float64, in driver.AIIntent, goals actorGoals, held *madeGoal) *madeGoal {
	if goalHeld(held, in, m.tick) {
		return held
	}
	raw := goals.envelopes
	placed := make([]placedEnvelope, 0, len(raw))
	target := uint32(0)
	byObjective := false // it is to stand by the objective, and is under it (over it is high ground, a good place)
	for _, env := range raw {
		center, entity, ok := m.resolveCenter(env.Center)
		// GetAITarget returns the pawn when it has no target. An explicit
		// pawn centre can still define a search around itself (0xBA7 n9).
		if !ok || entity == pawn && !env.PawnCenter && !env.SkipValid && len(goals.capture) == 0 {
			continue
		}
		placed = append(placed, placedEnvelope{center: center, PathEnvelope: env})
		byObjective = byObjective || goals.objective != nil && flat(center, *goals.objective) < 1 && at[1] < goals.objective[1]-floorApart
		if entity != 0 && entity != pawn {
			target = entity
		}
	}
	spatial := goals.spatial
	valid := func(p [3]float64) bool {
		_, free := spatialFit(p, spatial, goals.reservations)
		return free && goals.hasRoom(p) && goalStillValid(p, placed)
	}
	if !goalDue(held, in, m.tick, valid) {
		if held.tick != m.tick && in.GoalSeconds > 0 && float64(m.tick-held.tick)*world.TickSeconds >= in.GoalSeconds {
			held.tick = m.tick // still valid at its update: the next one is a period from now
		}
		return held
	}
	g := &madeGoal{tick: m.tick, move: in.MoveKey, repaths: in.Repaths}
	grid := m.navigation()
	reserved := goals.reservations
	scorers := goals.scorers
	bonus := goals.lineOfSight + scorers.most() // the most a point can earn beyond its envelopes
	for _, goal := range spatial {
		bonus += goal.MaxPref
	}
	box := samplingBox(placed, grid)
	for _, goal := range goals.capture {
		box = goal.bounds(box)
		bonus += goal.preference
	}
	found := goalRank{score: math.Inf(-1)}
	for _, sample := range goalSamples(at, in, placed, box, goals.capture...) {
		if found.direct && sample.score+bonus <= found.score {
			break // best first: nothing further on can beat what is found
		}
		if byObjective {
			// the middle of its area is metres over any floor (4.5 m at Oasis' University): with none found there, a filler under the point
			// took the floor it was on for a place on the point
			sample.point[1] = goals.objective[1]
		}
		ground, direct, ok := m.goalGround(grid, at, sample.point)
		if !ok && sample.point[1] != at[1] {
			ground, direct, ok = m.goalGround(grid, at, [3]float64{sample.point[0], at[1], sample.point[2]})
		}
		if !ok || !goals.hasRoom(ground) || !better(goalRank{direct, sample.score + bonus}, found) {
			continue
		}
		capture, inside := captureFit(goals.capture, ground)
		if !inside {
			continue
		}
		fit, free := spatialFit(ground, spatial, reserved)
		if !free {
			continue
		}
		scored, allowed := scorers.score(m.random, at, ground)
		if !allowed {
			continue
		}
		score := sample.score + fit + scored + capture
		seen, refused := m.goalSight(pawn, target, ground, goals)
		if refused {
			continue
		}
		if seen {
			score += goals.lineOfSight
		}
		if rank := (goalRank{direct, score}); better(rank, found) {
			found, g.point, g.ok = rank, ground, true
		}
	}
	return g
}

// goalSight is whether a destination has the lines its sight goals want (seen: it earns their preference) and whether one that must
// have its line has none (refused). A goal looks from the destination's ground raised by its eye offset (1 m with none) to its point,
// else to the move's target, within its furthest distance; a goal with nothing to look at is passed over.
func (m *Match) goalSight(pawn, target uint32, ground [3]float64, goals actorGoals) (seen, refused bool) {
	if len(goals.sights) == 0 {
		return target != 0 && goals.lineOfSight > 0 && (madeHost{m}).Sees(pawn, expr.Vec3{X: ground[0], Y: ground[1] + 1, Z: ground[2]}, target), false
	}
	seen = goals.lineOfSight > 0
	looked := false
	for _, goal := range goals.sights {
		eye := expr.Vec3{X: ground[0], Y: ground[1] + 1, Z: ground[2]}
		if goal.Eye != nil {
			eye = expr.Vec3{X: ground[0] + goal.Eye.X, Y: ground[1] + goal.Eye.Y, Z: ground[2] + goal.Eye.Z}
		}
		var line bool
		switch to := goal.Point.(type) {
		case expr.Vec3:
			line = (goal.MaxDistance <= 0 || unitDist([3]float64{eye.X, eye.Y, eye.Z}, [3]float64{to.X, to.Y, to.Z}) <= goal.MaxDistance) &&
				m.lineClear([3]float64{eye.X, eye.Y, eye.Z}, [3]float64{to.X, to.Y, to.Z}, collision.Shots)
		default:
			if target == 0 {
				continue
			}
			at, _, placed := (madeHost{m}).Place(target)
			line = placed && (goal.MaxDistance <= 0 || unitDist([3]float64{eye.X, eye.Y, eye.Z}, [3]float64{at.X, at.Y, at.Z}) <= goal.MaxDistance) &&
				(madeHost{m}).Sees(pawn, eye, target)
		}
		looked = true
		if !line {
			seen = false
			if goal.Reject {
				return false, true
			}
		}
	}
	return seen && looked, false
}

// goalRank orders the points a solve may choose: reachable in a line first, then the score.
type goalRank struct {
	direct bool
	score  float64
}

func better(a, b goalRank) bool {
	if a.direct != b.direct {
		return a.direct
	}
	return a.score > b.score
}
