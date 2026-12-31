// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// payloadSpawnMessage is the message a spawn payload's script waits on (025:862: 0x113F n0 and 0x13CE n0), payloadJobParam its
// job id (0A4:483, the scripts' #11035), payloadHandlesParam its spawner handles (0A4:491, #11231) and payloadRosterParam its
// roster ids (0A4:4B1, #11888).
const (
	payloadSpawnMessage = 0x0240000000000862
	payloadJobParam     = 0x483
	payloadHandlesParam = 0x491
	payloadRosterParam  = 0x4B1
)

// A spawn payload's script with nothing to make reports its job complete at once: Retribution's payload script 0x113F (played by
// the payloads 0DB:2C, 33, 34, ...) and 0x13CE (0DB:40) take 025:862 at n0, and with no spawner handle (n5) and no roster id (n6)
// go to n1, STUStatescriptActionEncounterSpawnsComplete of the job the message named (m_jobID #11035).
// Catches: the action run as the plain base state (no factory), so the spawn service is never told the job ended.
func TestAPayloadScriptWithNothingToMakeReportsItsJobComplete(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	for _, index := range []int{0x113F, 0x13CE} {
		g := store.Graph(index)
		if g == nil {
			t.Fatalf("graph %#x not in the data", index)
		}
		w := &orderWorld{}
		c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: w, Registry: nodes.New(), Graphs: store})
		if _, err := c.Create(g, runtime.NoID, nil, -1, nil, true); err != nil {
			t.Fatal(err)
		}
		c.RunFrame(0, nil)
		params := &runtime.Params{ByID: map[int]expr.Value{payloadJobParam: 7, payloadHandlesParam: expr.Array{}, payloadRosterParam: expr.Array{}}}
		if c.SendMessage(payloadSpawnMessage, params, 1) == 0 {
			t.Fatalf("graph %#x: nothing took 025:862", index)
		}
		c.RunFrame(1, nil)
		// 0x113F n5: != 0 in typed equality, so it first orders a no-handle activation.
		if index == 0x113F && (len(w.orders) == 0 || w.orders[0].Class != nodes.ActivatePvESpawnerClass ||
			expr.ToEntity(w.orders[0].Fields["m_spawnerHandle"]) != expr.InvalidEntity) {
			t.Errorf("graph %#x: the engine was told %+v, want a no-handle activation first", index, w.orders)
		}
		var done []nodes.Order
		for _, o := range w.orders {
			if o.Class == nodes.EncounterSpawnsCompleteClass {
				done = append(done, o)
			}
		}
		if len(done) != 1 || expr.Int(done[0].Fields["m_jobID"]) != 7 || done[0].Source != 1 {
			t.Errorf("graph %#x: the engine was told %+v, want one job 7 complete from entity 1", index, w.orders)
		}
	}
}

// A spawn payload's script given a spawner handle asks the service to open it for its job and the attackers' team: 0x113F n5
// (a handle at all) -> n13 -> n3, STUStatescriptActionActivatePvESpawner {m_forSpawnJob #11035, m_spawnerHandle #11231[#39], m_forTeam 1}.
// Catches: the action run as the plain base state, so the payload's spawner is never opened.
func TestAPayloadScriptWithASpawnerAsksForItToOpen(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	g := store.Graph(0x113F)
	if g == nil {
		t.Fatal("graph 0x113F not in the data")
	}
	w := &orderWorld{}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: w, Registry: nodes.New(), Graphs: store})
	if _, err := c.Create(g, runtime.NoID, nil, -1, nil, true); err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	params := &runtime.Params{ByID: map[int]expr.Value{payloadJobParam: 7, payloadHandlesParam: expr.Array{expr.Entity{ID: 42}}, payloadRosterParam: expr.Array{}}}
	c.SendMessage(payloadSpawnMessage, params, 1)
	c.RunFrame(1, nil)
	for _, o := range w.orders {
		if o.Class == nodes.ActivatePvESpawnerClass {
			if expr.Int(o.Fields["m_forSpawnJob"]) != 7 || expr.ToEntity(o.Fields["m_spawnerHandle"]) != 42 {
				t.Errorf("the spawner order carries %+v", o.Fields)
			}
			return
		}
	}
	t.Errorf("the engine was told %+v, want a spawner opened", w.orders)
}
