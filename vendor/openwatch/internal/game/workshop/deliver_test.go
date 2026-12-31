// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/workshop"
)

const deliverScript = `variables
{
	global:
		0: A
}

rule("hello")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	actions
	{
		Small Message(Event Player, Custom String("hi"));
		Global.A = 4;
	}
}
`

// Catches: an action graph run on a component no client is sent (the networked send of Small Message 0x1D7B n4 never reaches
// the client), and a driven (replicated) component's action instance destroyed before a frame carried it: with Actions set
// and Driven, 0x1D7B is made on the actions component and not on the conditions one, not stepped by the executor, kept with
// its arguments (0x4933: the player list and the string) until it ran and a frame took it (Sending), then gone; the next
// action (Set Global Variable) runs only after it.
func TestADrivenActionComponentKeepsTheActionUntilAFrameCarriedIt(t *testing.T) {
	t.Parallel()
	s, err := workshop.ParseText(deliverScript)
	if err != nil {
		t.Fatal(err)
	}
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	probe, err := workshop.NewExecutor(cat, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	ops := probe.OpsByBehaviour(component(store, 1, &runtime.BaseWorld{}), operators(t, store, cat))
	b := &workshop.Binder{Cat: cat, Names: names, Ops: ops, Heroes: workshop.HeroNames(store)}
	rules, cov := b.Bind(s)
	if len(cov.NotBound) != 0 {
		t.Fatalf("not bound: %v", cov.NotBound)
	}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x, err := workshop.NewExecutor(cat, store, rules)
	if err != nil {
		t.Fatal(err)
	}
	x.Match, x.Vars = &match{}, globals
	conds, acts := component(store, 0x101, globals), component(store, 0x101, globals, t.Logf)
	players := []workshop.Player{{Entity: 0x101, Comp: conds, Actions: acts, Driven: true}}
	small := func(c *runtime.Component) *runtime.Instance {
		for _, inst := range c.Instances() {
			if inst.Graph.Index == 0x1D7B {
				return inst
			}
		}
		return nil
	}
	key := expr.EntityVarKey(0)
	x.Tick(0, players)
	inst := small(acts)
	if inst == nil || small(conds) != nil {
		t.Fatalf("after the firing: 0x1D7B on the actions component %v, on the conditions one %v", inst, small(conds))
	}
	if args, ok := inst.FindVar(expr.InstanceScope, 0x4933, false).Value().(expr.Array); !ok || len(args) != 2 {
		t.Errorf("0x1D7B's arguments (0x4933) = %v, want the player and the string", inst.FindVar(expr.InstanceScope, 0x4933, false).Value())
	}
	if inst.Initialized && len(inst.States()) > 0 && inst.States()[0].Active {
		t.Errorf("0x1D7B ran before its owner's frame")
	}
	x.Tick(1, players)
	if small(acts) == nil {
		t.Fatalf("0x1D7B went before its owner ran it and a frame took it")
	}
	acts.RunFrame(1, nil) // the owner's command frame runs it
	acts.Sending()        // and its frame takes it
	x.Tick(2, players)
	if small(acts) != nil {
		t.Errorf("0x1D7B is kept after it finished and a frame carried it")
	}
	acts.RunFrame(2, nil)
	if got := expr.Float(globals.Vars[key]); got != 4 {
		t.Errorf("Global.A = %v after the message, want 4", globals.Vars[key])
	}
}
