// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"
	"time"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/workshop"
	"openwatch/internal/gamehost"
)

// ownAIRequests are requests a hero's AI graphs file on its controller: a move 3 m along +x, an aim along +x, primary fire over
// every order of its own, and the Forward and Jump keys (0x0C83's press-button states).
func ownAIRequests(m *Match, b *Player) []nodes.AIState {
	names := m.deps.Names.AI()
	at := b.mover.Position
	key := func(button int, id int) nodes.AIState {
		return nodes.AIState{Kind: names.Button, Key: [3]int{900, id, 1}, Entity: b.entity, Fields: map[string]expr.Value{
			names.ButtonEntity: expr.Entity{ID: b.body}, names.ButtonInput: button}}
	}
	return []nodes.AIState{
		{Kind: names.Move, Key: [3]int{900, 1, 1}, Fields: map[string]expr.Value{}},
		{Kind: names.Target, Key: [3]int{900, 2, 1}, Fields: map[string]expr.Value{names.TargetPlace: expr.Vec3{X: at[0] + 3, Y: at[1], Z: at[2]}}},
		{Kind: names.AimAlong, Key: [3]int{900, 3, 1}, Fields: map[string]expr.Value{names.AimWay: expr.Vec3{X: 1}}},
		{Kind: names.Trigger, Key: [3]int{900, 4, 1}, Fields: map[string]expr.Value{}},
		{Kind: names.Fire, Key: [3]int{900, 5, 1}, Fields: map[string]expr.Value{names.FireField: expr.Asset{GUID: names.FireInput},
			names.Priority: expr.Priority{Level: math.MaxFloat64, Above: true}}},
		key(7, 6),
	}
}

// mapLoaded waits for the map's collision: until it is there no bot takes a command (TakeCommands).
func mapLoaded(t *testing.T, m *Match) {
	t.Helper()
	for i := 0; i < 3000 && m.mapLoading(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if m.mapLoading() {
		t.Fatal("the map's collision did not load in 30 s")
	}
}

// standsHurt hurts the living bot, waits for its own AI to answer, then files ownAIRequests as its graphs do: in all that time
// the bot must stay where it is, face the same way and press nothing.
func standsHurt(t *testing.T, m *Match, b *Player, run func(seconds float64)) {
	t.Helper()
	run(0.5)                               // it lands
	authored := m.heroAIDefinition(b) != 0 // Brigitte's and Doomfist's bodies name no AI
	if authored != (b.bot.brain != nil && !b.bot.brain.failed) {
		t.Fatalf("%s names an AI: %v, but its controller is %v", b.hero.Name, authored, b.bot.brain)
	}
	start, yaw := b.mover.Position, b.mover.Yaw
	watch := func(when string, seconds float64) {
		t.Helper()
		for i := 0; i < int(seconds/0.016); i++ {
			run(0.016)
			c := b.lastCommand
			if c == nil || c.Buttons != 0 || c.Forward != 0 || c.Right != 0 {
				t.Fatalf("%s %s: it acts on its own: command %+v", b.hero.Name, when, c)
			}
			if d := flat(b.mover.Position, start); d > 0.1 || b.mover.Yaw != yaw {
				t.Fatalf("%s %s: it went %.2f m and faces yaw %d, made facing %d", b.hero.Name, when, d, b.mover.Yaw, yaw)
			}
		}
	}
	if taken := m.combat.LowerTo(b.steeredBody(), 0.25); taken <= 0 {
		t.Fatalf("%s lost no health", b.hero.Name)
	}
	watch("hurt", 2)
	if m.combat.IsDead(b) {
		t.Fatalf("%s is dead, want it hurt and alive", b.hero.Name)
	}
	if !authored {
		return
	}
	for _, r := range ownAIRequests(m, b) {
		b.bot.brain.script.World.AI.Request(r, true)
	}
	watch("asked by its AI", 0.5)
}

// playableHeroes are the heroes a player can pick, which the partner computer and Create Dummy Bot offer.
func playableHeroes(t *testing.T, m *Match) []uint64 {
	t.Helper()
	var out []uint64
	for _, name := range dummyHeroNames {
		out = append(out, heroGUID(t, m.deps, name))
	}
	return out
}

var dummyHeroNames = []string{"Ana", "Ashe", "Baptiste", "Bastion", "Brigitte", "Cassidy", "D.Va", "Doomfist", "Echo", "Genji", "Hanzo",
	"Junkrat", "Lúcio", "Mei", "Mercy", "Moira", "Orisa", "Pharah", "Reaper", "Reinhardt", "Roadhog", "Sigma", "Soldier: 76", "Sombra",
	"Symmetra", "Torbjörn", "Tracer", "Widowmaker", "Winston", "Wrecking Ball", "Zarya", "Zenyatta"}

// Catches: the Practice Range's training partner acting on its hero's AI (player report: changed to Soldier: 76 he runs around
// instead of standing still). Hurt and alive, Soldier's 0x0B16 asked for a move and he walked. A dummy bot "will only move, fire,
// or use abilities if executing Workshop actions" (Create Dummy Bot's text 0x0DE000000000CA6B; the computer 0x265F makes the
// partner with the same STUStatescriptActionRequestDummy). Every hero, picked at the computer.
func TestTheTrainingPartnerDoesNotActOnItsOwnAI(t *testing.T) {
	t.Parallel()
	s, p, _, _, instance, _ := atTheComputer(t)
	m := s.a.m
	mapLoaded(t, m)
	for _, hero := range playableHeroes(t, m) {
		m.GameMessage(p, gameMessageTo(p.entity, guidname.MessagePartnerPick, partnerPickBag(hero), instance), s.a.now)
		s.drive(0.5, actor{p, steady(input{})})
		b := newPartner(m)
		if b == nil || b.hero.GUID != hero {
			t.Fatalf("the computer made %v, want hero %016X", b, hero)
		}
		t.Run(b.hero.Name, func(t *testing.T) {
			standsHurt(t, m, b, func(seconds float64) { s.drive(seconds, actor{p, steady(input{})}) })
		})
	}
}

// dummyActionBench runs script in a match with player A as Genji, until the player stands: a Skirmish on Workshop Expanse, or
// a Deathmatch (free-for-all) with ffa.
func dummyActionBench(t *testing.T, ffa bool, script string) (*bench, *Player) {
	t.Helper()
	var a *bench
	var p *Player
	if ffa {
		bench, players := deathmatchBench(t, 1, nil)
		a, p = bench, players[0]
	} else {
		deps := testDeps(t)
		game, ok := deps.Maps.Find(guidname.MapWorkshopExpanse, guidname.ModeSkirmish, "", false, []int{1, 1})
		if !ok {
			t.Skip("no Skirmish data")
		}
		a = newBenchWith(t, game, nil)
	}
	s, err := workshop.ParseText(script)
	if err != nil {
		t.Fatal(err)
	}
	deps := a.m.deps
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
	a.m.RunWorkshop(x, names)
	if p == nil {
		p = a.join(1, "A", 0)
		a.spawn(p)
		a.pick(p, strikeHero)
	}
	for sec := 0; sec < 90 && !p.hasBody; sec++ {
		a.run(1)
	}
	if !p.hasBody {
		t.Fatal("no body of the pick")
	}
	mapLoaded(t, a.m)
	return a, p
}

// Catches: the same for the Workshop's own dummy bots, in a team mode and in a free-for-all.
func TestAWorkshopDummyBotDoesNotActOnItsOwnAI(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name string
		ffa  bool
		team int
	}{{"team mode", false, 1}, {"free-for-all", true, 4}} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			a, p := dummyActionBench(t, mode.ffa, crouchRule("Wait(1, Ignore Condition);"))
			for _, hero := range playableHeroes(t, a.m) {
				at := p.feet()
				a.m.destroyDummyBot(mode.team, 1) // the last hero's
				entity, ok := a.m.createDummyBot(nodes.DummyBot{Hero: hero, Team: mode.team, Slot: 1,
					Position: expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, Facing: expr.Vec3{Z: 1}})
				if !ok {
					t.Fatalf("no dummy bot of hero %016X", hero)
				}
				b := newPartner(a.m)
				if b == nil || b.entity != entity {
					t.Fatalf("the dummy bot is %v, want entity %08X", b, entity)
				}
				t.Run(b.hero.Name, func(t *testing.T) { standsHurt(t, a.m, b, a.run) })
			}
		})
	}
}

// The other half of the rule: Workshop actions still move a dummy bot, press its buttons and fire its weapon. They run on its
// body's script (wirePresses, the mover's mods), not on its AI controller, so dropping the controller's requests leaves them.
func TestWorkshopActionsStillDriveADummyBot(t *testing.T) {
	t.Parallel()
	type seen struct{ far, rise, used float64 }
	for _, c := range []struct {
		name, actions string
		ok            func(seen) bool
	}{
		{"Press Button", `Press Button(Last Created Entity, Button(Jump));`, func(s seen) bool { return s.rise > 0.5 }},
		{"Start Holding Button", `Start Holding Button(Last Created Entity, Button(Primary Fire));`, func(s seen) bool { return s.used >= 5 }},
		{"Start Throttle In Direction", `Start Throttle In Direction(Last Created Entity, Forward, 1, To World, Replace existing throttle, Direction and Magnitude);`,
			func(s seen) bool { return s.far > 2 }},
		{"Start Forcing Throttle", `Start Forcing Throttle(Last Created Entity, 1, 1, 0, 0, 0, 0);`, func(s seen) bool { return s.far > 2 }},
		{"Start Accelerating", `Start Accelerating(Last Created Entity, Up, 40, 10, To World, Direction Rate and Max Speed);`, func(s seen) bool { return s.rise > 1 }},
		{"Apply Impulse", `Apply Impulse(Last Created Entity, Up, 10, To World, Cancel Contrary Motion);`, func(s seen) bool { return s.rise > 0.5 }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, p := dummyActionBench(t, false, crouchRule(
				`Create Dummy Bot(Hero(Soldier: 76), Team 2, 2, Position Of(Event Player), Vector(0, 0, 1)); Wait(1, Ignore Condition); `+c.actions))
			holdCrouch(a, p, 2, nil)
			a.run(0.5)
			b := newPartner(a.m)
			if b == nil || !b.hasBody {
				t.Fatal("the rule made no dummy bot")
			}
			start, state := b.mover.Position, workshopState{a.m}
			full, known := state.Ammo(b.entity, false)
			if !known {
				t.Fatal("no ammunition of the dummy bot is known")
			}
			var got seen
			for i := 0; i < 2*62; i++ {
				a.step()
				got.far = max(got.far, flat(b.mover.Position, start))
				got.rise = max(got.rise, b.mover.Position[1]-start[1])
				left, _ := state.Ammo(b.entity, false)
				got.used = max(got.used, full-left)
			}
			if !c.ok(got) {
				t.Errorf("2 s after %s the dummy bot went %.2f m, rose %.2f m and fired %v rounds", c.name, got.far, got.rise, got.used)
			}
		})
	}
}

// What a dummy bot keeps of its controller and its life: it is made again in its place after a death, its AI controller runs on
// with the facts of its new body, its chat line after a match is said, and it stands through all of it.
func TestADummyBotKeepsItsRespawnChatAndFacts(t *testing.T) {
	t.Parallel()
	s, p, _, _, instance, soldier := atTheComputer(t)
	m := s.a.m
	mapLoaded(t, m)
	m.GameMessage(p, gameMessageTo(p.entity, guidname.MessagePartnerPick, partnerPickBag(soldier), instance), s.a.now)
	s.drive(1, actor{p, steady(input{})})
	b := newPartner(m)
	if b == nil || b.hero.GUID != soldier {
		t.Fatalf("the partner is %v, want Soldier: 76", b)
	}
	start, yaw, first := b.mover.Position, b.mover.Yaw, b.body
	if !m.combat.KillByCommand(b, p) {
		t.Fatal("the partner was not killed")
	}
	for i := 0; i < 8*62 && (b.body == first || !b.hasBody || m.combat.IsDead(b)); i++ {
		s.drive(0.016, actor{p, steady(input{})})
	}
	s.drive(1, actor{p, steady(input{})})
	if b.body == first || !b.hasBody || m.combat.IsDead(b) {
		t.Fatal("the partner did not come back in 8 s")
	}
	if d := flat(b.mover.Position, start); d > 0.1 || b.mover.Yaw != yaw {
		t.Fatalf("the partner came back %.2f m off, facing yaw %d, want its place and yaw %d", d, b.mover.Yaw, yaw)
	}
	br := b.bot.brain
	facts, ok := br.script.World.FilterFacts(b.entity)
	if !ok || facts.Pawn != b.body || !facts.Bot || br.script.Comp.Running(0x456) == nil {
		t.Fatalf("after the respawn the controller's facts are %+v (%v), want pawn %08X", facts, ok, b.body)
	}
	said := func() int {
		n := 0
		for _, out := range s.a.boxes[p].sent {
			if out.id == messages.ChatLineID {
				n++
			}
		}
		return n
	}
	before := said()
	for try := 0; try < 6 && said() == before; try++ { // one draw in five says nothing
		br.script.Comp.SendMessage(0x0240000000000045, &runtime.Params{ByID: map[int]expr.Value{0x8D: 1 - b.team}}, GameModeEntity)
		s.drive(7, actor{p, steady(input{})})
	}
	if said() == before {
		t.Error("the partner's controller says no chat line after a match")
	}
}

// The bots that play by their hero's AI still do: a hurt Soldier: 76 of a test command (not passive) and one of a custom room's
// AI walk as 0x0B16 asks; a passive test bot stands.
func TestOtherBotsStillActOnTheirHeroAI(t *testing.T) {
	t.Parallel()
	asked := func(b *Player, step func()) (walked float64, moves int) {
		start := b.mover.Position
		for i := 0; i < 5*62; i++ {
			step()
			walked = max(walked, flat(b.mover.Position, start))
			if c := b.lastCommand; b.bot.brain != nil && b.bot.brain.intent.Move && c != nil && (c.Forward != 0 || c.Right != 0) {
				moves++
			}
		}
		return walked, moves
	}
	for _, passive := range []bool{false, true} {
		a, p := dummyActionBench(t, false, crouchRule("Wait(1, Ignore Condition);"))
		info, err := a.m.SpawnBot(p, guidname.HeroSoldier76, gamehost.BotOptions{Team: gamehost.BotSelf, Passive: passive, Place: &gamehost.BotPlace{Ahead: 4}})
		if err != nil {
			t.Fatal(err)
		}
		a.run(1)
		b := a.m.heroBots()[slices.IndexFunc(a.m.heroBots(), func(b *Player) bool { return b.entity == info.Entity })]
		a.m.combat.LowerTo(b.body, 0.25)
		walked, moves := asked(b, a.step)
		if passive && (walked > 0.1 || moves > 0) || !passive && (walked < 1 || moves == 0) {
			t.Errorf("hurt test bot, passive %v: walked %.2f m, %d ticks on its AI's move", passive, walked, moves)
		}
	}
	a, players := deathmatchBench(t, 1, nil)
	mapLoaded(t, a.m)
	a.m.custom.On = true
	a.m.SetAI([]gamehost.AISpec{{ID: 0x7A00000000000001, Hero: guidname.HeroSoldier76, Team: 0, Difficulty: 3}})
	a.run(1)
	bots := a.m.heroBots()
	if len(bots) != 1 || !bots[0].bot.fill || !bots[0].hasBody {
		t.Fatalf("the room's AI made %d bots, want one filler with a body", len(bots))
	}
	players[0].mover.Relocate([3]float64{0, 1, 40})
	a.m.combat.LowerTo(bots[0].body, 0.25)
	if walked, moves := asked(bots[0], a.step); walked < 1 || moves == 0 {
		t.Errorf("hurt filler: walked %.2f m, %d ticks on its AI's move", walked, moves)
	}
}
