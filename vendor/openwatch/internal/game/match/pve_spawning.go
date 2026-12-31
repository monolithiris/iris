// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// pveSpawning runs the ecology selected by a mission's statescripts. The
// original graphs still decide when to register a wave and what it unlocks.
// The client has no server-side point ranking or allocation implementation.
type pveSpawning struct {
	enabled      bool
	ecologies    []*runtime.State
	families     []*runtime.State
	flows        []*runtime.State
	jobs         []*spawnJob
	outputs      []*spawnJob // finished requests still publish their surviving units
	units        []spawnMember
	rules        []uint64
	doors        []spawnDoor
	doorActors   []doorActor
	doorMotion   []doorMotion
	flights      []*vehicle
	flightRiders map[*vehicle][]flightRider
	// lastJob is the latest spawn job's id (spawnJob.id): every job the service starts takes the next.
	lastJob int
	// performed is when each spawner last played each performance (performanceUse), for m_oneShotPerformance and
	// m_delayBeforeReuse (performanceReady).
	performed map[performanceUse]float64
}

// performanceUse is one performance of one spawner: its placeable and the performance's m_uniquePerformanceID.
type performanceUse struct {
	placeable   int
	performance uint64
}

// performanceReady reports whether a spawner may play a performance (STUAISpawnPerformance) now, and if so marks it played:
// one whose m_oneShotPerformance is set plays once a spawner, any other not again until m_delayBeforeReuse seconds after it last
// did. INFERRED from the fields' names: no client code reads them (field-uses: no access at +0x68 / +0x6C on either build; the
// client has no spawn service) and no graph names them. DATA: 20 of the 51 performances are one-shot, among them the skylights'
// 0x482A, which under the All Heroes rule 0x1B54 opens twice on skylight 1233 (n92 tag 0x724, n149 tag 0x807); delays 2 (4), 8
// (2) and 12 (1), 0 on the rest.
func (s *pveSpawning) performanceReady(placeable int, perf data.Object, now float64) bool {
	use := performanceUse{placeable, data.GUID(perf["m_uniquePerformanceID"])}
	if last, played := s.performed[use]; played && (data.Truthy(perf["m_oneShotPerformance"]) || now < last+data.Float(perf["m_delayBeforeReuse"])) {
		return false
	}
	if s.performed == nil {
		s.performed = map[performanceUse]float64{}
	}
	s.performed[use] = now
	return true
}

type spawnJob struct {
	state              *runtime.State
	id                 int
	allocations, spent int
	next               float64
	units              []spawnMember
	// filled is set when the request's budget was found full after its last allocation: its post-fill cooldown is running.
	filled bool
}

// spawnMember is a unit the service made: its made body, the family it counts in, its bundle's cost and the spawn fountain its
// request names (m_srcSpawnFountain, 0 for none).
type spawnMember struct {
	body     uint32
	family   uint64
	cost     int
	fountain uint32
}

// spawnActor is a unit a spawn table names: the roster entry of the active ecology whose bundle the table's entry is, and the
// bundle's cost.
type spawnActor struct {
	roster uint64
	cost   int
}

type spawnMakeup struct {
	cost   int
	actors []spawnActor
}

type spawnDoor struct {
	target uint32
	family uint64
}

type doorActor struct {
	door               spawnDoor
	placeable          int // the door's placeable (graph.Point.Index)
	job                int
	roster, group      uint64
	start, end         [3]float64
	yaw, ready         float64
	cost               int
	arrival            data.Object
	extraBody          data.List
	motionAuthority    bool
	firstInPerformance bool
	hold               float64
	stay               bool
}

type doorMotion struct {
	body                   uint32
	clip                   uint64
	origin, first          [3]float64
	yaw, started, duration float64
}

// spawnState keeps a spawning state of the earlier restoration that began (active) or ended (missionFacts.PvESpawnState).
func (h missionFacts) spawnState(s *runtime.State, active bool) {
	r := &h.m.waves.spawning
	var states *[]*runtime.State
	switch s.Node.Class {
	case nodes.SetActiveEcologyClass:
		states = &r.ecologies
	case nodes.DeclareSpawnFamilyClass:
		states = &r.families
	case nodes.TrackAtoBClass:
		states = &r.flows
		if active {
			h.m.updatePvEFlow(s)
		}
	case nodes.RegisterSpawnRequestClass:
		if active {
			h.m.auditEnter(s)
		}
		if s.Field(stuname.M_spawnRequest) == nil {
			h.m.legacyRequestState(s, active) // the old form (spawnlegacy.go)
			return
		}
		if active {
			r.lastJob++
			job := &spawnJob{state: s, id: r.lastJob, next: h.m.now}
			if expr.Truthy(s.EvalField("m_startJobInCooldown", false)) {
				job.next += h.m.spawnCooldown(s, false)
			}
			r.jobs = append(r.jobs, job)
			r.outputs = slices.DeleteFunc(r.outputs, func(j *spawnJob) bool { return j.state == s })
			r.outputs = append(r.outputs, job)
		} else {
			r.jobs = slices.DeleteFunc(r.jobs, func(j *spawnJob) bool { return j.state == s })
		}
		return
	}
	if active {
		*states = append(*states, s)
	} else {
		*states = slices.DeleteFunc(*states, func(other *runtime.State) bool { return other == s })
	}
}

func spawnID(v expr.Value) uint64 {
	a, _ := v.(expr.Asset)
	return a.GUID
}

func (r *pveSpawning) ecology(store *graph.Store) graph.Record {
	if len(r.ecologies) == 0 {
		return graph.Record{}
	}
	s := r.ecologies[len(r.ecologies)-1]
	record, _ := store.Record(spawnID(s.EvalField(stuname.M_ecology, false)))
	return record
}

func (r *pveSpawning) activeEcology(store *graph.Store) (graph.Record, bool) {
	if !r.enabled || len(r.ecologies) == 0 {
		return graph.Record{}, false
	}
	return r.ecology(store), true
}

func (r *pveSpawning) addJobMember(units []spawnMember, member spawnMember) []spawnMember {
	r.units = append(r.units, member)
	return append(units, member)
}

func (m *Match) pruneSpawnMembers(units []spawnMember) []spawnMember {
	return slices.DeleteFunc(units, func(u spawnMember) bool { return !m.spawnedAlive(u.body) })
}

func (m *Match) takePvESpawnOrder(o nodes.Order) bool {
	if m.waves == nil {
		return false
	}
	r := &m.waves.spawning
	switch o.Class {
	case stuname.STUStatescriptActionAIEnablePvESpawningSystems:
		r.enabled = true
	case stuname.STUStatescriptActionAddAISpawningPvERulesetIdentifier:
		r.rules = append(r.rules, spawnID(o.Fields["m_aiRulesetIdentifier"]))
	case stuname.STUStatescriptActionManuallyActivateBlackDoors:
		for _, id := range expr.Entities(o.Fields[stuname.M_blackDoorEntities]) {
			r.doors = append(r.doors, spawnDoor{id, spawnID(o.Fields["m_forceIntoSpawnFamily"])})
		}
	default:
		return m.takeLegacyOrder(o) // a payload script's (spawnlegacy.go)
	}
	return true
}

func (h missionFacts) PvESpawnFact(cfg expr.Config, inst *runtime.Instance) (expr.Value, bool) {
	r := &h.m.waves.spawning
	switch cfg["$"] {
	case stuname.STUConfigVarGetActiveCostForSpawnFamily:
		family := spawnID(inst.Evaluate(cfg[stuname.M_familyID], nil))
		return r.cost(family), true
	case stuname.STUConfigVarGetEstimatedCostRemainingForSpawnFamily:
		family := spawnID(inst.Evaluate(cfg[stuname.M_familyID], nil))
		return r.remaining(h.m.deps.Graphs, family), true
	case stuname.STUConfigVarDifficultyNum:
		fields := [...]string{"m_normalNum", "m_hardNum", "m_expertNum", "m_legendaryNum"}
		return inst.Evaluate(cfg[fields[max(0, min(len(fields)-1, h.m.waves.mission.Difficulty-1))]], nil), true
	case owningFountainClass:
		if fountain, ok := h.m.spawnFountain(expr.ToEntity(inst.Evaluate(cfg["m_bot"], nil))); ok {
			return expr.Entity{ID: fountain}, true
		}
	}
	return nil, false
}

// owningFountainClass is STUConfigVarGetAIOwningSpawnFountain {m_bot}: the spawn fountain of the request that made the unit
// m_bot names. No client record (expr: NoRecordClasses); the unit controller's 0x193E n47 compares it with its #18872, which the
// dispatch's override sets (0x1B31 n1's second m_extraControllerScripts, DATA).
const owningFountainClass = "STUConfigVarGetAIOwningSpawnFountain"

// spawnFountain is the entity a unit's request names as its m_srcSpawnFountain (0x1B31 n1: FindEntity of tag 0x06F4, DATA),
// for the unit's body or its controller; false for an entity the service made none for. INFERRED from the two fields' names: the
// fountain the config var gives is the one the request named when it made the unit.
func (m *Match) spawnFountain(entity uint32) (uint32, bool) {
	if m.waves == nil || m.made == nil {
		return 0, false
	}
	body := entity
	if e := m.made.Get(entity); e != nil && e.Pawn != 0 {
		body = e.Pawn
	}
	for _, u := range m.waves.spawning.units {
		if u.body == body {
			return u.fountain, u.fountain != 0
		}
	}
	return 0, false
}

// SpawnFountain answers STUConfigVarGetAIOwningSpawnFountain for a made unit's graphs (spawnFountain). WAITING for the made
// entities' world to ask its host for that class (entities/world.go Native; board, "Spawn, steps 4 and 5"): until then 0x193E
// on a unit's controller reads no value.
func (h madeHost) SpawnFountain(bot uint32) (uint32, bool) { return h.m.spawnFountain(bot) }

func (r *pveSpawning) cost(family uint64) int {
	cost := 0
	for _, u := range r.units {
		if u.family == family {
			cost += u.cost
		}
	}
	return cost
}

func (r *pveSpawning) remaining(store *graph.Store, family uint64) int {
	total := 0
	eco := r.ecology(store)
	for _, j := range r.jobs {
		if !j.state.Active || j.family() != family {
			continue
		}
		if j.allocationLimit() > 0 {
			if makeup := j.makeup(store, eco, math.MaxInt); makeup.cost > 0 {
				total += max(0, j.allocationLimit()-j.allocations) * makeup.cost
			}
		} else if fuel := j.fuel(); fuel > 0 {
			total += max(0, fuel-j.spent)
		}
	}
	return total
}

func (j *spawnJob) family() uint64 { return spawnID(j.state.EvalField(stuname.M_spawnFamilyID, false)) }

func (j *spawnJob) allocationLimit() int {
	return expr.Int(j.state.Inst.Evaluate(j.state.Node.Field("m_lifetime.m_dieAfterNumAllocations"), nil))
}

func (j *spawnJob) fuel() int {
	return expr.Int(j.state.Inst.Evaluate(j.state.Node.Field("m_lifetime.m_spawnFuel"), nil))
}

func (j *spawnJob) slice() data.Object {
	list := data.Lst(j.state.Node.Field("m_spawnRequest.m_slices"))
	if len(list) == 0 {
		return nil
	}
	return data.Obj(list[0])
}

func (j *spawnJob) makeup(store *graph.Store, eco graph.Record, budget int) spawnMakeup {
	s := j.state
	slice := j.slice()
	activation := data.Obj(slice[stuname.M_activationInfo])
	identifier := spawnID(s.Inst.Evaluate(activation["m_identifier"], nil))
	required := spawnAssets(s.Inst.EvaluateRef(slice[stuname.M_makeupTags_Required], nil))
	lo := expr.Int(s.Inst.Evaluate(activation["m_minCostValue"], nil))
	hi := expr.Int(s.Inst.Evaluate(activation["m_maxCostValue"], nil))
	if activation["m_maxCostValue"] == nil {
		hi = math.MaxInt
	}
	hi = min(hi, budget)
	var best spawnMakeup
	for _, ref := range data.Lst(eco.Fields[stuname.M_ecologyMakeups]) {
		record, ok := store.Record(data.GUID(ref))
		if !ok || !includesSpawnIDs(record.Fields["m_tags"], required) {
			continue
		}
		for _, raw := range data.Lst(record.Fields[stuname.M_spawnTables]) {
			table := data.Obj(raw)
			cost := data.Int(table["m_cost"])
			if cost <= best.cost || cost < lo || cost > hi || identifier != 0 && !includesSpawnIDs(table["m_activationIdentifiers"], []uint64{identifier}) {
				continue
			}
			var actors []spawnActor
			for _, raw := range data.Lst(table["m_entries"]) {
				entry := data.Obj(raw)
				bundle, ok := store.Record(data.GUID(entry[stuname.M_bundle]))
				roster := rosterOfBundle(eco, bundle.GUID)
				if !ok || roster == 0 {
					actors = nil
					break
				}
				for range data.Int(entry["m_spawnCount"]) {
					actors = append(actors, spawnActor{roster, data.Int(bundle.Fields[stuname.M_spawnCost])})
				}
			}
			if len(actors) > 0 {
				best = spawnMakeup{cost, actors}
			}
		}
	}
	return best
}

// rosterOfBundle is the roster id (m_rosterEntryID) of the ecology's roster entry whose bundle is the one given, 0 for none: a
// spawn table names its units by bundle (m_entries[].m_bundle), the maker by roster entry (nodes.Making.RosterEntry, as a
// payload script's CreateEntity names its unit: 0x113F n9, DATA).
func rosterOfBundle(eco graph.Record, bundle uint64) uint64 {
	for _, raw := range data.Lst(eco.Fields["m_roster"]) {
		entry := data.Obj(raw)
		if data.GUID(entry["m_rosterEntryBundle"]) == bundle {
			return data.GUID(entry["m_rosterEntryID"])
		}
	}
	return 0
}

func spawnAssets(v expr.Value) []uint64 {
	if a, ok := v.(expr.Array); ok {
		var out []uint64
		for _, item := range a {
			if id := spawnID(item); id != 0 {
				out = append(out, id)
			}
		}
		return out
	}
	if id := spawnID(v); id != 0 {
		return []uint64{id}
	}
	return nil
}

func includesSpawnIDs(raw any, ids []uint64) bool {
	list := data.Lst(raw)
	for _, id := range ids {
		if !slices.ContainsFunc(list, func(v any) bool { return data.GUID(v) == id }) {
			return false
		}
	}
	return true
}

func (m *Match) stepPvESpawning(w *waveRun) {
	r := &w.spawning
	m.stepSpawnFlights(w)
	eco, active := r.activeEcology(m.deps.Graphs)
	if !active {
		return
	}
	r.units = m.pruneSpawnMembers(r.units)
	r.outputs = slices.DeleteFunc(r.outputs, func(j *spawnJob) bool { return j.state.Inst.Stopped })
	for _, j := range r.outputs {
		if len(j.units) == 0 {
			continue
		}
		j.units = m.pruneSpawnMembers(j.units)
		members := expr.Array{}
		for _, u := range j.units {
			members = append(members, expr.Entity{ID: u.body})
		}
		nodes.WriteSpawnOutput(j.state, stuname.M_spawnedEntities, members)
	}
	for _, s := range r.flows {
		m.updatePvEFlow(s)
	}
	for _, j := range slices.Clone(r.jobs) {
		if j.state.Active && m.now >= j.next {
			m.stepSpawnJob(w, j, eco)
		}
	}
	for _, s := range r.families {
		family := spawnID(s.EvalField(stuname.M_familyID, false))
		members := expr.Array{}
		for _, u := range r.units {
			if u.family == family {
				members = append(members, expr.Entity{ID: u.body})
			}
		}
		nodes.WriteSpawnOutput(s, stuname.M_out_aliveMembers, members)
	}
	for _, door := range r.doors {
		m.spawnFromDoor(w, eco, door)
	}
	r.doors = nil
	m.spawnDoorActors(w)
	m.stepDoorMotion(w)
}

func (m *Match) spawnPosition(v expr.Value) ([3]float64, bool) {
	switch e := v.(type) {
	case expr.Entity:
		return (objectHost{m}).PlaceOf(e.ID)
	case expr.Vec3:
		return [3]float64{e.X, e.Y, e.Z}, true
	}
	return [3]float64{}, false
}

func (m *Match) updatePvEFlow(s *runtime.State) {
	// TrackAtoB is server-only. The graph compares its output against
	// thresholds in metres. Use the nearest living player's distance to B.
	to, ok := m.spawnPosition(s.EvalField("m_endPos", false))
	if !ok {
		return
	}
	best := math.Inf(1)
	for _, p := range m.players {
		if p.bot == nil && !p.gone && p.team == 0 && p.hasBody && !m.combat.IsDead(p) {
			best = min(best, unitDist(p.feet(), to))
		}
	}
	if !math.IsInf(best, 1) {
		nodes.WriteSpawnOutput(s, stuname.M_out_flowValue, expr.F32(best))
	}
}

func (m *Match) stepSpawnJob(w *waveRun, j *spawnJob, eco graph.Record) {
	s := j.state
	j.next = m.now + 0.1
	family := j.family()
	punchThrough := expr.Truthy(s.Inst.Evaluate(data.Obj(j.slice()[stuname.M_activationInfo])[stuname.M_punchThrough], nil))
	budget := math.MaxInt
	for _, f := range w.spawning.families {
		if spawnID(f.EvalField(stuname.M_familyID, false)) == family {
			cap := expr.Int(f.EvalField(stuname.M_familyMaxAliveCost, false))
			active := w.spawning.cost(family)
			if cap > 0 && active >= cap {
				m.spawnJobFilled(j)
				return
			}
			if cap > 0 && !punchThrough {
				budget = min(budget, cap-active)
			}
		}
	}
	// m_useEncounterCostTowardBudget: whether the units' cost counts toward the request's own lifetime budget (its living cost
	// against m_maxActiveCost, its fuel). INFERRED from the name: every new-form request of the data sets it 1 (Storm Rising's
	// 75); the old-form requests that set it 0 (0x105C n148, n158; 0x128A n61, n62, n64) are those bounded by a literal
	// m_requestedSpawnCost (800 / 600 / 400) with m_finishAfterSpawnOverCost 99999.
	counted := s.Field("m_useEncounterCostTowardBudget") == nil || expr.Truthy(s.EvalField("m_useEncounterCostTowardBudget", false))
	if cap := expr.Int(s.Inst.Evaluate(s.Node.Field("m_lifetime.m_maxActiveCost"), nil)); counted && cap > 0 {
		alive := 0
		for _, u := range j.units {
			if m.spawnedAlive(u.body) {
				alive += u.cost
			}
		}
		budget = min(budget, cap-alive)
	}
	if fuel := j.fuel(); counted && fuel > 0 {
		budget = min(budget, fuel-j.spent)
	}
	if budget <= 0 {
		m.spawnJobFilled(j)
		return
	}
	fountain := expr.ToEntity(s.EvalField("m_srcSpawnFountain", false))
	makeup := j.makeup(m.deps.Graphs, eco, budget)
	if len(makeup.actors) == 0 {
		return
	}
	places := m.spawnJobPlaces(j)
	if len(places) == 0 {
		return
	}
	goal := m.playersCentre(places[0].position)
	if to, ok := m.spawnPosition(s.Inst.Evaluate(data.Obj(j.slice()[stuname.M_flowType])["m_destPoint"], nil)); ok {
		goal = to
	}
	var spawned expr.Array
	var cost int
	var flight *vehicle
	if places[0].vehicle {
		if flight = m.launchSpawnFlight(w, eco, places[0]); flight == nil {
			return
		}
	}
	for i, actor := range makeup.actors {
		place := places[(i+j.allocations)%len(places)]
		at := place.position
		if flight != nil {
			e := m.madeSet().Get(flight.entity)
			at = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
		}
		yaw, faced := 0.0, false
		if marker, ok := m.modePlay.points[place.entity]; ok {
			yaw, faced = yawOfRotation(marker.Rotation), true // the marker's facing, as a door arrival keeps its spawner's
		}
		body, ok := m.makeSpawnUnit(w, j.id, actor.roster, at, goal, yaw, faced)
		if !ok {
			continue
		}
		if flight != nil {
			m.boardSpawnFlight(w, flight, body, i, place.position)
		}
		method := auditNaked
		if flight != nil {
			method = auditVehicle
		}
		m.auditMade(body, auditSource{request: s, method: method})
		j.units = w.spawning.addJobMember(j.units, spawnMember{body, family, actor.cost, fountain})
		spawned = append(spawned, expr.Entity{ID: body})
		cost += actor.cost
		m.spawnJobScripts(j, body)
	}
	if len(spawned) == 0 {
		return
	}
	j.allocations++
	if counted {
		j.spent += cost
	}
	m.spawnJobAllocated(j)
	nodes.WriteSpawnOutput(s, stuname.M_spawnedEntities, spawned)
	nodes.WriteSpawnOutput(s, stuname.M_spawnedEntitiesCost, expr.I32(int64(cost)))
	s.Inst.Follow(s.Node, stuname.M_onSpawnedPayload, s)
	if limit, fuel := j.allocationLimit(), j.fuel(); limit > 0 && j.allocations >= limit || fuel > 0 && j.spent >= fuel {
		s.Inst.Follow(s.Node, stuname.M_onBudgetFilled, s)
		s.RequestFinish(0)
	}
}

// The two cooldowns of a request (spawn.storm.cooldown: every one of the 75 new-form requests authors both, and they differ:
// 0x1B61 n16 0.25 and 1, 0x1D17 n38 0.25 and 2, the one-allocation 0x1B61 n68 / n80 / n93 1..2 and 0.5..1). By their names the
// regular range (m_minSpawnCooldown, m_maxSpawnCooldown) runs after each allocation and the post-fill range
// (m_minSpawnCooldownPostFill, m_maxSpawnCooldownPostFill) once the request's budget is full, which a try finds when its
// family's cap or its own budget leaves no room (as the Retribution service's fill, pvespawn.go). INFERRED: the client has no
// code for the allocator (digest E); the order is the fields' names and the authored values, the floor of 0.1 s between tries
// is the server's own.

// spawnCooldown draws a request's regular or post-fill cooldown in seconds from the match's random stream.
func (m *Match) spawnCooldown(s *runtime.State, postFill bool) float64 {
	low, high := "m_minSpawnCooldown", "m_maxSpawnCooldown"
	if postFill {
		low, high = "m_minSpawnCooldownPostFill", "m_maxSpawnCooldownPostFill"
	}
	lo := expr.Float(s.EvalField(low, false))
	hi := expr.Float(s.EvalField(high, false))
	return m.random.FloatRange(lo, max(lo, hi))
}

// spawnJobAllocated holds the request for its regular cooldown after an allocation; its budget is open again.
func (m *Match) spawnJobAllocated(j *spawnJob) {
	j.filled = false
	j.next = m.now + max(0.1, m.spawnCooldown(j.state, false))
}

// spawnJobFilled holds the request for its post-fill cooldown, once per fill.
func (m *Match) spawnJobFilled(j *spawnJob) {
	if j.filled {
		return
	}
	j.filled = true
	j.next = max(j.next, m.now+max(0.1, m.spawnCooldown(j.state, true)))
}

type spawnJobPlace struct {
	position [3]float64
	entity   uint32
	vehicle  bool
}

func (m *Match) spawnJobPlaces(j *spawnJob) []spawnJobPlace {
	s := j.state
	for _, raw := range data.Lst(j.slice()[stuname.M_perSystemData]) {
		config := data.Obj(raw)
		var places []spawnJobPlace
		add := func(v expr.Value) {
			if at, ok := m.spawnPosition(v); ok {
				places = append(places, spawnJobPlace{position: at, entity: expr.ToEntity(v),
					vehicle: config["$"] == stuname.STUVehicleSpawnConfigData})
			}
		}
		// A vehicle request names a spawner marker whose instance data
		// supplies its approach and exit splines.
		for _, field := range []string{stuname.M_specificEntityReferencePoints, "m_specificPoints", stuname.M_targetSpawner} {
			v := s.Inst.EvaluateRef(config[field], nil)
			if list, ok := v.(expr.Array); ok {
				for _, item := range list {
					add(item)
				}
			} else {
				add(v)
			}
		}
		if len(places) > 0 {
			return places
		}
		if expr.Truthy(s.Inst.Evaluate(config[stuname.M_useSpecificPoints], nil)) || config["$"] == stuname.STUVehicleSpawnConfigData {
			continue
		}
		flow := data.Obj(j.slice()[stuname.M_flowType])
		center, ok := m.spawnPosition(s.Inst.Evaluate(flow["m_sourcePoint"], nil))
		if !ok {
			center = m.playersCentre([3]float64{})
		}
		lo := expr.Float(s.Inst.Evaluate(config["m_minFlow"], nil))
		hi := expr.Float(s.Inst.Evaluate(config["m_maxFlow"], nil))
		if hi <= 0 || hi > 80 {
			hi = 80
		}
		points, ready := m.walkableAround(expr.Vec3{X: center[0], Y: center[1], Z: center[2]}, hi)
		if !ready {
			continue
		}
		tags := spawnAssets(s.Inst.EvaluateRef(config["m_restrictVolumeTags"], nil))
		for _, point := range points {
			at := [3]float64{point.At.X, point.At.Y, point.At.Z}
			if point.Travel >= lo && point.Travel <= hi && m.inSpawnVolumes(at, tags) {
				places = append(places, spawnJobPlace{position: at})
			}
		}
		if len(places) > 0 {
			return places
		}
	}
	return nil
}

func (m *Match) inSpawnVolumes(at [3]float64, tags []uint64) bool {
	if len(tags) == 0 {
		return true
	}
	for _, p := range m.modePlay.points {
		if slices.ContainsFunc(tags, func(tag uint64) bool { return slices.Contains(p.Tags, tag) }) {
			if slices.ContainsFunc(p.Area, func(box graph.Box) bool { return box.Contains(at) }) {
				return true
			}
		}
	}
	return false
}

// spawnJobScripts launches the request's dispatches on a unit it made (m_spawnRequest.m_extraBodyScripts on its body,
// m_extraControllerScripts on its controller), each to the units whose body carries the dispatch's m_applyOnlyToTags, with its
// overrides evaluated in the request's instance: 0x1B31 n1's second controller dispatch is 0x193E (DATA).
func (m *Match) spawnJobScripts(j *spawnJob, body uint32) {
	e := m.madeSet().Get(body)
	if e == nil {
		return
	}
	controller, _ := m.made.ControllerOf(body)
	for _, field := range []string{"m_extraBodyScripts", "m_extraControllerScripts"} {
		comp := e.Component()
		if field == "m_extraControllerScripts" {
			comp = nil
			if c := m.made.Get(controller); c != nil {
				comp = c.Component()
			}
		}
		if comp == nil {
			continue
		}
		for _, raw := range data.Lst(j.state.Node.Field("m_spawnRequest." + field)) {
			dispatch := data.Obj(raw)
			tags := spawnAssets(j.state.Inst.EvaluateRef(dispatch["m_applyOnlyToTags"], nil))
			if len(tags) != 0 && !slices.ContainsFunc(tags, func(tag uint64) bool {
				return slices.Contains(m.tagsOf(e.Definition), tag)
			}) {
				continue
			}
			for _, raw := range data.Lst(dispatch["m_scripts"]) {
				script := data.Obj(raw)
				g := comp.Graphs().Graph(int(data.GUID(script["m_graph"]) & 0xffff))
				if g == nil {
					runtime.CensusLackedGraph("spawn job script", int(data.GUID(script["m_graph"])&0xffff))
					continue
				}
				values := comp.PublicSchema(g)
				for _, raw := range data.Lst(script["m_overrides"]) {
					o := data.Obj(raw)
					values = append(values, runtime.VarValue{Scope: expr.InstanceScope, ID: int(data.GUID(o["m_decl"]) & 0xffff), Value: j.state.Inst.Evaluate(o["m_value"], nil)})
				}
				comp.Launch(runtime.Launch{Graph: g, Policy: runtime.LaunchAnother, Schema: values, Sender: GameModeEntity})
			}
		}
	}
}

func (m *Match) spawnFromDoor(w *waveRun, eco graph.Record, door spawnDoor) {
	first, ok := m.deps.Graphs.FirstEntity(m.maps.MapGUID)
	if !ok {
		return
	}
	for _, p := range m.deps.Graphs.Points(m.maps.MapGUID) {
		if 0x80000000|uint32(first+p.Index) != door.target || p.PvESpawner == nil {
			continue
		}
		if slices.ContainsFunc(data.Lst(p.PvESpawner["m_requiredRulesetIdentifiers"]), func(v any) bool {
			return !slices.Contains(w.spawning.rules, data.GUID(v))
		}) {
			return
		}
		// a black door the graphs open is a spawn job of its own, whose units carry its id (INFERRED: the data names no job
		// for ManuallyActivateBlackDoors; the units a request makes carry the request's)
		w.spawning.lastJob++
		for _, raw := range data.Lst(p.PvESpawner[stuname.M_spawnHarnesses]) {
			harness := data.Obj(raw)
			m.spawnDoorPerformance(w, eco, door, w.spawning.lastJob, p, harness)
		}
	}
}

func (m *Match) spawnDoorPerformance(w *waveRun, eco graph.Record, door spawnDoor, job int, p graph.Point, harness data.Object) {
	performance := data.GUID(harness[stuname.M_spawnPerformanceID])
	for _, raw := range data.Lst(eco.Fields["m_spawnPerformances"]) {
		perf := data.Obj(raw)
		if data.GUID(perf["m_uniquePerformanceID"]) != performance {
			continue
		}
		if !w.spawning.performanceReady(p.Index, perf, m.now) {
			return
		}
		// .470 and .471 of 0x817, which F68 hands the door in 0x7C8 (F68 n0 binds them, the send at its end). In the door's
		// 0xF65 (and the skylight's 0x1CB7) the first decides, once the opening clip's blend #566 is over, whether the door
		// stays open (true) or holds its light #1926 for .471 seconds (Wait_15) and closes 3 s later (Wait_19). INFERRED from
		// the fields' names only: no graph, record or schema default gives either (0x817 has no sender in the data: the spawn
		// service's own), and these two spawner fields read so are -1 on all but three spawners of the data (Retribution's
		// 5, 7, 11, a bot count by its name).
		stay := data.Truthy(p.PvESpawner["m_restrictToAISpawnRequests"])
		hold := data.Float(p.PvESpawner["m_suppressOpenAndUnitSpawnsBotCountLimit"])
		yaw := yawOfRotation(p.Rotation)
		offset := data.Obj(harness["m_pointFinderPointOffset"])
		start := addVec(p.Position, turned([3]float64{data.Float(offset["X"]), data.Float(offset["Y"]), data.Float(offset["Z"])}, yaw))
		end := m.doorArrivalEnd(p, start, yaw)
		first := true
		for _, raw := range data.Lst(perf["m_actors"]) {
			actor := data.Obj(raw)
			kind := data.GUID(actor["m_rosterID"])
			for _, raw := range data.Lst(eco.Fields["m_roster"]) {
				roster := data.Obj(raw)
				if data.GUID(roster["m_rosterEntryID"]) != kind {
					continue
				}
				bundle, ok := m.deps.Graphs.Record(data.GUID(roster["m_rosterEntryBundle"]))
				if !ok {
					continue
				}
				w.spawning.doorActors = append(w.spawning.doorActors, doorActor{
					door: door, placeable: p.Index, job: job, roster: kind, group: performance, start: start, end: end, yaw: yaw,
					ready: m.now + data.Float(actor["m_spawnDelay"]), cost: data.Int(bundle.Fields[stuname.M_spawnCost]),
					arrival: data.Obj(eco.Fields["m_defaultBodySpawnPerformanceGraph"]), extraBody: data.Lst(actor["m_extraBodyScripts"]),
					motionAuthority:    data.Truthy(actor["m_spawnAnimIsVelAuthority"]),
					firstInPerformance: first, hold: hold, stay: stay,
				})
				first = false
				break
			}
		}
		if first {
			m.playDoorProp(door.target, performance, stay, hold)
		}
	}
}

// F68 sends the prop's arrival message itself. Use this path when a
// performance has no actor that can start the body arrival script.
func (m *Match) playDoorProp(spawner uint32, performance uint64, stay bool, hold float64) {
	if comp := m.componentOf(spawner); comp != nil {
		comp.SendMessage(guidname.MessageArrivalPlay, &runtime.Params{ByID: map[int]expr.Value{
			paramGroup: expr.Asset{GUID: performance}, paramStay: stay, paramHold: hold,
		}}, GameModeEntity)
	}
}

func (m *Match) doorArrivalEnd(p graph.Point, start [3]float64, yaw float64) [3]float64 {
	end := data.Obj(p.PvESpawner["m_endLocationLS"])
	switch end["$"] {
	case "STUAIPvESpawnEndPoint_Plane":
		point := data.Obj(end["m_point"])
		return addVec(p.Position, turned([3]float64{data.Float(point["X"]), data.Float(point["Y"]), data.Float(point["Z"])}, yaw))
	case "STUAIPvESpawnEndPoint_Raycast":
		if world := m.collisionWorld(); world != nil {
			if hit, ok := world.Ground(start[0], start[2], p.Position[1]+data.Float(end["m_rayStartOffsY"]),
				p.Position[1]+data.Float(end["m_rayEndOffsY"]), collision.Mover); ok {
				return [3]float64{start[0], hit.Y, start[2]}
			}
		}
	}
	return start
}

func (m *Match) spawnDoorActors(w *waveRun) {
	w.spawning.doorActors = slices.DeleteFunc(w.spawning.doorActors, func(actor doorActor) bool {
		if m.now < actor.ready {
			return false
		}
		body, made := m.makeSpawnUnit(w, actor.job, actor.roster, actor.start, actor.end, actor.yaw, true)
		played := false
		if made {
			m.auditMade(body, auditSource{method: auditDoor, placeable: actor.placeable, performance: actor.group})
			w.spawning.units = append(w.spawning.units, spawnMember{body: body, family: actor.door.family, cost: actor.cost})
			played = m.playDoorArrival(w, body, actor)
		}
		if actor.firstInPerformance && !played {
			m.playDoorProp(actor.door.target, actor.group, actor.stay, actor.hold)
		}
		return true
	})
}

// makeSpawnUnit makes a unit the spawn service spawns, by the one maker (rostermaker.go): the roster entry's made body on its
// made controller, of team 1, at the place, facing yaw (degrees about +Y) when faced, else the players it closes on from goal,
// carrying its job (MECAISpawnData m_spawnJobID). It makes it as a payload script's CreateEntity names its unit (0x113F n9:
// m_aiEcologyRosterEntryID, m_spawnJobID, m_explicitSpawnTeam 1, DATA); a request with no payload script makes it itself
// (INFERRED, spec spawn-service A1: no node names what the system does). False when the maker makes none.
func (m *Match) makeSpawnUnit(w *waveRun, job int, roster uint64, at, goal [3]float64, yaw float64, faced bool) (uint32, bool) {
	if !faced {
		units, _ := aimAt(at, m.playersCentre(goal))
		yaw = units * 360 / 65536
	}
	sin, cos := math.Sincos(yaw * math.Pi / 180)
	body, ok := m.madeSet().MakeEntity(nodes.Making{
		Maker: GameModeEntity, RosterEntry: roster, SpawnJob: job, HasSpawnJob: true, Team: 1, HasTeam: true,
		Position: expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, Facing: expr.Vec3{X: sin, Z: cos}, HasFacing: true,
	})
	if !ok {
		return 0, false
	}
	m.seedDifficulty(w, body)
	return body, true
}

// seedDifficulty writes a unit's graphs' own #9948, the difficulty's index (difficultyIndexVar).
func (m *Match) seedDifficulty(w *waveRun, body uint32) {
	if e := m.made.Get(body); e != nil && e.Component() != nil {
		for _, inst := range e.Component().Instances() {
			inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: difficultyIndexVar}, true, float64(w.mission.Difficulty-archives.Normal))
		}
	}
}

// spawnedAlive reports whether a unit the service made is still a living made body.
func (m *Match) spawnedAlive(body uint32) bool {
	e := m.madeSet().Get(body)
	return e != nil && !e.Gone() && !e.Died()
}

const (
	// F68's entry takes the actor's start and end as world positions.
	messagePlayBodyArrival = 0x0240000000000817
	paramArrivalSpawner    = 0x466
	paramArrivalClip       = 0x46C
	paramArrivalStart      = 0x46D
	paramArrivalEnd        = 0x46E
	paramArrivalRootMoves  = 0x579
	fallAfterArrivalGraph  = 0x13B4
	arrivalRootBone        = 1
)

func (m *Match) playDoorArrival(w *waveRun, body uint32, actor doorActor) bool {
	e := m.madeSet().Get(body)
	if e == nil || e.Component() == nil {
		return false
	}
	comp := e.Component()
	launch := func(spec data.Object) *runtime.Instance {
		g := comp.Graphs().Graph(int(data.GUID(spec["m_graph"]) & 0xFFFF))
		if g == nil {
			runtime.CensusLackedGraph("door arrival", int(data.GUID(spec["m_graph"])&0xFFFF))
			return nil
		}
		values := append(comp.PublicSchema(g), runtime.SchemaValues(data.Lst(spec["m_overrides"]), comp.Warn(), comp.Names(), nil)...)
		return comp.Launch(runtime.Launch{Graph: g, Policy: runtime.LaunchAnother, Schema: values, Sender: GameModeEntity})
	}
	falls := false
	for _, spec := range actor.extraBody {
		if script := launch(data.Obj(spec)); script != nil && script.Graph.Index == fallAfterArrivalGraph {
			falls = true
		}
	}
	var alias uint64
	var clips []uint64
	var seconds float32
	for _, id := range comp.AnimSets {
		if set := comp.Graphs().BlendSet(id); set != nil {
			if alias = set.Selectors[uint32(actor.group)]; alias != 0 {
				seconds, _ = set.Length(alias, 0)
				clips = set.Clips(alias, 0)
				break
			}
		}
	}
	if alias == 0 {
		return false
	}
	arrival := launch(actor.arrival)
	if arrival == nil {
		return false
	}
	m.putSpawned(e, actor.start, actor.yaw)
	if falls && len(clips) == 1 && seconds > 0 {
		if pose, ok := comp.Graphs().ClipPose(clips[0]); ok && pose[arrivalRootBone].HasPosition {
			start := pose[arrivalRootBone].Position
			w.spawning.doorMotion = append(w.spawning.doorMotion, doorMotion{
				body: body, clip: clips[0], origin: actor.start, first: [3]float64{float64(start[0]), float64(start[1]), float64(start[2])},
				yaw: actor.yaw, started: m.now, duration: float64(seconds),
			})
		}
	}
	comp.SendMessageTo(arrival, runtime.Delivery{Message: messagePlayBodyArrival, Sender: GameModeEntity,
		Params: &runtime.Params{ByID: map[int]expr.Value{
			paramGroup:            expr.Asset{GUID: actor.group},
			paramArrivalSpawner:   expr.Entity{ID: actor.door.target},
			paramArrivalClip:      expr.Asset{GUID: alias},
			paramArrivalStart:     expr.Vec3{X: actor.start[0], Y: actor.start[1], Z: actor.start[2]},
			paramArrivalEnd:       expr.Vec3{X: actor.end[0], Y: actor.end[1], Z: actor.end[2]},
			paramArrivalRootMoves: actor.motionAuthority,
			paramStay:             actor.stay,
			paramHold:             actor.hold,
		}},
	})
	return true
}

// F68 plays the arrival clip before it starts 13B4's free fall. Its root
// moves the actor through the opening while the arrival disables movement.
// Retain the clip's vertical track so the fall ray starts below the edge.
func (m *Match) stepDoorMotion(w *waveRun) {
	w.spawning.doorMotion = slices.DeleteFunc(w.spawning.doorMotion, func(motion doorMotion) bool {
		e := m.madeSet().Get(motion.body)
		if e == nil || e.Gone() || e.Died() {
			return true
		}
		elapsed := m.now - motion.started
		pose, ok := m.deps.Graphs.ClipPoseAt(motion.clip, min(elapsed, motion.duration))
		if !ok || !pose[arrivalRootBone].HasPosition {
			return true
		}
		root := pose[arrivalRootBone].Position
		offset := [3]float64{float64(root[0]) - motion.first[0], float64(root[1]) - motion.first[1], float64(root[2]) - motion.first[2]}
		m.putSpawned(e, addVec(motion.origin, turned(offset, motion.yaw)), motion.yaw)
		return elapsed >= motion.duration
	})
}

// putSpawned puts a unit's made body at a place facing yaw (degrees about +Y), still: its mover where it has one, and the entity.
func (m *Match) putSpawned(e *entities.Entity, at [3]float64, yaw float64) {
	if mv := e.Mover(); mv != nil {
		mv.Relocate(at)
		mv.Velocity = [3]float64{}
		mv.Yaw = wrapYaw(int(yaw * 65536 / 360))
	}
	m.made.Put(e.ID, expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, yaw*math.Pi/180)
}
