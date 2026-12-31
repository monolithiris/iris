// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/game/stu/stuname"
)

// nodeField is a field of a graph's node at a position.
func nodeField(t *testing.T, deps *Deps, graph, pos int, field string) any {
	t.Helper()
	g := deps.Graphs.Graph(graph)
	if g == nil {
		t.Skipf("no graph %04X", graph)
	}
	for _, n := range g.Nodes {
		if n.Pos == pos {
			return n.Fields[field]
		}
	}
	t.Fatalf("no node %d in %04X", pos, graph)
	return nil
}

// settingsReaders are an instance of each kind of world that reads the settings entity: its own graph, a body's, a map object's.
func settingsReaders(a *bench, p *Player) map[string]*runtime.Instance {
	readers := map[string]*runtime.Instance{"mode": a.m.modePlay.mode.Inst, "body": p.bodyScript.Comp.Instances()[0]}
	for _, r := range a.m.objects.Runners {
		if all := r.Comp.Instances(); len(all) > 0 {
			readers["object"] = all[0]
			break
		}
	}
	return readers
}

// Catches: a member of the settings entity answered the ruleset's value. The client's member zeroes the value and sets
// it only from a variable found, in every world, and GetGameRulesetValue is what asks the ruleset on a null. 0C8E n66
// 0C8E n66 reads settings().id(9523), schema true, written by no graph of Control; 0C90 n97 reads
// settings().id(8847), which Mystery Heroes' ruleset sets, and so holds it from the start.
func TestASettingIsNullUntilHeldAndItsRuleComesThroughGetGameRulesetValue(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	bodyOf := func(a *bench, pick bool) *Player {
		ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
		for _, p := range ps {
			a.spawn(p)
			if pick {
				a.pick(p, chargeHero)
			}
		}
		p := ps[0]
		for i := 0; i < 60*62 && (!p.hasBody || p.bodyScript == nil); i++ {
			a.step()
		}
		if !p.hasBody || p.bodyScript == nil {
			t.Fatal("no body after a minute")
		}
		return p
	}

	a := newBenchWith(t, game, nil)
	p := bodyOf(a, true)
	const rule = 9523
	if a.m.modePlay.mode.Comp.World.Ruleset(rule) != true {
		t.Skip("the mode's ruleset no longer gives 9523 true")
	}
	if v := a.m.modePlay.mode.Comp.EntityVar(rule, false); v != nil && v.Value() != nil {
		t.Fatalf("a graph wrote 9523 here (%v): the case needs another key", v.Value())
	}
	cond := data.Obj(nodeField(t, deps, 0xC8E, 66, "m_condition"))
	bare := cond["m_value"]
	for who, inst := range settingsReaders(a, p) {
		if got := expr.Evaluate(bare, inst.Context(nil)); got != nil {
			t.Errorf("%s reads %v of settings().id(9523), which holds nothing: the client's member answers null", who, got)
		}
		wrapped := expr.Config{"$": stuname.STUConfigVarGetGameRulesetValue, "m_value": bare}
		if got := expr.Evaluate(wrapped, inst.Context(nil)); got != true {
			t.Errorf("%s: GetGameRulesetValue over it reads %v, want the rule's true (hr9: the value, never the id)", who, got)
		}
	}

	card := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}, acked: map[*Player]int{}}
	card.m = New(deps, game, guidname.CardMysteryHeroes, func(sp server.Player) { card.left = append(card.left, sp.(*Player)) })
	q := bodyOf(card, false)
	set := data.Obj(nodeField(t, deps, 0xC90, 97, "m_condition"))["m_value"]
	for who, inst := range settingsReaders(card, q) {
		if got := expr.Evaluate(set, inst.Context(nil)); got != true {
			t.Errorf("%s reads %v of the rule Mystery Heroes sets (8847), want true", who, got)
		}
	}
}
