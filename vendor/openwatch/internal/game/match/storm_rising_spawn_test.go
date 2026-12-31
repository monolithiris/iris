// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: Storm Rising's units made as AI players of their heroes (a bot slot each, a hand command path on the authored
// controller) rather than by the one maker, and the request's fields the service left unread. Each unit 0x1B31's garage requests
// make is the made body of its roster entry of the active ecology 0x0AB0000000000008 on its made controller (rostermaker.go):
// of team 1, carrying its request's job; its body runs the ecology's m_ecologyWideBodyScripts 0x11A0 (DATA, both ecologies);
// STUConfigVarGetAIOwningSpawnFountain of the unit is the request's m_srcSpawnFountain (0x1B31 n1: FindEntity of tag 0x06F3), and the request's lifetime counts its
// cost (m_useEncounterCostTowardBudget 1 on every request of 0x1B31).
func TestStormRisingsSpawnJobsMakeTheirUnitsByTheOneMaker(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	a.onTick = func() { a.keepAlive(players) }
	a.stormToPlay(players)
	a.run(2)
	units := a.stormUnits()
	if len(units) == 0 {
		t.Fatal("the garage requests made no unit")
	}
	jobs := map[int]*spawnJob{}
	for _, j := range a.m.waves.spawning.outputs {
		jobs[j.id] = j
	}
	for _, u := range units {
		control := a.unitControl(u)
		if !u.Body || control == nil || a.m.madeTeam(u) != 1 {
			t.Fatalf("%s: body %v, controller %v, team %d", u.Name(), u.Body, control != nil, a.m.madeTeam(u))
		}
		if _, _, ok := a.m.made.AIOf(u.ID); !ok {
			t.Errorf("%s: its controller runs no AI engine", u.Name())
		}
		j := jobs[u.SpawnJob]
		if !u.HasSpawnJob || j == nil || !slices.ContainsFunc(j.units, func(m spawnMember) bool { return m.body == u.ID }) {
			t.Errorf("%s: job %d (%v) does not hold it", u.Name(), u.SpawnJob, u.HasSpawnJob)
			continue
		}
		if j.spent <= 0 {
			t.Errorf("%s: its request's lifetime counted no cost", u.Name())
		}
		if u.Component().Running(0x11A0) == nil {
			t.Errorf("%s: its body does not run the ecology-wide 0x11A0", u.Name())
		}
		// the fountain the request names (0x1B31 n1, n2: FindEntity of tag 0x06F3 / 0x06F4), as the mode world finds it; no
		// placeable the server makes carries either tag, so it is no entity there
		want := expr.ToEntity(j.state.EvalField("m_srcSpawnFountain", false))
		member := j.units[slices.IndexFunc(j.units, func(m spawnMember) bool { return m.body == u.ID })]
		if member.fountain != want {
			t.Errorf("%s: fountain %08X, its request names %08X", u.Name(), member.fountain, want)
		}
		if got, ok := a.m.spawnFountain(control.ID); ok != (want != 0) || got != want {
			t.Errorf("%s: its controller's fountain %08X (%v), want %08X", u.Name(), got, ok, want)
		}
	}
}
