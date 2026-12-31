// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"slices"
	"sort"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// The AI point finder's own search (STUStatescriptStateAIPointFinder with a m_position and m_radius and no spawn locations
// registered): where the Archives' waves land (0xD1C n7, every unit a wave with a radius makes). The client files the request and takes
// the result (pointfinder.go), so what is here follows the data's field names and the map's walkable voxels.
//
// DATA: m_position, m_radius, m_coneDirection and m_coneWidthInDegrees bound the search; m_maxSearchCount (300) points are tried and
// m_findSampleCount (10) are wanted; m_secondsBetweenFailures spaces the tries after a failure, which fires m_onPointFindFailed (0xD1C widens the
// cone there and tries again); the plug m_pointFindingSubgraph leads, through its branches, to the path goals that score a point.
// CODE: the request's defaults and the client's point constraint "Sphere Dir", which a
// point the search draws must pass. INFERRED (pointfinder.go): the points are drawn at random from the walkable voxels a walk of
// m_radius from m_position reaches, every metre, at a body's radius off the set's edge; that the client's "Sphere Dir" holds the
// request's place, radius, direction and the cosine of its half cone (the request evaluator's copy into the constraint is not read).
// Not ported: the client's "Avoid Spawn Blockers": the
// server's worlds hold no such layer.

const (
	pathEnvelopeClass  = "STUStatescriptStatePathGoal_DistanceEnvelope"   // StatePathGoal_DistanceEnvelope
	pathRandomClass    = "STUStatescriptStatePathGoal_Random"             // StatePathGoal_Random
	pathTraveledClass  = "STUStatescriptStatePathGoal_DistanceTraveled"   // StatePathGoal_DistanceTraveled
	pathHintClass      = "STUStatescriptStatePathGoal_HintVolume"         // StatePathGoal_HintVolume
	pathTacticalClass  = "STUStatescriptStatePathGoal_TacticalVisibility" // StatePathGoal_TacticalVisibility
	pathLineOfSight    = "STUStatescriptStatePathGoal_LOS"                // StatePathGoal_LOS
	branchOnCondition  = "STUStatescriptCondition_Bool"
	fieldMinPreference = "m_minPreference"
	fieldMaxPreference = "m_maxPreference"
)

// stopPathingClass is STUStatescriptActionStopPathing: 0xD8D and 0xD8F end a walk with it.
const stopPathingClass = "STUStatescriptActionStopPathing"

// AIPathStopper is a world whose controller can end its pawn's current walk.
type AIPathStopper interface{ StopPathing() }

func actionStopPathing(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if world, ok := inst.Comp.World.(AIPathStopper); ok {
		world.StopPathing()
	}
	return inst.Follow(node, "m_outPlug", nil)
}

// WalkPoint is a walkable point the search may use and the metres of walk to it from the search's centre.
type WalkPoint struct {
	At     expr.Vec3
	Travel float64
}

// WalkWorld is a world that knows its walkable set: the points a walk of travel metres from a place reaches; ready false while it
// looks (a search runs off the tick).
type WalkWorld interface {
	WalkableAround(center expr.Vec3, travel float64) (points []WalkPoint, ready bool)
}

// HintWorld is a world that knows the tagged volumes of its map: whether a point is in one of a tag's; known false for a tag with none.
type HintWorld interface {
	InTaggedVolume(tag uint64, at expr.Vec3) (inside, known bool)
}

// The names under which a distance envelope's AI request carries what the role table does not (aiState.envelopeExtras).
const (
	EnvelopeFeather     = "feather"
	EnvelopeFeatherKind = "feather_kind"
	EnvelopeSkipValid   = "skip_valid"
	// EnvelopeFrequency is its m_overrideSampleFrequency; the radial names its m_optionalRadialSampling (STURadialSamplerParameters).
	EnvelopeFrequency    = "sample_frequency"
	EnvelopeRadialMax    = "radial_max"
	EnvelopeRadialArc    = "radial_arc"
	EnvelopeRadialRings  = "radial_rings"
	EnvelopeRadialCentre = "radial_centre"
)

// FeatherPreferenceType: the data holds its value, as the client's table at numbers the
// hashes the STU files write (0x80E48EA1 is 0, 0x37474F99 is 1, 0xEA0DDE1F is 2).
const (
	FeatherMid  = 0
	FeatherMin  = 1
	FeatherMax  = 2
	FeatherNone = 3
)

// FeatherKind is the value of a m_featherPreferenceType field as the data writes it.
func FeatherKind(field any) int { return int(data.Float(field)) }

// EnvelopePreference is what a distance earns inside an envelope: m_maxPreference where the feather type's name puts it, falling in a
// line to m_minPreference at the far edge; flat at m_maxPreference with no feather. RECONSTRUCTION: the line; its ends are named by the enum.
func EnvelopePreference(distance, low, high, minPref, maxPref float64, feather bool, kind int) float64 {
	if !feather || kind == FeatherNone || high <= low {
		return maxPref
	}
	t := max(0, min(1, (distance-low)/(high-low)))
	switch kind {
	case FeatherMin:
		t = 1 - t
	case FeatherMid:
		t = 1 - math.Abs(2*t-1)
	}
	return minPref + t*(maxPref-minPref)
}

// walks reports whether the world answers a search with its walkable set: a WalkWorld that does not say it has none (a mode's
// world whose host gave it no navigation: the mission then samples the ground, pointFinder.sampled). Two restorations of the
// missions find a wave's points, by the map's navigation and by the ground under a drawn point; the world says which (the
// join's record).
func (f *pointFinder) walks() bool {
	world, ok := f.Inst.Comp.World.(WalkWorld)
	if !ok {
		return false
	}
	if able, says := world.(interface{ Walks() bool }); says {
		return able.Walks()
	}
	return true
}

// searches reports whether this finder looks around its position instead of choosing among registered spawn locations.
func (f *pointFinder) searches() bool {
	return f.Field("m_radius") != nil && f.Field("m_position") != nil
}

// search is one try: it stays on until the walkable points are known, and the failures come from the plug as the client's do.
func (f *pointFinder) search() {
	if f.Inst.Comp.Now < f.nextTry {
		return
	}
	world, ok := f.Inst.Comp.World.(WalkWorld)
	if !ok {
		f.failed()
		return
	}
	center, ok := f.placeOfValue(f.EvalField("m_position", false))
	if !ok {
		f.failed()
		return
	}
	request := f.request()
	points, ready := world.WalkableAround(center, request.radius)
	if !ready {
		return
	}
	found := f.drawn(center, points, request.most, request)
	f.scoreSearched(found)
	found = slices.DeleteFunc(found, func(c contender) bool { return c.vetoed })
	if len(found) == 0 {
		f.failed()
		return
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	// The client copies the actual result count. Return up to the requested count when the walkable
	// search has fewer qualifying samples. DATA: 0xE05 n36 asks 0xD1C for one Bastion in 5 m, and 0xD1C n7 asks for ten
	// points but consumes only element 0. Requiring ten regions rejected every retry at that yard marker.
	places := make(expr.Array, min(request.least, len(found)))
	for i := range places {
		places[i] = found[i].at
	}
	f.searching = false
	f.found(places, nil)
}

// failed tells the graph (code 1) and waits the request's seconds between failures before the next try.
func (f *pointFinder) failed() {
	f.nextTry = f.Inst.Comp.Now + int(f.request().wait*1000)
	f.failure()
}

// placeOfValue is the place a config var names: a point, or where an entity stands.
func (f *pointFinder) placeOfValue(value expr.Value) (expr.Vec3, bool) {
	switch v := value.(type) {
	case expr.Vec3:
		return v, true
	case expr.Entity:
		if world, ok := f.Inst.Comp.World.(PointWorld); ok {
			return world.PlaceOf(v.ID)
		}
	}
	return expr.Vec3{}, false
}

// drawn are up to most of the points "Sphere Dir" keeps, at random.
func (f *pointFinder) drawn(center expr.Vec3, points []WalkPoint, most int, request pointRequest) []contender {
	direction, _ := f.EvalField("m_coneDirection", false).(expr.Vec3)
	keep := newSphereDir(center, request.radius, direction, request.halfCone)
	inCone := make([]WalkPoint, 0, len(points))
	for _, p := range points {
		if keep.passes(p.At) {
			inCone = append(inCone, p)
		}
	}
	random := f.Inst.Context(nil).Rand()
	spacing := SampleSpacing(f.frequency())
	taken := map[[3]int]bool{}
	found := make([]contender, 0, min(most, len(inCone)))
	for i := 0; i < len(inCone) && len(found) < most; i++ {
		j := random.IntRange(i, len(inCone)-1)
		inCone[i], inCone[j] = inCone[j], inCone[i]
		at := inCone[i].At
		sample := [3]int{int(math.Floor(at.X / spacing)), int(math.Floor(at.Y / spacing)), int(math.Floor(at.Z / spacing))}
		if taken[sample] { // one point of each sample, wherever in it: two units of a wave do not land on one spot
			continue
		}
		taken[sample] = true
		found = append(found, contender{at: at, placed: true, travel: inCone[i].Travel})
	}
	return found
}

// goals are the path goals the plug leads to now, its branches followed, the ones that trace lines last: those are read only by the
// points the others did not reject.
func (f *pointFinder) goals() []*graph.Node {
	plug, ok := f.Field(scorersPlug).(data.Object)
	if !ok {
		return nil
	}
	var out []*graph.Node
	var walk func(links []graph.Link)
	walk = func(links []graph.Link) {
		for _, link := range links {
			node := f.Inst.Graph.Node(link.Pos)
			if node == nil {
				continue
			}
			if node.Class != branchOnCondition {
				out = append(out, node)
				continue
			}
			if expr.Truthy(f.Inst.EvalFieldOf(node.Class, node.Fields, "m_condition", nil, false)) {
				walk(node.Links("m_truePlug"))
			} else {
				walk(node.Links("m_falsePlug"))
			}
		}
	}
	walk(graph.LinksOf(plug))
	traces := func(n *graph.Node) bool { return n.Class == pathTacticalClass || n.Class == pathLineOfSight }
	sort.SliceStable(out, func(i, j int) bool { return !traces(out[i]) && traces(out[j]) })
	return out
}

func (f *pointFinder) scoreSearched(found []contender) {
	for _, node := range f.goals() {
		read := func(name string) expr.Value { return f.Inst.EvalFieldOf(node.Class, node.Fields, name, nil, false) }
		number := func(name string) float64 { return expr.Float(read(name)) }
		flag := func(name string) bool { return expr.Truthy(read(name)) }
		switch node.Class {
		case pathEnvelopeClass:
			f.scoreEnvelope(found, node)
		case pathRandomClass:
			random := f.Inst.Context(nil).Rand()
			low, high := number(fieldMinPreference), number(fieldMaxPreference)
			for i := range found {
				found[i].score += random.FloatRange(low, high)
			}
		case pathTraveledClass:
			beyond, within := number("m_distBeyondForNoPreference"), number("m_distWithinForMaxPreference")
			for i := range found {
				if found[i].travel >= beyond {
					found[i].vetoed = found[i].vetoed || flag("m_rejectIfNoPreference")
					found[i].score += number(fieldMinPreference)
					continue
				}
				t := 1.0
				if beyond > within {
					t = max(0, min(1, (beyond-found[i].travel)/(beyond-within)))
				}
				found[i].score += number(fieldMinPreference) + t*(number(fieldMaxPreference)-number(fieldMinPreference))
			}
		case pathHintClass:
			f.scoreHint(found, node, read, number, flag)
		case pathTacticalClass:
			f.scoreTactical(found, node, read, number, flag)
		case pathLineOfSight:
			f.scoreLineOfSight(found, node, read, number, flag)
		default:
			f.Inst.Comp.Warn().Once("pointsearch-"+node.Class, "a point search's goal %s has no model: it scores nothing", node.Class)
		}
	}
}

// scoreEnvelope is a distance envelope's reading, the one both the search and the registered candidates take: from
// m_envelopeCenterWS, a placed candidate outside m_envelopeMin..m_envelopeMax is removed with m_rejectOutsideEnvelope set, and
// every other earns EnvelopePreference (m_featherPreference, m_featherPreferenceType, m_minPreference, m_maxPreference). 0xD1C n8:
// the units come 15-45 m from where the wave is asked. The curve is a RECONSTRUCTION (EnvelopePreference); refuted by a retail
// unit made outside the envelope of its wave.
func (f *pointFinder) scoreEnvelope(found []contender, node *graph.Node) {
	read := func(name string) expr.Value { return f.Inst.EvalFieldOf(node.Class, node.Fields, name, nil, false) }
	number := func(name string) float64 { return expr.Float(read(name)) }
	center, ok := f.place(read("m_envelopeCenterWS"))
	if !ok {
		return
	}
	low, high := number("m_envelopeMin"), number("m_envelopeMax")
	reject, feather := expr.Truthy(read("m_rejectOutsideEnvelope")), expr.Truthy(read("m_featherPreference"))
	kind := FeatherKind(node.Fields["m_featherPreferenceType"])
	for i := range found {
		if !found[i].placed {
			continue
		}
		d := distance(found[i].at, center)
		if reject && (d < low || d > high) {
			found[i].vetoed = true
			continue
		}
		found[i].score += EnvelopePreference(d, low, high, number(fieldMinPreference), number(fieldMaxPreference), feather, kind)
	}
}

type (
	readField   = func(string) expr.Value
	readNumber  = func(string) float64
	readBoolean = func(string) bool
)

// scoreHint keeps a point to a tagged hint volume: m_rejectOutside refuses the points outside the volumes of m_hintVolumeTargetTag and
// a point inside earns m_maxPreference. The two m_penetration fields are 0 in Uprising and are not read.
func (f *pointFinder) scoreHint(found []contender, node *graph.Node, read readField, number readNumber, flag readBoolean) {
	world, ok := f.Inst.Comp.World.(HintWorld)
	tag := tagOf(read("m_hintVolumeTargetTag"))
	if !ok || tag == 0 {
		return
	}
	for i := range found {
		inside, known := world.InTaggedVolume(tag, found[i].at)
		if !known {
			f.Inst.Comp.Warn().Once("pointsearch-hint", "a point search names a hint volume the map has none of: tag %016X", tag)
			return
		}
		switch {
		case inside:
			found[i].score += number(fieldMaxPreference)
		case flag("m_rejectOutside"):
			found[i].vetoed = true
		default:
			found[i].score += number(fieldMinPreference)
		}
	}
}

// scoreTactical is the visibility of a point to m_visibilityToEntities: seen by more than the share m_minimumVisibilityValue it earns
// m_minPreference, else m_maxPreference; m_preferVisible swaps the two. RECONSTRUCTION of the arithmetic, from the 2019 recording and the
// data's launches: the waves that appear in the open are the ones 0xD1C runs with #10297 and a reveal (#9647, the purple column), which
// skip this goal; a unit without one comes from out of sight. m_preferenceAdjustPerVolumeOrEntity is not read.
//
// On a map with tactical volumes the goal is read by them instead (tacticalvis.go): the volumes' visibility of the data, not traces.
func (f *pointFinder) scoreTactical(found []contender, node *graph.Node, read readField, number readNumber, flag readBoolean) {
	places := f.placesOf(node.Fields["m_visibilityToEntities"])
	if goal, ok := tacticalGoalOf(f.Inst.Comp.World, node, read, places); ok {
		f.scoreVolumes(found, goal)
		return
	}
	world, traces := f.Inst.Comp.World.(SightWorld)
	if !traces || len(places) == 0 {
		return
	}
	low, high, share := number(fieldMinPreference), number(fieldMaxPreference), number("m_minimumVisibilityValue")
	preferVisible, reject := flag("m_preferVisible"), flag("m_rejectUnpreferred")
	for i := range found {
		if found[i].vetoed {
			continue
		}
		seen := 0
		for _, from := range places {
			if clear, known := world.Clear(raised(from), raised(found[i].at)); clear && known {
				seen++
			}
		}
		visible := float64(seen)/float64(len(places)) > share
		preference := high
		if visible != preferVisible {
			preference = low
		}
		if reject && preference <= low {
			found[i].vetoed = true
			continue
		}
		found[i].score += preference
	}
}

// scoreVolumes adds a visibility goal's preference by the tactical volumes to the candidates it does not refuse.
func (f *pointFinder) scoreVolumes(found []contender, goal tacticalGoal) {
	for i := range found {
		if found[i].vetoed || !found[i].placed {
			continue
		}
		preference, refused := goal.score(found[i].at)
		if refused {
			found[i].vetoed = true
			continue
		}
		found[i].score += preference
	}
}

// scoreLineOfSight earns m_maxPreference for a clear line to m_lineOfSightPoint within m_maxDistance; m_rejectFailure refuses a
// point without one (driver.SightGoal). In a search that also keeps out of sight (a m_visibilityToEntities goal) it does not count a point
// that goal will mark as seen: 0xD1C's four of these would otherwise outweigh it and land a unit in front of the player.
func (f *pointFinder) scoreLineOfSight(found []contender, node *graph.Node, read readField, number readNumber, flag readBoolean) {
	if f.keepsOutOfSight() {
		return
	}
	world, traces := f.Inst.Comp.World.(SightWorld)
	target, ok := f.placeOfValue(read("m_lineOfSightPoint"))
	if !traces || !ok {
		return
	}
	most := number("m_maxDistance")
	refuse := flag("m_rejectFailure")
	for i := range found {
		if found[i].vetoed {
			continue
		}
		clear := false
		if most <= 0 || distance(found[i].at, target) <= most {
			clear, _ = world.Clear(raised(found[i].at), target)
		}
		switch {
		case clear:
			found[i].score += number(fieldMaxPreference)
		case refuse:
			found[i].vetoed = true
		default:
			found[i].score += number(fieldMinPreference)
		}
	}
}

// keepsOutOfSight reports whether a goal that is on prefers points the players do not see.
func (f *pointFinder) keepsOutOfSight() bool {
	for _, node := range f.goals() {
		if node.Class == pathTacticalClass && !expr.Truthy(f.Inst.EvalFieldOf(node.Class, node.Fields, "m_preferVisible", nil, false)) {
			return true
		}
	}
	return false
}

// SampleRegion is STUAISampleFrequency::REGION, what a search without an override samples at.
const SampleRegion = 4

// SampleSpacing is the metres between the samples a STUAISampleFrequency asks for, by the levels of the walkable set: a node is a
// 1 m brick, a region a 4 m block, the root a 16 m cell, odd every other. RECONSTRUCTION of which level is which: 0xD1C asks NODE
// within 4 m and REGION for a 35-70 m ring, which at this size is m_maxSearchCount's few hundred points.
func SampleSpacing(frequency int) float64 {
	switch frequency {
	case 7:
		return 1
	case 5, 6:
		return 2
	case 2, 3:
		return 8
	case 1:
		return 16
	}
	return 4
}

// frequency is the densest m_overrideSampleFrequency of the goals that are on; SampleRegion for none.
func (f *pointFinder) frequency() int {
	best := 0
	for _, node := range f.goals() {
		if node.Fields["m_overrideSampleFrequency"] != nil {
			best = max(best, expr.Int(f.Inst.EvalFieldOf(node.Class, node.Fields, "m_overrideSampleFrequency", nil, false)))
		}
	}
	if best == 0 {
		return SampleRegion
	}
	return best
}

// tagOf is the tag a config var holds.
func tagOf(value expr.Value) uint64 {
	if asset, ok := value.(expr.Asset); ok {
		return asset.GUID
	}
	return 0
}

// sphereDir is the client's point constraint "Sphere Dir" for a point: refused
// outside the cube of half-size radius round the centre; with a direction and a cosine above -1, refused when
// the direction from the centre makes a cosine with it below the cone's. The client tests a candidate's bounds, the point of their
// sphere nearest the cone's axis; a point's bounds are the point. INFERRED: the direction is normalized (the test projects onto the axis
// as onto a unit vector) and the cosine is the cosine of the request's half cone.
type sphereDir struct {
	centre, direction [3]float32
	radius, cosine    float32
}

// sphereTiny is the float: a squared length under it is no length.
const sphereTiny = float32(1.1754944e-36)

func newSphereDir(centre expr.Vec3, radius float64, direction expr.Vec3, halfCone float64) sphereDir {
	s := sphereDir{centre: [3]float32{float32(centre.X), float32(centre.Y), float32(centre.Z)}, radius: float32(radius), cosine: -1}
	d := [3]float32{float32(direction.X), float32(direction.Y), float32(direction.Z)}
	if l := float32(math.Sqrt(float64(d[0]*d[0] + d[1]*d[1] + d[2]*d[2]))); l > 0 {
		s.direction = [3]float32{d[0] / l, d[1] / l, d[2] / l}
		s.cosine = float32(math.Cos(halfCone))
	}
	return s
}

func (s sphereDir) passes(at expr.Vec3) bool {
	p := [3]float32{float32(at.X), float32(at.Y), float32(at.Z)}
	for i := range p {
		if p[i] < s.centre[i]-s.radius || p[i] > s.radius+s.centre[i] {
			return false
		}
	}
	d := s.direction
	if d[0]*d[0]+d[1]*d[1]+d[2]*d[2] < sphereTiny || s.cosine <= -1 {
		return true
	}
	w := [3]float32{p[0] - s.centre[0], p[1] - s.centre[1], p[2] - s.centre[2]}
	t := w[0]*d[0] + w[1]*d[1] + w[2]*d[2] // a point on the axis's line passes, either side of the centre
	if a := [3]float32{t*d[0] - w[0], t*d[1] - w[1], t*d[2] - w[2]}; a[0]*a[0]+a[1]*a[1]+a[2]*a[2] < sphereTiny {
		return true
	}
	l := w[0]*w[0] + w[1]*w[1] + w[2]*w[2]
	if l < sphereTiny {
		return true
	}
	n := float32(math.Sqrt(float64(l)))
	return d[0]*w[0]/n+d[1]*w[1]/n+d[2]*w[2]/n >= s.cosine
}
