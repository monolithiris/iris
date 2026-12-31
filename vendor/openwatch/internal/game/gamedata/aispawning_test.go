// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gamedata_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
)

// retributionMap is Retribution's map (002), whose entity chunk places the mission's directors and spawners.
const retributionMap = 0x080000000000079F

// Catches: the map chunk's AI instance data dropped by the decoder (it decoded every placeable's instance blobs and kept only a
// tagged spawner's STUAIPvESpawnComponentInstanceData, 13 of the 39), so Retribution's directors, smart objects and spawners
// were read only through an extracted data file. The graph data holds, for Retribution's map: 11 directors (definition 0x2012,
// STUECAIEncounterInstanceData, m_encounterScript 0x1289) with 61 fights (59 on 0x128A, 2 on 0x1429) and 84 constraints; 39 PvE
// spawners (doors 0x23ED x19, side doors 0x2314 x7, windows 0x23D7 x6, boats 0x22E8 x4, dropships 0x22EF x2, 0x1EB8 x1); 66
// smart objects (0x20D8), 91 spawn locations and 168 waypoints, the last two the clients' own placeables. DATA: the same
// directors, fight ids, fight overrides (725 values), spawners' harnesses and places and smart objects' spots as the map's
// extraction (data/retribution_encounter_174.json).
func TestRetributionsMapHoldsItsDirectorsAndSpawners(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	classes := map[string]int{}
	spawners := map[uint64]int{}
	fights, constraints := 0, 0
	scripts := map[uint64]int{}
	for _, p := range store.AIPlaceables(retributionMap) {
		for class := range p.Instances {
			classes[class]++
		}
		if p.Instances["STUAIPvESpawnComponentInstanceData"] != nil {
			spawners[p.Definition]++
		}
		encounter := p.Instances["STUECAIEncounterInstanceData"]
		if encounter == nil {
			continue
		}
		if p.Definition != 0x0400000000002012 || p.Client != 0 {
			t.Errorf("director %d: definition %016X client %d, want 0x2012 made by the server", p.Index, p.Definition, p.Client)
		}
		if g := data.GUID(data.Obj(encounter["m_encounterScript"])["m_graph"]); g != 0x0580000000001289 {
			t.Errorf("director %d: encounter script %016X, want 0x1289", p.Index, g)
		}
		for _, f := range data.Lst(encounter["m_fights"]) {
			fight := data.Obj(f)
			fights++
			constraints += len(data.Lst(fight["m_constraints"]))
			scripts[data.GUID(data.Obj(fight["m_fightScript"])["m_graph"])]++
			if data.GUID(fight["m_fightTypeID"]) == 0 {
				t.Errorf("director %d: a fight with no m_fightTypeID", p.Index)
			}
		}
	}
	want := map[string]int{"STUECAIEncounterInstanceData": 11, "STUAIPvESpawnComponentInstanceData": 39, "STUAISmartObjectInstanceData": 66,
		"STUAISmartObjectSpawnLocationInstanceData": 91, "STUWaypointInstanceData": 168}
	for class, n := range want {
		if classes[class] != n {
			t.Errorf("%d placeables with %s, want %d", classes[class], class, n)
		}
	}
	if fights != 61 || constraints != 84 || scripts[0x058000000000128A] != 59 || scripts[0x0580000000001429] != 2 {
		t.Errorf("%d fights, %d constraints, scripts %v; want 61, 84, 0x128A x59 and 0x1429 x2", fights, constraints, scripts)
	}
	for definition, n := range map[uint64]int{0x04000000000023ED: 19, 0x0400000000002314: 7, 0x04000000000023D7: 6, 0x04000000000022E8: 4,
		0x04000000000022EF: 2, 0x0400000000001EB8: 1} {
		if spawners[definition] != n {
			t.Errorf("%d spawners of %016X, want %d", spawners[definition], definition, n)
		}
	}
	for _, g := range []int{0x1289, 0x128A, 0x1429} {
		if store.Graph(g) == nil {
			t.Errorf("no graph %#x", g)
		}
	}
}

// Catches: a smart object's spawn location's definition left out of the graph data. The spawn locations are the clients' own
// placeables, so their definitions were never queued, and what a fight's smart-object constraint spawns at one, its
// STUAISmartObjectSpawnLocationComponent's m_spawnPerformanceID, was read only through an extracted data file. DATA: Retribution's
// 91 spawn locations stand on seven definitions, each naming one performance of the ecology 0x0AB...02 (0x20D9 the Trooper's
// 0x3157, 0x20DB 0x31FD, 0x20DC 0x31FE, 0x20DD 0x31FB, 0x20DF 0x31FC, 0x20F4 the gunship's 0x320F, 0x2493 the boat's 0x3759).
func TestASpawnLocationsDefinitionNamesItsPerformance(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	want := map[uint64]uint64{0x20D9: 0x3157, 0x20DB: 0x31FD, 0x20DC: 0x31FE, 0x20DD: 0x31FB, 0x20DF: 0x31FC, 0x20F4: 0x320F, 0x2493: 0x3759}
	seen := map[uint64]bool{}
	for _, p := range store.AIPlaceables(retributionMap) {
		if p.Instances["STUAISmartObjectSpawnLocationInstanceData"] == nil {
			continue
		}
		seen[p.Definition&0xFFFF] = true
		def, ok := store.Definition(p.Definition)
		got := data.GUID(def.ComponentField("STUAISmartObjectSpawnLocationComponent", "m_spawnPerformanceID"))
		if !ok || got != 0x0D80000000000000|want[p.Definition&0xFFFF] {
			t.Errorf("spawn location %d: definition %016X held %v, performance %016X; want %X", p.Index, p.Definition, ok, got,
				want[p.Definition&0xFFFF])
		}
	}
	if len(seen) != len(want) {
		t.Errorf("spawn locations on definitions %v, want the seven of %v", seen, want)
	}
}

// Catches: the spawn payloads (STUAISpawnPayload, 0DC) an old-form spawn request names left out of the graph data, and with them
// the graphs that make their units: the record queue did not follow a request's m_availableEncounters. Retribution's 0x128A and
// 0x105C name 11 payloads (0x0DB...2C, 33, 34, 40, 41, 43, 44, 45, 46, 47, 48); each makes its units by 0x113F, but the
// Assassin's 0x40 by 0x13CE. DATA (the second XML decode, 0DC): 0x34 is three of roster 0x2DBF (the Trooper), naked; 0x47 one of
// 0x2F3C; extra flow -999..999 on all.
func TestRetributionsSpawnRequestsHoldTheirPayloadsAndPayloadScripts(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	scripts := map[uint64]int{}
	for _, index := range []uint64{0x2C, 0x33, 0x34, 0x40, 0x41, 0x43, 0x44, 0x45, 0x46, 0x47, 0x48} {
		guid := 0x0DB0000000000000 | index
		r, ok := store.Record(guid)
		if !ok || r.Class != "STUAISpawnPayload" {
			t.Errorf("payload %016X: held %v, class %q", guid, ok, r.Class)
			continue
		}
		scripts[data.GUID(data.Obj(r.Fields["m_spawnScript"])["m_graph"])]++
		for _, s := range data.Lst(r.Fields["m_slices"]) {
			slice := data.Obj(s)
			if data.Float(slice["m_extraConstrainedMinFlow"]) != -999 || data.Float(slice["m_extraConstrainedMaxFlow"]) != 999 {
				t.Errorf("payload %016X: extra flow %v..%v, want -999..999", guid, slice["m_extraConstrainedMinFlow"], slice["m_extraConstrainedMaxFlow"])
			}
		}
	}
	if scripts[0x058000000000113F] != 10 || scripts[0x05800000000013CE] != 1 {
		t.Errorf("payload scripts %v, want 0x113F x10 and 0x13CE x1", scripts)
	}
	trooper, _ := store.Record(0x0DB0000000000034)
	unit := data.Obj(data.Obj(data.Lst(trooper.Fields["m_slices"])[0])["m_requirement"])
	if data.GUID(unit["m_rosterID"]) != 0x0D80000000002DBF || data.Int(unit["m_minCount"]) != 3 || data.Int(unit["m_maxCount"]) != 3 {
		t.Errorf("payload 0x34's unit %v, want three of roster 0x2DBF", unit)
	}
	for _, g := range []int{0x113F, 0x13CE} {
		if store.Graph(g) == nil {
			t.Errorf("no payload script %#x", g)
		}
	}
}

// Catches: a roster id of an ecology not resolved to its unit. Retribution's ecology 0x0AB...02 gives roster 0x2DBF the bundle
// 0x06B...0C (the Trooper: hero 0x1AC, cost 100) and 0x3037 the bundle 0x06B...14 (the Enforcer: hero 0x1CE, cost 100), with the
// ecology-wide body script 0x11A0 and no specific controller; a roster id the ecology does not list resolves to nothing.
func TestARosterEntryOfAnEcologyIsItsHeroBundle(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	const ecology = 0x0AB0000000000002
	for roster, want := range map[uint64]struct{ bundle, hero uint64 }{
		0x0D80000000002DBF: {0x06B000000000000C, 0x02E00000000001AC},
		0x0D80000000003037: {0x06B0000000000014, 0x02E00000000001CE},
	} {
		u, ok := store.RosterUnit(ecology, roster)
		if !ok || u.Bundle != want.bundle || u.Hero != want.hero || u.Cost != 100 || u.Controller != 0 {
			t.Errorf("roster %X: %+v (%v), want bundle %X hero %X cost 100", roster, u, ok, want.bundle, want.hero)
		}
		if len(u.BodyScripts) != 1 || u.BodyScripts[0].Graph != 0x11A0 || len(u.ControllerScripts) != 0 {
			t.Errorf("roster %X: body scripts %+v, controller scripts %+v; want 0x11A0 and none", roster, u.BodyScripts, u.ControllerScripts)
		}
	}
	if _, ok := store.RosterUnit(ecology, 0x0D80000000000001); ok {
		t.Error("a roster id the ecology does not list resolved")
	}
}
