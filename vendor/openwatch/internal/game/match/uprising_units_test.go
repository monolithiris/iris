// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// uprisingFirstUnits runs the mission to play and then until its waves made a unit, the players kept alive; it fails the test
// when none came within 30 s.
func (a *bench) uprisingFirstUnits(players []*Player) []*entities.Entity {
	a.t.Helper()
	a.uprisingToPlay(players)
	for waited := 0.0; len(a.uprisingUnits()) == 0; waited += 0.5 {
		if waited > 30 {
			a.t.Fatal("no unit 30 s into the mission")
		}
		a.keepAlive(players)
		a.run(0.5)
	}
	return a.uprisingUnits()
}

// controllerOf is the made controller that plays the body; nil for none.
func (a *bench) controllerOf(body uint32) *entities.Entity {
	for e := range a.m.made.Each() {
		if e.Pawn == body {
			return e
		}
	}
	return nil
}

// Catches: the waves' units never made. 0xD1C n13 is a CreateEntity of the hero #8398 (0xD48 gives the Nulltrooper 0x179) as the
// AI (m_spawnAsAI) on team 1: each must be a made body of that hero (its m_gameplayEntity) on team 1, played by a made
// controller, and the body must be the entity the wave graph keeps (#38, then its list #8399) so the wave counts its dead.
func TestUprisingsWavesMakeTheirUnitsAsMadeBodies(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, false)
	units := a.uprisingFirstUnits(players)
	nulltrooper, ok := a.m.spawnable().Get(guidname.HeroNulltrooper)
	if !ok {
		t.Fatal("no Nulltrooper in the spawn table")
	}
	kept := map[uint32]bool{}
	for _, inst := range a.m.mode.Comp.Instances() {
		if inst.Graph.Index != 0xD1C {
			continue
		}
		if v := inst.FindVar(expr.InstanceScope, 8399, false); v != nil {
			if list, ok := v.Value().(expr.Array); ok {
				for _, e := range list {
					kept[expr.ToEntity(e)] = true
				}
			}
		}
	}
	for _, u := range units {
		if u.Definition != nulltrooper.Body || a.m.madeTeam(u) != 1 || a.controllerOf(u.ID) == nil {
			t.Errorf("unit %08X: definition %X team %d controller %v", u.ID, u.Definition, a.m.madeTeam(u), a.controllerOf(u.ID) != nil)
		}
		if !kept[u.ID] {
			t.Errorf("unit %08X is not in a wave's list", u.ID)
		}
	}
}

// Catches: Retribution's body script 0xF45 (a slice of it, the mission camera) played on an Uprising player's body. And the owner's
// playtest of the earlier work, where the clients drew none of the units: a unit's body must reach the player's client as its
// definition (a create of its entity, which the stock checker of the bench accepts), and its AI controller must reach the client
// named by 44 by an update, with no statescript chunk of its own (checkUnitShown: the kill feed and the body's graphs find it
// through the possessor table). The body's 0xE5E mirrors its controller's hide flag #10147, which the controller's 0xD80 stacks
// true 0.1 s after its entry and holds; 0xE5E's server-only watch (state 5) then hides the server's copy of the body
// (SetGameHideState, rid 11: MEASURED on this bench, hidden from the unit's first tenth of a second and never shown again in
// 60 s), and its client-only watch (state 8) hides the client's copy only by the client's copy of the controller's #10147,
// which no chunk brings: the client draws the body.
func TestUprisingsUnitsReachTheClientShown(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, false)
	viewOf(t, a, players[0])
	a.ackDelay(players[0], pingTrip, nil) // the 44 waits for the client to have the body's first statescript frame
	a.uprisingFirstUnits(players)
	a.keepAlive(players)
	a.run(3)
	var graphs []int
	for _, inst := range players[0].bodyScript.Comp.Instances() {
		if !inst.Stopped {
			graphs = append(graphs, inst.Graph.Index)
		}
	}
	// the mode's body script 0xD29 (its m_teams[0].m_bodyScript), not Retribution's 0xF45 or a slice of it
	if !slices.Contains(graphs, 0xD29) || slices.Contains(graphs, 0xF45) {
		t.Errorf("graphs on the player: %X", graphs)
	}
	units := a.uprisingUnits()
	if len(units) == 0 {
		t.Fatal("no unit lives 3 s on")
	}
	for _, u := range units {
		controller := a.controllerOf(u.ID)
		if controller == nil {
			t.Errorf("unit %08X has no controller", u.ID)
			continue
		}
		checkUnitShown(t, a, a.boxes[players[0]], "unit", u.ID, controller.ID, u.Definition, 0)
		if u.Script() == nil || u.Script().Comp.Running(0xE5E) == nil {
			t.Errorf("unit %08X runs no 0xE5E", u.ID)
		}
	}
}
