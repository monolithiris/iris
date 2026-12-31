// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/workshop"
)

const ws6Script = `variables
{
	global:
		0: Count
	player:
		0: Hits
}

rule("count on slot 0")
{
	event
	{
		Ongoing - Each Player;
		All;
		Slot 0;
	}

	actions
	{
		Global.Count = 10;
		Global.Count += 5;
		Global.Count -= 2;
	}
}

rule("never on slot 5")
{
	event
	{
		Ongoing - Each Player;
		All;
		Slot 5;
	}

	actions
	{
		Global.Count = 99;
	}
}

rule("hp and ult")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Health(Event Player) == 15;
		Ultimate Charge Percent(Event Player) == 100;
	}

	actions
	{
		Event Player.Hits += 7;
		Small Message(Event Player, Custom String("hi {0}", 3));
		Big Message(All Players(Team Of(Event Player)), Custom String("SIGMA HAS LOWERED GRAVITY"));
	}
}
`

// Catches: compound assignments not bound to Modify Player/Global Variable (or bound with the wrong operation member), the
// "Slot N" event filter ignored, Health/Ultimate Charge Percent/Custom String/Team Of not evaluated, and a value rule that fires
// before its value holds: Count = 10 + 5 - 2 = 13 from the slot-0 player only, Hits = 7 for both players once health is 15.
func TestCompoundAssignmentsSlotsAndPlayerValuesRun(t *testing.T) {
	t.Parallel()
	s, err := workshop.ParseText(ws6Script)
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
	m := &match{}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x, err := workshop.NewExecutor(cat, store, rules)
	if err != nil {
		t.Fatal(err)
	}
	x.Match, x.Vars = m, globals
	fired := map[string]int{}
	x.Logf = func(f string, a ...any) {
		if len(a) >= 2 {
			if name, ok := a[1].(string); ok {
				fired[name]++
			}
		}
	}
	players := []workshop.Player{{Entity: 0x101, Comp: component(store, 0x101, globals, t.Logf)}, {Entity: 0x102, Comp: component(store, 0x102, globals)}}
	for frame := 0; frame < 30; frame++ {
		if frame == 10 {
			m.health = 15
		}
		x.Tick(frame, players)
		if frame == 9 && fired["hp and ult"] != 0 {
			t.Errorf("hp and ult fired before health was 15")
		}
	}
	t.Logf("fired %v; variables %v; player variables %v", fired, globals.Vars, globals.Players)
	if fired["count on slot 0"] != 1 || fired["never on slot 5"] != 0 || fired["hp and ult"] != 2 {
		t.Errorf("fired %v, want count on slot 0 once, never on slot 5 never, hp and ult twice", fired)
	}
	if got := expr.Float(globals.Vars[expr.EntityVarKey(0)]); got != 13 {
		t.Errorf("Count = %v, want 13 (10 += 5 -= 2)", globals.Vars[expr.EntityVarKey(0)])
	}
	for _, p := range []uint32{0x101, 0x102} {
		v, _ := globals.PlayerVar(p, int(expr.EntityVarKey(0)))
		if got := expr.Float(v); got != 7 {
			t.Errorf("player %X Hits = %v, want 7", p, v)
		}
	}
}

const manyPlayersScript = `variables
{
	global:
		0: Loops
		1: Again
		2: Spin
		3: Ping
		4: Zero
		5: Ready
		6: NullSeen
	player:
		0: Mark
		1: I
}

subroutines
{
	0: Again
	1: Spin
	2: Ping
	3: Pong
}

rule("every player")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.Zero = 0;
		Global.Ready = True;
		Set Player Variable(All Players(All Teams), Mark, 3);
		Modify Player Variable(All Players(All Teams), Mark, Add, 1);
		For Player Variable(All Players(All Teams), I, 0, 3, 1);
			Global.Loops += 1;
		End;
		Start Rule(Again, Restart Rule);
		Start Rule(Spin, Restart Rule);
		Start Rule(Ping, Restart Rule);
	}
}

rule("null is zero")
{
	event
	{
		Ongoing - Global;
	}

	conditions
	{
		Global.Ready == True;
		Global.Zero == Null;
	}

	actions
	{
		Global.NullSeen = 1;
	}
}

rule("again")
{
	event
	{
		Subroutine;
		Again;
	}

	actions
	{
		Global.Again += 1;
		Wait(0.016, Ignore Condition);
		Start Rule(Again, Restart Rule);
	}
}

rule("spin")
{
	event
	{
		Subroutine;
		Spin;
	}

	actions
	{
		Global.Spin += 1;
		Start Rule(Spin, Restart Rule);
	}
}

rule("ping")
{
	event
	{
		Subroutine;
		Ping;
	}

	actions
	{
		Global.Ping += 1;
		Start Rule(Pong, Restart Rule);
	}
}

rule("pong")
{
	event
	{
		Subroutine;
		Pong;
	}

	actions
	{
		Start Rule(Ping, Restart Rule);
	}
}
`

// The client's texts: Set / Modify Player Variable set "each of their Variables" when several players are given; For Player
// Variable uses "the first player"; Start Rule with Restart Rule restarts a rule that runs, also the one that runs it.
// Catches: a list of players taken as no player (Mark unset, the For variable never set: the loop never ended); a rule
// restarting itself lost by the old run's end (Again stopped at 2) or run inside itself without end (Spin, and Ping and Pong
// restarting each other: a stack overflow, the server's crash); a condition comparing 0 with Null that does not hold.
func TestPlayerListsAndRulesThatRestartThemselves(t *testing.T) {
	t.Parallel()
	s, err := workshop.ParseText(manyPlayersScript)
	if err != nil {
		t.Fatal(err)
	}
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, store, names, scripttest.Names(), s)
	if err != nil || len(cov.NotBound) != 0 {
		t.Fatalf("compile: %v; %s %v", err, cov, cov.NotBound)
	}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x.Match, x.Vars = &match{}, globals
	players := []workshop.Player{{Entity: 0x101, Comp: component(store, 0x101, globals)}, {Entity: 0x102, Comp: component(store, 0x102, globals)}}
	const frames = 30
	for frame := 0; frame < frames; frame++ {
		x.Tick(frame, players)
	}
	global := func(i int) float64 { return expr.Float(globals.EntityVar(0x7F00, int(expr.EntityVarKey(i)))) }
	for _, p := range []uint32{0x101, 0x102} {
		if v, _ := globals.PlayerVar(p, int(expr.EntityVarKey(0))); expr.Float(v) != 4 {
			t.Errorf("player %X Mark = %v, want 4 (set 3 for every player, then 1 added)", p, v)
		}
	}
	if v, _ := globals.PlayerVar(0x101, int(expr.EntityVarKey(1))); global(0) != 3 || expr.Float(v) != 3 {
		t.Errorf("Loops = %v, the first player's I = %v: want 3 and 3", global(0), v)
	}
	if got := global(1); got < frames/4 {
		t.Errorf("Again = %v after %d frames, want one pass a frame or so", got, frames)
	}
	if got := global(2); got < frames/2 {
		t.Errorf("Spin = %v after %d frames, want it to go on restarting", got, frames)
	}
	if got := global(3); got < 1 {
		t.Errorf("Ping = %v, want it run", got)
	}
	if got := global(6); got != 1 {
		t.Errorf("NullSeen = %v, want 1: a condition Zero == Null holds for Zero = 0", got)
	}
}
