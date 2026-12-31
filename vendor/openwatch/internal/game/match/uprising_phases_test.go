// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches: the three hacks not playing from the original graphs: 0xD48 names each terminal in turn (#9451, tags 0x3D1, 0x36D,
// 0x36E), its capture 0xD56 counts the players in its area up to #11239 (60 s) and tells 0xD48 (0x711), which after the third
// tells the director (0x712) to deploy the payload; and the hack waves (0xD1C) making their Null Sector units.
func TestUprisingsThreeHacksEndInTheDeployment(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 2, true)
	a.uprisingToPlay(players)
	visited := map[uint32]bool{}
	start := a.now
	if !a.uprisingDrive(players, 400, func() bool {
		if target := a.uprisingTarget(0xD48, 9451); target != 0 {
			visited[target] = true
		}
		return a.uprisingStep() >= uprisingDeploy
	}) {
		t.Fatalf("director at %d after 400 s, terminals %d, units %d", a.uprisingStep(), len(visited), len(a.unitsSeen))
	}
	if len(visited) != 3 {
		t.Errorf("the hacks named %d terminals, want 3", len(visited))
	}
	// three captures of 60 s each (#11239, 0xD48 n26/n27/n61's parameter 0x17E) and the walks between them
	if took := a.now - start; took < 180 {
		t.Errorf("the hacks took %.0f s, less than their three captures", took)
	}
	if len(a.unitsSeen) < 10 {
		t.Errorf("%d units came in the hacks", len(a.unitsSeen))
	}
}

// Catches: the payload's deployment (0xD49: the zone at the place tagged 0x3CA, then 0x7F4 to the payload and its line) or its
// charge (0xD4A: three stages of 60 s and their waves) not ending, or the escort (0xD4B) not bringing the payload (0xD57) to the
// final yard.
func TestUprisingsPayloadIsDeployedChargedAndEscorted(t *testing.T) {
	inlineOffTick = true // the units' way searches answer on the tick that asked, whatever the load
	t.Cleanup(func() { inlineOffTick = false })
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 2, true)
	a.uprisingToPlay(players)
	if !a.uprisingDrive(players, 400, func() bool { return a.uprisingStep() >= uprisingDeploy }) {
		t.Fatal("the hacks did not end")
	}
	deployed := a.now
	if !a.uprisingDrive(players, 120, func() bool { return a.uprisingStep() >= uprisingCharge }) {
		t.Fatal("the deployment did not end")
	}
	charged := a.now
	if !a.uprisingDrive(players, 400, func() bool { return a.uprisingStep() >= uprisingEscort }) {
		t.Fatal("the charge did not end")
	}
	if took := a.now - charged; took < 180 {
		t.Errorf("the charge took %.0f s, less than its three 60 s stages", took)
	}
	made, escorted := len(a.unitsSeen), a.now
	if a.uprisingPayload() == nil {
		t.Fatal("no payload runs 0xD57")
	}
	// these players do not shoot, and the payload stops while units are near it: 370 to 875 s were measured
	if !a.uprisingDrive(players, 1200, func() bool { return a.uprisingStep() >= uprisingFinal }) {
		if p := a.uprisingPayload(); p != nil {
			at, _, _ := p.Pose()
			t.Fatalf("the escort did not end: the payload at %v", at)
		}
		t.Fatal("the escort did not end, and no payload runs 0xD57 any more")
	}
	if len(a.unitsSeen) == made {
		t.Error("no escort wave came")
	}
	t.Logf("deployment %.0f s, charge %.0f s, escort %.0f s", charged-deployed, escorted-charged, a.now-escorted)
}

// Catches: the final yard (0xE05) not ending in the players' win: its OR14s (Orisa's body 0x13E under the controller 0x196C, in the
// skin 0x1B61, tagged 0x373 by their wave) must come one after another as each before them dies (#9987 counts them up to #9961, 4),
// then 0x71B with success to the mode graph, its end stage 3 and team 0 the winner. Each OR14 is a made body of team 1 whose create
// carries the skin its wave names (0xD1C's m_aiSkinTheme).
func TestUprisingsFinalYardIsWonOnceItsOR14sFall(t *testing.T) {
	inlineOffTick = true // the units' way searches answer on the tick that asked, whatever the load
	t.Cleanup(func() { inlineOffTick = false })
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 2, true)
	viewOf(t, a, players[0]) // its outbox keeps the creates
	a.uprisingToPlay(players)
	if !a.uprisingDrive(players, 2100, func() bool { return a.uprisingStep() >= uprisingFinal }) {
		var payload [3]float64
		if r := a.uprisingPayload(); r != nil {
			payload, _, _ = r.Pose()
		}
		t.Fatalf("the yard was not reached: director at %d, over %v, payload at %.1f, units %d", a.uprisingStep(), a.m.over(),
			payload, len(a.unitsSeen))
	}
	orisa, ok := a.m.spawnable().Get(guidname.HeroOrisa)
	if !ok {
		t.Fatal("no Orisa in the spawn table")
	}
	or14s := map[uint32]bool{}
	if !a.uprisingDrive(players, 600, func() bool {
		for _, u := range a.uprisingUnits() {
			if u.Definition == orisa.Body {
				or14s[u.ID] = true
			}
		}
		return a.m.over()
	}) {
		t.Fatalf("the yard did not end: %d OR14s came", len(or14s))
	}
	if team, named := a.m.wonBy(); !named || team != 0 || a.m.stage() != 3 {
		t.Fatalf("the mission ended with team %d (%v) at stage %d", team, named, a.m.stage())
	}
	if len(or14s) < 4 {
		t.Errorf("%d OR14s came, want 4", len(or14s))
	}
	sent := creates(t, a.boxes[players[0]])
	for body := range or14s {
		if c := sent[body].create; c == nil || c.SkinTheme != 0x1B61 {
			t.Errorf("OR14 %08X: create %+v, want the skin 0x1B61", body, c)
		}
	}
}

// Catches: a mission that goes on with every player dead: 0xD28's count of the living players (n19, 3 s into the play stage) sends
// 0x71B without success (n215), so the end stage names the Null Sector side.
func TestUprisingIsLostWhenEveryPlayerIsDead(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, false)
	a.uprisingToPlay(players)
	a.run(4)
	if a.m.over() {
		t.Fatal("the mission is over with its player alive")
	}
	a.m.combat.Kill(players[0], nil)
	a.run(3)
	if !a.m.over() || a.m.stage() != 3 {
		t.Fatalf("over %v at stage %d after the last player died", a.m.over(), a.m.stage())
	}
	if team, named := a.m.wonBy(); named && team == 0 {
		t.Fatal("the players won a mission they all died in")
	}
	inst := a.m.mode.Comp.Running(a.m.mode.Graph)
	if v := inst.FindVar(expr.InstanceScope, 8617, false); v == nil || expr.Truthy(v.Value()) {
		t.Errorf("0xD28's success #8617 is %v", v)
	}
}
