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

const madeScript = `
settings
{
	workshop
	{
		Round Count: 7
		Hard Mode: On
	}
}

variables
{
	global:
		0: Rounds
		1: Hard
		2: Missing
		3: Stunned
		4: After
		5: NoTime
		6: Chased
	player:
		0: Y
}

rule("made")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.Rounds = Workshop Setting Integer(Custom String("Game"), Custom String("Round Count"), 3, 1, 10);
		Global.Hard = Workshop Setting Toggle(Custom String("Game"), Custom String("Hard Mode"), False);
		Global.Missing = Workshop Setting Integer(Custom String("Game"), Custom String("Not There"), 4, 1, 10);
		Create HUD Text(All Players(All Teams), Custom String("hello"), Null, Null, Left, 0, Color(White), Color(White), Color(White), Visible To and String, Default Visibility);
		Destroy HUD Text(Last Text ID);
		Set Status(All Players(All Teams), Null, Stunned, 9999);
		Global.Stunned = Has Status(First Of(All Players(All Teams)), Stunned);
		Clear Status(All Players(All Teams), Stunned);
		Global.After = Has Status(First Of(All Players(All Teams)), Stunned);
		Set Status(All Players(All Teams), Null, Rooted, 0);
		Global.NoTime = Has Status(First Of(All Players(All Teams)), Rooted);
	}
}

rule("chase")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	actions
	{
		Event Player.Y = 5;
		Chase Global Variable Over Time(Chased, Event Player.Y, 0.020, None);
	}
}
`

// Catches (docs/WORKSHOP.md 3i batch 3): Workshop Setting values not read from the export's settings (Rounds 7, Hard true; a
// setting the export lacks gives its default 4), Last Text ID not naming the Create HUD Text so Destroy HUD Text leaves it
// (a kept instance after the rule), Has Status not answering Set Status and Clear Status, a status of no duration kept for
// ever ("remain in effect for the specified Duration"), a chase whose Event Player is not the rule's player (Chased 0, not
// the player's 5).
func TestMadeIdsStatusesAndSettingsRun(t *testing.T) {
	t.Parallel()
	s, err := workshop.ParseText(madeScript)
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
		t.Fatalf("compile: %v %v", err, cov.NotBound)
	}
	x.Match = &match{}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x.Vars = globals
	players := []workshop.Player{{Entity: 0x101, Comp: component(store, 0x101, globals)}}
	for frame := 0; frame < 5; frame++ {
		x.Tick(frame, players)
	}
	get := func(i int) expr.Value { return globals.EntityVar(0x7F00, int(expr.EntityVarKey(i))) }
	if expr.Float(get(0)) != 7 || !expr.Truthy(get(1)) || expr.Float(get(2)) != 4 {
		t.Errorf("settings: Rounds %v Hard %v Missing %v, want 7 true 4", get(0), get(1), get(2))
	}
	if !expr.Truthy(get(3)) || expr.Truthy(get(4)) || expr.Truthy(get(5)) {
		t.Errorf("Has Status: after Set %v, after Clear %v, after a Set of 0 s %v; want true, false, false", get(3), get(4), get(5))
	}
	if got := expr.Float(get(6)); got != 5 {
		t.Errorf("Chased = %v, want 5 (the event player's Y)", get(6))
	}
}
