// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
)

// retributionOnTheMap is retributionBench on the map's own collision and navigation (the install's), which the walkable point
// search a naked spawn reads needs; the test is skipped without the install.
func retributionOnTheMap(t *testing.T, card uint64) (*bench, *Player) {
	t.Helper()
	lib := gameModels(t)
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Retribution")
	}
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	if lib.NavigationNow(game.MapGUID) == nil {
		t.Skip("the map's navigation did not load")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, card, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	return a, p
}

// toRendezvous plays the mission to its rendezvous phase (0x105C's objective 2, under which 0x9E4 is held): the player is
// moved to the first area, completes it, and the breach's charge is written full. ASSISTED: the test moves the player and
// fills the charge; it proves no ordinary play.
func toRendezvous(t *testing.T, a *bench, p *Player) {
	t.Helper()
	a.runToPlay()
	a.live(2, p)
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	p.mover.Position = [3]float64{-91, 3.15, -100.5}
	a.live(1, p)
	for range 3 {
		frame := commandsOf(p) + 1
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = at
		a.run(0.016)
	}
	a.live(2, p)
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, 1.0)
	a.live(3, p)
	if phase := a.m.objectivePhase(a.m.waves); phase != archives.PhaseRendezvous {
		t.Fatalf("phase %d, not the rendezvous", phase)
	}
}

// Catches: an old-form spawn request (STUStatescriptStateRegisterSpawnRequest with no m_spawnRequest and its payloads in
// m_availableEncounters) made nothing: the one spawn service returned early on it and Retribution's request service read only
// the new form. 0x105C n148 draws payload 0x0DB...2C (two of roster 0x2DBF) or 0x0DB...33 (one of 0x2DBF, one of 0x3037) at
// weights 1 and 0.75 until its living cost reaches its m_requestedSpawnCost (two or three hundred, a draw), each unit costing
// its bundle's 100; each unit is a made body of team 1 carrying the request's spawn job, made by the one maker
// (rostermaker.go) as Uprising's and Storm Rising's requests make theirs, and the request's m_spawnedEntities (#10647) lists
// them.
//
// n148 begins in the rendezvous once a director has told the mode 0xA14 with its parameter 0x5A2 true (0x1289 n37/n38 send
// their #13973 in it; 0x105C's entry n131 takes it into #13973, then n149 -> n164 -> n165 -> n150 -> n148 while #10647 is empty;
// n149's false plug aborts n148, DATA). The test sends that message as 0x1289 would instead of playing a director to it:
// ASSISTED. The units are the payload's script's (0x113F, made on 0x862 from the spawn service).
func TestAnOldFormSpawnRequestMakesItsPayloadsUnitsAsMadeBodies(t *testing.T) {
	const directorDoneParam, spawned = 0x5A2, 10647
	a, p := retributionOnTheMap(t, guidname.CardRetributionStoryNormal)
	log := &auditLog{}
	a.m.deps.Log = log
	a.m.deps.Settings.StateTrace = true
	toRendezvous(t, a, p)
	a.m.modeMessage(guidname.MessageDirectorDone, &runtime.Params{ByID: map[int]expr.Value{directorDoneParam: true}}, GameModeEntity)
	a.live(4, p)
	var bodies []uint32
	trooper, _ := objectHost{a.m}.HeroBody(guidname.HeroTrooper)
	troopers := 0
	for e := range a.m.madeSet().Each() {
		if e.Body && e.HasSpawnJob && a.m.madeTeam(e) == 1 {
			bodies = append(bodies, e.ID)
			if e.Definition == trooper {
				troopers++
			}
		}
	}
	if len(bodies) == 0 {
		t.Fatal("no made body of team 1 with a spawn job four seconds into the rendezvous: 0x105C n148 made nothing")
	}
	if troopers == 0 || len(bodies) > 4 {
		t.Errorf("%d made units, %d of them the Trooper's body %X: want two to four (a budget of 200 or 300 in payloads of 200), the Trooper in each", len(bodies), troopers, trooper)
	}
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	v := obj.FindVar(expr.InstanceScope, spawned, false)
	if v == nil || len(expr.Entities(v.Value())) != len(bodies) {
		t.Errorf("n148's m_spawnedEntities #10647 is %v, want the %d units", v, len(bodies))
	}
	// the payload's own script made them: 0x113F's EncounterSpawnsComplete (n1) of their job, on the request's entity (the mode)
	jobs := map[int]bool{}
	for _, o := range a.m.Orders() {
		if o.Class == nodes.EncounterSpawnsCompleteClass && o.Source == GameModeEntity {
			jobs[expr.Int(o.Fields["m_jobID"])] = true
		}
	}
	for _, body := range bodies {
		e := a.m.made.Get(body)
		if !jobs[e.SpawnJob] {
			t.Errorf("unit %08X of job %d: no payload script ended that job (orders' jobs %v): the service made it itself", body, e.SpawnJob, jobs)
		}
		lines := log.find("spawn", map[string]string{"entity": fmt.Sprintf("0x%08X", body)})
		if len(lines) != 1 || lines[0]["graph"] != "105C" || lines[0]["node"] != "148" ||
			lines[0]["method"] != "naked" || lines[0]["made"] != fmt.Sprintf("0x%016X", e.Definition) {
			t.Errorf("unit %08X: audit spawns %v, want one naked spawn attributed to 0x105C n148", body, lines)
		}
	}
}

// At director 1422 the three All Heroes middle fights author a positive #12660 (request finish cost) and #13760 true.
// Graph 0x128A n10/n24/n28/n31/n58 passes #12660 as m_finishAfterSpawnOverCost and !#13760 as
// m_useEncounterCostTowardBudget. Finishing the request lets its end plug set #12874, so the fight can end after the units die.
// ASSISTED: the player is invulnerable, moved to the encounter, and the test kills the units.
func TestAnAllHeroesFightEndsAfterItsOldFormRequestSpendsItsFinishCost(t *testing.T) {
	a, p := retributionOnTheMap(t, guidname.CardRetributionAllHeroesNormal)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	toRendezvous(t, a, p)
	d := graphDirector(t, a, 1422)
	box := d.trigger[0]
	p.mover.Relocate(walkableIn(t, a.m, archives.Box{Rotation: box.Rotation, Centre: box.Centre, Half: box.Half}))
	var request *legacyJob
	for end := a.now + 90; a.now < end && !d.done; {
		a.live(0.5, p)
		for _, job := range a.m.waves.legacy {
			if job.state.Inst.Comp == d.runner.Comp && !expr.Truthy(job.state.EvalField("m_useEncounterCostTowardBudget", false)) &&
				expr.Int(job.state.EvalField("m_finishAfterSpawnOverCost", false)) > 0 {
				request = job
			}
		}
		for _, unit := range madeFoes(a, 0) {
			a.m.scriptHealth(unit.ID, -1e6)
		}
	}
	if request == nil {
		t.Fatal("director 1422 never registered its All Heroes middle fight's request")
	}
	finish := expr.Int(request.state.EvalField("m_finishAfterSpawnOverCost", false))
	if !d.done || request.spent < finish {
		t.Errorf("director done %v, request spent %d of %d", d.done, request.spent, finish)
	}
}

// Catches: a payload's own script (STUAISpawnPayload m_spawnScript) never run, so a black door was opened by the service as it
// drew the payload instead of by the script's ActivatePvESpawner; a fight's black-door subset held its requests to doors none
// of them may open, and never opened by the fight itself; and no test held a request to its finish-after bound or its areas: a
// fight's areas (0x128A's #13686, the director's override: a list of entity references to AI hint volumes, whose
// STUECAIHintVolumeInstanceData m_area is the map area) evaluated to nothing, so no request kept to them.
//
// DATA: the breach's director 618 runs its fights on 0x128A, each with a black-door constraint that activates its entire subset
// (doors whose m_restrictToAISpawnRequests is 0), #13686 one hint volume, #12689 700 or 800 and #12660 300 or 600 (fights 2
// to 6). 0x128A's requests n24 and n28 draw the black-door payloads 0x0DB...43 (three Troopers) and 44 among the naked ones,
// and consider only the doors kept for spawn requests (m_onlyConsiderAISpawnRequestBlackDoors); every payload plays 0x113F,
// which opens its handles' spawners (ActivatePvESpawner, n3) before it makes its roster ids' units (CreateEntity, n9) and ends
// (EncounterSpawnsComplete, n1).
//
// ASSISTED: the player is invulnerable and places the breach's charge (placeBreach), and the first payload of the first request
// of a fight is 0x0DB...43, chosen by the test instead of the weights' draw; it proves no ordinary play.
func TestABreachFightsOldFormRequestsRunTheirPayloadScriptsDoorsAndBounds(t *testing.T) {
	const doorPayload = 0x0DB0000000000043
	a, p := retributionOnTheMap(t, guidname.CardRetributionStoryNormal)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.runToPlay()
	a.live(2, p)
	d := graphDirector(t, a, 618)
	a.placeBreach(p)
	payload, ok := a.m.deps.Graphs.Record(doorPayload)
	if !ok {
		t.Fatal("payload 0x0DB...43 is not in the data")
	}
	fightOf := func(inst *runtime.Instance) *fightRun {
		for _, f := range d.fights {
			if f.inst == inst {
				return f
			}
		}
		return nil
	}
	var chosen *legacyJob
	var boxes []graph.Box
	jobs := map[*legacyJob]bool{}
	fights := map[*fightRun]bool{}
	for end := a.now + 150; a.now < end; {
		a.live(0.25, p)
		for _, f := range d.fights {
			fights[f] = true
		}
		for _, j := range a.m.waves.legacy {
			jobs[j] = true
			if chosen == nil && fightOf(j.state.Inst) != nil && j.payload == nil && j.state.Active && !j.ended {
				chosen, boxes = j, a.m.restrictAreas(a.m.requestAreas(j.state))
				a.m.beginLegacyPayload(a.m.waves, j, a.m.waves.spawning.ecology(a.m.deps.Graphs), payload)
				if j.payload == nil {
					t.Fatal("payload 0x0DB...43 did not begin: no black door serves the fight's request")
				}
			}
		}
	}
	if chosen == nil {
		t.Fatal("no fight of director 618 registered an old-form request in 150 s of the breach")
	}
	if len(boxes) == 0 {
		t.Error("the fight's request keeps to no area: #13686's hint volume named none")
	}
	opened := map[int][]uint32{}
	completed := map[int]bool{}
	for _, o := range a.m.Orders() {
		switch o.Class {
		case nodes.ActivatePvESpawnerClass:
			// a payload with no door hands its script no handle; 0x113F n5 (#11231 != 0) still runs n3 once with none (0)
			if handle := expr.ToEntity(o.Fields["m_spawnerHandle"]); handle != 0 {
				job := expr.Int(o.Fields["m_forSpawnJob"])
				opened[job] = append(opened[job], handle)
			}
		case nodes.EncounterSpawnsCompleteClass:
			completed[expr.Int(o.Fields["m_jobID"])] = true
		}
	}
	if !completed[chosen.id] {
		t.Fatalf("the chosen payload's script never ended its job %d: the script did not run", chosen.id)
	}
	doors := opened[chosen.id]
	if len(doors) != 1 {
		t.Fatalf("the script opened the spawners %X for job %d, want one black door", doors, chosen.id)
	}
	index := int(doors[0]&0x7FFFFFFF) - a.m.firstEntity()
	for _, pt := range a.m.deps.Graphs.Points(a.m.maps.MapGUID) {
		if pt.Index == index && (pt.PvESpawner == nil || !data.Truthy(pt.PvESpawner["m_restrictToAISpawnRequests"]) || !insideAreas(boxes, pt.Position)) {
			t.Errorf("the door opened, placeable %d, is not a black door kept for spawn requests within the request's areas", index)
		}
	}
	came := 0
	for _, u := range chosen.units {
		if e := a.m.made.Get(u.body); e != nil && e.SpawnJob == chosen.id {
			came++
		}
	}
	if came < 3 && chosen.spent < 300 {
		t.Errorf("%d units of job %d came, want the payload's three through the door", came, chosen.id)
	}
	finished := false
	for j := range jobs {
		// a request whose state ended (legacyRequestState drops it) once what it brought reached its m_finishAfterSpawnOverCost
		if finish := expr.Int(j.state.EvalField("m_finishAfterSpawnOverCost", false)); finish > 0 && j.spent >= finish && !slices.Contains(a.m.waves.legacy, j) {
			finished = true
		}
	}
	if !finished {
		t.Error("no request reached its finish-after bound (#12660) and ended")
	}
	subsetUnits := 0
	for f := range fights {
		subsetUnits += len(f.taken)
	}
	if subsetUnits == 0 {
		t.Error("no fight's own black-door subset brought a unit counted as the fight's")
	}
}

// A naked spawn's walkable points (walkableAround) are answered from the tick after the search's ask on, once the search is done:
// the tick never waits for a search still out. One still out on a tick after its ask is late and serves a place of the same walk
// within reachShare metres; one done in time serves no other place.
// Catches: the tick waiting for the search, an answer on the ask's own tick, a moving place left to begin a search of its own
// (a late search not shared), a search shared too far, across walks or when it was in time.
func TestAWalkablePointSearchIsAnsweredOnceDoneAndNeverWaitedFor(t *testing.T) {
	t.Parallel()
	s := &reachSearch{done: make(chan struct{}), points: []nodes.WalkPoint{{Travel: 3}}, tick: 10, travel: 40}
	inTime := &reachSearch{done: make(chan struct{}), tick: 10, from: [3]float32{0, 0, 50}, travel: 40}
	close(inTime.done)
	m := &Match{tick: 11, reachSearches: map[reachKey]*reachSearch{{travel: 40}: s, {travel: 41}: inTime}}
	answered := make(chan bool, 1)
	go func() { _, ok := s.answer(11); answered <- ok }()
	select {
	case ok := <-answered:
		if ok {
			t.Fatal("answered while its search is out")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the tick waits for the search")
	}
	if m.lateSearch([3]float32{1, 0, 1}, 40) != s {
		t.Fatal("a place 1.4 m from a late search of its walk does not share it")
	}
	if m.lateSearch([3]float32{3, 0, 0}, 40) != nil || m.lateSearch([3]float32{1, 0, 0}, 35) != nil || m.lateSearch([3]float32{0, 0, 51}, 40) != nil {
		t.Fatal("a search shared 3 m off, across walks or after it was done in time")
	}
	close(s.done)
	if _, ok := s.answer(10); ok {
		t.Fatal("answered on its ask's own tick")
	}
	if points, ok := s.answer(11); !ok || len(points) != 1 {
		t.Fatalf("once done: %v, %v; want its one point", points, ok)
	}
}
