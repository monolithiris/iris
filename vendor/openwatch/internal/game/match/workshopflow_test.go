// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/workshop"
)

const matchFlowScript = `
variables
{
	global:
		0: Total
		1: Deaths
		2: Near
		3: Loop
		4: Cooldown
		5: Clip
	player:
		0: Where
}

rule("count")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.Total = 0;
		For Global Variable(Loop, 0, 4, 1);
			Global.Total += 2;
		End;
	}
}

rule("where")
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
		Y Component Of(Position Of(Event Player)) > -1000;
	}

	actions
	{
		Event Player.Where = Position Of(Event Player);
		Global.Near = Distance Between(Event Player, Event Player.Where) < 1;
	}
}

rule("body values")
{
	event
	{
		Ongoing - Each Player;
		All;
		Slot 0;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Set Ability Cooldown(Event Player, Button(Ability 1), 5);
		Wait(0.250, Ignore Condition);
		Global.Cooldown = Ability Cooldown(Event Player, Button(Ability 1));
		Global.Clip = Ammo(Event Player, 0);
	}
}

rule("died")
{
	event
	{
		Player Died;
		All;
		All;
	}

	actions
	{
		Global.Deaths += 1;
	}
}
`

// Catches: a match that does not run the executor's own parts (docs/WORKSHOP.md 3i): Ongoing - Global not run on the settings
// entity (Total stays null; For 0..3 adds 2 four times = 8), the world values not read from the match (Position Of the
// feet into a player variable, Distance Between a player and that point under 1), Ability Cooldown not reading what Set
// Ability Cooldown wrote, Ammo not the weapon graph's clip, Player Died not fired from combat's death.
func TestAMatchRunsWorkshopBlocksWorldValuesAndDeaths(t *testing.T) {
	t.Parallel()
	const eliminationMode, ecopointMap = 0x0230000000000009, 0x08000000000006D1
	deps := testDeps(t)
	game, ok := deps.Maps.Find(ecopointMap, eliminationMode, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Elimination data")
	}
	s, err := workshop.ParseText(matchFlowScript)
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
	var ps []*Player
	for i := 0; i < 2; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), i)
		a.spawn(p)
		ps = append(ps, p)
	}
	for _, p := range ps {
		a.pick(p, strikeHero)
	}
	for sec := 0; sec < 90 && !(ps[0].hasBody && ps[1].hasBody); sec++ {
		a.run(1)
	}
	a.run(2)
	g := a.m.WorkshopGlobals()
	get := func(i int) expr.Value { return g.EntityVar(g.Entity, int(expr.EntityVarKey(i))) }
	if got := expr.Float(get(0)); got != 8 {
		t.Errorf("Total %v, want 8", get(0))
	}
	if !expr.Truthy(get(2)) {
		t.Errorf("Near %v, want true", get(2))
	}
	where, _ := g.PlayerVar(ps[0].entity, int(expr.EntityVarKey(0)))
	if v, ok := where.(expr.Vec3); !ok || v == (expr.Vec3{}) {
		t.Errorf("A.Where %v, want A's feet", where)
	}
	for sec := 0; sec < 3 && get(4) == nil; sec++ {
		a.run(1)
	}
	if cd := expr.Float(get(4)); cd <= 3 || cd > 5 {
		t.Errorf("Ability Cooldown %v a quarter second after Set Ability Cooldown 5, want in (3, 5]", get(4))
	}
	if clip := expr.Float(get(5)); clip <= 0 {
		t.Errorf("Ammo %v, want the weapon's clip", get(5))
	}
	if !a.m.combat.Kill(ps[0], ps[1]) {
		t.Fatal("A was not killed")
	}
	a.run(1)
	if got := expr.Float(get(1)); got != 1 {
		t.Errorf("Deaths %v after one kill, want 1", get(1))
	}
}
