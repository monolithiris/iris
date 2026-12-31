// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"slices"
	"testing"
)

func TestMadeMissionBodyReportsItsAuthoredController(t *testing.T) {
	a, _ := uprisingBench(t)
	id, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: 0x040000000000184A, Maker: GameModeEntity, HasTeam: true, Team: 1})
	if !ok {
		t.Fatal("original Nulltrooper body could not be created")
	}
	body := a.m.made.Get(id)
	var controller uint32
	for _, e := range a.m.made.Entities() {
		if e.Pawn == id {
			controller = e.ID
			break
		}
	}
	if controller == 0 {
		t.Fatal("original Nulltrooper has no controller")
	}
	a.run(0.032)
	// E62's death branch asks for its AI controller through this evaluator.
	death := body.Script().Comp.Running(0xE62)
	if death == nil || death.Graph.Node(81) == nil {
		t.Fatal("original death graph controller evaluator is missing")
	}
	cfg := death.Graph.Node(81).Field("m_onEntity")
	if got := death.Evaluate(cfg, nil); got != (expr.Entity{ID: controller}) {
		t.Errorf("body's original controller evaluator = %#v, want %X", got, controller)
	}
	facts, _ := a.m.filterFacts(nil, id)
	if facts.Controller != controller {
		t.Errorf("body controller in shared facts = %X, want %X", facts.Controller, controller)
	}
	mode := a.m.mode.Comp.Running(0xD28)
	asked := mode.Comp.World.(runtime.Asked)
	if got, _ := asked.Fact("STUConfigVarGetPrimaryPossessorEntity", id, nil, mode); got != (expr.Entity{ID: controller}) {
		t.Errorf("mode controller evaluator = %#v, want %X", got, controller)
	}
	if got, _ := asked.Fact(expr.PawnClass, controller, nil, mode); got != (expr.Entity{ID: id}) {
		t.Errorf("mode pawn evaluator = %#v, want %X", got, id)
	}
}

func TestSymmetrasBeamHitsMissionBodiesAfterTheServerModelHides(t *testing.T) {
	for _, def := range []uint64{0x040000000000184A, 0x0400000000001D40} {
		a, sym, other := symmetraOn(t, [3]float64{-20, 0, 0}, beamFloor(t), guidname.HeroReaper)
		pawn, _ := makeEnemy(t, a, sym, def, 0)
		a.run(0.2)
		if !pawn.Component().Hidden {
			t.Fatalf("%X: the controller did not hide the server model", def)
		}
		before := a.m.combat.Vitals(pawn.ID).Total()
		for range 25 {
			at := pawn.Position
			yaw, pitch := symAimAt(a, sym, [3]float64{at.X, at.Y + 1.1, at.Z})
			aimed(a, sym, aim{buttons: 1, yaw: yaw, pitch: pitch}, other, aim{})
		}
		if got := a.m.combat.Vitals(pawn.ID).Total(); got >= before {
			t.Errorf("%X: beam left health at %g, target %v", def, got, symVar(sym.bodyScript.Comp, 0x157C, 536))
		}
	}
}

func TestMadeNPCUsesItsOwnTeamToFindPlayerFoes(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[],"entities":{"0x0400000000000001":{"graphs":[],"components":[]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	m := &Match{deps: &Deps{Graphs: store}, combat: &combat.Combat{}}
	p := &Player{m: m, entity: 0xA0000100, body: 0xA0000101, team: 0, hasBody: true, spawned: true, out: &testBox{}}
	m.players = []*Player{p}
	m.made = entities.New(entities.Config{Graphs: store, Names: scripttest.Names()}, 0)
	id, ok := m.made.MakeEntity(nodes.Making{Definition: 0x0400000000000001, Maker: GameModeEntity, HasTeam: true, Team: 1})
	if !ok {
		t.Fatal("made NPC missing")
	}
	if foes := (madeHost{m}).Foes(id); !slices.Contains(foes, p.body) {
		t.Fatalf("NPC foes %X, want player body %X", foes, p.body)
	}
	if word := (madeHost{m}).BodyWord(m.made.Get(id)); word&(uint64(teamBit)<<1) == 0 {
		t.Fatalf("authored enemy body word %X has no team1bit", word)
	}
}
