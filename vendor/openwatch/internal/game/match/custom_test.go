// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// The settings of the tests (keys of the 1.74 .0C6 schemas, rulesets.LimitOf).
const (
	healthKey     = 0x2537 // hero setting Health, float 0.1..5? (schema), read by 36 heroes' Hold a value (id 2537 or else 1)
	projectileKey = 0x2536 // hero setting Projectile Speed, read by graph 0x1D36 (max(0, id 2536 or else 1 x Value x 0.01))
	startManual   = 0x25CB // Game Mode Start: Manual
)

func floatSetting(id uint16, v float32) gamehost.HeroSetting {
	return gamehost.HeroSetting{ID: id, Kind: gamehost.SettingFloat, Bits: math.Float32bits(v)}
}

// newCustomBench is newBenchWith for a custom game room's match (NewCustom).
func newCustomBench(t testing.TB, game catalog.GameMap, c Custom) *bench {
	t.Helper()
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}, acked: map[*Player]int{}}
	deps := *testDeps(t)
	deps.Log = parentRuleLog{t}
	deps.Bots = &bots.Table{}
	a.m = NewCustom(&deps, game, 7, c, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	return a
}

// A custom game's mode settings go over the match's played values and each team's hero settings over its team's values
// (the team's for every hero, then the hero's): every graph's GetGameRulesetValue answers them. A setting the 1.74 schema
// does not allow (out of bounds, wrong kind) is left out.
func TestACustomGamesSettingsReachTheGraphsAsRulesetValues(t *testing.T) {
	t.Parallel()
	var c Custom
	c.On = true
	c.ModeRules = []gamehost.HeroSetting{{ID: 0x25C8, Kind: gamehost.SettingEnum, Bits: startManual}}
	c.HeroSettings[0].General = []gamehost.HeroSetting{floatSetting(healthKey, 2), floatSetting(projectileKey, 99)}
	c.HeroSettings[0].Heroes = map[uint64][]gamehost.HeroSetting{strikeHero: {floatSetting(projectileKey, 0.5)}}
	a := newCustomBench(t, practice([2]int{2, 2}), c)
	mode := a.m.maps.ModeGUID
	if got := a.m.rulesTable.Default(0x25C8, 0, mode); got != (expr.Asset{GUID: uint64(guidname.TypeIdentifier) | startManual}) {
		t.Errorf("Game Mode Start: %v, want Manual", got)
	}
	t0, t1 := a.m.rulesFor(&Player{team: 0}), a.m.rulesFor(&Player{team: 1})
	if got := t0.Default(healthKey, chargeHero, mode); got != 2.0 {
		t.Errorf("team 0's Health: %v, want 2", got)
	}
	if got := t0.Default(projectileKey, strikeHero, mode); got != 0.5 {
		t.Errorf("team 0's Projectile Speed for the hero: %v, want its own 0.5", got)
	}
	if got := t0.Default(projectileKey, chargeHero, mode); got == 99.0 {
		t.Errorf("an out-of-bounds Projectile Speed reached the graphs")
	}
	if got := t1.Default(healthKey, chargeHero, mode); got == 2.0 {
		t.Errorf("team 1 got team 0's Health")
	}
	if !a.m.IsCustom() {
		t.Error("the match is no custom game")
	}
}

// A body of a team whose Health is 2 sees 2 for its graphs' Hold a value (id 2537 or else 1): the ruleset reaches the body
// world. OPEN: the server's pools do not follow it yet (health 200 with Health 2 and without), see OPEN.md "From cg2".
func TestACustomGamesHealthSettingReachesTheBody(t *testing.T) {
	t.Parallel()
	var c Custom
	c.On = true
	c.HeroSettings[0].General = []gamehost.HeroSetting{floatSetting(healthKey, 2)}
	a := newCustomBench(t, practice([2]int{1, 0}), c)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	a.run(1)
	if p.bodyScript == nil {
		t.Fatal("no body script")
	}
	if got := p.bodyScript.World.Ruleset(healthKey); got != 2.0 {
		t.Fatalf("the body's ruleset value of Health: %v, want 2", got)
	}
	// The pools are 0033's base times its code value 0x254B (healthScale): the client's bar shows the same maximum.
	base := a.m.deps.Pools.Body(strikeHero)
	want := 2 * (base.Health + base.Armour + base.Shields)
	if got := p.Pools(); got[0]+got[1]+got[2] != want {
		t.Errorf("pools under Health 200 %%: %v, want a sum of %v", got, want)
	}
}

// A body's graphs see the team's Projectile Speed for its hero (the body world answers a ruleset key that has a value as its
// entity variable: driver.BodyWorld.EntityVar), the value combat scales a weapon's m_projectileSpeed by (ReadFlight).
func TestACustomGamesProjectileSpeedReachesTheBody(t *testing.T) {
	t.Parallel()
	var c Custom
	c.On = true
	c.HeroSettings[0].Heroes = map[uint64][]gamehost.HeroSetting{strikeHero: {floatSetting(projectileKey, 0.5)}}
	a := newCustomBench(t, practice([2]int{1, 0}), c)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	a.run(1)
	if p.bodyScript == nil {
		t.Fatal("no body script")
	}
	if got := p.bodyScript.World.Ruleset(projectileKey); got != 0.5 {
		t.Fatalf("the body's ruleset value of Projectile Speed: %v, want 0.5", got)
	}
}

// Game Mode Start Manual holds the mode graph in its waiting stage (#59 = 0) until the owner starts the game mode (24018
// action 5 -> StartGameMode -> message 0x789 to the graph). 0xF4A: n0 switches on #59, stage 0 is n11 (s6, keeps 0x700 up
// through n10) whose transition reads 0x25C8: Immediately n77 -> n12 (#59 = 1), Manual n79 -> n80 (#9677, which n81 -> n82
// set from 0x789) -> n12, All Slots n78 -> n7 -> n14 (both teams) -> n12 else n80. The engine's 0x691 (n1 -> n51 -> n74 ->
// n385 -> n148: #59 + 1) moves the stage on by itself, so a custom game does not send it at the world entry and the waiting
// stage decides. Assault, Escort and Control (their graphs have the same three-way test), one player a team.
func TestACustomGameWaitsForStartGameModeUnderManualStart(t *testing.T) {
	t.Parallel()
	const startImmediately = 0x25C9
	cases := []struct {
		name     string
		mapGUID  uint64
		modeGUID uint64
		mode     string
		slots    []int
	}{
		{"Assault", guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", []int{1, 1}},
		{"Escort", guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", []int{3, 3}},
		{"Control", guidname.MapIlios, guidname.ModeControl, "Control", []int{1, 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			game, ok := testDeps(t).Maps.Find(tc.mapGUID, tc.modeGUID, tc.mode, false, tc.slots)
			if !ok {
				t.Skip("no " + tc.mode + " data")
			}
			open := func(start uint32) *bench {
				var c Custom
				c.On = true
				c.ModeRules = []gamehost.HeroSetting{{ID: 0x25C8, Kind: gamehost.SettingEnum, Bits: start}}
				a := newCustomBench(t, game, c)
				a.m.deps.Settings.AssembleSeconds = 2
				if a.m.modePlay.mode == nil {
					t.Fatal("no mode script")
				}
				for i := 0; i < 2; i++ {
					p := a.join(uint64(i+1), string(rune('A'+i)), i)
					a.spawn(p)
					a.pick(p, strikeHero)
				}
				return a
			}
			a := open(startManual)
			for sec := 0; sec < 20; sec++ {
				a.run(1)
				if s := modeStage(a); s != 0 {
					t.Fatalf("stage %d after %d s under Manual with no Start Game Mode, want 0", s, sec+1)
				}
			}
			if !a.m.modePlay.mode.Raised(guidname.MessageWaiting) || a.now < a.m.assembleEnds.Get() {
				t.Fatal("the mode must still wait after the host's countdown expires")
			}
			if got := a.m.Phase(); got != combat.PhaseAssemble {
				t.Fatalf("phase %d while the mode waits, want assembly pending", got)
			}
			a.m.StartGameMode()
			if !a.m.GameModeStarted() || a.m.modePlay.mode.Received(guidname.MessageGameModeStart) == 0 {
				t.Fatalf("Start Game Mode: started %v, graph took 0x789 %d times", a.m.GameModeStarted(), a.m.modePlay.mode.Received(guidname.MessageGameModeStart))
			}
			a.run(2)
			if s := modeStage(a); s < 1 {
				t.Fatalf("stage %d 2 s after Start Game Mode, want >= 1", s)
			}
			a.m.EndMatch()
			if !a.m.over() {
				t.Error("End Match left the custom game on")
			}
			b := open(startImmediately)
			b.run(2)
			if s := modeStage(b); s < 1 {
				t.Fatalf("stage %d 2 s into an Immediately game, want >= 1", s)
			}
		})
	}
}

// The lobby's spec reaches the match: a room's Start hands the game server a MapSpec with Custom and the settings, and the
// factory makes a custom game's match with them (server.NewMatchFunc).
func TestARoomsStartMakesACustomMatchWithItsSettings(t *testing.T) {
	t.Parallel()
	spec := gamehost.MapSpec{Practice: true, TeamSizes: [2]int{2, 2}, Custom: true, Owner: 42}
	spec.HeroSettings[1].General = []gamehost.HeroSetting{floatSetting(healthKey, 3)}
	sm, err := NewFactory(testDeps(t)).NewMatch(spec, 0, func(server.Player) {})
	if err != nil {
		t.Fatal(err)
	}
	m := sm.(*Match)
	if !m.IsCustom() || m.custom.Owner != 42 {
		t.Fatalf("custom %v owner %d, want a custom game of 42", m.IsCustom(), m.custom.Owner)
	}
	if got := m.rulesFor(&Player{team: 1}).Default(healthKey, chargeHero, m.maps.ModeGUID); got != 3.0 {
		t.Errorf("team 1's Health: %v, want 3", got)
	}
	var _ server.GameModeStarter = m
	var _ server.Ender = m
}

// Catches: a room's Add AI that reaches the game server and makes no bot (the match kept no AI roster: SetAI was dropped),
// AI players on the wrong team, AI that stand still (no hero AI), and a Remove AI or a team move that leaves the old bot in.
// Assault, one player: the room's two AI players join their teams as their heroes with their difficulty and run their
// hero's AI; SetAI without the first takes it away, and SetAI with the second on the other team makes it again there.
func TestARoomsAIPlayersJoinTheirTeamsAndLeaveWhenRemoved(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Skip("no Assault data")
	}
	var heroes []uint64
	for _, h := range deps.Heroes.All() {
		if !h.NPC && h.GUID != strikeHero {
			heroes = append(heroes, h.GUID)
		}
	}
	if len(heroes) < 2 {
		t.Skip("fewer than two heroes")
	}
	ai := []gamehost.AISpec{
		{ID: 0x7A00000000000001, Hero: heroes[0], Team: 1, Difficulty: 3},
		{ID: 0x7A00000000000002, Hero: heroes[1], Team: 0, Difficulty: 1},
	}
	a := newCustomBench(t, game, Custom{On: true, AI: ai})
	roomBots := func() map[uint64]*Player {
		out := map[uint64]*Player{}
		for _, b := range a.m.heroBots() {
			if b.bot.customAI != 0 {
				out[b.bot.customAI] = b
			}
		}
		return out
	}
	if n := len(roomBots()); n != 0 {
		t.Fatalf("%d room AI bots before any player joined, want 0 (they wait as the fill does)", n)
	}
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for k := 0; k < 5*62 && len(roomBots()) < 2; k++ {
		a.step()
	}
	a.run(1) // the AI controllers are made at the bots' first steps
	got := roomBots()
	for _, want := range ai {
		b := got[want.ID]
		if b == nil {
			t.Fatalf("no bot for the room's AI player %X; bots %v", want.ID, got)
		}
		if b.team != want.Team || b.hero.GUID != want.Hero || b.bot.level != want.Difficulty || !b.hasBody || !b.spawned {
			t.Errorf("AI %X: team %d hero %X level %d body %v spawned %v, want team %d hero %X level %d", want.ID, b.team,
				b.hero.GUID, b.bot.level, b.hasBody, b.spawned, want.Team, want.Hero, want.Difficulty)
		}
		if b.bot.brain == nil {
			t.Errorf("AI %X (%s) runs no hero AI", want.ID, b.hero.Name)
		}
	}
	first, second := got[ai[0].ID], got[ai[1].ID]
	a.m.SetAI([]gamehost.AISpec{{ID: ai[1].ID, Hero: ai[1].Hero, Team: 1, Difficulty: 2}})
	a.step()
	got = roomBots()
	if !first.gone || got[ai[0].ID] != nil {
		t.Errorf("the removed AI player %X is still in the match", ai[0].ID)
	}
	if !second.gone {
		t.Error("the AI player moved to the other team kept its old bot")
	}
	if b := got[ai[1].ID]; b == nil || b.team != 1 || b.bot.level != 2 {
		t.Fatalf("the moved AI player: %v, want a bot on team 1 at difficulty 2", b)
	}
	if n := len(a.m.Players()); n != 1 {
		t.Errorf("the match lists %d players, want the one human", n)
	}
}

// Catches: a custom game's hero roster not applied. A room of one hero (Settings > Heroes: only Doomfist) offered and took
// every hero (live 2026-11-10).
func TestACustomGamesHeroRosterLimitsTheHeroes(t *testing.T) {
	t.Parallel()
	var c Custom
	c.On = true
	c.HeroSettings[0] = gamehost.TeamSettings{Roster: []uint64{strikeHero}, RosterEnabled: true} // team 1: only that hero
	c.HeroSettings[1] = gamehost.TeamSettings{Roster: []uint64{strikeHero}}                      // team 2: all but it
	a := newCustomBench(t, practice([2]int{2, 2}), c)
	p0, p1 := a.join(1, "A", 0), a.join(2, "B", 1)
	f := controllerFacts{a.m}
	if !f.CanUse(p0.entity, strikeHero) || f.CanUse(p0.entity, chargeHero) {
		t.Errorf("team 1 (only %X): uses it %v, another %v", strikeHero, f.CanUse(p0.entity, strikeHero), f.CanUse(p0.entity, chargeHero))
	}
	if f.CanUse(p1.entity, strikeHero) || !f.CanUse(p1.entity, chargeHero) {
		t.Errorf("team 2 (all but %X): uses it %v, another %v", strikeHero, f.CanUse(p1.entity, strikeHero), f.CanUse(p1.entity, chargeHero))
	}
	// the body before the pick: a room of Bastion alone spawned Soldier: 76 (a hosted server, 2026-11-24)
	if a.m.deps.Heroes.Fallback().GUID == strikeHero {
		t.Fatal("the fallback hero is the roster's: the check below proves nothing")
	}
	if p0.hero.GUID != strikeHero || !c.HeroSettings[1].Allows(p1.hero.GUID) {
		t.Errorf("before a pick team 1 plays %X, team 2 %X; want each a hero its roster gives", p0.hero.GUID, p1.hero.GUID)
	}
	// a roster without the fallback hero: the first hero it gives that a player may pick, never a training or mission one
	fallback := testDeps(t).Heroes.Fallback().GUID
	c.HeroSettings[1] = gamehost.TeamSettings{Roster: []uint64{strikeHero, fallback}}
	b := newCustomBench(t, practice([2]int{2, 2}), c)
	q := b.join(2, "B", 1)
	if q.hero.NPC || !c.HeroSettings[1].Allows(q.hero.GUID) {
		t.Errorf("a team of all but %X and the fallback %X plays %X (NPC %v) before a pick", strikeHero, fallback, q.hero.GUID, q.hero.NPC)
	}
}

// Catches: a custom game's Respawn Time Scalar (0x253B) and Allow Hero Switching (0x2533) not reaching the mode's body script
// 0x0C8E, which reads them as variables of the mode entity (STUConfigVarGetMasterEntity), not by GetGameRulesetValue: n55
// makes the respawn wait 9575 from the mode's time 2153 and 0x253B (1 when unset), n56 and n61 switch on 0x2533 (true when
// unset). The body worlds read the mode entity's variables from the mode's runner (othersOf), which takes the settings as
// variables when it starts (modescript.Config.Rules).
func TestACustomGamesModeEntityHoldsItsSettingsForTheBodies(t *testing.T) {
	t.Parallel()
	var c Custom
	c.On = true
	c.ModeRules = []gamehost.HeroSetting{floatSetting(0x253B, 0.5), {ID: 0x2533, Kind: gamehost.SettingBool, Bits: 0}}
	a := newCustomBench(t, practice([2]int{2, 2}), c)
	comp := a.m.othersOf(a.m.modeSettings())
	if comp == nil {
		t.Fatal("the body worlds find no component for the mode entity")
	}
	for key, want := range map[int]expr.Value{0x253B: 0.5, 0x2533: false} {
		if v := comp.EntityVar(key, false); v == nil || v.Base() != want {
			t.Errorf("the mode entity's %#x is %v, want %v", key, v, want)
		}
	}
}

// Catches: a custom game's Spawn Training Bots off (0x6B7A) still filling the Practice Range with its training bots. No graph
// reads the setting, so the match itself leaves them out.
func TestACustomGameWithoutTrainingBotsMakesNone(t *testing.T) {
	t.Parallel()
	if len(newBenchWith(t, practice([2]int{1, 1}), nil).m.bots) == 0 {
		t.Skip("no training bots in the data")
	}
	open := func(spawn uint32) int {
		var c Custom
		c.On = true
		c.ModeRules = []gamehost.HeroSetting{{ID: spawnTrainingBots, Kind: gamehost.SettingBool, Bits: spawn}}
		deps := *testDeps(t)
		deps.Log = parentRuleLog{t}
		return len(NewCustom(&deps, practice([2]int{1, 1}), 7, c, func(server.Player) {}).bots)
	}
	if n := open(0); n != 0 {
		t.Errorf("Spawn Training Bots off: %d training bots, want none", n)
	}
	if n := open(1); n == 0 {
		t.Error("Spawn Training Bots on: no training bots")
	}
}

// Catches: the clients playing a custom game with the mode's defaults and every hero open. The merge a784ace50 left 20300's
// game setup with the viewer's entry alone at +0xD8 and no team roster, so the graphs the clients run themselves (Enemy
// Health Bars 0x2543 in the nameplate graph 0D24) and the hero select never saw the room's choices.
func TestACustomGamesSetupCarriesItsModeSettingsAndRosters(t *testing.T) {
	t.Parallel()
	var c Custom
	c.On = true
	c.ModeRules = []gamehost.HeroSetting{
		{ID: 0x2543, Kind: gamehost.SettingBool, Bits: 0}, // Enemy Health Bars off
		{ID: 0x2543, Kind: gamehost.SettingInt, Bits: 5},  // the wrong kind: left out
		{ID: 0xFFFF, Kind: gamehost.SettingBool, Bits: 1}, // no such setting: left out
	}
	c.HeroSettings[0] = gamehost.TeamSettings{Roster: []uint64{strikeHero}, RosterEnabled: true}
	a := newCustomBench(t, practice([2]int{2, 2}), c)
	p0 := a.join(1, "A", 0)
	setup := jamcodec.MessageAt(jamcodec.MessageAt(a.m.gameStruct(p0), "+0x0"), "+0x0")
	vars := jamcodec.ListAt(setup, "+0xD8")
	want := []any{jamcodec.Message{"+0x0": p0.entity}, jamcodec.Message{"+0x0": uint32(0), "+0x4": uint16(0x2543), "+0x6": uint8(gamehost.SettingBool)}}
	if !reflect.DeepEqual(vars, want) {
		t.Errorf("the game setup's +0xD8 is %v, want %v", vars, want)
	}
	teams := jamcodec.ListAt(setup, "+0xC0")
	if len(teams) != 2 {
		t.Fatalf("the game setup has %d teams", len(teams))
	}
	first, second := teams[0].(jamcodec.Message), teams[1].(jamcodec.Message)
	if !reflect.DeepEqual(first["+0x48"], []any{uint16(strikeHero & 0xFFFF)}) || first["+0x62"] != true {
		t.Errorf("team 1's roster is %v, enabled %v; want only %X", first["+0x48"], first["+0x62"], strikeHero)
	}
	if _, has := second["+0x48"]; has {
		t.Errorf("team 2 has no roster setting but is sent %v", second["+0x48"])
	}
}

// Catches: a pick of a hero the custom game's roster leaves out freezing the player's hero select (a tester, 2026-11-25: a hero
// set off in the lobby, then picked and locked in). The client's Pressed Hero / Pressed Lock (288B n242 -> n34 -> n241 -> n208)
// shows the lock (#17598 := 1) and sends 1361; the server's n31 -> n41 -> n214 -> n36 refuses a hero IsHeroPlayable does not pass
// and n200 sends 1399 to the owner, whose client n201 -> n205 / n204 lifts the lock and goes back to the hero played. The controller's
// 1399 never reached its own client, so the screen stayed locked on a hero the server never took.
func TestARefusedPickOfAHeroTheRosterLeavesOutReachesTheOwner(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{3, 3})
	if !ok {
		t.Skip("no Gibraltar Escort in the map list")
	}
	var c Custom
	c.On = true
	c.HeroSettings[0] = gamehost.TeamSettings{Roster: []uint64{strikeHero}} // team 1: every hero but this one
	a := newCustomBench(t, game, c)
	p := a.join(1, "Ann", 0)
	view := viewOf(t, a, p)
	a.ackDelay(p, 2, nil)
	a.spawn(p)
	if p.controller == nil {
		t.Fatal("the player's controller does not run from its graph")
	}
	a.pick(p, strikeHero)
	a.run(1)
	if l := lockState(a, view, p); l.server || l.serverHero == strikeHero {
		t.Fatalf("the server took the pick of a hero the roster leaves out: %+v", l)
	}
	if ran := view.Ran(p.entity, 0x288B, 200); len(ran) != 1 {
		t.Errorf("the owner's client ran 288B n200 (1399, the refusal) %d times, want once", len(ran))
	}
	a.pick(p, chargeHero) // the next pick of a hero the roster gives is taken
	a.run(1)
	if l := lockState(a, view, p); !l.server || !l.client || l.serverHero != chargeHero {
		t.Errorf("a pick after the refusal: %+v, want %X locked", l, chargeHero)
	}
	if ran := view.Ran(p.entity, 0x288B, 200); len(ran) != 1 {
		t.Errorf("after a taken pick the owner's client ran 288B n200 %d times, want once", len(ran))
	}
}

// clientRosterAllows is the client's roster test of a game setup (called by CanUseHero with the hero GUID
// and the player's team): the team whose +0x60 is the player's team, else the one whose +0x60 is 5 (STUGameRulesetTeamTeamAllOthers,
// ), else every hero; then the hero's low word in +0x48, with +0x62 set the heroes allowed, clear the heroes refused.
func clientRosterAllows(setup jamcodec.Message, team int, hero uint64) bool {
	find := func(id uint64) (jamcodec.Message, bool) {
		for _, raw := range jamcodec.ListAt(setup, "+0xC0") {
			if t, ok := raw.(jamcodec.Message); ok && jamcodec.UintAt(t, "+0x60") == id {
				return t, true
			}
		}
		return nil, false
	}
	t, ok := find(uint64(team))
	if !ok {
		if t, ok = find(5); !ok {
			return true
		}
	}
	listed := false
	for _, v := range jamcodec.ListAt(t, "+0x48") {
		if n, ok := jamcodec.Uint(v); ok && uint16(n) == uint16(hero) {
			listed = true
		}
	}
	return listed == (t["+0x62"] == true)
}

// clientTeam is the team the client's CanUseHero asks the roster for: reads the entity's filter bits 23 to 27 (the
// index of the bit set).
func clientTeam(p *Player) int { return bits.TrailingZeros64(p.teamBit() >> 23) }

// Catches: the hero select letting a player pick a hero the server then refuses. The client greys a hero out and sends no pick
// for it (288B n241, and the list's item 0x63AB) from IsHeroPlayable, which is CanUseHero over 20300's
// game setup; the server's IsHeroPlayable is controllerFacts.CanUse. A free-for-all's setup carried no roster, so the client
// offered every hero while the server refused those the room's roster left out (the room's only team entry, +0x60 4).
func TestTheHeroSelectOffersTheHeroesTheServerTakes(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	escort, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{3, 3})
	if !ok {
		t.Skip("no Gibraltar Escort in the map list")
	}
	ffa, ok := deps.Maps.Find(guidname.MapKingsRow, guidname.ModeDeathmatch, "Deathmatch", true, []int{8})
	if !ok {
		t.Skip("no King's Row Deathmatch in the map list")
	}
	for _, tc := range []struct {
		name  string
		game  catalog.GameMap
		teams [2]gamehost.TeamSettings
	}{
		{"both teams", escort, [2]gamehost.TeamSettings{{Roster: []uint64{strikeHero}}, {Roster: []uint64{chargeHero}, RosterEnabled: true}}},
		{"one team", escort, [2]gamehost.TeamSettings{{}, {Roster: []uint64{strikeHero}}}},
		{"free-for-all", ffa, [2]gamehost.TeamSettings{{Roster: []uint64{strikeHero}}}},
	} {
		var c Custom
		c.On, c.HeroSettings = true, tc.teams
		a := newCustomBench(t, tc.game, c)
		f := controllerFacts{a.m}
		for i, p := range []*Player{a.join(1, "A", 0), a.join(2, "B", 1)} {
			setup := jamcodec.MessageAt(jamcodec.MessageAt(a.m.gameStruct(p), "+0x0"), "+0x0")
			for _, h := range []uint64{strikeHero, chargeHero} {
				if client, server := clientRosterAllows(setup, clientTeam(p), h), f.CanUse(p.entity, h); client != server {
					t.Errorf("%s, player %d (team %d): the client's hero select offers %X %v, the server takes it %v", tc.name, i, clientTeam(p), h, client, server)
				}
			}
		}
	}
}

// Catches: the server refusing a hero a "Filter categories" state allows (0C90 n6 STUStatescriptStateHeroSelect, component 74's
// list) for the roster's sake. The client's CanUseHero answers true at the list's allowed heroes before it reads the
// game setup's roster, so the client offers the hero.
func TestAHeroAFilterAllowsIsTakenAsTheClientOffersIt(t *testing.T) {
	t.Parallel()
	var c Custom
	c.On = true
	c.HeroSettings[0] = gamehost.TeamSettings{Roster: []uint64{strikeHero}}
	a := newCustomBench(t, practice([2]int{2, 2}), c)
	p := a.join(1, "A", 0)
	f := controllerFacts{a.m}
	f.SetHeroFilter(p.entity, &runtime.State{}, &heroselect.Filter{Allow: []uint64{strikeHero}})
	if !f.CanUse(p.entity, strikeHero) {
		t.Errorf("a filter allows %X, which the client offers, but the server refuses it for the roster", strikeHero)
	}
}

// Catches: a pick the roster leaves out taken where the hand-written controller runs (no mode graph: GameMessage's switchHero),
// which read no roster.
func TestTheHandWrittenControllerRefusesAHeroTheRosterLeavesOut(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{3, 3})
	if !ok {
		t.Skip("no Gibraltar Escort in the map list")
	}
	var c Custom
	c.On = true
	c.HeroSettings[0] = gamehost.TeamSettings{Roster: []uint64{strikeHero}}
	a := newCustomBench(t, game, c)
	a.m.modePlay.mode = nil // no mode graph: the hand-written controller
	p := a.join(1, "Ann", 0)
	a.spawn(p)
	if p.controller != nil {
		t.Fatal("the controller runs from its graph")
	}
	a.pick(p, strikeHero)
	a.run(1)
	if p.hero.GUID == strikeHero {
		t.Errorf("the hand-written controller took a pick of %X, which the roster leaves out", strikeHero)
	}
	a.pick(p, chargeHero)
	a.run(1)
	if p.hero.GUID != chargeHero {
		t.Errorf("a pick of %X, which the roster gives, left the player %X", chargeHero, p.hero.GUID)
	}
}

// A room's match writes its settings in its recording's match line, and a replay makes the same room of them (recordedCustom);
// a match that is no room's writes none. Catches: the 494C recording of 2026-11-30 (a room's Escort with 2 mode settings),
// whose replay made a plain match that left stage 0 before its players loaded and agreed with 21 lines of the recording. The
// line is read as the replay reads it (readReplayLines): the 8162 recording of 2026-12-01 lost its AI heroes' low bits in a
// float64, and its replay's bots were all Roadhog.
func TestARoomsRecordingLineHoldsItsSettings(t *testing.T) {
	t.Parallel()
	c := Custom{On: true, Owner: 318161845, ModeRules: []gamehost.HeroSetting{floatSetting(2598, 1.5)}}
	c.HeroSettings[1].General = []gamehost.HeroSetting{floatSetting(2550, 2)}
	c.AI = []gamehost.AISpec{{ID: 0x7A00000000000001, Hero: 0x02E0000000000079, Team: 1, Difficulty: 2}}
	read := func(m *Match) map[string]any {
		text, err := json.Marshal(m.matchLine())
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "inputs.jsonl")
		if err := os.WriteFile(path, append(text, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		return readReplayLines(t, path)[0]
	}
	room := newCustomBench(t, practice([2]int{1, 1}), c).m
	if got := recordedCustom(t, read(room)); !reflect.DeepEqual(got, room.custom) {
		t.Errorf("the replay's room: %+v, the match's %+v", got, room.custom)
	}
	room.maps.PremadeRuleset = 0x0FD000000000002E // the room's mode's (customroom.go +0xA8): the replay plays its rules
	if got := replayHex(read(room)["premade_ruleset"]); got != room.maps.PremadeRuleset {
		t.Errorf("the line's premade ruleset is %X, the match's %X", got, room.maps.PremadeRuleset)
	}
	if line := read(newBenchWith(t, practice([2]int{1, 1}), nil).m); line["custom"] != nil {
		t.Errorf("a plain match's line holds a room: %v", line["custom"])
	}
}

// A recording holds each tick a match ran with the time it was given, and a room owner's start of the game mode at its tick,
// and its replay starts at the first of those ticks. Catches: the replay of CC39 (2026-11-30), which began its ticks at the
// bench's 1000 where the live match began at the server's 193012, drew the first tick's pick there and never started the
// mode the owner started from the lobby (stage 1 at tick 193409).
func TestARecordingHoldsTheTicksTimesAndTheOwnersStart(t *testing.T) {
	dir := t.TempDir()
	a := recordedBench(t, practice([2]int{1, 1}), 0, Custom{On: true, Owner: 1}, func(d *Deps) { d.InputsDir = dir })
	times := map[int]float64{}
	a.onTick = func() { times[a.tick] = a.now }
	a.step()
	a.step()
	a.m.StartGameMode()
	a.step()
	a.m.inputs.close()
	path, err := matchInputs(dir)
	if err != nil {
		t.Fatal(err)
	}
	lines := readReplayLines(t, path)
	ticks, started := map[int]float64{}, -1
	for _, l := range lines {
		k, _ := l["k"].(float64)
		switch l["t"] {
		case "tick":
			ticks[int(k)] = replayNum(l["now"])
		case "gamemodestart":
			started = int(k)
		}
	}
	if !reflect.DeepEqual(ticks, times) {
		t.Errorf("the tick lines: %v, the ticks run: %v", ticks, times)
	}
	if started != 1002 {
		t.Errorf("the owner's start recorded at tick %d, want 1002", started)
	}
	if start, ok := recordedStart(lines); !ok || start != 1001 {
		t.Errorf("a replay starts at %d (%v), want 1001", start, ok)
	}
}
