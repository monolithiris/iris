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

const lastingScript = `variables
{
	global:
		0: A
}

rule("hud")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	actions
	{
		Create HUD Text(All Players(All Teams), Custom String("hello"), Null, Null, Top, 0, White, White, White, Visible To and String, Default Visibility);
		Global.A = 4;
		Wait(0.250, Ignore Condition);
		Destroy All HUD Text;
	}
}
`

// Catches: a created presentation (Create HUD Text 0x1D8A) destroyed when its graph reaches "action finished": stock keeps
// the instance (its presenting states stay on) until its own Destroy entry ends it. The rule goes on past it (Global.A = 4),
// the instance is still on the component and counted as lasting; Destroy All HUD Text (0x1D8C) later sends 0xE36 to the
// settings entity (STUConfigVarGetMasterEntity), where the action graphs run (workshop.Player.Actions), so 0x1D8A's own entry takes it, runs
// StopScript, and the kept instance goes.
func TestCreateHUDTextLastsUntilDestroyAllHUDText(t *testing.T) {
	t.Parallel()
	s, err := workshop.ParseText(lastingScript)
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
	comp := component(store, 0x101, globals)
	settings := component(store, 0x7F00, globals) // the settings (mode) entity: the action graphs run on its component
	players := []workshop.Player{{Entity: 0x101, Comp: comp, Actions: settings}}
	hud := func() *runtime.Instance {
		for _, inst := range settings.Instances() {
			if inst.Graph.Index == 0x1D8A {
				return inst
			}
		}
		return nil
	}
	x.Tick(0, players)
	if hud() == nil || x.Lasting() != 1 {
		t.Fatalf("after Create HUD Text: 0x1D8A instance %v, lasting %d; want it kept", hud(), x.Lasting())
	}
	if got := expr.Float(globals.EntityVar(0x7F00, expr.EntityVarKey(0))); got != 4 {
		t.Errorf("Global.A = %v: the rule did not go on past the lasting action", got)
	}
	for f := 1; f < 40 && (hud() != nil || x.Lasting() != 0); f++ {
		comp.RunFrame(f, nil)
		settings.RunFrame(f, nil)
		x.Tick(f, players)
	}
	if hud() != nil || x.Lasting() != 0 {
		t.Errorf("0x1D8A still on after Destroy All HUD Text (lasting %d): 0xE36 to the settings entity did not reach it", x.Lasting())
	}
}
