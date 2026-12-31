// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"slices"
	"sort"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The AI point finder STUStatescriptStateAIPointFinder and the registration of its candidates,
// STUStatescriptStateRegisterEntitySpawnLocations: with them the spawn managers of Deathmatch and Team Deathmatch
// (graphs 0xF63 and 0xF72) choose the point a player respawns at, and where the Archives' waves land (pointsearch.go).
//
// What the client does (PC build): the enter files a request in the entity's point-finder component (component 89) and does
// nothing else; the component only keeps its queue sorted and nothing in the client
// takes a request off it, so the state ends only through its result entry, slot 18, which the server's own search raises. The
// request's numbers are read by (pointRequest). The entry has three codes, each acting only while the state is on. Code 1
// (failure) reads m_out_numConsecutiveFailures, writes it plus one, follows m_onPointFindFailed and reads the request again. Code 2
// (found) writes 0 there, copies the result into m_out_foundPoints and the int of each record into m_out_foundPointSpawnDataIndices,
// closes the plug m_pointFindingSubgraph and finishes the state (m_onFinishedPlug follows). Code 3 opens or closes that plug. The
// client never receives the found points: the state's payload reader (slot 43) is a stub.
//
// INFERRED, the server's own (the search that empties the queue is in neither build: research B2b-point-finder-search, absent once):
// which candidates are taken (the registered spawn locations, else the walkable points or the ground round m_position), the scoring of
// every path goal the plug leads to (each reading below and in pointsearch.go: what a goal's numbers mean), the order the goals run
// in, which points are returned (the best scores, ties in the order of a walk from a random start), when a try runs (at once, and
// after a failure m_secondsBetweenFailures later), and that code 3 is never raised: the goals are read from the finder's node, not
// begun. Refuted by a recorded retail respawn at a point that is not among the registered entities, or by retail units that land
// outside their wave's goals.

// PointWorld is a world that knows where its entities are: the candidates, and the entities the scorers measure from.
type PointWorld interface {
	// PlaceOf is where the entity stands, a player's entity where its body does; false when that is not known.
	PlaceOf(entity uint32) (expr.Vec3, bool)
}

// NavigationWorld is a world with the map's navigation: OnNavigation is the walkable point nearest p (the floor of its voxel, a
// little over the ground), false when the map has none near or is still loading. The AI point finder's points are points of the
// navigation; m_position itself can stand under the collision's ground (four of Ecopoint's snow pile spawners 0x1733, 0.04 m to
// 0.3 m under it, whose 5 m ground cast 0xCD5 n9 then met nothing and whose pile was made at the origin, live 2026-11-21 20:26:41).
type NavigationWorld interface {
	OnNavigation(p expr.Vec3) (expr.Vec3, bool)
}

// SightWorld is a world that can trace a line of sight.
type SightWorld interface {
	// Clear reports whether nothing of the map stands between the points; known is false when the world cannot trace.
	Clear(from, to expr.Vec3) (clear, known bool)
}

const (
	finderClass     = stuname.STUStatescriptStateAIPointFinder
	candidatesClass = stuname.STUStatescriptStateRegisterEntitySpawnLocations

	failurePlug = stuname.M_onPointFindFailed
	scorersPlug = stuname.M_pointFindingSubgraph

	// The scorers, by what they measure of a candidate.
	ringClass     = stuname.STUStatescriptStatePathGoal_AvoidEnemyLocations            // the nearest entity is too near: a loss, or a veto
	bandClass     = stuname.STUStatescriptStatePathGoal_PreferNearFriendLocations      // the nearest entity is between two distances: a gain
	sightClass    = stuname.STUStatescriptStatePathGoal_TacticalVisibility             // how many entities see it
	flatClass     = stuname.STUStatescriptStatePathGoal_Random                         // its weight to all
	unreadClass   = stuname.STUStatescriptStatePathGoal_UseRegisteredSpawnLocationList // a value with no weight; not read
	envelopeClass = "STUStatescriptStatePathGoal_DistanceEnvelope"

	// eyeHeight is how far (m) over the feet both ends of a line of sight are. HYPOTHESIS: about a hero's eye; refuted by a respawn
	// in an enemy's plain view while the trace calls another point hidden.
	eyeHeight = 1.5
)

func registerPointFinder(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &pointCandidates{runtime.Base{State: s}} }, candidatesClass)
	r.State(func(s *runtime.State) runtime.Hooks { return &pointFinder{Base: runtime.Base{State: s}} }, finderClass)
	r.Handler(actionStopPathing, stopPathingClass)
}

// pointCandidates is the registration: while it is on, the entities of m_spawnEntities are candidates of the finders of its
// instance.
type pointCandidates struct{ runtime.Base }

func (p *pointCandidates) entities() []uint32 {
	return expr.Entities(p.EvalFieldRef(stuname.M_spawnEntities, false))
}

type pointFinder struct {
	runtime.Base
	searching bool // pointsearch.go: looking around m_position, not among registered locations
	nextTry   int  // when the next try may run (component ms)
}

// contender is a candidate while it is scored.
type contender struct {
	entity uint32
	at     expr.Vec3
	placed bool // at is known
	score  float64
	vetoed bool    // a scorer took it out, whatever its score
	travel float64 // metres of walk from the search's centre (pointsearch.go)
}

// Tick is a search's next try while it has not found its points.
func (f *pointFinder) Tick() {
	if f.searching && f.Active {
		f.search()
	}
}

// pointRequest is a finder's request as the client reads it, with its defaults for a field the node does not set:
// the radius m_radius at most 1e6 (1e6 when unset); the half cone m_coneWidthInDegrees (360) times pi / 360, in radians; at least one of
// m_findSampleCount (1) points wanted and m_maxSearchCount (the wanted count) tried, never fewer than wanted; m_secondsBetweenFailures
// (1 s) at least 0.5 s.
type pointRequest struct {
	radius, halfCone float64
	least, most      int
	wait             float64
}

// Defaults and bounds of.
const (
	requestRadius    = 1e6
	requestCone      = 360
	requestHalfAngle = float32(0.008726646) // pi / 360
	requestWait      = 1
	requestWaitLeast = 0.5
)

func (f *pointFinder) request() pointRequest {
	number := func(name string, absent float64) float64 {
		if v := f.EvalField(name, false); v != nil {
			return expr.Float(v)
		}
		return absent
	}
	r := pointRequest{
		radius:   math.Min(requestRadius, number("m_radius", requestRadius)),
		halfCone: float64(float32(number(stuname.M_coneWidthInDegrees, requestCone)) * requestHalfAngle),
		least:    max(int(number(stuname.M_findSampleCount, 1)), 1),
		wait:     math.Max(number("m_secondsBetweenFailures", requestWait), requestWaitLeast),
	}
	r.most = max(int(number(stuname.M_maxSearchCount, float64(r.least))), r.least)
	return r
}

// failure is the result entry's code 1: the counter m_out_numConsecutiveFailures plus one, then m_onPointFindFailed.
func (f *pointFinder) failure() {
	if counter, ok := expr.Lvalue(f.Field("m_out_numConsecutiveFailures")); ok {
		f.Inst.Write(counter, true, expr.Int(f.Inst.FindVar(counter.Scope, counter.ID, true).Value())+1)
	}
	f.Inst.Follow(f.Node, failurePlug, f.State)
}

// found is the result entry's code 2: the counter 0, the points and their spawn data, the point-finding subgraph closed, the
// state finished. A nil list is not written.
func (f *pointFinder) found(places, spawnData expr.Array) {
	if counter, ok := expr.Lvalue(f.Field("m_out_numConsecutiveFailures")); ok {
		f.Inst.Write(counter, true, 0)
	}
	if out, ok := expr.Lvalue(f.Field(stuname.M_out_foundPoints)); ok && places != nil {
		f.Inst.Write(out, true, places)
	}
	if out, ok := expr.Lvalue(f.Field(stuname.M_out_foundPointSpawnDataIndices)); ok && spawnData != nil {
		f.Inst.Write(out, true, spawnData)
	}
	f.Inst.ExitSubgraph(f.Node, scorersPlug)
	f.RequestFinish(0)
}

// OnEnter serves the request at once.
func (f *pointFinder) OnEnter() {
	request := f.request()
	least, most := request.least, request.most
	if f.searches() && f.walks() {
		f.searching, f.nextTry = true, 0
		f.Ticks()
		f.search()
		return
	}
	found, registers := f.contenders()
	if len(found) == 0 {
		found = f.sampled(most)
		if len(found) == 0 && !registers {
			found = f.atPosition()
		}
	} else if f.Field("m_radius") != nil || f.Field(stuname.M_coneWidthInDegrees) != nil || f.Field(stuname.M_coneDirection) != nil {
		f.Inst.Comp.Warn().Once(finderClass+"/cone", "%s: the radius, angle and direction do not cut its registered candidates", finderClass)
	}
	f.score(found)
	found = slices.DeleteFunc(found, func(c contender) bool { return c.vetoed })
	if len(found) < least {
		f.failure()
		return
	}
	// candidates with the same score stand as in a walk of the list from a random start
	start := f.Inst.Context(nil).Rand().IntRange(0, len(found)-1)
	found = slices.Concat(found[start:], found[:start])
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	found = found[:min(len(found), most)]
	entities, places := make(expr.Array, len(found)), make(expr.Array, len(found))
	for i, c := range found {
		entities[i], places[i] = expr.Entity{ID: c.entity}, c.at
	}
	f.found(places, entities)
}

// contenders are the candidates the registrations that are on give, each once, in the order they were registered; registers is
// false when the instance has no registration state at all.
func (f *pointFinder) contenders() (out []contender, registers bool) {
	places, _ := f.Inst.Comp.World.(PointWorld)
	taken := map[uint32]bool{}
	for _, s := range f.Inst.States() {
		candidates, is := s.H.(*pointCandidates)
		if !is {
			continue
		}
		registers = true
		if !s.Active {
			continue
		}
		for _, id := range candidates.entities() {
			if taken[id] {
				continue
			}
			taken[id] = true
			next := contender{entity: id}
			if places != nil {
				next.at, next.placed = places.PlaceOf(id)
			}
			out = append(out, next)
		}
	}
	return out, registers
}

// atPosition is the one candidate of a finder whose instance registers none: the point m_position names (a vector, or an entity's
// place), none when it names nothing. The snowball pile spawners of Snowball Deathmatch (0xCD5 n3, def 0x1733) search so, with
// m_radius unset; without a candidate the failure plug fired and no pile was ever made. HYPOTHESIS: the server's finder samples
// around m_position within m_radius, and with radius 0 or a radius it takes the centre; refuted by a retail pile that stands off
// its spawner. In a NavigationWorld the point is the walkable one nearest m_position, as a finder of the navigation's points finds
// (HYPOTHESIS: the nearest; refuted by a retail pile that stands on no walkable floor).
func (f *pointFinder) atPosition() []contender {
	at, ok := pointValue(f.Inst, f.EvalField("m_position", false))
	if !ok {
		return nil
	}
	if world, isNav := f.Inst.Comp.World.(NavigationWorld); isNav {
		if on, found := world.OnNavigation(at); found {
			at = on
		}
	}
	return []contender{{at: at, placed: true}}
}

// GroundWorld is a world that knows the floor a body stands on: the walkable ground at a point's x and z near its height; false for
// none there.
type GroundWorld interface {
	StandAt(at expr.Vec3) (expr.Vec3, bool)
}

// sampled are the candidates of a finder no registration gives any (Uprising's wave graph 0xD1C n7 registers none and asks for points
// within m_radius of m_position, inside the cone of m_coneWidthInDegrees about m_coneDirection): up to most points drawn on the ground of a GroundWorld,
// at a uniform angle in the cone and a uniform distance within the radius. HYPOTHESIS, the finder being the server's: the client only
// files the request and the native search is not in the client; refuted by retail units that come only at the radius's edge
// or on the map's navigation points. None without a radius, a place or a GroundWorld.
func (f *pointFinder) sampled(most int) []contender {
	ground, ok := f.Inst.Comp.World.(GroundWorld)
	radius := expr.Float(f.EvalField("m_radius", false))
	if !ok || radius <= 0 {
		return nil
	}
	centre, placed := f.place(f.EvalField("m_position", false))
	if !placed {
		return nil
	}
	heading, width := 0.0, 360.0
	if v, isVec := f.EvalField(stuname.M_coneDirection, false).(expr.Vec3); isVec && (v.X != 0 || v.Z != 0) {
		heading = math.Atan2(v.X, v.Z)
		if w := f.EvalField(stuname.M_coneWidthInDegrees, false); w != nil {
			width = math.Min(expr.Float(w), 360)
		}
	}
	rand := f.Inst.Context(nil).Rand()
	var out []contender
	for range most {
		angle := heading + rand.FloatRange(-0.5, 0.5)*width*math.Pi/180
		distance := radius * math.Sqrt(rand.FloatRange(0, 1))
		at := expr.Vec3{X: centre.X + distance*math.Sin(angle), Y: centre.Y, Z: centre.Z + distance*math.Cos(angle)}
		if stand, ok := ground.StandAt(at); ok {
			out = append(out, contender{at: stand, placed: true})
		}
	}
	return out
}

// place is where a field's value stands: a point, or the place of an entity.
func (f *pointFinder) place(v expr.Value) (expr.Vec3, bool) {
	switch x := v.(type) {
	case expr.Vec3:
		return x, true
	case expr.Entity:
		if world, ok := f.Inst.Comp.World.(PointWorld); ok {
			return world.PlaceOf(x.ID)
		}
	case expr.Array:
		if len(x) > 0 {
			return f.place(x[0])
		}
	}
	return expr.Vec3{}, false
}

// score runs the finder's scorers over the candidates. The distances, weights and fractions are the data's; what each class does
// with them is a HYPOTHESIS, given at its case with what refutes it. A scorer that measures passes over a candidate without a place.
// The scorers are the goals the plug leads to with its branches followed, as a search's are (goals: 0x0D1C n7's plug reaches its
// envelope n8 through the condition n92), and a distance envelope ranks as a search's does (scoreEnvelope).
func (f *pointFinder) score(found []contender) {
	for _, node := range f.goals() {
		weight := expr.Float(f.Inst.EvalFieldOf(node.Class, node.Fields, stuname.M_maxPreference, nil, false))
		switch node.Class {
		case ringClass:
			// A candidate whose nearest entity of m_enemies is nearer than m_nearEnemyRadius loses m_maxPreference, or with
			// m_rejectUnpreferred is out (meant to keep bodies apart: that ring's weight is 1, the others' are 10 to 40). Refuted by a
			// respawn inside a ring while a free point stood outside all of them, or by two players at one point nearer than the veto.
			distance := expr.Float(f.Inst.EvalFieldOf(node.Class, node.Fields, stuname.M_nearEnemyRadius, nil, false))
			veto := expr.Truthy(f.Inst.EvalFieldOf(node.Class, node.Fields, stuname.M_rejectUnpreferred, nil, false))
			places := f.placesOf(node.Fields[stuname.M_enemies])
			for i := range found {
				if d, ok := nearest(found[i], places); !ok || !(d < distance) {
					continue
				}
				if veto {
					found[i].vetoed = true
				} else {
					found[i].score -= weight
				}
			}
		case bandClass:
			// A candidate whose nearest entity of m_friends is between m_perFriendPreference and m_nearFriendRadius, in whichever order,
			// gains m_maxPreference. Refuted by a respawn outside each band, with friends alive, while a point inside one was there.
			low := expr.Float(f.Inst.EvalFieldOf(node.Class, node.Fields, stuname.M_perFriendPreference, nil, false))
			high := expr.Float(f.Inst.EvalFieldOf(node.Class, node.Fields, stuname.M_nearFriendRadius, nil, false))
			low, high = min(low, high), max(low, high)
			places := f.placesOf(node.Fields[stuname.M_friends])
			for i := range found {
				if d, ok := nearest(found[i], places); ok && d >= low && d <= high {
					found[i].score += weight
				}
			}
		case sightClass:
			// On a map with tactical volumes, the volumes' visibility of the data (tacticalvis.go). Else, with m_preferVisible unset the
			// candidate loses m_maxPreference when at least the fraction m_minimumVisibilityValue of the entities of m_visibilityToEntities
			// have a clear line to it; set, it gains it. Refuted by a respawn in plain view of an enemy while an unseen free point exists.
			places := f.placesOf(node.Fields[stuname.M_visibilityToEntities])
			read := func(name string) expr.Value { return f.Inst.EvalFieldOf(node.Class, node.Fields, name, nil, false) }
			if goal, ok := tacticalGoalOf(f.Inst.Comp.World, node, read, places); ok {
				f.scoreVolumes(found, goal)
				continue
			}
			world, traces := f.Inst.Comp.World.(SightWorld)
			if !traces || len(places) == 0 {
				continue
			}
			fraction := expr.Float(f.Inst.EvalFieldOf(node.Class, node.Fields, stuname.M_minimumVisibilityValue, nil, false))
			gain := expr.Truthy(f.Inst.EvalFieldOf(node.Class, node.Fields, stuname.M_preferVisible, nil, false))
			for i := range found {
				if !found[i].placed {
					continue
				}
				seen, all := 0, true
				for _, place := range places {
					clear, known := world.Clear(raised(place), raised(found[i].at))
					if !known {
						all = false
						break
					}
					if clear {
						seen++
					}
				}
				if !all || !(float64(seen)/float64(len(places)) >= fraction) {
					continue
				}
				if gain {
					found[i].score += weight
				} else {
					found[i].score -= weight
				}
			}
		case envelopeClass:
			f.scoreEnvelope(found, node)
		case flatClass:
			// The same weight to all changes no order. Its spread m_minPreference, 0 in the spawn managers, is left out.
			for i := range found {
				found[i].score += weight
			}
		case unreadClass:
		default:
			f.Inst.Comp.Warn().Once(finderClass+"/"+node.Class, "%s: the scorer %s has no model and scores nothing", finderClass, node.Class)
		}
	}
}

// placesOf are the places of the entities a list config var names, those of nested lists too: a player's entity and its body
// are one place. The list is read whole (EvaluateRef): the scorers have no client class, so the reading is the one the client's list
// consumers make (the tag collector and the message targets of walk every item through //
// ); the first item only would score against one enemy (Deathmatch's ring of every other player, 0xF63/0xF72).
func (f *pointFinder) placesOf(list any) []expr.Vec3 {
	world, ok := f.Inst.Comp.World.(PointWorld)
	if !ok {
		return nil
	}
	var out []expr.Vec3
	for _, entity := range expr.Entities(f.Inst.EvaluateRef(list, nil)) {
		if at, known := world.PlaceOf(entity); known && !slices.Contains(out, at) {
			out = append(out, at)
		}
	}
	return out
}

// nearest is how far the candidate is from the closest of the places, straight through space; false when it has no place itself
// or there are none.
func nearest(c contender, places []expr.Vec3) (float64, bool) {
	if !c.placed || len(places) == 0 {
		return 0, false
	}
	least := math.Inf(1)
	for _, p := range places {
		dx, dy, dz := p.X-c.at.X, p.Y-c.at.Y, p.Z-c.at.Z
		least = math.Min(least, math.Sqrt(dx*dx+dy*dy+dz*dz))
	}
	return least, true
}

// raised is a place on the ground at the height sight lines run.
func raised(at expr.Vec3) expr.Vec3 {
	at.Y += eyeHeight
	return at
}
