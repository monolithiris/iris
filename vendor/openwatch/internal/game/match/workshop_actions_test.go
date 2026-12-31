// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/workshop"
)

const setHealthScript = `
rule("set health")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
		Health(Event Player) > 100;
	}

	actions
	{
		Set Player Health(Event Player, 37);
	}
}
`

// Set Player Health's graph 0x2A32 runs STUStatescriptActionSetHealth on the players' bodies. Catches: the class with no
// handler (the action only followed its out plug: the health stayed full), the players not mapped to their bodies, the
// set taken as a heal or a hit by the amount.
func TestSetPlayerHealthSetsTheBodysHealth(t *testing.T) {
	t.Parallel()
	const eliminationMode, ecopointMap = 0x0230000000000009, 0x08000000000006D1
	deps := testDeps(t)
	game, ok := deps.Maps.Find(ecopointMap, eliminationMode, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Elimination data")
	}
	s, err := workshop.ParseText(setHealthScript)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil || len(cov.NotBound) != 0 {
		t.Fatalf("compile: %v %v", err, cov.NotBound)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for sec := 0; sec < 90 && !p.hasBody; sec++ {
		a.run(1)
	}
	health := func() float64 { return (workshopState{a.m}).Health(p.entity) }
	for sec := 0; sec < 5 && health() != 37; sec++ {
		a.run(1)
	}
	if got := health(); got != 37 {
		t.Errorf("health %v after Set Player Health(Event Player, 37), want 37", got)
	}
}

const dummyBotScript = `
variables
{
	global:
		0: Bot
		1: IsBot
		2: T1
		3: T2
}

rule("bots")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
		Is Dummy Bot(Event Player) == False;
	}

	actions
	{
		Create Dummy Bot(Hero(Ana), Team 2, -1, Position Of(Event Player), Vector(0, 0, 1));
		Create Dummy Bot(Hero(Ana), Team 2, -1, Position Of(Event Player), Vector(0, 0, 1));
		Global.Bot = Last Created Entity;
		Global.IsBot = Is Dummy Bot(Global.Bot);
		Set Team Score(All Teams, 4);
		Modify Team Score(Team 1, 1);
		Global.T1 = Team Score(Team 1);
		Global.T2 = Team Score(Team 2);
	}
}
`

// Create Dummy Bot's slot -1 is "first available slot" (graph 0x203A clamps the slot to -1..23 and hands -1 on), and Last
// Created Entity is "the last effect, icon entity, or dummy bot created". Catches: -1 refused (no bot made when scripts
// request slot -1), both bots put in one slot (the second replaced the first), Last Created Entity an id of
// the executor's that names no player (Is Dummy Bot of it false); Set Team Score of All Teams ("one or both Teams") kept
// apart from either team (Team 1 then 1, not 5).
func TestCreateDummyBotTakesTheFirstFreeSlot(t *testing.T) {
	t.Parallel()
	const eliminationMode, ecopointMap = 0x0230000000000009, 0x08000000000006D1
	deps := testDeps(t)
	game, ok := deps.Maps.Find(ecopointMap, eliminationMode, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Elimination data")
	}
	s, err := workshop.ParseText(dummyBotScript)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil || len(cov.NotBound) != 0 {
		t.Fatalf("compile: %v %v", err, cov.NotBound)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for sec := 0; sec < 90 && !p.hasBody; sec++ {
		a.run(1)
	}
	g := a.m.WorkshopGlobals()
	get := func(i int) expr.Value { return g.EntityVar(g.Entity, int(expr.EntityVarKey(i))) }
	for sec := 0; sec < 5 && get(1) == nil; sec++ {
		a.run(1)
	}
	slots := map[int]bool{}
	for _, b := range a.m.heroBots() {
		if b.bot.dummy {
			slots[b.bot.dummySlot] = true
		}
	}
	if len(slots) != 2 || !slots[0] || !slots[1] {
		t.Errorf("dummy bots in slots %v, want 0 and 1", slots)
	}
	if !expr.Truthy(get(1)) {
		t.Errorf("Is Dummy Bot(Last Created Entity) = %v (Last Created Entity %v), want true", get(1), get(0))
	}
	if expr.Float(get(2)) != 5 || expr.Float(get(3)) != 4 {
		t.Errorf("Team Score: Team 1 %v, Team 2 %v; want 5 and 4", get(2), get(3))
	}
}
