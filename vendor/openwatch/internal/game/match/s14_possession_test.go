// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"reflect"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/workshop"
)

// workshopActionOfGraph is the name of the Workshop action whose graph is index, "" for none.
func workshopActionOfGraph(t *testing.T, index int) string {
	t.Helper()
	deps := testDeps(t)
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	for name, i := range names.Actions {
		if cat.Actions[i].Graph == index {
			return name
		}
	}
	return ""
}

// Catches: a graph a PlayScript runs for a player's entity on his body's component (the mode's Launch, componentOf: no
// controller graph runs) reading GetOwner as the body. Stock runs it on the player entity's statescript, so the Workshop's
// per-player action graphs (0x1D1E -> PlayScript 0x1D1F on each of its Players) list STUConfigVarGetPrimaryAndCurrentPossessedEntities{GetOwner} = the player
// entity's component 44: his body; with GetOwner the body, which has no component 44, the list is empty and
// the per-target state n5 makes no child, so "Hold a value" n13 never writes the body's #9524 (the damage dealt scale).
func TestAWorkshopPerPlayerActionReachesTheBodyThroughThePossessionList(t *testing.T) {
	t.Parallel()
	name := workshopActionOfGraph(t, 0x1D1E)
	if name == "" {
		t.Skip("no Workshop action of graph 1D1E")
	}
	p := runAbilityStateAction(t, strikeHero, name+"(Event Player, 50)", name)
	v := p.bodyScript.Comp.EntityVar(9524, false)
	if v == nil {
		t.Fatalf("%s(Event Player, 50) left the body %08X without #9524", name, p.body)
	}
	if got := expr.Float(v.Value()); got < 0.49 || got > 0.51 {
		t.Errorf("%s(Event Player, 50) left the body's #9524 at %v, want 0.5", name, v.Value())
	}
}

// Catches: a graph besides the Practice Range computer's 0x265F whose per-target section children (runtime.CreateSection) would take
// a client's game message, which sectionClientMessage was only tested on. A client's game message reaches a graph that whitelists
// it (m_validClientToServerGameMessages), and a section child takes only the entries numbered like it (m_proxyUniqueID, runtime.takesEntry): of the 5 graphs
// with a whitelist (0x02CF, 0x0686, 0x265F, 0x288B, 0x292E) only 0x265F has numbered entries (n474 section 126, n504 section 12)
// and server-run per-target states; 0x288B's (n420, n494) are client-only and its entries unnumbered, the other 48 graphs with
// numbered entries (the Workshop's presentation actions) whitelist nothing.
func TestOnlyTheComputersSectionsTakeClientMessages(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	sections, perTarget := map[int]bool{}, map[int]bool{}
	for _, idx := range deps.Graphs.Indexes() {
		g := deps.Graphs.Graph(idx)
		if g == nil {
			continue
		}
		if list, _ := g.Fields["m_validClientToServerGameMessages"].([]any); len(list) == 0 {
			continue
		}
		for _, n := range g.Nodes {
			switch {
			case n.ClientOnly:
			case n.Class == "STUStatescriptEntryGameMessage" && data.Int(n.Fields["m_proxyUniqueID"]) != 0:
				sections[idx] = true
			case n.Class == "STUStatescriptStateForEachTarget" || n.Class == "STUStatescriptStateForEachIndex":
				perTarget[idx] = true
			}
		}
	}
	want := map[int]bool{0x265F: true}
	if !reflect.DeepEqual(sections, want) || !reflect.DeepEqual(perTarget, want) {
		t.Errorf("graphs that whitelist client messages with numbered entries %v, with server-run per-target states %v; want only 265F",
			sections, perTarget)
	}
}

// Catches: the Practice Range computer's TrackTargets (0x265F n69) listing player entities in #375 Targets. The data says bodies:
// its filter's condition asks the candidate's controller (STUConfigVarGetEntityController of param 8), and the per-target children n73 makes on the
// listed entities read the target's own button (n114 LogicalButton, n81 e.#33) and show their screen only where
// GetLocalPlayerPossessedView() (STUConfigVarGetLocalPlayerPossessedView, the local body) is GetOwner (client-only n89/n122), so stock's #375 holds the bodies,
// as the server's map-object search does (nodes.pawnTargets).
func TestTheComputersTargetsAreBodies(t *testing.T) {
	t.Parallel()
	s, p, _, computer, _, _ := atTheComputer(t)
	inst := s.a.m.objects.Runner(computer).Comp.Running(0x265F)
	var targets expr.Value
	for _, v := range inst.Vars() {
		if v.ID == 375 {
			targets = v.Value()
		}
	}
	list, _ := targets.(expr.Array)
	if len(list) != 1 || expr.ToEntity(list[0]) != p.body {
		t.Errorf("the computer's #375 is %v with the player (entity %08X, body %08X) beside it, want his body", targets, p.entity, p.body)
	}
}
