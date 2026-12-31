// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/workshop"
)

// dummyActionScript makes a dummy Ana at the player once the player has spawned (Global.Bot) and runs ACTION while the player holds
// Crouch.
const dummyActionScript = `
variables
{
	global:
		0: Bot
}

rule("bot")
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
		Global.Bot = Last Created Entity;
	}
}

rule("crouch")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Is Dummy Bot(Event Player) == False;
		Is Button Held(Event Player, Button(Crouch)) == True;
	}

	actions
	{
		ACTION
	}
}
`

// dummyAction is a Skirmish on Workshop Expanse that runs dummyActionScript with action, player A as Genji: it returns the
// dummy bot (made facing yaw 0) once it stands, A having pressed Crouch, and then runs on for seconds.
func dummyAction(t *testing.T, action string, seconds float64) (*bench, *Player) {
	t.Helper()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWorkshopExpanse, guidname.ModeSkirmish, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Skirmish data")
	}
	s, err := workshop.ParseText(strings.Replace(dummyActionScript, "ACTION", action, 1))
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
	var bot *Player
	for sec := 0; sec < 90 && bot == nil; sec++ {
		a.run(1)
		for _, b := range a.m.heroBots() {
			if b.bot.dummy && b.hasBody && (workshopState{a.m}).Alive(b.entity) {
				bot = b
			}
		}
	}
	if bot == nil {
		t.Fatal("no dummy bot stands")
	}
	if bot.mover.Yaw != 0 {
		t.Fatalf("the dummy bot was made facing yaw %d, want 0", bot.mover.Yaw)
	}
	holdCrouch(a, p, 2, nil)
	a.run(seconds)
	return a, bot
}

// Catches: a Workshop Set Facing that does not turn a dummy bot (player report: "Set facing does not change the dummy bot's
// facing direction"). Graph 0x1DB2 takes its server-only branch (n18 -> n19) for a target whose 0x5C89 is set, which nothing
// set; that branch holds the aim mods 28-31 for one command frame (n22 -> n21), which the mover took only from the next frame and
// a bot's step then ran again without; and the bot's next command turned it back to the yaw it was made with. Facing +x is yaw
// 16384; the pitch (26.6 degrees down) is not kept, as a dummy's made pitch is not (the report's thread: vanilla too).
func TestWorkshopSetFacingTurnsADummyBot(t *testing.T) {
	t.Parallel()
	_, bot := dummyAction(t, "Set Facing(Global.Bot, Vector(1, -0.500, 0), To World);", 2)
	if bot.mover.Yaw != 16384 || bot.mover.Pitch != 0 {
		t.Errorf("2 s after Set Facing +x the dummy bot faces yaw %d pitch %d, want 16384 and 0", bot.mover.Yaw, bot.mover.Pitch)
	}
}

// Catches: a Workshop Start Facing that does not turn a dummy bot ("does not work, even when continuously executed in a loop"):
// 0x1DAC n31 takes the server-only aim mods (n41) only for a target whose 0x5C89 is set. At 180 degrees a second it turns the
// quarter turn to +x in half a second and holds it, its pitch with it (26.6 degrees down, 4836).
func TestWorkshopStartFacingTurnsADummyBot(t *testing.T) {
	t.Parallel()
	_, bot := dummyAction(t, "Start Facing(Global.Bot, Vector(1, -0.500, 0), 180, To World, Direction and Turn Rate);", 2)
	if bot.mover.Yaw != 16384 || bot.mover.Pitch != 4836 {
		t.Errorf("2 s after Start Facing +x the dummy bot faces yaw %d pitch %d, want 16384 and 4836", bot.mover.Yaw, bot.mover.Pitch)
	}
}

// Catches: a dummy bot invulnerable after the Workshop's Resurrect, which Clear Status(Invincible) did not end (player report:
// "Dummy bots remain invulnerable for approximately 2 seconds after resurrection"). The Workshop's Resurrect plays no status in
// the data: 0x1481 n2 -> n1 sends 0xA21, which only the mode body script 0x0C8E takes (n86 -> n87 -> n88 Respawn with
// m_isResurrection -> n89 0x67 -> n144), and 0x67's takers only count it (0x026A n54 -> n53 -> n175 TrackStat, 0x0B8B n79 -> n75
// -> n76 SetVar). Mercy's Resurrect reaches the same graph's 0x686 way (n3 -> n4 -> n12 Respawn -> n13 0x67 -> n14 0x6B), and
// only 0x6B brings the PhaseOut (0x01C7 n34 -> n32 plays 0x00CB). The server held every revived body invincible 2.25 s on its own
// (the Overwatch Wiki's figure), so a Damage 0.3 s after did nothing. A dummy bot gets no such hold (user, 2026-12-20: retail's
// Workshop dummy bots are hurt at once); a player keeps it (TestAWorkshopResurrectedPlayerIsInvincibleForAMoment).
func TestWorkshopResurrectedDummyBotIsHurtAtOnce(t *testing.T) {
	t.Parallel()
	a, bot := dummyAction(t, "Kill(Global.Bot, Null); Wait(1, Ignore Condition); Resurrect(Global.Bot); Wait(0.300, Ignore Condition); Damage(Global.Bot, Event Player, 100);", 2)
	st := workshopState{a.m}
	if !st.Alive(bot.entity) || st.Health(bot.entity) != 100 {
		t.Errorf("after Kill, Resurrect and Damage 100 0.3 s later the dummy Ana is alive %v at %.0f, want alive at 100", st.Alive(bot.entity), st.Health(bot.entity))
	}
}

// Catches: a player the Workshop's Resurrect brings back who is hurt at once. The data plays no status for it (0x0C8E n86 -> n88
// -> n89 -> n144, TestWorkshopResurrectedDummyBotIsHurtAtOnce); the server holds a resurrected player invincible for
// reviveInvincibleFor (holdRevived), so a Damage with no damager 0.3 s after does nothing, and one 2.5 s after hurts.
func TestAWorkshopResurrectedPlayerIsInvincibleForAMoment(t *testing.T) {
	t.Parallel()
	a, _ := dummyAction(t, "Kill(Event Player, Null); Wait(1, Ignore Condition); Resurrect(Event Player); Wait(0.300, Ignore Condition); Damage(Event Player, Null, 50); Wait(2.200, Ignore Condition); Damage(Event Player, Null, 50);", 1.5)
	var p *Player
	for _, q := range a.m.players {
		if q.bot == nil {
			p = q
		}
	}
	st := workshopState{a.m}
	full := st.MaxHealth(p.entity)
	if h := st.Health(p.entity); !st.Alive(p.entity) || full <= 50 || h != full {
		t.Fatalf("0.2 s after the Damage the player is alive %v at %.0f, want alive at %.0f", st.Alive(p.entity), h, full)
	}
	a.run(2.5)
	if h := st.Health(p.entity); h != full-50 {
		t.Errorf("after a second Damage 50 2.5 s after the revive the player is at %.0f, want %.0f", h, full-50)
	}
}

// Catches: a dummy bot that drops a yaw a test command gave it (PressWithBot's Keep with a Yaw sets the bot's yaw): the bot takes
// its body's yaw only when something other than its own command turned the body (Set Facing's aim mods), so a yaw set between
// its commands is the next command's.
func TestADummyBotKeepsATestCommandsYaw(t *testing.T) {
	t.Parallel()
	a, bot := dummyAction(t, "Wait(0.016, Ignore Condition);", 0.5)
	bot.bot.yaw = wrapYaw(8192) // a quarter of the way to +x, as PressWithBot's Keep with a Yaw of 45 sets it
	a.run(1)
	if bot.mover.Yaw != 8192 {
		t.Errorf("1 s after the bot's yaw was set to 8192 its body faces yaw %d, want 8192", bot.mover.Yaw)
	}
}

// Catches: a Workshop Destroy All Dummy Bots that takes no dummy bot, or a player: 0x2115 n1 keeps the participants (the
// players' own entities) whose 0x5C89 (dummyBotVar) is set, which a dummy bot's body held and its own entity did not.
func TestWorkshopDestroyAllDummyBotsTakesOnlyTheDummy(t *testing.T) {
	t.Parallel()
	a, _ := dummyAction(t, "Destroy All Dummy Bots;", 1)
	var dummies, players int
	for _, p := range a.m.players {
		switch {
		case p.bot != nil && p.bot.dummy && !p.gone:
			dummies++
		case p.bot == nil && p.hasBody:
			players++
		}
	}
	if dummies != 0 || players != 1 {
		t.Errorf("after Destroy All Dummy Bots %d dummy bots stay and %d players have a body, want 0 and 1", dummies, players)
	}
}

// Catches: the server-only mod timing of a dummy bot's step reaching another body. Only a Workshop dummy bot takes a mod begun
// between its frames into its step and keeps its server-only mods at a hold's end; a player, a filler, a custom-game AI and a
// test bot are stepped as a client predicts them.
func TestOnlyADummyBotStepsServerOnlyMods(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		p    *Player
		want bool
	}{
		{"player", &Player{}, false},
		{"filler", &Player{bot: &heroBot{fill: true, level: 2}}, false},
		{"custom-game AI", &Player{bot: &heroBot{customAI: 7}}, false},
		{"test bot", &Player{bot: &heroBot{passive: true}}, false},
		{"dummy bot", &Player{bot: &heroBot{dummy: true}}, true},
	} {
		if got := c.p.stepsServerOnlyMods(); got != c.want {
			t.Errorf("a %s steps server-only mods: %v, want %v", c.name, got, c.want)
		}
	}
}

// Catches: a dummy bot that shares a slot with a player, so Player At Slot (ParticipantAt, the walk over the
// participants by filter team and component 74 slot byte) answers whichever comes first, a create into a held slot making a
// bot ("so long as the slot is available", 07C CA6B), a dummy bot's slot as much as a player's, and the dummy bot work
// renumbering the players (F-2629: they keep the match slots they had, a team-1 player in slot 1). Outside Genji: two Mercy
// players and Ana, Reinhardt and Zenyatta dummy bots.
func TestADummyBotNeverSharesAPlayersSlot(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWorkshopExpanse, guidname.ModeSkirmish, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Skirmish data")
	}
	a := newBenchWith(t, game, nil)
	p0 := a.join(1, "A", 0)
	p1 := a.join(2, "B", 1)
	for _, p := range []*Player{p0, p1} {
		a.spawn(p)
		a.pick(p, heroGUID(t, a.m.deps, "Mercy"))
	}
	a.run(1)
	f := modeFacts{a.m}
	for i, p := range []*Player{p0, p1} {
		if got := a.m.participantSlot(p); got != i || p.slot != i {
			t.Errorf("the team %d player is in slot %d (match slot %d), want its match slot %d", p.team, got, p.slot, i)
		}
		if got := (workshopState{a.m}).Slot(p.entity); got != i {
			t.Errorf("Slot Of the team %d player is %d, want %d", p.team, got, i)
		}
		if got, _ := f.ParticipantAt(p.team, i); got != p.entity {
			t.Errorf("Player At Slot(%d, %d) is %#x, want the player %#x", i, p.team, got, p.entity)
		}
	}
	hero := func(name string) uint64 { return heroGUID(t, a.m.deps, name) }
	id, made := a.m.createDummyBot(nodes.DummyBot{Hero: hero("Ana"), Team: 1, Slot: -1, Position: expr.Vec3{X: 2}})
	if !made {
		t.Fatal("Create Dummy Bot with slot -1 made no bot")
	}
	bot := a.m.playerByEntity(id)
	if got := a.m.participantSlot(bot); got != 0 {
		t.Errorf("a team-1 dummy bot made with slot -1 took slot %d, want 0 (the team-1 player holds 1)", got)
	}
	for _, c := range []struct {
		name string
		slot int
	}{{"the player's", 1}, {"the dummy bot's", 0}} {
		if id, made := a.m.createDummyBot(nodes.DummyBot{Hero: hero("Reinhardt"), Team: 1, Slot: c.slot, Position: expr.Vec3{X: 4}}); made {
			t.Errorf("Create Dummy Bot into %s slot %d made bot %#x, want none", c.name, c.slot, id)
		}
	}
	if bot.gone {
		t.Error("the Ana dummy bot was taken away by a create into its slot")
	}
	for _, c := range []struct {
		team, slot int
		want       uint32
	}{{0, 0, p0.entity}, {1, 1, p1.entity}, {1, 0, bot.entity}, {0, 1, 0}} {
		if got, _ := f.ParticipantAt(c.team, c.slot); got != c.want {
			t.Errorf("Player At Slot(%d, %d) is %#x, want %#x", c.slot, c.team, got, c.want)
		}
	}
	// team 0's slot 1 is free though the match's slot 1 is the team-1 player's
	id, made = a.m.createDummyBot(nodes.DummyBot{Hero: hero("Zenyatta"), Team: 0, Slot: 1, Position: expr.Vec3{X: 6}})
	if !made {
		t.Fatal("Create Dummy Bot into team 0's free slot 1 made no bot")
	}
	if got, _ := f.ParticipantAt(0, 1); got != id {
		t.Errorf("Player At Slot(1, 0) is %#x, want the new bot %#x", got, id)
	}
}

// Catches: a free-for-all's slots taken from the players' own teams (0 or 1) where Player At Slot matches the filter word's
// free-for-all team (4, 07C CA4B: "12 bots to the free-for-all team"): slot -1 then took a player's slot and an explicit
// player's slot made a bot. A free-for-all takes a create on All Teams only (dummyTeam). Outside Genji: Cassidy players
// (strikeHero) and Ana dummy bots.
func TestADummyBotTakesAFreeForAllSlotNobodyHolds(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 2, nil)
	f := modeFacts{a.m}
	for i, p := range ps {
		if got := a.m.participantSlot(p); got != i {
			t.Errorf("free-for-all player %d is in slot %d, want %d", i, got, i)
		}
		if got, _ := f.ParticipantAt(freeForAllTeam, i); got != p.entity {
			t.Errorf("Player At Slot(%d, free-for-all) is %#x, want %#x", i, got, p.entity)
		}
	}
	ana := heroGUID(t, a.m.deps, "Ana")
	id, made := a.m.createDummyBot(nodes.DummyBot{Hero: ana, Team: freeForAllTeam, Slot: -1, Position: expr.Vec3{X: 2}})
	if !made {
		t.Fatal("Create Dummy Bot with slot -1 made no bot")
	}
	if got := a.m.participantSlot(a.m.playerByEntity(id)); got != 2 {
		t.Errorf("a free-for-all dummy bot made with slot -1 took slot %d, want 2", got)
	}
	for _, slot := range []int{1, 2} {
		if other, made := a.m.createDummyBot(nodes.DummyBot{Hero: ana, Team: freeForAllTeam, Slot: slot}); made {
			t.Errorf("Create Dummy Bot into the held free-for-all slot %d made bot %#x, want none", slot, other)
		}
	}
	for slot, want := range []uint32{ps[0].entity, ps[1].entity, id, 0} {
		if got, _ := f.ParticipantAt(freeForAllTeam, slot); got != want {
			t.Errorf("after the creates Player At Slot(%d, free-for-all) is %#x, want %#x", slot, got, want)
		}
	}
	// a free-for-all takes All Teams (-1) only (07C BC8B: 'The "All" option only works in free-for-all game modes, while the
	// "Team" options only work in team-based game modes', dummyTeam): Team 1 (0) makes none, All Teams takes the next free slot
	if other, made := a.m.createDummyBot(nodes.DummyBot{Hero: ana, Team: 0, Slot: -1}); made {
		t.Errorf("Create Dummy Bot on Team 1 in a free-for-all made bot %#x, want none", other)
	}
	all, made := a.m.createDummyBot(nodes.DummyBot{Hero: ana, Team: -1, Slot: -1, Position: expr.Vec3{X: 4}})
	if !made {
		t.Fatal("Create Dummy Bot on All Teams with slot -1 made no bot")
	}
	if got, _ := f.ParticipantAt(freeForAllTeam, 3); got != all {
		t.Errorf("Player At Slot(3, free-for-all) is %#x, want the All Teams bot %#x", got, all)
	}
	a.m.destroyDummyBot(freeForAllTeam, 3)
	if got, _ := f.ParticipantAt(freeForAllTeam, 3); got != 0 {
		t.Errorf("after Destroy Dummy Bot(free-for-all, 3) Player At Slot(3) is %#x, want none", got)
	}
}

// Catches: a dummy bot's facing after a teleport, and a respawn that differs from origin/main's. A Teleport moves the body and
// leaves its facing (stock 0x1D45 n3 passes the target's own yaw and pitch), so the bot keeps the facing it had (Set Facing's +x,
// yaw 16384). A respawn is left as it was: the new body comes at the bot's spawn (addBot: the place Create Dummy Bot gave it, not
// the teleport's) and turns to the bot's own yaw, here the one Set Facing gave it. No stock source settles a dummy's respawn
// place or facing (07C BC88: "an appropriate spawn location"); this test only pins that the facing work does not change it.
func TestADummyBotKeepsItsFacingThroughATeleportAndRespawnsAsBefore(t *testing.T) {
	t.Parallel()
	a, bot := dummyAction(t, "Set Facing(Global.Bot, Vector(1, 0, 0), To World); Wait(0.500, Ignore Condition); Teleport(Global.Bot, Vector(5, 0, 5));", 2)
	if bot.mover.Yaw != 16384 {
		t.Fatalf("2 s after Set Facing +x and a Teleport the dummy bot faces yaw %d, want 16384", bot.mover.Yaw)
	}
	if d := math.Hypot(bot.mover.Position[0]-5, bot.mover.Position[2]-5); d > 0.5 {
		t.Fatalf("the Teleport left the dummy bot %.2f m from (5, 0, 5)", d)
	}
	dummyRespawns(t, a, bot, 16384)
}

// Catches: a respawned dummy bot that faces otherwise than on origin/main, for a yaw of its own no Set Facing gave it (the test
// command's press yaw, testcommands.go): the respawn turned it to its spawn's facing.
func TestADummyBotRespawnsFacingItsOwnYawAsBefore(t *testing.T) {
	t.Parallel()
	a, bot := dummyAction(t, "Wait(0.500, Ignore Condition); Teleport(Global.Bot, Vector(5, 0, 5));", 2)
	bot.bot.yaw = 16384
	a.run(1)
	if bot.mover.Yaw != 16384 {
		t.Fatalf("1 s after its own yaw became 16384 the dummy bot faces yaw %d", bot.mover.Yaw)
	}
	dummyRespawns(t, a, bot, 16384)
}

// dummyRespawns kills the dummy bot and checks its respawn: a new body at its spawn (where it was made, not where a Teleport put
// it), turned to yaw, the bot's own, 1 s later.
func dummyRespawns(t *testing.T, a *bench, bot *Player, yaw int) {
	t.Helper()
	st := workshopState{a.m}
	first := bot.body
	a.m.killByWorld(bot)
	for i := 0; i < 200 && (bot.body == first || !st.Alive(bot.entity) || !bot.hasBody); i++ {
		a.run(0.1)
	}
	if bot.body == first || !st.Alive(bot.entity) {
		t.Fatal("the killed dummy bot did not respawn in 20 s")
	}
	a.run(1)
	if d := math.Hypot(bot.mover.Position[0]-bot.spawn.position[0], bot.mover.Position[2]-bot.spawn.position[2]); d > 0.5 {
		t.Errorf("the respawned dummy bot stands %.2f m from its spawn %v, at %v", d, bot.spawn.position, bot.mover.Position)
	}
	if math.Hypot(bot.spawn.position[0]-5, bot.spawn.position[2]-5) < 1 {
		t.Fatalf("the spawn %v is the teleport's place: the test cannot tell them apart", bot.spawn.position)
	}
	if got := wrapYaw(bot.mover.Yaw); got != wrapYaw(yaw) || wrapYaw(bot.bot.yaw) != wrapYaw(yaw) {
		t.Errorf("1 s after its respawn the dummy bot's body faces yaw %d and it aims at %d, want %d", got, wrapYaw(bot.bot.yaw), wrapYaw(yaw))
	}
}
