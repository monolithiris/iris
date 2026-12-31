// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// normalDifficulty is the difficulty identifier of Normal (0x195E), which 0x100B's master #6751 holds on the Normal card.
const normalDifficulty = 0x0D8000000000195E

// rosterUnit is a unit made as a payload script's CreateEntity makes it (0x113F n9: m_aiEcologyRosterEntryID, m_spawnJobID,
// m_aiDifficulty, m_explicitSpawnTeam 1), in a Retribution match at its play stage, whose 0x100B n147 made the ecology
// 0x0AB...02 active: its body, its body's controller and the client box of the match's player, after a second.
func rosterUnit(t *testing.T, roster uint64, job int) (a *bench, body, controller *entities.Entity, p *Player) {
	t.Helper()
	a, p = retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	if ecology, ok := a.m.activeEcologyRecord(); !ok || ecology.GUID != 0x0AB0000000000002 {
		t.Fatalf("the active ecology is %X (%v), want 0x0AB...02 of 0x100B n147", ecology.GUID, ok)
	}
	viewOf(t, a, p)
	a.ackDelay(p, pingTrip, nil)
	at := p.feet()
	id, ok := modeMaker{a.m}.MakeEntity(nodes.Making{Maker: GameModeEntity, RosterEntry: roster, SpawnJob: job, HasSpawnJob: true,
		Difficulty: normalDifficulty, HasTeam: true, Team: 1, Position: expr.Vec3{X: at[0] + 20, Y: at[1], Z: at[2]}})
	if !ok {
		t.Fatalf("roster %X made nothing", roster)
	}
	a.run(1)
	body = a.m.made.Get(id)
	for _, e := range a.m.made.Entities() {
		if e.Pawn == id {
			controller = e
		}
	}
	if body == nil || controller == nil {
		t.Fatalf("roster %X: body %v, controller %v", roster, body != nil, controller != nil)
	}
	return a, body, controller, p
}

// checkRosterUnit checks a roster unit: its body and controller definitions, the controller's graphs running, its profile's values
// answering its graphs' tuning asks, the ecology-wide body script 0x11A0 on the body, the job on the body alone, and the client
// told the controller possesses the body (checkUnitShown).
func checkRosterUnit(t *testing.T, a *bench, p *Player, body, controller *entities.Entity, bodyDef, controllerDef uint64, graphs []int, job int) {
	t.Helper()
	if body.Definition != bodyDef || controller.Definition != controllerDef {
		t.Fatalf("body %X on controller %X, want %X on %X", body.Definition, controller.Definition, bodyDef, controllerDef)
	}
	for _, g := range graphs {
		if controller.Component() == nil || controller.Component().Running(g) == nil {
			t.Errorf("the controller does not run %#x", g)
		}
	}
	if s := body.Script(); s == nil || s.Comp.Running(0x11A0) == nil {
		t.Error("the body does not run the ecology-wide body script 0x11A0")
	}
	profile, err := a.m.deps.Graphs.AIDifficultyProfile(controllerDef, normalDifficulty)
	if err != nil || len(profile) == 0 {
		t.Fatalf("no Normal profile of %X: %v", controllerDef, err)
	}
	tuning, _ := controller.Component().World.(interface{ Setting(int) expr.Value })
	for key, want := range profile {
		if got := tuning.Setting(int(key & 0xFFFFFFFF)); expr.Float(got) != want {
			t.Errorf("the controller's tuning %X is %v, want the profile's %v", key, got, want)
		}
	}
	if !body.HasSpawnJob || body.SpawnJob != job || controller.HasSpawnJob {
		t.Errorf("job: body %v %d, controller %v; want the body's %d alone", body.HasSpawnJob, body.SpawnJob, controller.HasSpawnJob, job)
	}
	if team, ok := body.TeamIndex(); !ok || team != 1 {
		t.Errorf("the body's team %d (%v), want 1", team, ok)
	}
	if got := expr.ToInt(a.m.mode.Comp.World.Native(expr.Config{"$": "STUConfigVarGetNumAISpawnDataEntities"}, nil), -1); got != 1 {
		t.Errorf("AI spawn data entities %d, want the unit's 1", got)
	}
	checkUnitShown(t, a, a.boxes[p], "roster unit", body.ID, controller.ID, bodyDef, 0)
}

// Catches: a payload script's CreateEntity (0x113F n9: a roster id and a spawn job, no hero, no definition) making nothing. A
// Trooper from roster 0x2DBF of Retribution's active ecology (bundle 0x06B...0C, hero 0x1AC) is the made body 0x1D40 possessed by
// its controller 0x1D41, which runs its five graphs (0x142A, 0x11E3, 0x0E5C, 0x0C83, 0x102F) with the Normal profile 0x0B5...6C;
// the body runs the ecology's 0x11A0 and carries the job.
func TestATrooperFromItsRosterEntryIsItsBodyOnItsController(t *testing.T) {
	a, body, controller, p := rosterUnit(t, 0x0D80000000002DBF, 5)
	checkRosterUnit(t, a, p, body, controller, 0x0400000000001D40, 0x0400000000001D41, []int{0x142A, 0x11E3, 0x0E5C, 0x0C83, 0x102F}, 5)
}

// The same for the Enforcer: roster 0x3037 (bundle 0x06B...14, hero 0x1CE) is the body 0x2279 on its controller 0x227A, which
// runs 0x142A, 0x0E5C, 0x0C83, 0x13E9 and 0x13EA.
func TestAnEnforcerFromItsRosterEntryIsItsBodyOnItsController(t *testing.T) {
	a, body, controller, p := rosterUnit(t, 0x0D80000000003037, 9)
	checkRosterUnit(t, a, p, body, controller, 0x0400000000002279, 0x040000000000227A, []int{0x142A, 0x0E5C, 0x0C83, 0x13E9, 0x13EA}, 9)
}
