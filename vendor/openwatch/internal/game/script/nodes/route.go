// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// The states of a payload: the search of the bodies around it (TrackTargets) and the walk along its route (STUStatescriptStateParametricMoveTo).

func registerRoute(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &pathFollow{Base: runtime.Base{State: s}} }, "STUStatescriptStateParametricMoveTo")
	r.Handler(resetRoute, "STUStatescriptActionRestartParametricMovers")
}

// chooseTargets gives a TrackTargets state its search: a world that knows the bodies of its match as pawns (a map object's)
// is searched by pawnTargets, any other world by the target search of the base (trackTargets, presentation.go).
func chooseTargets(s *runtime.State) runtime.Hooks {
	if _, ok := s.Inst.Comp.World.(runtime.PawnFinder); ok {
		return &pawnTargets{Base: runtime.Base{State: s}}
	}
	return &trackTargets{Base: runtime.Base{State: s}}
}

// heroKind is the kinds value (m_acceptBitmask) of a filter that takes heroes only, as the base's search reads it (query.Passes'
// old reading, from before the filter words were read). The scans of a spawn room have it, and so find no map object.
const heroKind = 1

// playerKind is the kind bit of a player's entity (bit 18 of the player's filter word 0x40001, match.playerFilter), which no map
// object's word carries: a filter whose kinds name it takes players, and finds no map object. Capture the Flag's flag (0xCDE n6,
// n18: kinds 0x40000) looked for its touchers among the map's objects too and found the other flag, whose pickup aura then took
// it (0xCF2 n1's broadcast 0x6C3 with the other flag as the toucher).
const playerKind = 0x40000

// TeamWorld is a world that knows the team of an entity (a map object's: the team index its graph gave it); false for none.
type TeamWorld interface {
	TeamOf(entity uint32) (int, bool)
}

// RotationWorld is a world that knows how a placed entity is turned (a quaternion x y z w): a search's m_posOffset turns with it.
type RotationWorld interface {
	RotationOf(entity uint32) ([4]float64, bool)
}

// reach is how far above the feet a body is measured from (its middle).
const reach = 1.0

// pawnDistance is how far a candidate is from a search's centre. A body whose capsule the world knows (Pawn.Height) is measured as
// the base search measures it (query.Search, the client's capsule test 0xDC8720): from the centre to the nearest point of its
// segment (feet plus the radius to the top less the radius), less the radius, never below 0. Horizon's airlock doors 1BD4 (0xFCB
// n9: radius 1 round the door, the body inside the volume 0x800001BA) were never opened by a body in the doorway: its middle, 1 m
// over the feet, was 1.02 m from the door's origin. Any other candidate (a map object, a body of no known shape) is a point
// reach over its feet, as before.
func pawnDistance(p runtime.Pawn, origin expr.Vec3) float64 {
	if p.Height <= 0 {
		dx, dy, dz := p.Position.X-origin.X, p.Position.Y+reach-origin.Y, p.Position.Z-origin.Z
		return math.Sqrt(dx*dx + dy*dy + dz*dz)
	}
	low, high := p.Position.Y+p.Radius, p.Position.Y+max(p.Radius, p.Height-p.Radius)
	y := min(max(origin.Y, low), high)
	dx, dy, dz := p.Position.X-origin.X, y-origin.Y, p.Position.Z-origin.Z
	return max(0, math.Sqrt(dx*dx+dy*dy+dz*dz)-p.Radius)
}

// pawnTargets is the search for bodies: while it is on, the variable m_out_Targets holds the bodies of the world within m_radius of
// m_lineOfSightOverrideStartPos (the owner when it names none) that pass m_filter, nearest first, and, unless the filter's kinds take heroes only,
// the objects of the map (runtime.MapEntityFinder: a control point finds its ring by the tag 0x302). The
// list stays when it ends (OnEnd). m_filter's m_requiresBitmask is the filter flags a body
// must carry one of (a player carries 0x800000 shifted left by its team) and m_rejectBitmask the flags it must not. The 360 degree
// cone and the sight test are not done: everyone in the sphere counts. m_condition is evaluated for each body as the candidate
// (runtime.CandidateParam) and a false one drops it, as query.Passes does; nothing else tells the two scans of a spawn room apart
// (team and volume). In a world that knows no bodies the search finds nothing, as it
// always did. The centre is m_posEntity's place (the owner's when it names none) moved by m_posOffset, turned by that entity's
// yaw as the base search turns it (query.originOf). A member that is no longer found stays the state's m_delayBeforeRemoval
// seconds and at most m_maxNumberOfTargets are kept, as the base search keeps them (trackTargets.merge): the spawn room's hoop
// 0xC24 counts a ball that passed its upper sensor (n1, +0.35 m, kept 0.2 s) and then its lower one (n31, -0.35 m).
type pawnTargets struct {
	runtime.Base
	found expr.Array
	set   bool
	lost  map[uint32]int // when (ms) each member was first no longer found
	hits  []pawnHit      // refresh's list, kept for the next: nobody else holds it
	// candidate is passes' parameters: new ones for each body of each search were 5 KB a tick of a fight (MEASURED 2026-12-28)
	candidate *runtime.Params
	// outNode's m_out_Targets as Lvalue reads it, once per node (the graph data does not change)
	outNode *graph.Node
	out     expr.VarRef
	outOK   bool
}

// outTargets is Lvalue of the node's m_out_Targets.
func (t *pawnTargets) outTargets() (expr.VarRef, bool) {
	if t.outNode != t.Node {
		t.outNode = t.Node
		t.out, t.outOK = expr.Lvalue(t.Field("m_out_Targets"))
	}
	return t.out, t.outOK
}

// pawnHit is a body a search found and how far it is.
type pawnHit struct {
	entity   uint32
	distance float64
}

func (t *pawnTargets) OnBegin() {
	t.set, t.lost = false, nil
	if _, ok := t.Inst.Comp.World.(runtime.PawnFinder); ok {
		t.Ticks()
		t.refresh()
	}
}

func (t *pawnTargets) Tick() {
	if _, ok := t.Inst.Comp.World.(runtime.PawnFinder); ok {
		t.refresh()
	}
}

// OnEnd leaves the variable its list: the client's class (begin 0xc93570) has no end that clears it, and the C++ server kept it too
// (map_entities.cpp, live session 15, capture_rings). 0xE8E pos 7 ends by its transition into pos 5, which sends the ring its
// message and reads the list for it; an emptied list lost that message.
func (t *pawnTargets) OnEnd(finished bool) { t.set = false }

func (t *pawnTargets) refresh() {
	target, ok := t.outTargets()
	if !ok {
		return
	}
	finder := t.Inst.Comp.World.(runtime.PawnFinder)
	origin, owned := t.EvalField("m_lineOfSightOverrideStartPos", false).(expr.Vec3)
	if !owned {
		origin = t.centre()
	}
	radius := expr.Float(t.EvalField("m_radius", false))
	var anyTag, allTag, noTag []uint64 // the tags a filter wants of a body
	var mask, excluded uint32
	heroesOnly := false     // the filter's kinds take heroes or players only: no map object is a candidate
	var relations [6]uint64 // the filter's masks with only its relation masks set (the kinds are the pawns' flags above)
	asker, askerKnown := uint64(0), false
	var riders map[uint32]bool // the bodies a rider filter leaves out
	prune := false             // the search keeps its own list: it only drops the bodies that are no longer riders
	rider := false
	var condition any   // the filter's m_condition
	var masks [6]uint64 // the filter's masks, where masksRead (runtime.FilterMasks)
	masksRead := false
	if filter, isFilter := t.Field("m_filter").(data.Object); isFilter {
		mask, excluded = uint32(data.Int(filter["m_requiresBitmask"])), uint32(data.Int(filter["m_rejectBitmask"]))
		kinds := data.Int(filter["m_acceptBitmask"])
		heroesOnly = kinds == heroKind || (kinds != runtime.AnyKind && kinds&playerKind != 0)
		if masks, masksRead = runtime.FilterMasks(filter); masksRead && masks[3]|masks[4]|masks[5] != 0 {
			// the relations the filter names (an enemy of the owner: a flag is touched by the other team) are tested against the
			// owner's team, where the world knows it; after LeSqueed's vm-casc-parser commit ecebf592 (nodes/route.go)
			if teams, ok := t.Inst.Comp.World.(TeamWorld); ok {
				if team, known := teams.TeamOf(t.Inst.Comp.Entity); known && team >= 0 && team < 4 {
					relations = [6]uint64{runtime.AnyKind, 0, 0, masks[3], masks[4], masks[5]}
					asker, askerKnown = uint64(0x800000)<<uint(team), true
				}
			}
		}
		condition = filter["m_condition"]
		anyTag, allTag, noTag = expr.Tags(t.Evaluate(filter["m_acceptTargetTags"], false)), expr.Tags(t.Evaluate(filter["m_requireTargetTags"], false)), expr.Tags(t.Evaluate(filter["m_rejectTargetTags"], false))
		var list any
		if list, rider = riderFilter(filter); rider {
			mask, excluded = 0, 0
			condition = nil // what it asks is the rider test below
			// a list that is the search's own output (the phase-0 search keeps the riders already on board) leaves nobody out
			if list != nil {
				listed, _ := expr.Lvalue(list)
				own, has := t.outTargets()
				riders = map[uint32]bool{}
				if items, isArray := t.EvaluateRef(list, false).(expr.Array); isArray {
					for _, item := range items {
						riders[expr.ToEntity(item)] = true
					}
				}
				// HYPOTHESIS: the phase-0 search writes the list it is told to leave out (the riders already on board), so what it
				// does with it is keep the ones still riding; taking in new riders would leave them out of the first search's list
				prune = has && listed == own
			}
		}
	}
	hits := t.hits[:0]
	candidates := [2][]runtime.Pawn{finder.Pawns()} // the bodies, then the map's objects: walked in turn, not copied into one list
	if objects, ok := t.Inst.Comp.World.(runtime.MapEntityFinder); ok && !heroesOnly {
		candidates[1] = objects.MapEntities()
	}
	filter, _ := t.Field("m_filter").(data.Object)
	tester, testing := t.Inst.Comp.World.(runtime.MaskTester)
	// a world that takes the filter's masks read (runtime.MaskReader) is given them once for the whole search
	reader, reading := t.Inst.Comp.World.(runtime.MaskReader)
	reading = reading && masksRead
	// masksPass is the client's filter test of a candidate for the owner (0xd0da20: the gate, the kinds on its word and
	// Entity_IsHostile), the world's where it settles it (p110_word3); else the reading of the flags and the owner's team from
	// before. A rider search tests no masks.
	masksPass := func(p runtime.Pawn) bool {
		if testing && filter != nil && !rider {
			var pass, settled bool
			if reading {
				pass, settled = reader.PassesReadMasksOf(filter, masks, t.Inst.Comp.Entity, p.Entity)
			} else {
				pass, settled = tester.PassesMasksOf(filter, t.Inst.Comp.Entity, p.Entity)
			}
			if settled {
				return pass
			}
		}
		if (mask != 0 && p.Flags&mask == 0) || p.Flags&excluded != 0 {
			return false
		}
		if askerKnown {
			if pass, settled := runtime.PassesMasks(relations, uint64(p.Flags), asker, p.Entity == t.Inst.Comp.Entity); settled && !pass {
				return false
			}
		}
		return true
	}
	for _, list := range candidates {
		for _, p := range list {
			d := pawnDistance(p, origin)
			if d > radius { // asked first: the masks read both entities' facts, and most bodies of the map are out of reach
				continue
			}
			if !hasTags(p.Tags, anyTag, allTag, noTag) || !masksPass(p) {
				continue
			}
			if rider && (p.Parent == 0 || p.Parent != t.Inst.Comp.Entity || (prune != riders[p.Entity])) {
				continue // not on the owner; or on board already (the other search), or not (the pruning one)
			}
			if condition != nil && !t.passes(condition, p.Entity) {
				continue
			}
			hits = append(hits, pawnHit{p.Entity, d})
		}
	}
	slices.SortStableFunc(hits, func(a, b pawnHit) int {
		switch {
		case a.distance < b.distance:
			return -1
		case a.distance > b.distance:
			return 1
		}
		return int(a.entity) - int(b.entity)
	})
	hits = t.linger(hits)
	if cfg := t.Field("m_maxNumberOfTargets"); cfg != nil {
		hits = hits[:min(max(expr.Int(t.Evaluate(cfg, false)), 0), len(hits))]
	}
	t.hits = hits
	// expr.Equal of the list and the last, both of entities alone: the same entities in the same order; no list is made for it
	if t.set && slices.EqualFunc(t.found, hits, func(v expr.Value, h pawnHit) bool { return v == expr.Entity{ID: h.entity} }) {
		return
	}
	found := make(expr.Array, len(hits))
	for i, h := range hits {
		found[i] = expr.Entity{ID: h.entity}
	}
	t.found, t.set = found, true
	t.Inst.Write(target, true, found)
}

// centre is m_posEntity's place (the owner's) moved by m_posOffset turned by its yaw.
func (t *pawnTargets) centre() expr.Vec3 {
	w := t.Inst.Comp.World
	around := t.Inst.Comp.Entity
	if v := t.EvalField("m_posEntity", false); v != nil {
		if e := expr.ToEntity(v); e != 0 {
			around = e
		}
	}
	at := w.Position(around)
	offset, ok := t.EvalField("m_posOffset", false).(expr.Vec3)
	if !ok {
		return at
	}
	if r, turns := w.(RotationWorld); turns {
		if q, placed := r.RotationOf(around); placed {
			yaw := math.Atan2(2*(q[0]*q[2]+q[3]*q[1]), 1-2*(q[0]*q[0]+q[1]*q[1]))
			s, c := math.Sincos(yaw)
			offset.X, offset.Z = offset.X*c+offset.Z*s, offset.Z*c-offset.X*s
		}
	}
	return expr.Vec3{X: at.X + offset.X, Y: at.Y + offset.Y, Z: at.Z + offset.Z}
}

// linger keeps after hits the members of the last list that the scan no longer found, for m_delayBeforeRemoval seconds from the
// first scan that missed them.
func (t *pawnTargets) linger(hits []pawnHit) []pawnHit {
	cfg := t.Field(trackLinger)
	if cfg == nil {
		return hits
	}
	linger := int(math.Round(expr.Float(t.Evaluate(cfg, false)) * 1000))
	now := t.Now()
	for _, v := range t.found {
		id := expr.ToEntity(v)
		if slices.ContainsFunc(hits, func(h pawnHit) bool { return h.entity == id }) {
			delete(t.lost, id)
			continue
		}
		if t.lost == nil {
			t.lost = map[uint32]int{}
		}
		since, known := t.lost[id]
		if !known {
			since, t.lost[id] = now, now
		}
		if now-since <= linger {
			hits = append(hits, pawnHit{entity: id, distance: math.Inf(1)})
		} else {
			delete(t.lost, id)
		}
	}
	return hits
}

func (t *pawnTargets) Payload() runtime.Payload { return runtime.Payload{"targets": []any{}} }

// pathFollow is STUStatescriptStateParametricMoveTo, the payload's movement: while it is on, the entity goes along its route at the speed m_speed gives
// (in the route's units a second), never past the route's end nor behind the distance the graph last put in m_out_CurrentDistance (where the
// round placed the entity: RouteWorld.RoundStart). It reads the progress from m_out_ProgressToFinalDestination when it begins (a fraction of the route's
// length: the three movement states hand the cart over through it) and writes it back as it moves; m_out_IsMoving (when the node has
// one) is whether it is moving; passing an event waypoint it writes the waypoint's entity to m_out_DestinationReached and follows m_onReachedDestination; at
// the end it finishes and follows m_onFinishedPlug. Two more outputs feed the cart's escort bar (its presenter, 0x1225 state 119, binds
// them; payload.md 23 of the C++ server's documents, live-settled there in session 13): m_out_CurrentDistance (0x1DF) is written with the
// distance along the route whenever it changes, and m_out_CheckpointList (0x1D9E) with the route's phase ends as fractions of its length,
// a mark for each checkpoint, at every begin.
type pathFollow struct {
	runtime.Base
	distance float32
	last     int
	next     int // the first event waypoint ahead
	moving   bool
	finished bool
}

func (f *pathFollow) route() (runtime.RouteWorld, bool) {
	w, ok := f.Inst.Comp.World.(runtime.RouteWorld)
	return w, ok
}

// floor is the distance the state never rolls back past: what the graph last wrote to m_out_CurrentDistance, or the farthest event waypoint
// passed since then where the world keeps it (runtime.RouteEventFloor: user-approved retail behaviour, not file-derived). The
// variable is also the state's output (writeDistance), so a value the state wrote itself is not the graph's and leaves the floor
// where it was.
func (f *pathFollow) floor(world runtime.RouteWorld) float32 {
	var start float32
	if _, has := expr.Lvalue(f.Field("m_out_CurrentDistance")); !has {
		start = float32(expr.Float(f.EvalField("m_out_CurrentDistance", false)))
	} else {
		start = world.RoundStart(float32(expr.Float(f.EvalField("m_out_CurrentDistance", false))))
	}
	if events, ok := world.(runtime.RouteEventFloor); ok {
		if floor, passed := events.EventFloor(); passed {
			start = max(start, floor)
		}
	}
	return start
}

// passed tells the world (runtime.RouteEventFloor) the state passed the event waypoint at distance.
func passed(world runtime.RouteWorld, distance float32) {
	if events, ok := world.(runtime.RouteEventFloor); ok {
		events.PassedEvent(distance)
	}
}

// writeDistance puts the distance in m_out_CurrentDistance (the marker of the escort bar) and tells the world what it wrote, so that
// floor does not take it for a value of the graph's.
func (f *pathFollow) writeDistance(world runtime.RouteWorld, distance float32) {
	if target, has := expr.Lvalue(f.Field("m_out_CurrentDistance")); has {
		world.WroteDistance(distance) // before the write, which can run what reads the floor
		f.Inst.Write(target, true, float64(distance))
	}
}

// writeMarks puts the route's phase ends, as fractions of its length, in m_out_CheckpointList (the marks of the escort bar).
func (f *pathFollow) writeMarks(world runtime.RouteWorld, length float32) {
	target, has := expr.Lvalue(f.Field("m_out_CheckpointList"))
	if !has || length <= 0 {
		return
	}
	ends := world.PhaseEnds()
	marks := make(expr.Array, len(ends))
	for i, end := range ends {
		marks[i] = float64(min(max(end/length, 0), 1))
	}
	f.Inst.Write(target, true, marks)
}

func (f *pathFollow) OnEnter() {
	world, ok := f.route()
	if !ok {
		return
	}
	length := world.RouteLength()
	if f.restart(world) {
		return
	}
	if f.Field("m_out_ProgressToFinalDestination") == nil { // a state with no progress variable (the contested one) stands where the entity is
		f.distance = world.Distance()
	} else {
		f.distance = max(float32(expr.Float(f.EvalField("m_out_ProgressToFinalDestination", false)))*length, f.floor(world))
		f.distance = min(f.distance, length)
	}
	f.setNextEvent(world)
	f.moving, f.finished = false, f.distance >= length && length > 0
	if f.Field("m_out_ProgressToFinalDestination") != nil {
		world.Advance(f.distance)
	}
	f.writeMarks(world, length)
	f.writeDistance(world, f.distance)
	f.last = f.Now()
	f.Ticks()
}

// restart starts the walk again from the route's start when the route was reset (STUStatescriptActionRestartParametricMovers ran) since the state last looked: the
// state may be on already (the lift's stays on between its rides), so the reset is taken on every tick too.
func (f *pathFollow) restart(world runtime.RouteWorld) bool {
	resetter, ok := world.(runtime.RouteResetter)
	if !ok || !resetter.TakeReset() {
		return false
	}
	f.distance = 0 // whatever the progress variable still says
	if restarter, ok := world.(runtime.RouteRestarter); ok {
		f.distance = min(max(restarter.ResetDistance(), 0), world.RouteLength())
	}
	if target, has := expr.Lvalue(f.Field("m_out_ProgressToFinalDestination")); has {
		progress := float64(0)
		if length := world.RouteLength(); length > 0 {
			progress = float64(f.distance / length)
		}
		f.Inst.Write(target, true, progress)
	}
	f.setNextEvent(world)
	f.moving, f.finished = false, false
	world.Advance(f.distance)
	f.writeDistance(world, f.distance)
	f.last = f.Now()
	f.Ticks()
	return true
}

// setNextEvent leaves a waypoint at zero pending until the first forward step of the route.
func (f *pathFollow) setNextEvent(world runtime.RouteWorld) {
	passedStart := true
	if events, ok := world.(runtime.RouteEventFloor); ok {
		_, passedStart = events.EventFloor()
	}
	events := world.RouteEvents()
	for f.next = 0; f.next < len(events); f.next++ {
		at := events[f.next].Distance
		if at > f.distance || at == 0 && f.distance == 0 && !passedStart {
			break
		}
	}
}

// jumpTo stands the walk at distance d: what Tick writes for a step, with the waypoints up to d taken as passed.
func (f *pathFollow) jumpTo(world runtime.RouteWorld, d, length float32) {
	f.distance = d
	world.Advance(d)
	if target, has := expr.Lvalue(f.Field("m_out_ProgressToFinalDestination")); has && length > 0 {
		f.Inst.Write(target, true, float64(d/length))
	}
	f.writeDistance(world, d)
	events := world.RouteEvents()
	for f.next = 0; f.next < len(events) && events[f.next].Distance <= d; f.next++ {
	}
}

func (f *pathFollow) Tick() {
	world, ok := f.route()
	if !ok {
		return
	}
	if f.restart(world) {
		return
	}
	dt := float32(f.Now()-f.last) / 1000
	f.last = f.Now()
	if dt <= 0 {
		return
	}
	length := world.RouteLength()
	if jumper, ok := world.(runtime.RouteJumper); ok {
		if d, jump := jumper.TakeJump(); jump {
			f.jumpTo(world, min(d, length), length)
		}
	}
	speed := float32(expr.Float(f.EvalField("m_speed", false)))
	moving := speed != 0
	if moving != f.moving {
		f.moving = moving
		if target, has := expr.Lvalue(f.Field("m_out_IsMoving")); has {
			f.Inst.Write(target, true, moving)
		}
	}
	d := min(max(f.distance+speed*dt, f.floor(world)), length)
	if d == f.distance {
		return
	}
	f.distance = d
	world.Advance(d)
	if target, has := expr.Lvalue(f.Field("m_out_ProgressToFinalDestination")); has && length > 0 {
		f.Inst.Write(target, true, float64(d/length))
	}
	f.writeDistance(world, d)
	events := world.RouteEvents()
	for f.next > 0 && events[f.next-1].Distance > d { // rolled back past a waypoint: it can be passed again
		f.next--
	}
	for f.next < len(events) && events[f.next].Distance <= d {
		if target, has := expr.Lvalue(f.Field("m_out_DestinationReached")); has {
			f.Inst.Write(target, true, expr.Entity{ID: events[f.next].Entity})
		}
		passed(world, events[f.next].Distance)
		f.next++
		f.Inst.Follow(f.Node, "m_onReachedDestination", f.State)
	}
	if d >= length && speed > 0 && !f.finished {
		f.finished = true
		f.Inst.Follow(f.Node, "m_onFinishedPlug", f.State)
	} else if d < length {
		f.finished = false
	}
}

func (f *pathFollow) OnEnd(finished bool) {
	if f.moving {
		f.moving = false
		if target, has := expr.Lvalue(f.Field("m_out_IsMoving")); has {
			f.Inst.Write(target, true, false)
		}
	}
}

// resetRoute is STUStatescriptActionRestartParametricMovers: the entity goes back to the start of its route (HYPOTHESIS from how the lift's graph uses it: it runs
// before every start of the movement state, and nothing else writes the progress back to 0; menkai's notes read it so too).
// m_progress (m_progress, a literal 0 in the payload's uses) is not applied.
//
// m_initialDestination, when the node has one, is where the entity starts again: INFERRED from the cart's graph 0x1225
// (no client record: class_rva 4A4BEDAA finds none, the class is server-only). Its n103 gives #12648, which the 0x91A restart sets
// to 0 (n265, n227) or to the end distance of the phase before the restarted one (n224: STUConfigVarGetParametricMoverInfo mode 0 of #13185 - 1, n250),
// and which n261 hands STUConfigVarGetParametricMoverPreviousCheckpoints (GetParametricMoverPreviousCheckpoints) as m_currentCheckpoint, so the waypoints it lists
// answer 0xB3A with the 0x938 they give a cart that passes them (0x121E n11 -> n10, as n0 0x070 -> n1 -> n3 -> n10): the cart
// stands at that checkpoint. At 0 after a restart at a later checkpoint, the cart had to be pushed over the finished phase again.
func resetRoute(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if restarter, ok := inst.Comp.World.(runtime.RouteRestarter); ok && node.Field("m_initialDestination") != nil {
		to := float32(expr.Float(inst.Evaluate(node.Field("m_initialDestination"), nil)))
		restarter.ResetRouteTo(to)
		inst.Comp.Logf("[script] entity %08X ResetRouteTo %.2f (STUStatescriptActionRestartParametricMovers m_initialDestination)", inst.Comp.Entity, to)
	} else if resetter, ok := inst.Comp.World.(runtime.RouteResetter); ok {
		resetter.ResetRoute()
	}
	return noOp(inst, node, caller)
}

// riderFilter reports whether a filter picks bodies that stand on the owner: its condition asks for the movement parent of the
// body (STUConfigVarGetSurfaceEntity == self, the lift's riders, as menkai reads the lift's graph). excluded is the list the condition leaves out.
func riderFilter(filter data.Object) (excluded any, ok bool) {
	condition, isObject := filter["m_condition"].(data.Object)
	if !isObject {
		return nil, false
	}
	for _, v := range data.Lst(condition["m_configVars"]) {
		o, isObject := v.(data.Object)
		if !isObject {
			continue
		}
		switch data.Str(o["$"]) {
		case "STUConfigVarGetSurfaceEntity":
			ok = true
		case "STUConfigVarArrayContains":
			excluded = o["m_array"]
		}
	}
	return excluded, ok
}

// hasTags reports whether a body's tags satisfy a filter: any of the first (when it names some), all of the second, none of the third.
func hasTags(have, any, all, none []uint64) bool {
	has := func(tag uint64) bool { return slices.Contains(have, tag) }
	if len(any) > 0 && !slices.ContainsFunc(any, has) {
		return false
	}
	for _, tag := range all {
		if !has(tag) {
			return false
		}
	}
	return !slices.ContainsFunc(none, has)
}

// passes reports whether the filter's condition holds for a body, which it reads as the candidate.
func (t *pawnTargets) passes(condition any, candidate uint32) bool {
	p := t.candidate
	t.candidate = nil // one tested while this one is has parameters of its own
	if p == nil {
		p = &runtime.Params{ByID: map[int]expr.Value{}}
	}
	p.ByID[runtime.CandidateParam] = expr.Entity{ID: candidate}
	t.Inst.Params = append(t.Inst.Params, p)
	defer func() {
		t.Inst.Params = t.Inst.Params[:len(t.Inst.Params)-1]
		t.candidate = p
	}()
	return expr.Truthy(t.Evaluate(condition, false))
}
