// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The old form of a spawn request, as the one spawn service (pve_spawning.go) runs it. An old-form request is an
// STUStatescriptStateRegisterSpawnRequest with no m_spawnRequest: what it spawns is a weighted list of payloads
// (m_availableEncounters: STUDesiredSpawnEntry {m_encounter, m_weight}), each an STUAISpawnPayload whose slices name units by
// roster id of the active ecology, a count and a spawn method (STUAIUnitSpawnMethodNaked {m_preferLOS, m_rejectUnpreferred},
// STUAIUnitSpawnMethodBlackDoor), and whose m_spawnScript makes them. DATA: ten requests of the data are of this form, all
// Retribution's (0x105C n148, n158; 0x128A n10, n24, n28, n31, n58, n61, n62, n64); the eleven payloads play 0x113F, the
// Assassin's 0x0DB...40 plays 0x13CE.
//
// The payload scripts take message 0x862 (0x113F n0, 0x13CE n0) with the job (.483 -> #11035), the spawner handles (.491 ->
// #11231), the roster ids (.4B1 -> #11888) and the positions (.490 -> #11230); .48F (#11228) has no reader. 0x113F opens each
// spawner by STUStatescriptActionActivatePvESpawner {m_forSpawnJob, m_spawnerHandle #11231[#39]} two frames apart, then makes each
// roster id's unit by CreateEntity {m_aiEcologyRosterEntryID #11888[#39], m_position #11230[#39], m_spawnJobID, team 1} two frames
// apart, and ends by STUStatescriptActionEncounterSpawnsComplete {m_jobID}; 0x13CE makes its one unit and plays 0x13C3 on it. No
// graph, record, placeable or client code sends 0x862 (specs research B1: absent, once): the spawn service raised it.
//
// The client builds no spawn request and none of the
// records it names: the allocator was the game server's own. So everything below but the data it reads and the payload scripts'
// own nodes is the server's rule, INFERRED from the fields' names and the authored values (docs/KNOWN-GAPS.md
// gap-archives-legacy-spawn-requests):
// - While the request is on and no payload of it is being made it draws one whenever the cost of its living units is under
// m_requestedSpawnCost (read as it begins), by the weights; a unit costs its roster entry's bundle's m_spawnCost
// (STUAIHeroBundle), a payload the sum of its units.
// - The service plays the payload's m_spawnScript on the request's entity (the one whose graph registered it) and sends that
// instance 0x862: the naked units' roster ids and places, and one handle for each black door it drew. An ActivatePvESpawner
// of the job opens that door: its first harness's performance plays and the units drawn for it come at its end point. The
// units the script's CreateEntity makes with the job are the request's. EncounterSpawnsComplete ends the payload.
// - Between two payloads it waits m_spawnDelayMin to m_spawnDelayMax from the payload's end; with m_startJobInCooldown the
// first wait comes before the first payload too. Once its living cost reaches m_requestedSpawnCost it is filled:
// m_onBudgetFilled is followed once and it waits m_spawnPostFillDelayMin to m_spawnPostFillDelayMax before it may bring again
// (0x105C n148's 9999 s makes it bring once).
// - Each completed payload's cost counts toward the request's m_finishAfterSpawnOverCost. The positive bound is independent
// of the encounter budget: 0x128A n10 reads both fields, and director 1422's middle fights set a positive bound with
// m_useEncounterCostTowardBudget false. At the bound the state ends and m_onEndPlug takes the graph to n9, setting #12874.
// - Where: a naked slice's units at walkable points m_minFlow to m_maxFlow metres of walk from the flow's source (its
// m_flowType.m_sourcePoint, else the players' centre), narrowed by the slice's m_extraConstrainedMinFlow and
// m_extraConstrainedMaxFlow; m_rejectUnpreferred keeps them to that window, else any point reached serves when none is in
// it; m_preferLOS puts the points a living player sees first. A black-door slice's units come out of a black door (a map
// placeable with STUAIPvESpawnComponentInstanceData) whose required ruleset identifiers the mission set, the least used
// first, only those with m_restrictToAISpawnRequests when m_onlyConsiderAISpawnRequestBlackDoors is set. Both keep to the
// areas m_restrictSpawningAreas names (restrictAreas; none: anywhere).
// - Outputs: m_spawnedEntities and m_spawnedEntitiesCost are its living units and their cost; m_onSpawnedPayload is followed
// after each payload that brought a unit.
// - A request that ends while its payload is being made keeps the payload's units: they are counted until the payload ends.

// The message the spawn service sends a payload script, and its parameters (0x113F n0 and 0x13CE n0, DATA).
const (
	payloadMessage      = 0x0240000000000862
	payloadJobParam     = 0x483
	payloadHandlesParam = 0x491
	payloadRostersParam = 0x4B1
	payloadPlacesParam  = 0x490
)

// legacyJob is an old-form request's run while its state is on.
type legacyJob struct {
	state  *runtime.State
	id     int // its spawn job (spawnJob.id's counter)
	next   float64
	spent  int
	filled bool
	units  []spawnMember
	doors  map[uint32]int // the black doors it used, and how often
	// requested is its m_requestedSpawnCost as it began: 0x105C n148's is a draw (2 or 3 hundreds, opcode 70), so read again
	// each tick it asked anew and brought payloads past its first draw
	requested int
	// payload is the payload whose script is making its units, nil for none
	payload *legacyPayload
	// ended is set when its state ended while its payload was being made: it runs until the payload ends
	ended bool
}

// legacyPayload is a payload the script of which is making a request's units: the script's instance, the naked units it is
// to make (by their bodies' definitions, for their costs), the black doors drawn for it (by entity) and what came.
type legacyPayload struct {
	script   *runtime.Instance
	family   uint64
	fountain uint32
	naked    []legacyUnit
	doors    map[uint32]*legacyDoorPick
	opened   []uint32 // the doors an ActivatePvESpawner of the job opened, to be acted on in the service's step
	complete bool     // EncounterSpawnsComplete of the job came
	cost     int      // the cost of the units that came
}

// legacyUnit is a unit a payload is to make: its roster id, its body's definition and its cost.
type legacyUnit struct {
	roster     uint64
	definition uint64
	cost       int
}

// legacyDoorPick is a black door drawn for a payload: where its units start and end, its facing, its first harness's
// performance, how it opens, and the units it brings.
type legacyDoorPick struct {
	start, end  [3]float64
	yaw         float64
	performance uint64
	stay        bool
	hold        float64
	units       []legacyUnit
}

// legacyRequestState keeps an old-form request that began (on) or ended.
func (m *Match) legacyRequestState(s *runtime.State, on bool) {
	w := m.waves
	w.legacy = slices.DeleteFunc(w.legacy, func(j *legacyJob) bool {
		if j.state != s || j.ended {
			return false
		}
		j.ended = j.payload != nil
		return !j.ended
	})
	if !on {
		return
	}
	w.spawning.lastJob++
	j := &legacyJob{state: s, id: w.spawning.lastJob, next: m.now, doors: map[uint32]int{},
		requested: expr.Int(s.EvalField("m_requestedSpawnCost", false))}
	if expr.Truthy(s.EvalField("m_startJobInCooldown", false)) {
		j.next += m.legacyDelay(s, "m_spawnDelayMin", "m_spawnDelayMax")
	}
	w.legacy = append(w.legacy, j)
}

// stepLegacyJobs runs the old-form requests for the tick, once the mission has enabled the spawning systems and made an ecology
// active (0x100B n319 and n147 on Retribution).
func (m *Match) stepLegacyJobs(w *waveRun) {
	eco, active := w.spawning.activeEcology(m.deps.Graphs)
	if !active {
		return
	}
	for _, j := range slices.Clone(w.legacy) {
		j.units = m.pruneSpawnMembers(j.units)
		if j.payload != nil {
			m.stepLegacyPayload(w, j)
		}
		if j.ended {
			if j.payload == nil {
				w.legacy = slices.DeleteFunc(w.legacy, func(other *legacyJob) bool { return other == j })
			}
			continue
		}
		m.writeLegacyOutputs(j)
		if j.payload == nil && j.state.Active && m.now >= j.next {
			m.stepLegacyJob(w, j, eco)
		}
	}
}

// stepLegacyJob begins a payload for the request when its budgets leave room (the rules above).
func (m *Match) stepLegacyJob(w *waveRun, j *legacyJob, eco graph.Record) {
	s := j.state
	if living := legacyCost(j.units); living >= j.requested {
		if !j.filled {
			j.filled = true
			j.next = m.now + m.legacyDelay(s, "m_spawnPostFillDelayMin", "m_spawnPostFillDelayMax")
			s.Inst.Follow(s.Node, stuname.M_onBudgetFilled, s)
		}
		return
	}
	if payload, ok := m.drawPayload(s); ok {
		m.beginLegacyPayload(w, j, eco, payload)
	}
}

// beginLegacyPayload plays a payload's script for the request with its units' places and doors (the rules above).
func (m *Match) beginLegacyPayload(w *waveRun, j *legacyJob, eco graph.Record, payload graph.Record) {
	s := j.state
	units := m.payloadUnits(eco, payload)
	if len(units) == 0 {
		return
	}
	script := data.Obj(payload.Fields["m_spawnScript"])
	g := m.deps.Graphs.Graph(int(data.GUID(script["m_graph"]) & 0xFFFF))
	if g == nil {
		m.warnf("spawn payload %016X: its script %016X is not in the data", payload.GUID, data.GUID(script["m_graph"]))
		j.next = m.now + legacyRetry
		return
	}
	p := &legacyPayload{family: spawnID(s.EvalField(stuname.M_spawnFamilyID, false)),
		fountain: expr.ToEntity(s.EvalField("m_srcSpawnFountain", false)), doors: map[uint32]*legacyDoorPick{}}
	var rosters, places, handles expr.Array
	if !m.legacyPlaces(w, j, eco, units, p, &rosters, &places) {
		j.next = m.now + legacyRetry // no place yet: the players are not where the request's window lies
		return
	}
	for id := range p.doors {
		handles = append(handles, expr.Entity{ID: id})
	}
	slices.SortFunc(handles, func(a, b expr.Value) int { return cmp.Compare(expr.ToEntity(a), expr.ToEntity(b)) })
	comp := s.Inst.Comp
	values := m.schemaEntries(data.Lst(data.Obj(g.Fields["m_publicSchema"])["m_entries"]), comp.Warn())
	values = append(values, m.schemaEntries(data.Lst(script["m_overrides"]), comp.Warn())...)
	p.script = comp.Launch(runtime.Launch{Graph: g, Policy: runtime.LaunchAnother, Schema: values, Sender: GameModeEntity, IdleStop: true})
	if p.script == nil {
		j.next = m.now + legacyRetry
		return
	}
	comp.SendMessageTo(p.script, runtime.Delivery{Message: payloadMessage, Sender: GameModeEntity, Params: &runtime.Params{ByID: map[int]expr.Value{
		payloadJobParam: expr.I32(int64(j.id)), payloadHandlesParam: handles, payloadRostersParam: rosters, payloadPlacesParam: places,
	}}})
	j.payload = p
}

// stepLegacyPayload acts on what the payload's script did since the last tick: the doors it opened bring their units, the units
// its CreateEntity made with the job are the request's, and once it ended (EncounterSpawnsComplete, or its instance stopped)
// the payload is over (the rules above).
func (m *Match) stepLegacyPayload(w *waveRun, j *legacyJob) {
	p := j.payload
	for _, id := range p.opened {
		if door := p.doors[id]; door != nil {
			m.openLegacyDoor(w, j, id, door)
			delete(p.doors, id)
		}
	}
	p.opened = nil
	for e := range m.madeSet().Each() {
		if !e.Body || !e.HasSpawnJob || e.SpawnJob != j.id || e.Gone() || e.Died() ||
			slices.ContainsFunc(j.units, func(u spawnMember) bool { return u.body == e.ID }) {
			continue
		}
		cost := 0
		if k := slices.IndexFunc(p.naked, func(u legacyUnit) bool { return u.definition == e.Definition }); k >= 0 {
			cost = p.naked[k].cost
			p.naked = slices.Delete(p.naked, k, k+1)
		}
		m.seedDifficulty(w, e.ID)
		m.takeLegacyUnit(w, j, e.ID, cost)
	}
	if !p.complete && !p.script.Stopped {
		return
	}
	j.payload = nil
	if p.cost == 0 {
		j.next = m.now + legacyRetry
		return
	}
	j.filled = false
	j.spent += p.cost
	if j.ended {
		return
	}
	s := j.state
	j.next = m.now + m.legacyDelay(s, "m_spawnDelayMin", "m_spawnDelayMax")
	m.writeLegacyOutputs(j)
	s.Inst.Follow(s.Node, stuname.M_onSpawnedPayload, s)
	if finish := expr.Int(s.EvalField("m_finishAfterSpawnOverCost", false)); finish > 0 && j.spent >= finish {
		s.RequestFinish(0)
	}
}

// takeLegacyUnit counts a unit the payload brought as the request's: in its family, its fight's when the request is a fight's.
func (m *Match) takeLegacyUnit(w *waveRun, j *legacyJob, body uint32, cost int) {
	j.units = w.spawning.addJobMember(j.units, spawnMember{body, j.payload.family, cost, j.payload.fountain})
	j.payload.cost += cost
	m.fightUnit(j.state.Inst, body)
}

// openLegacyDoor opens a black door an ActivatePvESpawner of the request's job named: its performance plays and the units drawn
// for it are made at its end point by the one maker with the job.
func (m *Match) openLegacyDoor(w *waveRun, j *legacyJob, id uint32, door *legacyDoorPick) {
	m.playDoorProp(id, door.performance, door.stay, door.hold)
	for i, u := range door.units {
		at := door.end
		if i > 0 { // round the end point, a body and a half apart
			angle := float64(i) * 2.4
			at = [3]float64{at[0] + legacySpread*math.Cos(angle), at[1], at[2] + legacySpread*math.Sin(angle)}
		}
		body, ok := m.makeSpawnUnit(w, j.id, u.roster, at, m.playersCentre(at), door.yaw, true)
		if !ok {
			continue
		}
		m.auditMade(body, auditSource{request: j.state, method: auditDoor, placeable: int(id&0x7FFFFFFF) - m.firstEntity(), performance: door.performance})
		m.takeLegacyUnit(w, j, body, u.cost)
	}
}

// firstEntity is the entity number of the map's first placeable (0 without one).
func (m *Match) firstEntity() int {
	first, _ := m.deps.Graphs.FirstEntity(m.maps.MapGUID)
	return first
}

// takeLegacyOrder acts on a payload script's two orders (nodes/orders.go): ActivatePvESpawner opens a door its job drew,
// EncounterSpawnsComplete ends its payload; both are carried out in the service's step (stepLegacyPayload). False for another
// order, or one of a job the service does not run.
func (m *Match) takeLegacyOrder(o nodes.Order) bool {
	var job int
	switch o.Class {
	case nodes.ActivatePvESpawnerClass:
		job = expr.Int(o.Fields["m_forSpawnJob"])
	case nodes.EncounterSpawnsCompleteClass:
		job = expr.Int(o.Fields["m_jobID"])
	default:
		return false
	}
	if m.waves == nil {
		return false
	}
	for _, j := range m.waves.legacy {
		if j.id != job || j.payload == nil {
			continue
		}
		if o.Class == nodes.ActivatePvESpawnerClass {
			j.payload.opened = append(j.payload.opened, expr.ToEntity(o.Fields["m_spawnerHandle"]))
		} else {
			j.payload.complete = true
		}
		return true
	}
	return false
}

// legacyRetry is how soon a request with no place for its payload tries again (INFERRED, the server's own, as the one service's
// floor between tries).
const legacyRetry = 1.0

// legacyDelay draws a wait between two of the request's fields (seconds), no shorter than the one service's floor between tries.
func (m *Match) legacyDelay(s *runtime.State, low, high string) float64 {
	lo := expr.Float(s.EvalField(low, false))
	hi := expr.Float(s.EvalField(high, false))
	return max(0.1, m.random.FloatRange(lo, max(lo, hi)))
}

// legacyCost is the cost of the units.
func legacyCost(units []spawnMember) int {
	cost := 0
	for _, u := range units {
		cost += u.cost
	}
	return cost
}

// writeLegacyOutputs gives the request its living units and their cost.
func (m *Match) writeLegacyOutputs(j *legacyJob) {
	members := expr.Array{}
	for _, u := range j.units {
		members = append(members, expr.Entity{ID: u.body})
	}
	nodes.WriteSpawnOutput(j.state, stuname.M_spawnedEntities, members)
	nodes.WriteSpawnOutput(j.state, stuname.M_spawnedEntitiesCost, expr.I32(int64(legacyCost(j.units))))
}

// drawPayload draws one of the request's payloads by the weights of m_availableEncounters; false for none of positive weight.
func (m *Match) drawPayload(s *runtime.State) (graph.Record, bool) {
	type choice struct {
		payload graph.Record
		weight  float64
	}
	var choices []choice
	total := 0.0
	for _, raw := range data.Lst(s.Field("m_availableEncounters")) {
		entry := data.Obj(raw)
		payload, ok := m.deps.Graphs.Record(data.GUID(entry["m_encounter"]))
		weight := expr.Float(s.Inst.Evaluate(entry["m_weight"], nil))
		if ok && weight > 0 {
			choices = append(choices, choice{payload, weight})
			total += weight
		}
	}
	if len(choices) == 0 {
		return graph.Record{}, false
	}
	draw := m.random.FloatRange(0, total)
	for _, c := range choices {
		if draw -= c.weight; draw < 0 {
			return c.payload, true
		}
	}
	return choices[len(choices)-1].payload, true
}

// payloadUnit is one unit of a payload: its roster id, its cost, and its slice and the slice's place in the payload.
type payloadUnit struct {
	roster uint64
	cost   int
	slice  data.Object
	n      int
}

// payloadUnits are the payload's units: each slice's roster entry m_minCount to m_maxCount times (a draw between them), each
// at its bundle's m_spawnCost in the ecology; nil when a slice's roster entry is not the ecology's.
func (m *Match) payloadUnits(eco graph.Record, payload graph.Record) []payloadUnit {
	var out []payloadUnit
	for n, raw := range data.Lst(payload.Fields["m_slices"]) {
		slice := data.Obj(raw)
		unit := data.Obj(slice["m_requirement"])
		roster := data.GUID(unit["m_rosterID"])
		bundle, ok := m.deps.Graphs.Record(bundleOfRoster(eco, roster))
		if !ok {
			return nil
		}
		lo, hi := data.Int(unit["m_minCount"]), data.Int(unit["m_maxCount"])
		for range m.random.IntRange(lo, max(lo, hi)) {
			out = append(out, payloadUnit{roster, data.Int(bundle.Fields[stuname.M_spawnCost]), slice, n})
		}
	}
	return out
}

// bundleOfRoster is the bundle (m_rosterEntryBundle) of the ecology's roster entry of the id, 0 for none.
func bundleOfRoster(eco graph.Record, roster uint64) uint64 {
	for _, raw := range data.Lst(eco.Fields["m_roster"]) {
		entry := data.Obj(raw)
		if data.GUID(entry["m_rosterEntryID"]) == roster {
			return data.GUID(entry["m_rosterEntryBundle"])
		}
	}
	return 0
}

// legacyPlaces deals the payload's units their places by their slices' spawn methods: a naked unit's roster id and place go into
// rosters and places (the script makes it there), a black-door unit to the door drawn for its slice (p.doors); false when a slice
// has none.
func (m *Match) legacyPlaces(w *waveRun, j *legacyJob, eco graph.Record, units []payloadUnit, p *legacyPayload, rosters, places *expr.Array) bool {
	s := j.state
	areas := m.restrictAreas(m.requestAreas(s))
	byKind := map[int][][3]float64{} // the places found for a naked slice, dealt to its units in turn
	doorOf := map[int]uint32{}       // the door drawn for a black-door slice
	turn := map[int]int{}
	for _, u := range units {
		unit := legacyUnit{roster: u.roster, definition: m.rosterBody(eco, u.roster), cost: u.cost}
		method := data.Obj(data.Obj(u.slice["m_requirement"])["m_spawnMethod"])
		key := u.n
		if data.Str(method["$"]) == "STUAIUnitSpawnMethodBlackDoor" {
			id, drawn := doorOf[key]
			if !drawn {
				pick, door, ok := m.pickLegacyDoor(w, j, areas)
				if !ok {
					return false
				}
				id, doorOf[key] = door, door
				if p.doors[id] == nil {
					p.doors[id] = pick
				}
			}
			p.doors[id].units = append(p.doors[id].units, unit)
			continue
		}
		found, ok := byKind[key]
		if !ok {
			found = m.nakedPlaces(s, u.slice, method, areas)
			byKind[key] = found
		}
		if len(found) == 0 {
			return false
		}
		at := found[turn[key]%len(found)]
		if ring := turn[key] / len(found); ring > 0 { // more units than places: round the place, a body and a half apart
			angle := float64(ring) * 2.4
			at = [3]float64{at[0] + legacySpread*math.Cos(angle), at[1], at[2] + legacySpread*math.Sin(angle)}
		}
		turn[key]++
		*rosters = append(*rosters, expr.Asset{GUID: u.roster})
		*places = append(*places, expr.Vec3{X: at[0], Y: at[1], Z: at[2]})
		p.naked = append(p.naked, unit)
	}
	return true
}

// rosterBody is the body definition of the ecology's roster entry (its hero's gameplay entity), 0 for none.
func (m *Match) rosterBody(eco graph.Record, roster uint64) uint64 {
	unit, ok := m.deps.Graphs.RosterUnit(eco.GUID, roster)
	if !ok {
		return 0
	}
	body, _ := objectHost{m}.HeroBody(unit.Hero)
	return body
}

// legacySpread is how far apart two units dealt to one place stand (INFERRED: a body's width and a half).
const legacySpread = 1.5

// nakedPlaces are the walkable points a naked slice's units may come at (the rules above), shuffled by the match's stream; nil
// while the point search is out.
func (m *Match) nakedPlaces(s *runtime.State, slice, method data.Object, areas []graph.Box) [][3]float64 {
	flow := data.Obj(s.Field("m_flowType"))
	center, ok := m.spawnPosition(s.Inst.Evaluate(flow["m_sourcePoint"], nil))
	if !ok {
		center = m.playersCentre([3]float64{})
	}
	lo := expr.Float(s.EvalField("m_minFlow", false))
	hi := expr.Float(s.EvalField("m_maxFlow", false))
	if extra := data.Float(slice["m_extraConstrainedMinFlow"]); extra > lo {
		lo = extra
	}
	if extra := data.Float(slice["m_extraConstrainedMaxFlow"]); extra < hi {
		hi = extra
	}
	if hi <= 0 {
		return nil
	}
	points, ready := m.walkableAround(expr.Vec3{X: center[0], Y: center[1], Z: center[2]}, hi)
	if !ready {
		return nil
	}
	var preferred, others [][3]float64
	for _, p := range points {
		at := [3]float64{p.At.X, p.At.Y, p.At.Z}
		if !insideAreas(areas, at) {
			continue
		}
		if p.Travel >= lo && p.Travel <= hi {
			preferred = append(preferred, at)
		} else {
			others = append(others, at)
		}
	}
	if len(preferred) == 0 && !data.Truthy(method["m_rejectUnpreferred"]) {
		preferred = others
	}
	shuffled := slices.Clone(preferred)
	for i := len(shuffled) - 1; i > 0; i-- {
		k := m.random.IntRange(0, i)
		shuffled[i], shuffled[k] = shuffled[k], shuffled[i]
	}
	if data.Truthy(method["m_preferLOS"]) {
		slices.SortStableFunc(shuffled, func(a, b [3]float64) int {
			sa, sb := m.seenByPlayer(a), m.seenByPlayer(b)
			switch {
			case sa && !sb:
				return -1
			case sb && !sa:
				return 1
			}
			return 0
		})
	}
	return shuffled
}

// seenByPlayer reports whether a living player of team 0 sees the point at a body's eye height: no shot-blocking surface
// between their eyes.
func (m *Match) seenByPlayer(at [3]float64) bool {
	world := m.collisionWorld()
	if world == nil {
		return false
	}
	from := [3]float64{at[0], at[1] + legacyEye, at[2]}
	for _, p := range m.players {
		if p.bot != nil || p.gone || p.team != 0 || !p.hasBody || m.combat.IsDead(p) {
			continue
		}
		f := p.feet()
		to := [3]float64{f[0] - from[0], f[1] + legacyEye - from[1], f[2] - from[2]}
		d := math.Sqrt(to[0]*to[0] + to[1]*to[1] + to[2]*to[2])
		if d == 0 {
			return true
		}
		if _, _, hit := world.RayHit(from, [3]float64{to[0] / d, to[1] / d, to[2] / d}, d, collision.Shots, nil); !hit {
			return true
		}
	}
	return false
}

// legacyEye is the eye height a point is seen from and sees from (INFERRED: a standing body's).
const legacyEye = 1.5

// pickLegacyDoor draws a black door for a black-door slice (the rules above): the least used by the request that serves, its
// units' start and end; false for none.
func (m *Match) pickLegacyDoor(w *waveRun, j *legacyJob, areas []graph.Box) (*legacyDoorPick, uint32, bool) {
	first, ok := m.deps.Graphs.FirstEntity(m.maps.MapGUID)
	if !ok {
		return nil, 0, false
	}
	only := expr.Truthy(j.state.EvalField("m_onlyConsiderAISpawnRequestBlackDoors", false))
	var best *graph.Point
	var bestID uint32
	for _, p := range m.deps.Graphs.Points(m.maps.MapGUID) {
		if p.PvESpawner == nil || only && !data.Truthy(p.PvESpawner["m_restrictToAISpawnRequests"]) || !insideAreas(areas, p.Position) {
			continue
		}
		if slices.ContainsFunc(data.Lst(p.PvESpawner["m_requiredRulesetIdentifiers"]), func(v any) bool {
			return !slices.Contains(w.spawning.rules, data.GUID(v))
		}) {
			continue
		}
		id := 0x80000000 | uint32(first+p.Index)
		if best == nil || j.doors[id] < j.doors[bestID] {
			best, bestID = &p, id
		}
	}
	if best == nil {
		return nil, 0, false
	}
	j.doors[bestID]++
	harnesses := data.Lst(best.PvESpawner[stuname.M_spawnHarnesses])
	pick := &legacyDoorPick{yaw: yawOfRotation(best.Rotation), start: best.Position,
		stay: data.Truthy(best.PvESpawner["m_restrictToAISpawnRequests"]), hold: data.Float(best.PvESpawner["m_suppressOpenAndUnitSpawnsBotCountLimit"])}
	if len(harnesses) > 0 {
		harness := data.Obj(harnesses[0])
		pick.performance = data.GUID(harness[stuname.M_spawnPerformanceID])
		offset := data.Obj(harness["m_pointFinderPointOffset"])
		pick.start = addVec(best.Position, turned([3]float64{data.Float(offset["X"]), data.Float(offset["Y"]), data.Float(offset["Z"])}, pick.yaw))
	}
	pick.end = m.doorArrivalEnd(*best, pick.start, pick.yaw)
	return pick, bestID, true
}

// requestAreas is what a request's m_restrictSpawningAreas names: its value in the request's instance (0x128A's #13686, which a
// director's fight overrides with entity references), or, for the references written in the node itself (0x128A n55's
// STUConfigVarArray of one STUConfigVarEntityReference), the placeables they name.
func (m *Match) requestAreas(s *runtime.State) expr.Value {
	if v := m.placeableReferences(data.Obj(s.Field("m_restrictSpawningAreas"))); v != nil {
		return v
	}
	return s.EvalFieldRef("m_restrictSpawningAreas", false)
}

// restrictAreas are the boxes of the map areas a value names: an area's UUID, or the entity of a placeable whose instance data
// names its area (an AI hint volume, STUECAIHintVolumeInstanceData m_area: DATA, every placeable 0x128A's #13686 and n55's
// references name is one), or a list of them; none for no value or the null area, which restricts nothing (0x128A's #13686
// defaults to one null UUID).
func (m *Match) restrictAreas(v expr.Value) []graph.Box {
	var ids []string
	var add func(v expr.Value)
	add = func(v expr.Value) {
		switch x := v.(type) {
		case string:
			ids = append(ids, x)
		case expr.Entity:
			ids = append(ids, m.placeableArea(x.ID))
		case expr.Array:
			for _, item := range x {
				add(item)
			}
		}
	}
	add(v)
	var out []graph.Box
	for _, id := range ids {
		if strings.Trim(id, "0") == "" {
			continue
		}
		for _, area := range m.deps.Graphs.MapAreas(m.maps.MapGUID) {
			if strings.EqualFold(area.UUID, id) {
				out = append(out, area.Shapes...)
			}
		}
	}
	return out
}

// placeableArea is the area UUID the instance data of the map placeable of the entity names (its first non-null m_area), "" for
// none.
func (m *Match) placeableArea(entity uint32) string {
	index := int(entity&0x7FFFFFFF) - m.firstEntity()
	for _, p := range m.deps.Graphs.Placeables(m.maps.MapGUID) {
		if p.Index != index {
			continue
		}
		for _, inst := range p.Instances {
			if id := data.Str(data.Obj(inst["m_area"])["Value"]); strings.Trim(id, "0") != "" {
				return id
			}
		}
	}
	return ""
}

// insideAreas reports whether the point is in one of the boxes; true for none.
func insideAreas(boxes []graph.Box, at [3]float64) bool {
	return len(boxes) == 0 || slices.ContainsFunc(boxes, func(b graph.Box) bool { return b.Contains(at) })
}

// PvESpawnState implements nodes.PvESpawnWorld for the mission's mode world (modescript): the one spawn service keeps the state
// (missionFacts.spawnState, pve_spawning.go), an old-form request among them.
func (h missionFacts) PvESpawnState(s *runtime.State, on bool) {
	if h.m.waves == nil {
		return
	}
	h.spawnState(s, on)
}

// TracksFlow keeps the earlier restoration's distance metric for TrackAtoB. Other states use the shared tracker.
func (h missionFacts) TracksFlow(s *runtime.State, on bool) bool {
	if !h.m.earlier() || s.Node.Class != nodes.TrackAtoBClass {
		return false
	}
	h.spawnState(s, on)
	return true
}
