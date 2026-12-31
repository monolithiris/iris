// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/ids"
)

// Another entity's variable is answered in every world that reads one, for every kind of entity (ov1; cp2 had fixed only the
// capture ring's read of its point). On Ilios in Control with one hero a side, once the controllers run:
// - a body's graph reads its player's controller entity (DB742151(self), graph 0xC8E n133 reads #20769 of it): the controller's
// variable, which the body's component does not hold;
// - a map object's graph reads a player's entity too (objectHost.EntityVar).
func TestEveryWorldAnswersAnotherEntitysVariable(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	p := ps[0]
	for i := 0; i < 60*62 && (!p.hasBody || p.controller == nil || p.bodyScript == nil); i++ {
		a.step()
	}
	if !p.hasBody || p.controller == nil || p.bodyScript == nil {
		t.Fatalf("no body from the controller's graph after a minute (body %v, controller %v)", p.hasBody, p.controller != nil)
	}
	open := ids.Default().Var("heroselect.open")
	const mine = 0x7777 // a variable only the controller holds, set here
	p.controller.Comp.Set(mine, float64(42))
	if v := p.bodyScript.World.EntityVar(p.entity, mine); expr.Float(v) != 42 {
		t.Errorf("the body reads %v of its controller's variable, want 42", v)
	}
	if v := (objectHost{a.m}).EntityVar(nil, p.entity, mine); expr.Float(v) != 42 {
		t.Errorf("a map object reads %v of the player's controller variable, want 42", v)
	}
	if v := (madeHost{a.m}).OtherVar(p.entity, mine); expr.Float(v) != 42 {
		t.Errorf("a made entity reads %v of the player's controller variable, want 42", v)
	}
	_ = open
}
