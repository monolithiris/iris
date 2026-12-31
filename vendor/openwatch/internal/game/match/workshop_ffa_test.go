// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/workshop"
)

// ffaDummyScript makes one Ana dummy bot in the event player's team (Team Of) at the first free slot.
const ffaDummyScript = `rule("dummy")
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
		Create Dummy Bot(Hero(Ana), Team Of(Event Player), -1, Position Of(Event Player) + Vector(0, 0, 5), Vector(0, 0, -1));
	}
}
`

// workshopModeBench runs script in a match of mode on map (free-for-all or two teams of 6) with one player on Soldier: 76,
// until the player has a body and the mode's round (or 90 s) is on.
func workshopModeBench(t *testing.T, mapGUID, mode uint64, ffa bool, script string) (*bench, *Player, *workshop.Names) {
	t.Helper()
	deps := testDeps(t)
	sizes := []int{6, 6}
	if ffa {
		sizes = []int{8}
	}
	game, ok := deps.Maps.Find(mapGUID, mode, "", ffa, sizes)
	if !ok {
		t.Skip("no data for the map")
	}
	s, err := workshop.ParseText(script)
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
	if err != nil || len(cov.NotBound) > 0 {
		t.Fatalf("compile: %v %v", err, cov.NotBound)
	}
	a := newBenchCard(t, game, 7, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for sec := 0; sec < 90 && (!p.hasBody || ffa && modeStage(a) < stageRound); sec++ {
		a.run(1)
	}
	a.run(3)
	return a, p, names
}

func memberOf(names *workshop.Names, id uint64) string {
	for n, ms := range names.Members {
		for _, m := range ms {
			if m.ID == id {
				return n
			}
		}
	}
	return ""
}

// Catches: Team Of a Deathmatch player answering Team 1 (the server's team index 0), and its dummy bot missing from the Tab
// rows. The client's Team evaluator answers Team 1 / Team 2 only for an entity of team 0 / 1 and All Teams (4D4E)
// for any other, and every free-for-all player is the client's team 4; the rows are 0xF75 n42's, one per entry of 0x2C2A,
// which only a controller (0xF74 -> 0x104B) adds, and the server ran none for a dummy bot. With Team Of All Teams, Create
// Dummy Bot (team index -1) still makes the bot, now listed beside the player.
func TestADeathmatchPlayersTeamIsAllTeamsAndItsDummyBotIsListed(t *testing.T) {
	t.Parallel()
	a, p, names := workshopModeBench(t, guidname.MapTempleOfAnubis, deathmatchMode, true, ffaDummyScript)
	if got := memberOf(names, workshopState{a.m}.TeamOf(p.entity)); got != "All Teams" {
		t.Errorf("Team Of the Deathmatch player = %q, want All Teams", got)
	}
	var d *Player
	for _, b := range a.m.heroBots() {
		if b.bot.dummy {
			d = b
		}
	}
	if d == nil {
		t.Fatalf("Create Dummy Bot with the player's team (All Teams) made no bot")
	}
	if d.controller == nil {
		t.Errorf("the free-for-all dummy bot runs no controller graph")
	}
	list, _ := modeVar(a.m.modePlay.mode, 0x2C2A).(expr.Array)
	ids := map[uint32]int{}
	for _, v := range list {
		ids[expr.ToEntity(v)]++
	}
	if ids[d.entity] != 1 || ids[p.entity] != 1 {
		t.Errorf("player list 0x2C2A %v, want the player %08X and the dummy bot %08X once each", list, p.entity, d.entity)
	}
	if !d.hasBody {
		t.Fatalf("the dummy bot has no body after its controller started")
	}
	// its controller's hero select picks the hero it has: no new body, so it stays where Create Dummy Bot put it
	want := [3]float64{p.mover.Position[0], 0, p.mover.Position[2] + 5}
	if at := d.mover.Position; math.Hypot(at[0]-want[0], at[2]-want[2]) > 1 {
		t.Errorf("the dummy bot stands at %v, not 5 m in front of the player (%v)", at, want)
	}
}

// Catches: the free-for-all change reaching a team mode. On Workshop Expanse Skirmish Team Of the player stays Team 1, its
// dummy bot is made in that team and runs no controller (the team's slots list it).
func TestATeamModePlayersTeamStaysItsOwnAndItsDummyBotRunsNoController(t *testing.T) {
	t.Parallel()
	a, p, names := workshopModeBench(t, guidname.MapWorkshopExpanse, guidname.ModeSkirmish, false, ffaDummyScript)
	if got := memberOf(names, workshopState{a.m}.TeamOf(p.entity)); got != "Team 1" {
		t.Errorf("Team Of the Skirmish player = %q, want Team 1", got)
	}
	var d *Player
	for _, b := range a.m.heroBots() {
		if b.bot.dummy {
			d = b
		}
	}
	if d == nil || d.team != p.team {
		t.Fatalf("no dummy bot in the player's team (%v)", d)
	}
	if d.controller != nil {
		t.Errorf("the team mode's dummy bot runs a controller graph")
	}
}

// ffaTeamScript makes a dummy bot in Team 1 (slot 0) and one in All Teams (slot 1), counts the players Team 1 and All Teams
// hold (Ana: the bots), and once the bots stand destroys the All Teams one. Then it makes an All Teams bot (slot 2) again.
// Players Within Radius counts Team 1, and a rule filtered on Team 1 marks that it ran.
const ffaTeamScript = `variables
{
	global:
		0: Team1
		1: All
		2: Anas1
		3: AnasAll
		4: Slot1
		5: Made
		6: Gone
		7: Again
		8: Team1Rule
		9: Within
		10: WithinAll
}

rule("make")
{
	event
	{
		Ongoing - Global;
	}

	conditions
	{
		Number Of Players(All Teams) >= 1;
	}

	actions
	{
		Create Dummy Bot(Hero(Ana), Team 1, 2, Vector(0, 0, 0), Vector(0, 0, 1));
		Create Dummy Bot(Hero(Ana), All Teams, 1, Vector(0, 0, 0), Vector(0, 0, 1));
		Global.Made = Number Of Players(All Teams);
		Wait(0.5, Ignore Condition);
		Global.Team1 = Number Of Players(Team 1);
		Global.All = Number Of Players(All Teams);
		Global.Anas1 = Count Of(Players On Hero(Hero(Ana), Team 1));
		Global.AnasAll = Count Of(Players On Hero(Hero(Ana), All Teams));
		Global.Slot1 = Players In Slot(1, Team 1) == Null;
		Global.Within = Count Of(Players Within Radius(Vector(0, 0, 0), 1000, Team 1, Off));
		Global.WithinAll = Count Of(Players Within Radius(Vector(0, 0, 0), 1000, All Teams, Off));
		Destroy Dummy Bot(All Teams, 1);
		Wait(0.5, Ignore Condition);
		Global.Gone = Number Of Players(All Teams);
		Create Dummy Bot(Hero(Ana), All Teams, 2, Vector(0, 0, 0), Vector(0, 0, 1));
		Wait(0.5, Ignore Condition);
		Global.Again = Number Of Players(All Teams);
	}
}

rule("team 1")
{
	event
	{
		Ongoing - Each Player;
		Team 1;
		All;
	}

	actions
	{
		Global.Team1Rule = True;
	}
}
`

// Catches: the Workshop's Team filters and dummy bot teams in a free-for-all read as the server's team index 0. Stock: the
// team filter of All Players / Number Of Players / Players On Hero (graph 0x1B4A 0x4B5C, 0x4BA5, 0x4C10) is "All Teams or
// the player's Team Of", and Team Of a free-for-all player is All Teams, so Team 1 holds no one there; Create and Destroy
// Dummy Bot's text (0DE000000000BC8B, 0DE000000000CC23): 'The "All" option only works in free-for-all game modes, while the
// "Team" options only work in team-based game modes'. So on Deathmatch the Team 1 bot is not made, the All Teams bot is
// and goes again with Destroy Dummy Bot(All Teams); Team 1 counts 0. On Skirmish (the team mode) it is the other way round.
// Players In Slot(1, Team 1) is Null on both (0x49C6: GetPlayerAtSlot over team 0's slots, a free-for-all's players hold team
// 4's). Destroy All Dummy Bots (0x2115 n3) takes the bot by its own team, team 4 on Deathmatch. The rule event's team filter
// and Players Within Radius, whose stock forms are not read, keep the server's team index test: a Team 1 rule runs and Team 1
// counts the player and its bot on both.
func TestFreeForAllTeamFiltersAndDummyBotTeamsFollowTheWorkshopsText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name             string
		mapGUID, mode    uint64
		ffa              bool
		team1, all, made float64
		anas1, anasAll   float64
		slot1Null        bool
		gone, again      float64
		within           float64
	}{
		// free-for-all: the All Teams bot only (made 2), Team 1 holds no one, the bot goes again (1); the next All Teams bot
		// is made (2)
		{"deathmatch", guidname.MapTempleOfAnubis, deathmatchMode, true, 0, 2, 2, 0, 1, true, 1, 2, 1},
		// team mode: the Team 1 bot only (in slot 2: the player holds slot 0, and a held slot takes no bot), Team 1 holds the
		// player and that bot, Destroy Dummy Bot(All Teams) and the second
		// All Teams bot change nothing (2)
		{"skirmish", guidname.MapWorkshopExpanse, guidname.ModeSkirmish, false, 2, 2, 2, 1, 1, true, 2, 2, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, _, _ := workshopModeBench(t, c.mapGUID, c.mode, c.ffa, ffaTeamScript)
			g := a.m.WorkshopGlobals()
			get := func(i int) expr.Value { return g.EntityVar(g.Entity, int(expr.EntityVarKey(i))) }
			for sec := 0; sec < 10 && get(7) == nil; sec++ {
				a.run(1)
			}
			// the rule event's team filter and Players Within Radius keep the team index test (OnTeamIndex): their stock form
			// is not read, and a free-for-all's players hold index 0 here, so Team 1 holds whom All Teams holds
			want := []expr.Value{c.team1, c.all, c.anas1, c.anasAll, c.slot1Null, c.made, c.gone, c.again, true, c.within, c.within}
			for i, w := range want {
				if got := get(i); !expr.Equal(got, w) || got == nil {
					t.Errorf("global %d = %v, want %v", i, got, w)
				}
			}
			// Destroy All Dummy Bots: 0x2115 n3 takes each dummy bot (n1: the participants with the dummy mark 0x5C89) as
			// STUConfigVarGetTeam and STUConfigVarGetEntitySlot of it name it, the client's team 4 in a free-for-all.
			dummies := 0
			for _, b := range a.m.heroBots() {
				if !b.bot.dummy {
					continue
				}
				dummies++
				team, _ := a.m.teamOf(b.entity)
				if c.ffa != (team == freeForAllTeam) {
					t.Errorf("the dummy bot's team is %d, want the free-for-all team %v", team, c.ffa)
				}
				modeDummyBots{a.m}.DestroyDummyBot(0, team, b.bot.dummySlot)
			}
			if dummies != 1 {
				t.Errorf("%d dummy bots before Destroy All Dummy Bots, want 1", dummies)
			}
			for _, b := range a.m.heroBots() {
				if b.bot.dummy && !b.gone {
					t.Errorf("dummy bot %s (team %d slot %d) stays after Destroy All Dummy Bots", b.Describe(), b.team, b.bot.dummySlot)
				}
			}
		})
	}
}
