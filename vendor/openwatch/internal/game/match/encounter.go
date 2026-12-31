// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// difficultyIndexVar is the difficulty's index, 0 Normal to 3 Legendary (0x100B n77 sets #9948e on the mode entity). The units'
// graphs read it as their own instance's #9948 (the Enforcer's 0x13EB n29: its pellet's damage [2 4 6 8][#9948]), which no
// graph sets: the server seeds it on the unit's body graphs (INFERRED: the game's spawn did).
const difficultyIndexVar = driver.DifficultyIndexVar

// missionSpeakers are the entities an entry's line may be said by (0x128A n41's pool #14247e, which 0x105C fills with the
// bodies and the pilot's speaker, round 21): the players' bodies and the map's speakers.
func (m *Match) missionSpeakers() []uint32 {
	var out []uint32
	for _, p := range m.players {
		if p.bot == nil && !p.gone && p.team == 0 && p.hasBody {
			out = append(out, p.body)
		}
	}
	if m.objects != nil {
		for _, r := range m.objects.Runners {
			for _, g := range r.Graphs {
				if g.Index == speakerGraph {
					out = append(out, r.Entity())
				}
			}
		}
	}
	return out
}

// speakerGraph is the graph of the mission's placed speakers (the pilot, the mansion's PA: round 21).
const speakerGraph = 0xE61

// The parameters of the arrival message 0x7C8 a door prop takes (0xF65 n7: the group .465 -> #10633, the keep-open flag .470
// and the alarm hold .471), which the spawn service sends with a black door's performance (pve_spawning.go). DATA.
const (
	paramGroup = 0x465
	paramStay  = 0x470
	paramHold  = 0x471
)

// turned is v (x left, y up, z ahead) turned by the yaw in degrees, as the placeables' rotations turn their units.
func turned(v [3]float64, yaw float64) [3]float64 {
	s, c := math.Sincos(yaw * math.Pi / 180)
	return [3]float64{v[0]*c + v[2]*s, v[1], -v[0]*s + v[2]*c}
}

func addVec(a, b [3]float64) [3]float64 { return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

// The encounter runtime (PLAN-2 step 4.2): a map director's own graphs, with its placeable's overrides. DATA: a director is a
// placeable whose STUECAIEncounterInstanceData names its script m_encounterScript (0x1289 with the director's overrides: its fight
// types #13187, how many of each #13186, its first wait #13249, its done message #13766), the scripts it runs beside it
// m_otherScripts (0x129C: #12899, the director's off switch, is stacked true while 0x9E4 is not held), its start area
// m_triggerArea and its fights m_fights (STUAIEncounterFight: m_fightTypeID, m_fightWeight, m_useOnlyOnce, m_constraints,
// m_fightScript, 0x128A or 0x1429 with the fight's overrides). The graphs sequence the fights themselves (0x1289 n18 to n41, read
// in both readings of the graph). Four of their states have no code in the client (no implementation record; the role table's
// requests and marker: STUStatescriptStateAIEncounter, STUStatescriptStateAIRequestAndStartFight, STUStatescriptStateAIFight,
// STUStatescriptStateAISpawnSmartObjectLocs): the game server ran them, and what the runtime below does for them is the server's,
// INFERRED from their fields and plugs (docs/KNOWN-GAPS.md gap-archives-encounter-runtime):
// - AIEncounter follows m_encounterTriggerHit once an activation of it sees a living player in its director's m_triggerArea.
// - AIRequestAndStartFight takes the director's fights of the type its m_fightTypeID names that are not suppressed and not spent
// (m_useOnlyOnce), draws one by m_fightWeight, writes its m_fightID into m_out_foundFightID and starts its script on the
// director's entity; m_noFightFound when there is none. When the fight's AIFight state ends the fight's script is stopped,
// the request finishes and m_fightFinished is followed; a request that ends first stops its fight.
// - The fight's living units are #12970 of its script and the director's #12969 (entity): 0x128A n46 watches the count of
// #12970 to arm its ends (n48) and n34/n39 compare #12969 with #13636; no node writes either.
// - A fight's black-door constraint (STUAIFightConstraint_BlackDoors) with m_defaultActivateEntireSubset (set on every one of
// the data) opens the doors of its m_blackDoorSubset as the fight starts, and their units are the fight's (openFightDoors).
// Its spawn requests do not keep to that subset: DATA, every subset door has m_restrictToAISpawnRequests 0 and both
// requests of 0x128A that draw black-door payloads (n24, n28) set m_onlyConsiderAISpawnRequestBlackDoors, so a request
// held to the subset could open none.
// - AISpawnSmartObjectLocs spawns at the smart objects its m_smartObjectSpawnLocHandles name (#12865, which the fights'
// smart-object constraints fill) and finishes (the smart objects, below). The runtime takes the directors whose fights'
// constraints are all of the classes it reads (directorTaken); no other plays a director.
// - A fight's rule-set constraint (STUAIFightConstraint_GameRuleSet: m_gameRuleSetConstraint's m_requiredRulesetIdentifiers)
// and difficulty constraint (STUAIFightConstraint_Difficulty: m_difficultyConstraint's m_atLeastDifficulty and
// m_atMostDifficulty) let the fight be drawn only when the mission meets them, as a smart object's m_constraintsForSpawn
// does (spawnServes): Retribution's director 1422 draws its "MiddleFightsPhaseOne" under the Story rule 0x294C and its
// "All Heroes" fights under 0x27CA, 2195 its "End - Phase2 - Brute" from Normal to Expert and its Legendary one on
// Legendary alone. The classes have only their data's create and construct in the client (no implementation record).

// The four states the encounter runtime runs, and the variables it writes.
const (
	aiEncounterClass       = "STUStatescriptStateAIEncounter"
	aiRequestFightClass    = "STUStatescriptStateAIRequestAndStartFight"
	aiFightClass           = "STUStatescriptStateAIFight"
	aiSmartObjectLocsClass = "STUStatescriptStateAISpawnSmartObjectLocs"
	encounterInstanceClass = "STUECAIEncounterInstanceData"
	blackDoorsConstraint   = "STUAIFightConstraint_BlackDoors"
	gameRuleSetConstraint  = "STUAIFightConstraint_GameRuleSet"
	difficultyConstraint   = "STUAIFightConstraint_Difficulty"
	fightUnitsVar          = 12970 // the fight's living units (0x128A n46, n56)
	encounterUnitsVar      = 12969 // the director's living units, an entity variable (0x128A n34, n39)
)

// directorGraph is a director the encounter runtime runs by its graphs.
type directorGraph struct {
	index   int
	runner  *mapobjs.Runner
	data    data.Object // its STUECAIEncounterInstanceData
	trigger []graph.Box
	area    []graph.Box         // m_encounterArea, the fight area distinct from the player trigger
	hit     map[activation]bool // the AIEncounter activations that saw a player in the trigger area
	used    map[int]bool        // the fights m_useOnlyOnce spent, by their place in m_fights
	fights  map[activation]*fightRun
	located map[activation]*spotRun // the AISpawnSmartObjectLocs activations begun
	done    bool                    // an encounter state that saw a player in the trigger area has ended: the director is over
}

// activation names one activation of a state: its instance, its m_states index and its activation counter.
type activation struct{ inst, state, counter int }

func activationOf(s *runtime.State) activation { return activation{s.Inst.ID, s.Index, s.Counter} }

// fightRun is a fight a request started: its script's instance and the spawn jobs of the black doors it opened (openFightDoors).
type fightRun struct {
	request  *runtime.State
	inst     *runtime.Instance
	jobs     []int
	taken    map[uint32]bool // the units of its doors' jobs counted already
	units    []uint32        // the living units its spawn requests and its doors brought
	fought   bool            // its AIFight state was seen on
	finished bool
}

// directorTaken reports whether the encounter runtime runs the director: one not suppressed (m_debugSuppress, INFERRED: the
// shipped game ran none so marked) whose fights' constraints are all of the classes the runtime reads. A smart object's spawn
// location may bring a vehicle (its performance's actor is the gunship's or the boat's bundle), which comes by its own graphs
// (retribution35.go, the path state).
func (m *Match) directorTaken(inst data.Object) bool {
	if inst == nil || data.Truthy(inst["m_debugSuppress"]) {
		return false
	}
	for _, raw := range data.Lst(inst["m_fights"]) {
		for _, raw := range data.Lst(data.Obj(raw)["m_constraints"]) {
			c := data.Obj(raw)
			switch data.Str(c["$"]) {
			case blackDoorsConstraint, gameRuleSetConstraint, difficultyConstraint, smartObjectsConstraint, bonusObjectsConstraint:
			default:
				return false
			}
		}
	}
	return true
}

// startDirectorGraphs starts the scripts of the directors the runtime takes, on their placeables' entities.
func (m *Match) startDirectorGraphs(w *waveRun) {
	if m.objects == nil || m.deps.Graphs == nil {
		return
	}
	first, ok := m.deps.Graphs.FirstEntity(m.maps.MapGUID)
	if !ok {
		return
	}
	w.directors = []*directorGraph{}
	for _, p := range m.deps.Graphs.AIPlaceables(m.maps.MapGUID) {
		inst := p.Instances[encounterInstanceClass]
		if !m.directorTaken(inst) {
			continue
		}
		r := m.objects.Runner(0x80000000 | uint32(p.Index+first))
		if r == nil {
			m.warnf("director %d has no running object: its graphs do not run", p.Index)
			continue
		}
		d := &directorGraph{index: p.Index, runner: r, data: inst,
			trigger: m.restrictAreas(data.Str(data.Obj(inst["m_triggerArea"])["Value"])),
			area:    m.restrictAreas(data.Str(data.Obj(inst["m_encounterArea"])["Value"])),
			hit:     map[activation]bool{}, used: map[int]bool{}, fights: map[activation]*fightRun{}, located: map[activation]*spotRun{}}
		scripts := append(data.List{inst["m_encounterScript"]}, data.Lst(inst["m_otherScripts"])...)
		for _, script := range scripts {
			if _, err := m.launchWithOverrides(r, data.Obj(script)); err != nil {
				m.warnf("director %d: %v", p.Index, err)
			}
		}
		w.directors = append(w.directors, d)
		m.logf("director %d runs its graphs", p.Index)
	}
}

// launchWithOverrides starts an STUStatescriptGraphWithOverrides on the object's entity (launchOn).
func (m *Match) launchWithOverrides(r *mapobjs.Runner, script data.Object, extra ...runtime.VarValue) (*runtime.Instance, error) {
	return m.launchOn(r.Comp, script, extra...)
}

// launchOn starts an STUStatescriptGraphWithOverrides on a component: the graph's public schema, then the overrides, then the
// extra values (a fight's smart-object handles, fightHandles).
func (m *Match) launchOn(comp *runtime.Component, script data.Object, extra ...runtime.VarValue) (*runtime.Instance, error) {
	index := int(data.GUID(script["m_graph"]) & 0xFFFF)
	g := m.deps.Graphs.Graph(index)
	if g == nil {
		return nil, fmt.Errorf("graph %04X is not in the data", index)
	}
	values := m.schemaEntries(data.Lst(data.Obj(g.Fields["m_publicSchema"])["m_entries"]), comp.Warn())
	values = append(values, m.schemaEntries(data.Lst(script["m_overrides"]), comp.Warn())...)
	return comp.Create(g, runtime.NoID, nil, -1, append(values, extra...), true)
}

// schemaEntries are the instance variables a list of STUStatescriptSchemaEntry sets, each entry's config var read as a reference,
// so that a list stays the whole list (0x1289's #13187, the director's fight types, and #13186, their counts; 0x128A's #13686, its
// areas); an entry that gives no value is left out. Like runtime.Component.PublicSchema and entities.Overrides, it preserves the
// list for indexed readers such as 0x1289 n18's m_fightTypeID, GetArrayValue(#13187, #13190). An entity reference by UUID
// (STUConfigVarEntityReference {m_entityRef}) is the map
// placeable of that UUID: a vehicle's spawn location hands its 0x1412 the waypoints of its ways so (0x35D1, 0x35D2), its 0x13A8
// its way's (0x33C7); read with no world it evaluates to nothing. A list of such references (STUConfigVarArray) is the list of
// their placeables' entities: a fight's areas (0x128A's #13686, the AI hint volumes its spawns keep to, restrictAreas).
func (m *Match) schemaEntries(entries data.List, w *expr.Warner) []runtime.VarValue {
	var values []runtime.VarValue
	for _, entry := range entries {
		o := data.Obj(entry)
		id := int(data.GUID(o["m_decl"]) & 0xFFFF)
		value := m.placeableReference(data.Obj(o["m_value"]))
		if value == nil {
			value = m.placeableReferences(data.Obj(o["m_value"]))
		}
		if value == nil {
			value = expr.EvaluateRef(o["m_value"], expr.BaseContext{R: expr.NewRand(1), W: w, N: m.deps.Names})
		}
		if id == 0 || value == nil {
			continue
		}
		values = append(values, runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: value})
	}
	return values
}

// placeableReference is the entity of the map placeable an STUConfigVarEntityReference names by UUID, the server's or a client's
// own; nil for another config var or a UUID no placeable of the match's map has.
func (m *Match) placeableReference(cv data.Object) expr.Value {
	if data.Str(cv["$"]) != "STUConfigVarEntityReference" {
		return nil
	}
	id := data.Str(data.Obj(cv["m_entityRef"])["Value"])
	for _, p := range m.deps.Graphs.Placeables(m.maps.MapGUID) {
		if strings.EqualFold(p.UUID, id) {
			if entity, ok := m.placeableEntity(p.Index); ok {
				return expr.Entity{ID: entity}
			}
		}
	}
	return nil
}

// placeableReferences is the list of the entities an STUConfigVarArray of entity references names (placeableReference), in its
// order; nil for another config var or a list one of whose items names no placeable.
func (m *Match) placeableReferences(cv data.Object) expr.Value {
	if data.Str(cv["$"]) != "STUConfigVarArray" || len(data.Lst(cv["m_configVars"])) == 0 {
		return nil
	}
	var out expr.Array
	for _, raw := range data.Lst(cv["m_configVars"]) {
		v := m.placeableReference(data.Obj(raw))
		if v == nil {
			return nil
		}
		out = append(out, v)
	}
	return out
}

// stepDirectorGraphs runs the encounter runtime's part of the directors' states for the tick (the rules above).
func (m *Match) stepDirectorGraphs(w *waveRun) {
	if w.directors == nil {
		m.startDirectorGraphs(w)
	}
	for _, d := range w.directors {
		comp := d.runner.Comp
		on := map[activation]bool{}
		for _, s := range comp.StatesOf(aiEncounterClass) {
			if !s.Active {
				continue
			}
			key := activationOf(s)
			on[key] = true
			if !d.hit[key] && m.playerInBoxes(d.trigger) {
				d.hit[key] = true
				m.logf("director %d: a player is in its trigger area", d.index)
				s.Inst.Follow(s.Node, "m_encounterTriggerHit", s)
			}
		}
		maps.DeleteFunc(d.hit, func(k activation, _ bool) bool {
			d.done = d.done || !on[k]
			return !on[k]
		})
		for _, s := range comp.StatesOf(aiRequestFightClass) {
			if key := activationOf(s); s.Active && d.fights[key] == nil {
				d.fights[key] = m.startFight(d, s)
			}
		}
		for key, f := range d.fights {
			m.stepFight(d, key, f)
		}
		for _, s := range comp.StatesOf(aiSmartObjectLocsClass) {
			if key := activationOf(s); s.Active && d.located[key] == nil {
				d.located[key] = m.spawnAtSmartObjects(w, d, s)
			}
		}
		for key, run := range d.located {
			if run != nil && m.stepSpots(w, run) {
				delete(d.located, key)
			}
		}
		m.writeEncounterUnits(d)
	}
}

// playerInBoxes reports whether a living player of team 0 stands in one of the boxes; false for none.
func (m *Match) playerInBoxes(boxes []graph.Box) bool {
	if len(boxes) == 0 {
		return false
	}
	for _, p := range m.players {
		if p.bot == nil && !p.gone && p.team == 0 && p.hasBody && !m.combat.IsDead(p) && insideAreas(boxes, p.feet()) {
			return true
		}
	}
	return false
}

// startFight starts a fight for the request (the rules above); a finished run, with m_noFightFound followed, when none serves.
func (m *Match) startFight(d *directorGraph, s *runtime.State) *fightRun {
	kind := spawnID(s.EvalField("m_fightTypeID", false))
	type choice struct {
		n      int
		fight  data.Object
		weight float64
	}
	var choices []choice
	total := 0.0
	for n, raw := range data.Lst(d.data["m_fights"]) {
		fight := data.Obj(raw)
		weight := data.Float(fight["m_fightWeight"])
		if data.GUID(fight["m_fightTypeID"]) != kind || data.Truthy(fight["m_debugSuppressThisFight"]) || d.used[n] || weight <= 0 {
			continue
		}
		if _, met := m.fightHandles(d, fight, false); !met || !m.fightServes(fight) {
			continue
		}
		choices = append(choices, choice{n, fight, weight})
		total += weight
	}
	var inst *runtime.Instance
	var picked choice
	if len(choices) > 0 {
		picked = choices[len(choices)-1]
		draw := m.random.FloatRange(0, total)
		for _, c := range choices {
			if draw -= c.weight; draw < 0 {
				picked = c
				break
			}
		}
		handles, _ := m.fightHandles(d, picked.fight, true)
		var err error
		if inst, err = m.launchWithOverrides(d.runner, data.Obj(picked.fight["m_fightScript"]), handles...); err != nil {
			m.warnf("director %d fight %q: %v", d.index, data.Str(picked.fight["m_name"]), err)
		}
	}
	if inst == nil {
		m.logf("director %d finds no fight of type %X", d.index, kind)
		s.RequestFinish(0)
		s.Inst.Follow(s.Node, "m_noFightFound", s)
		return &fightRun{request: s, finished: true}
	}
	if data.Truthy(picked.fight["m_useOnlyOnce"]) {
		d.used[picked.n] = true
	}
	nodes.WriteSpawnOutput(s, "m_out_foundFightID", expr.Asset{GUID: data.GUID(picked.fight["m_fightID"])})
	m.logf("director %d starts its fight %q", d.index, data.Str(picked.fight["m_name"]))
	run := &fightRun{request: s, inst: inst}
	m.openFightDoors(run, picked.fight)
	return run
}

// fightServes reports whether the mission meets a fight's rule-set and difficulty constraints (the rules above); a suppressed
// constraint (m_debugSuppressThisConstraint) asks nothing.
func (m *Match) fightServes(fight data.Object) bool {
	for _, raw := range data.Lst(fight["m_constraints"]) {
		c := data.Obj(raw)
		if data.Truthy(c["m_debugSuppressThisConstraint"]) {
			continue
		}
		switch data.Str(c["$"]) {
		case gameRuleSetConstraint:
			if !m.spawnServes(data.Obj(c["m_gameRuleSetConstraint"])) {
				return false
			}
		case difficultyConstraint:
			if !m.spawnServes(data.Obj(c["m_difficultyConstraint"])) {
				return false
			}
		}
	}
	return true
}

// openFightDoors opens the black doors of a fight's black-door constraints as the fight starts (the rules above): each
// constraint that activates its entire subset (m_defaultActivateEntireSubset) opens every door of m_blackDoorSubset whose required
// ruleset identifiers the mission set, playing the harness of each performance its m_requiredBlackDoors names (m_num doors each)
// or, with none named, each door's first harness, as the graphs' manual activation does (spawnDoorPerformance); the units they
// bring are the fight's (fightRun.jobs).
func (m *Match) openFightDoors(run *fightRun, fight data.Object) {
	w := m.waves
	if !w.spawning.enabled || len(w.spawning.ecologies) == 0 {
		return
	}
	eco := w.spawning.ecology(m.deps.Graphs)
	first, ok := m.deps.Graphs.FirstEntity(m.maps.MapGUID)
	if !ok {
		return
	}
	points := m.deps.Graphs.Points(m.maps.MapGUID)
	for _, raw := range data.Lst(fight["m_constraints"]) {
		c := data.Obj(raw)
		if data.Str(c["$"]) != blackDoorsConstraint || data.Truthy(c["m_debugSuppressThisConstraint"]) || !data.Truthy(c["m_defaultActivateEntireSubset"]) {
			continue
		}
		var doors []graph.Point
		for _, ref := range data.Lst(c["m_blackDoorSubset"]) {
			for _, p := range m.deps.Graphs.AIPlaceables(m.maps.MapGUID) {
				if !strings.EqualFold(p.UUID, data.Str(data.Obj(ref)["Value"])) {
					continue
				}
				if k := slices.IndexFunc(points, func(pt graph.Point) bool { return pt.Index == p.Index && pt.PvESpawner != nil }); k >= 0 &&
					!slices.ContainsFunc(data.Lst(points[k].PvESpawner["m_requiredRulesetIdentifiers"]), func(v any) bool {
						return !slices.Contains(w.spawning.rules, data.GUID(v))
					}) {
					doors = append(doors, points[k])
				}
			}
		}
		open := func(p graph.Point, harness data.Object) {
			w.spawning.lastJob++
			run.jobs = append(run.jobs, w.spawning.lastJob)
			m.spawnDoorPerformance(w, eco, spawnDoor{target: 0x80000000 | uint32(first+p.Index)}, w.spawning.lastJob, p, harness)
		}
		required := data.Lst(c["m_requiredBlackDoors"])
		if len(required) == 0 {
			for _, p := range doors {
				if harnesses := data.Lst(p.PvESpawner[stuname.M_spawnHarnesses]); len(harnesses) > 0 {
					open(p, data.Obj(harnesses[0]))
				}
			}
			continue
		}
		for _, raw := range required {
			req := data.Obj(raw)
			left := data.Int(req["m_num"])
			for _, p := range doors {
				for _, h := range data.Lst(p.PvESpawner[stuname.M_spawnHarnesses]) {
					if harness := data.Obj(h); left > 0 && data.GUID(harness[stuname.M_spawnPerformanceID]) == data.GUID(req["m_performance"]) {
						open(p, harness)
						left--
					}
				}
			}
		}
	}
}

// stepFight ends a fight whose AIFight state ended (or whose request ended first) and forgets it once its request is over.
func (m *Match) stepFight(d *directorGraph, key activation, f *fightRun) {
	requestOn := f.request.Active && activationOf(f.request) == key
	if !f.finished && f.inst != nil {
		fighting := false
		for _, s := range d.runner.Comp.StatesOf(aiFightClass) {
			if s.Inst == f.inst && s.Active {
				fighting = true
			}
		}
		f.fought = f.fought || fighting
		switch {
		case !requestOn:
			f.finished = true
			d.runner.Comp.Stop(f.inst)
		case f.fought && !fighting || f.inst.Stopped:
			f.finished = true
			d.runner.Comp.Stop(f.inst)
			m.logf("director %d: its fight is over", d.index)
			f.request.RequestFinish(0)
			f.request.Inst.Follow(f.request.Node, "m_fightFinished", f.request)
		}
	}
	if f.finished && !requestOn {
		delete(d.fights, key)
	}
}

// The smart objects (PLAN-2 step 4.2, DATA: Retribution's 66 STUAISmartObjectInstanceData and 91
// STUAISmartObjectSpawnLocationInstanceData, all the clients' own placeables). A smart object carries target tags
// (m_objectLevelTargetTags) and names its spawn locations (m_connectedEntityRefs); a spawn location's definition names the
// performance of the ecology that comes at it (STUAISmartObjectSpawnLocationComponent m_spawnPerformanceID), and the location
// names the scripts its units run (m_scripts, 0x121D on every one, the specials' 0x13FB and 0x1433 beside it), a delay
// (m_extraSpawnDelay) and its own constraints. A fight's STUAIFightConstraint_SmartObjects asks, per STUAISingleSmartObjectConstraint,
// m_num smart objects of a tag into the fight script's variable m_scriptArray (0x3241, #12865), which 0x128A n19
// (AISpawnSmartObjectLocs) reads as m_smartObjectSpawnLocHandles; its units go into m_out_Entities (#12911), which n21 filters
// and n22 on watches until they are all dead (#12917). No client code runs any of it (the four states above): what the runtime
// does with the fields is the server's, INFERRED (docs/KNOWN-GAPS.md gap-archives-encounter-runtime):
// - A smart object or spawn location serves when it is not suppressed and the mission meets its m_constraintsForSpawn
// (difficulty window, ruleset identifiers); a smart object's m_chanceToSpawn is drawn once a match, a location's at each spawn.
// - A requirement draws its m_num smart objects at random among those that serve (m_furthestMatchInsteadOfRandom: the
// farthest from the director's placeable); a fight with a requirement it cannot meet is not drawn.
// - AISpawnSmartObjectLocs brings at each connected spawn location that serves its performance's actors, each after the
// actor's m_spawnDelay and the location's m_extraSpawnDelay (a negative delay is none), by the one maker at the location's
// place and facing, with the actor's m_extraBodyScripts, the ecology's arrival graph as a door's actors have it, and the
// location's scripts; it finishes once every actor came.

// The classes the smart-object part of the runtime reads.
const (
	smartObjectsConstraint = "STUAIFightConstraint_SmartObjects"
	bonusObjectsConstraint = "STUAIFightConstraint_BonusSmartObjects"
	smartObjectClass       = "STUAISmartObjectInstanceData"
	spawnLocationClass     = "STUAISmartObjectSpawnLocationInstanceData"
	spawnLocationComponent = "STUAISmartObjectSpawnLocationComponent"
	waypointClass          = "STUWaypointInstanceData"
)

// spotRun is an AISpawnSmartObjectLocs activation: its spawn job, the actors still to come and the units that came.
type spotRun struct {
	state   *runtime.State
	key     activation
	job     int
	pending []spotActor
	units   []uint32
	actors  []uint32        // the actors it made, living or not
	riders  map[uint32]bool // the bodies its actors' own graphs made (takeRiders)
	done    bool
}

// spotActor is a performance's actor that comes at a spawn location once ready.
type spotActor struct {
	ready       float64
	roster      uint64
	cost        int
	location    graph.AIPlaceable
	performance uint64
	extraBody   data.List
	motion      bool
	arrival     data.Object
}

// placeableEntity is the entity id of a placeable of the match's map; false without the map's first entity.
func (m *Match) placeableEntity(index int) (uint32, bool) {
	first, ok := m.deps.Graphs.FirstEntity(m.maps.MapGUID)
	return 0x80000000 | uint32(first+index), ok
}

// spawnServes reports whether the mission meets an STUAISmartObjectSpawnConstraints: its difficulty window and its ruleset
// identifiers (the ones the mode's graphs made the spawning system hold).
func (m *Match) spawnServes(c data.Object) bool {
	w := m.waves
	if lo, ok := archives.DifficultyOf(data.GUID(c["m_atLeastDifficulty"])); ok && w.mission.Difficulty < lo {
		return false
	}
	if hi, ok := archives.DifficultyOf(data.GUID(c["m_atMostDifficulty"])); ok && w.mission.Difficulty > hi {
		return false
	}
	return !slices.ContainsFunc(data.Lst(c["m_requiredRulesetIdentifiers"]), func(v any) bool {
		return !slices.Contains(w.spawning.rules, data.GUID(v))
	})
}

// smartObjectsTagged are the smart objects of the map that carry the tag and are not suppressed, in chunk order.
func (m *Match) smartObjectsTagged(tag uint64) []graph.AIPlaceable {
	var out []graph.AIPlaceable
	for _, p := range m.deps.Graphs.AIPlaceables(m.maps.MapGUID) {
		so := p.Instances[smartObjectClass]
		if so != nil && !data.Truthy(so["m_debugSuppress"]) &&
			slices.ContainsFunc(data.Lst(so["m_objectLevelTargetTags"]), func(v any) bool { return data.GUID(v) == tag }) {
			out = append(out, p)
		}
	}
	return out
}

// spawnLocationsOf are the spawn locations a smart object names (m_connectedEntityRefs), in its order.
func (m *Match) spawnLocationsOf(so graph.AIPlaceable) []graph.AIPlaceable {
	all := m.deps.Graphs.AIPlaceables(m.maps.MapGUID)
	var out []graph.AIPlaceable
	for _, raw := range data.Lst(so.Instances[smartObjectClass]["m_connectedEntityRefs"]) {
		id := data.Str(data.Obj(data.Obj(raw)["m_object"])["Value"])
		for _, p := range all {
			if strings.EqualFold(p.UUID, id) && p.Instances[spawnLocationClass] != nil {
				out = append(out, p)
			}
		}
	}
	return out
}

// smartObjectPresent reports whether a smart object is in the match: its m_chanceToSpawn, drawn once a match.
func (m *Match) smartObjectPresent(so graph.AIPlaceable) bool {
	w := m.waves
	if present, drawn := w.smartObjects[so.Index]; drawn {
		return present
	}
	if w.smartObjects == nil {
		w.smartObjects = map[int]bool{}
	}
	chance := data.Float(so.Instances[smartObjectClass]["m_chanceToSpawn"])
	present := chance >= 1 || chance > 0 && m.random.FloatRange(0, 1) < chance
	w.smartObjects[so.Index] = present
	return present
}

// fightHandles are the smart-object handles a fight's smart-object constraints ask into its script's variables (the rules
// above), as values of its launch, its requirements' first and then its bonus objects'; met is false when a requirement finds
// fewer smart objects than it asks. Without draw only met is answered.
func (m *Match) fightHandles(d *directorGraph, fight data.Object, draw bool) (values []runtime.VarValue, met bool) {
	arrays := map[int]expr.Array{}
	var order []int
	add := func(req data.Object, picked []graph.AIPlaceable) {
		id := int(data.GUID(req["m_scriptArray"]) & 0xFFFF)
		if _, seen := arrays[id]; !seen {
			order = append(order, id)
		}
		for _, so := range picked {
			if entity, ok := m.placeableEntity(so.Index); ok {
				arrays[id] = append(arrays[id], expr.Entity{ID: entity})
			}
		}
	}
	taken := map[int]bool{}
	for _, class := range []string{smartObjectsConstraint, bonusObjectsConstraint} {
		for _, raw := range data.Lst(fight["m_constraints"]) {
			c := data.Obj(raw)
			if data.Str(c["$"]) != class || data.Truthy(c["m_debugSuppressThisConstraint"]) {
				continue
			}
			if class == smartObjectsConstraint {
				for _, raw := range data.Lst(c["m_requiredObjects"]) {
					req := data.Obj(raw)
					serving := m.servingSmartObjects(d, data.GUID(req["m_tag"]), taken)
					n := data.Int(req["m_num"])
					if len(serving) < n {
						return nil, false
					}
					if draw {
						add(req, m.pickSmartObjects(d, req, serving, n, taken))
					}
				}
				continue
			}
			if !draw {
				continue
			}
			for _, raw := range data.Lst(c["m_bonusObjects"]) {
				if req := data.Obj(raw); m.bonusServes(req) {
					serving := m.servingSmartObjects(d, data.GUID(req["m_tag"]), taken)
					add(req, m.pickSmartObjects(d, req, serving, min(data.Int(req["m_num"]), len(serving)), taken))
				}
			}
		}
	}
	for _, id := range order {
		values = append(values, runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: arrays[id]})
	}
	return values, true
}

// servingSmartObjects are the smart objects of the tag in the encounter's fight area that serve the mission and have not
// been taken by a constraint of this fight. INFERRED from m_encounterArea: separate encounters reuse the same tags. The
// area contains the smart object; its linked actors may enter from beyond it.
func (m *Match) servingSmartObjects(d *directorGraph, tag uint64, taken map[int]bool) []graph.AIPlaceable {
	var serving []graph.AIPlaceable
	for _, so := range m.smartObjectsTagged(tag) {
		if !taken[so.Index] && insideAreas(d.area, so.Position) &&
			m.spawnServes(data.Obj(so.Instances[smartObjectClass]["m_constraintsForSpawn"])) && m.smartObjectPresent(so) {
			serving = append(serving, so)
		}
	}
	return serving
}

// pickSmartObjects draws n of the serving smart objects for a constraint: at random, or the farthest from the director's
// placeable with m_furthestMatchInsteadOfRandom; the picked ones are taken.
func (m *Match) pickSmartObjects(d *directorGraph, req data.Object, serving []graph.AIPlaceable, n int, taken map[int]bool) []graph.AIPlaceable {
	if data.Truthy(req["m_furthestMatchInsteadOfRandom"]) {
		from := d.runner.Position
		slices.SortStableFunc(serving, func(a, b graph.AIPlaceable) int {
			return cmp.Compare(across(b.Position, from), across(a.Position, from))
		})
	} else {
		for i := len(serving) - 1; i > 0; i-- {
			k := m.random.IntRange(0, i)
			serving[i], serving[k] = serving[k], serving[i]
		}
	}
	for _, so := range serving[:n] {
		taken[so.Index] = true
	}
	return serving[:n]
}

// bonusServes reports whether a fight's bonus smart objects (STUAIBonusSingleSmartObjectConstraint) come in this draw: the
// mission meets their difficulty window and ruleset identifiers (spawnServes reads the same three fields), the mission's players
// number within m_minValidFightCardinality to m_maxValidFightCardinality, and m_chanceToAddBonus, drawn now, lets them. INFERRED
// (no client code: the class has only its data's create and construct): that a fight's cardinality is its mission's players;
// the data sets 0 to 255 on all but director 618's three All Heroes bonuses (5 to 255, under the rule 0x27CA alone).
func (m *Match) bonusServes(req data.Object) bool {
	if !m.spawnServes(req) {
		return false
	}
	players, _ := m.missionPlayers()
	if players < data.Int(req["m_minValidFightCardinality"]) || players > data.Int(req["m_maxValidFightCardinality"]) {
		return false
	}
	chance := data.Float(req["m_chanceToAddBonus"])
	return chance >= 1 || chance > 0 && m.random.FloatRange(0, 1) < chance
}

// spawnAtSmartObjects begins an AISpawnSmartObjectLocs activation (the rules above); nil while the mission has no active
// ecology yet, so that it is asked again.
func (m *Match) spawnAtSmartObjects(w *waveRun, d *directorGraph, s *runtime.State) *spotRun {
	if !w.spawning.enabled || len(w.spawning.ecologies) == 0 {
		return nil
	}
	eco := w.spawning.ecology(m.deps.Graphs)
	first, _ := m.deps.Graphs.FirstEntity(m.maps.MapGUID)
	w.spawning.lastJob++
	run := &spotRun{state: s, key: activationOf(s), job: w.spawning.lastJob}
	handles := expr.Entities(s.EvalFieldRef("m_smartObjectSpawnLocHandles", false)) // the whole list, not its first item
	for _, h := range handles {
		index := int(h&0x7FFFFFFF) - first
		for _, so := range m.deps.Graphs.AIPlaceables(m.maps.MapGUID) {
			if so.Index != index || so.Instances[smartObjectClass] == nil {
				continue
			}
			for _, loc := range m.spawnLocationsOf(so) {
				run.pending = append(run.pending, m.locationActors(eco, loc)...)
			}
		}
	}
	m.logf("director %d: %d smart objects bring %d units", d.index, len(handles), len(run.pending))
	return run
}

// locationActors are the actors a spawn location brings now: none when it does not serve or its chance fails.
func (m *Match) locationActors(eco graph.Record, loc graph.AIPlaceable) []spotActor {
	inst := loc.Instances[spawnLocationClass]
	if !m.spawnServes(data.Obj(inst["m_constraintsForSpawn"])) {
		return nil
	}
	if chance := data.Float(inst["m_chanceToSpawn"]); chance < 1 && (chance <= 0 || m.random.FloatRange(0, 1) >= chance) {
		return nil
	}
	def, ok := m.deps.Graphs.Definition(loc.Definition)
	if !ok {
		m.warnf("spawn location %d: definition %016X is not in the data", loc.Index, loc.Definition)
		return nil
	}
	performance := data.GUID(def.ComponentField(spawnLocationComponent, stuname.M_spawnPerformanceID))
	delay := max(data.Float(inst["m_extraSpawnDelay"]), 0)
	var out []spotActor
	for _, raw := range data.Lst(eco.Fields["m_spawnPerformances"]) {
		perf := data.Obj(raw)
		if data.GUID(perf["m_uniquePerformanceID"]) != performance {
			continue
		}
		for _, raw := range data.Lst(perf["m_actors"]) {
			actor := data.Obj(raw)
			roster := data.GUID(actor["m_rosterID"])
			bundle, ok := m.deps.Graphs.Record(bundleOfRoster(eco, roster))
			if !ok {
				continue
			}
			out = append(out, spotActor{ready: m.now + delay + data.Float(actor["m_spawnDelay"]), roster: roster,
				cost: data.Int(bundle.Fields[stuname.M_spawnCost]), location: loc, performance: performance,
				extraBody: data.Lst(actor["m_extraBodyScripts"]), motion: data.Truthy(actor["m_spawnAnimIsVelAuthority"]),
				arrival: data.Obj(eco.Fields["m_defaultBodySpawnPerformanceGraph"])})
		}
	}
	if len(out) == 0 {
		m.warnf("spawn location %d: performance %X brings no unit of the ecology", loc.Index, performance)
	}
	return out
}

// stepSpots brings the activation's actors that are ready, gives it its living units (m_out_Entities) and finishes it once every
// actor came; true once it is done and its activation is over, to be forgotten. An activation that ends first brings no more.
func (m *Match) stepSpots(w *waveRun, run *spotRun) bool {
	s := run.state
	on := s.Active && activationOf(s) == run.key
	if !on {
		run.pending = nil
	}
	run.pending = slices.DeleteFunc(run.pending, func(a spotActor) bool {
		if m.now < a.ready {
			return false
		}
		m.bringSpotActor(w, run, a)
		return true
	})
	m.takeRiders(w, run)
	run.units = slices.DeleteFunc(run.units, func(body uint32) bool { return !m.spawnedAlive(body) })
	if on {
		units := expr.Array{}
		for _, body := range run.units {
			units = append(units, expr.Entity{ID: body})
		}
		nodes.WriteSpawnOutput(s, "m_out_Entities", units)
		if len(run.pending) == 0 && !run.done {
			run.done = true
			s.RequestFinish(0)
		}
	}
	return !on
}

// bringSpotActor makes an actor at its spawn location and starts its scripts (the rules above).
func (m *Match) bringSpotActor(w *waveRun, run *spotRun, a spotActor) {
	body, ok := m.bringAtLocation(w, run.job, a)
	if !ok {
		return
	}
	m.auditMade(body, auditSource{request: run.state, method: auditNaked, placeable: a.location.Index, performance: a.performance})
	run.units = append(run.units, body)
	run.actors = append(run.actors, body)
	m.fightUnit(run.state.Inst, body)
}

// bringAtLocation makes a performance's actor at its spawn location by the one maker, plays its arrival and starts the location's
// scripts on it; false when the maker makes none.
func (m *Match) bringAtLocation(w *waveRun, job int, a spotActor) (uint32, bool) {
	at, yaw := a.location.Position, yawOfRotation(a.location.Rotation)
	body, ok := m.makeSpawnUnit(w, job, a.roster, at, m.playersCentre(at), yaw, true)
	if !ok {
		return 0, false
	}
	w.spawning.units = append(w.spawning.units, spawnMember{body: body, cost: a.cost})
	m.playDoorArrival(w, body, doorActor{placeable: a.location.Index, job: job, roster: a.roster, group: a.performance,
		start: at, end: at, yaw: yaw, cost: a.cost, arrival: a.arrival, extraBody: a.extraBody, motionAuthority: a.motion})
	if e := m.madeSet().Get(body); e != nil && e.Component() != nil {
		for _, raw := range data.Lst(a.location.Instances[spawnLocationClass]["m_scripts"]) {
			if _, err := m.launchOn(e.Component(), data.Obj(raw)); err != nil {
				m.warnf("spawn location %d: %v", a.location.Index, err)
			}
		}
	}
	return body, true
}

// takeRiders counts as the activation's units the bodies its actors' own graphs made: a vehicle's riders (the gunship's 0x11E0
// n33..n37, the boat's 0x13A8 CreateEntity of #14128[i]), which come with no spawn job of the request (#11035, set by 0xAF1 alone,
// is none). INFERRED (no client code runs the state): that the fight's living units (#12970) and the state's m_out_Entities count
// them, as the units the location brought.
func (m *Match) takeRiders(w *waveRun, run *spotRun) {
	if len(run.actors) == 0 {
		return
	}
	for e := range m.madeSet().Each() {
		if !e.Body || run.riders[e.ID] || !slices.Contains(run.actors, e.Maker) || e.Gone() || e.Died() {
			continue
		}
		if run.riders == nil {
			run.riders = map[uint32]bool{}
		}
		run.riders[e.ID] = true
		w.spawning.units = append(w.spawning.units, spawnMember{body: e.ID})
		run.units = append(run.units, e.ID)
		m.fightUnit(run.state.Inst, e.ID)
	}
}

// writeEncounterUnits gives each running fight its living units (#12970: those its spawn requests brought, fightUnit) and the
// director its fights' (#12969), each written when it changed.
func (m *Match) writeEncounterUnits(d *directorGraph) {
	all := expr.Array{}
	for _, f := range d.fights {
		if f.inst == nil || f.inst.Stopped {
			continue
		}
		if len(f.jobs) > 0 {
			for e := range m.madeSet().Each() {
				if e.Body && e.HasSpawnJob && slices.Contains(f.jobs, e.SpawnJob) && !f.taken[e.ID] && !e.Gone() && !e.Died() {
					if f.taken == nil {
						f.taken = map[uint32]bool{}
					}
					f.taken[e.ID] = true
					f.units = append(f.units, e.ID)
				}
			}
		}
		f.units = slices.DeleteFunc(f.units, func(body uint32) bool { return !m.spawnedAlive(body) })
		units := expr.Array{}
		for _, body := range f.units {
			units = append(units, expr.Entity{ID: body})
		}
		writeChanged(f.inst, expr.VarRef{Scope: expr.InstanceScope, ID: fightUnitsVar}, units)
		all = append(all, units...)
	}
	for _, inst := range d.runner.Comp.Instances() {
		if !inst.Stopped {
			writeChanged(inst, expr.VarRef{Scope: expr.EntityScope, ID: encounterUnitsVar}, all)
			return
		}
	}
}

// writeChanged writes a variable when its value differs.
func writeChanged(inst *runtime.Instance, ref expr.VarRef, value expr.Value) {
	if v := inst.FindVar(ref.Scope, ref.ID, false); v != nil && expr.Equal(v.Value(), value) {
		return
	}
	inst.Write(ref, true, value)
}

// fightUnit counts a unit a spawn request of the instance brought as its fight's, when the instance is a fight's script.
func (m *Match) fightUnit(inst *runtime.Instance, body uint32) {
	for _, d := range m.waves.directors {
		for _, f := range d.fights {
			if f.inst == inst {
				f.units = append(f.units, body)
			}
		}
	}
}

// PvESpawnState implements nodes.PvESpawnWorld for the map objects' world: a director's fight registers spawn requests.
func (h objectHost) PvESpawnState(s *runtime.State, on bool) { missionFacts(h).PvESpawnState(s, on) }
