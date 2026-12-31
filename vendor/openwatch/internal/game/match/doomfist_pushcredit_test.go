// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

// glorp-doom's push-credit tests (doomfist_knock_test.go: TestAPushEndsWhenThePushedBodyLands, ...Jumps,
// TestDoomfistsRocketPunchMakesAFallHisKill, TestAnAllysPushCreditsNoFall, TestDoomfistsSlamMakesAFallHisKill,
// TestDoomfistsMeteorStrikeMakesAFallHisKill), on main's push book (combat.RecordPush, PushOf; the match's stepPushes).

import (
	"math"
	"openwatch/internal/game/guidname"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/barred"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/placement"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// pusherOf is the enemy whose push of p's body is within the push window, as combat.pushCredit reads it; nil for none.
func (a *bench) pusherOf(p *Player) combat.Combatant {
	push, at, ok := a.m.combat.PushOf(p.body)
	if !ok || a.now-at > a.m.deps.Names.PushWindow() {
		return nil
	}
	for _, q := range a.m.players {
		if q.body == push.Instigator && q != p && (a.m.maps.FreeForAll || q.Team() != p.Team()) {
			return q
		}
	}
	return nil
}

// pushWith is the ability of p's last push, 0 for none.
func (a *bench) pushWith(p *Player) uint64 {
	push, _, _ := a.m.combat.PushOf(p.body)
	return push.Loadout
}

// pushOn gives victim a push by by with the ability loadout.
func (a *bench) pushOn(victim, by *Player, loadout uint64) {
	a.m.combat.RecordPush(nodes.PushRecord{Victim: victim.body, Instigator: by.body, Loadout: loadout})
}

// holdFor sends p's commands with the buttons held for seconds (glorp-doom's bench.hold).
func (a *bench) holdFor(p *Player, buttons int, seconds float64) {
	frame := uint32(300000)
	if p.lastCommand != nil {
		frame = p.lastCommand.Frame
	}
	for i := 0; i < int(seconds/0.016); i++ {
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
}

// fallWhenThrown plays press and kills p as the world does (killByWorld) at the first tick a push has it in the air: the
// pusher and the push's ability then; nil when nothing threw it or the kill killed nothing.
func (a *bench) fallWhenThrown(p *Player, press func()) (by combat.Combatant, with uint64) {
	watch, thrown := a.onTick, false
	a.onTick = func() {
		if watch != nil {
			watch()
		}
		if !thrown && a.pusherOf(p) != nil && p.mover.Airborne() {
			thrown = true
			if killer, ability := a.pusherOf(p), a.pushWith(p); a.m.killByWorld(p) {
				by, with = killer, ability
			}
		}
	}
	press()
	a.onTick = watch
	return by, with
}

// A push ends when the pushed body lands (stepPushes): it holds while the body stands and while it is in the air, and a
// fall after the landing is nobody's.
func TestAPushEndsWhenThePushedBodyLands(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 3})
	a.pushOn(other, doom, 0)
	a.holdFor(other, 0, 0.5)
	if got := a.pusherOf(other); got != combat.Combatant(doom) {
		t.Fatalf("the push went while the body stood (pusher %v)", got)
	}
	other.mover.KnockFrom(func([3]float64) ([3]float64, bool) { return [3]float64{0, 6, 0}, true }) // a knock's lift
	a.holdFor(other, 0, 0.15)
	if got := a.pusherOf(other); !other.mover.Airborne() || got != combat.Combatant(doom) {
		t.Fatalf("in the air %v, pusher %v: want Doomfist's push in the air", other.mover.Airborne(), got)
	}
	a.holdFor(other, 0, 1.5)
	if other.mover.Airborne() {
		t.Fatal("the body never landed")
	}
	if got := a.pusherOf(other); got != nil {
		t.Errorf("the push still counts after the body landed: %v", got)
	}
}

// A jump of the pushed body's own ends the push at once (stepPushes).
func TestAPushEndsWhenThePushedBodyJumps(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 3})
	a.pushOn(other, doom, 0)
	a.holdFor(other, 0, 0.2)
	if got := a.pusherOf(other); got != combat.Combatant(doom) {
		t.Fatalf("the push went while the body stood (pusher %v)", got)
	}
	a.holdFor(other, commands.Jump, 0.05)
	if other.mover.Flags()&mover.Jumped == 0 {
		t.Fatal("the body did not jump")
	}
	if got := a.pusherOf(other); got != nil {
		t.Errorf("the push still counts after the body jumped: %v", got)
	}
}

// The punch's hit graph 0D07 says who moved the target (STUStatescriptActionSetKnockerback, STUStatescriptActionAddCGLogicCombatEvent n68): a fall within the push window is
// Doomfist's, one after it nobody's. The knock's own hop lands within the press while the target still slides: the push
// holds through it (stepPushes, knocking).
func TestDoomfistsRocketPunchMakesAFallHisKill(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 3})
	window := a.m.deps.Names.PushWindow()
	if window <= 0 {
		t.Fatalf("push window %v", window)
	}
	hopped := false
	a.onTick = func() { hopped = hopped || other.mover.Airborne() }
	a.pressVersus(doom, other, doomPunch, punchTap, punchTap+60)
	a.onTick = nil
	if !hopped || other.mover.Airborne() {
		t.Fatalf("hopped %v, in the air at the end %v: want the knock's hop and a landing", hopped, other.mover.Airborne())
	}
	if got := a.pusherOf(other); got != combat.Combatant(doom) {
		t.Fatalf("the punched target's pusher after the knock is %v, want Doomfist", got)
	}
	if got := a.pushWith(other); got != guidname.LoadoutRocketPunch {
		t.Errorf("the push's ability is %#x, want Rocket Punch 0x0B90000000000107", got)
	}
	if a.pusherOf(doom) != nil {
		t.Error("Doomfist has a pusher he was never pushed by")
	}
	a.pushOn(other, doom, 0) // a push that never lifts the body: only the window ends it
	a.run(window - 0.5)
	if got := a.pusherOf(other); got != combat.Combatant(doom) {
		t.Fatalf("the push went within the window (pusher %v)", got)
	}
	a.run(1)
	if got := a.pusherOf(other); got != nil {
		t.Errorf("the push still counts 0.5 s after the window: %v", got)
	}
}

// An ally's push is none: a fall after it is nobody's kill.
func TestAnAllysPushCreditsNoFall(t *testing.T) {
	a := newBench(t, practice([2]int{2, 0}))
	doom, ally := a.join(1, "Doom", 0), a.join(2, "Ally", 0)
	a.spawn(doom)
	a.spawn(ally)
	a.pick(doom, guidname.HeroDoomfist)
	a.pick(ally, guidname.HeroReaper)
	a.run(1)
	a.pushOn(ally, doom, guidname.LoadoutSeismicSlam)
	if got := a.pusherOf(ally); got != nil {
		t.Errorf("an ally's push makes %s the pusher", got.Name())
	}
	if a.m.killByWorld(ally); doom.Stats().Value(guidname.StatFinalBlows) != 0 {
		t.Error("the ally's fall is Doomfist's kill")
	}
}

// The slam's knock (0B27's ModifyHealth packages with knockback rings; no credit node of its own) is Doomfist's push, with
// the package's ability: a fall while the target flies is his kill with the slam's icon.
func TestDoomfistsSlamMakesAFallHisKill(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{200, 0, 0})
	p := doom.mover.Position
	other.mover.Relocate([3]float64{p[0], p[1], p[2] + 8.22 + 4}) // 4 m beyond his landing
	by, with := a.fallWhenThrown(other, func() {
		for i := 0; i < 150; i++ {
			b := 0
			if i >= 2 && i < 6 {
				b = doomSlam
			}
			a.press(other, 0, 0, 1, 0, 0)
			a.press(doom, b, 1, 1, 0, 0)
		}
	})
	if by != combat.Combatant(doom) || with != guidname.LoadoutSeismicSlam {
		t.Fatalf("the fall after the slam's knock is %s's kill with %#x, want Doomfist's with the slam 0x0B9000000000011F", nameOf(by), with)
	}
	if kills := doom.Stats().Value(guidname.StatFinalBlows); kills != 1 {
		t.Errorf("Doomfist has %v final blows, want the fall's 1", kills)
	}
}

// Meteor Strike's knock (0C51 node 7's package) credits him the same way, with the ultimate's icon.
func TestDoomfistsMeteorStrikeMakesAFallHisKill(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{4, 0, 0})
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	by, with := a.fallWhenThrown(other, func() {
		a.pressVersus(doom, other, 0, 0, 5)
		a.pressVersus(doom, other, doomUltimate, 5, 300)
		a.pressVersus(doom, other, doomHandCanon, 2, 400) // fire lands it early
	})
	if by != combat.Combatant(doom) || with != guidname.LoadoutMeteorStrike {
		t.Fatalf("the fall after Meteor Strike's knock is %s's kill with %#x, want Doomfist's with 0x0B90000000000108", nameOf(by), with)
	}
	if kills := doom.Stats().Value(guidname.StatFinalBlows); kills != 1 {
		t.Errorf("Doomfist has %v final blows, want the fall's 1", kills)
	}
}

// The uppercut's 0E7D (its STUStatescriptActionSetKnockerback, no STUStatescriptActionAddCGLogicCombatEvent) is his push: a fall while the target flies is his kill.
func TestDoomfistsUppercutMakesAFallHisKill(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 2})
	by, _ := a.fallWhenThrown(other, func() { a.pressVersus(doom, other, doomUppercut, 3, 120) })
	if by != combat.Combatant(doom) {
		t.Fatalf("the fall after the uppercut is %s's kill, want Doomfist's", nameOf(by))
	}
	if kills := doom.Stats().Value(guidname.StatFinalBlows); kills != 1 {
		t.Errorf("Doomfist has %v final blows, want the fall's 1", kills)
	}
}

// A training bot the slam knocks is his push too (combat.KillBotByWorld): its fall under the barred height is his kill.
func TestDoomfistsSlamMakesATrainingBotsFallHisKill(t *testing.T) {
	a, doom, bot := practiceBot(t)
	here := doom.mover.Position
	bot.Position = [3]float64{here[0], here[1], here[2] + 8.22 + 4}
	a.run(0.2)
	for i := 0; i < 150; i++ {
		b := 0
		if i >= 2 && i < 6 {
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, 0)
	}
	if bot.Dead || bot.Health-a.m.combat.Vitals(bot.Entity).Total() <= 0 {
		t.Fatalf("the slam left the bot dead %v, with %v of %v", bot.Dead, a.m.combat.Vitals(bot.Entity).Total(), bot.Health)
	}
	height, ok := a.m.barredHeight, a.m.barredHeight > barred.Height // port: main's barred height (s150) is glorp's kill height
	if !ok {
		t.Fatal("the Practice Range has no kill height")
	}
	bot.Position[1] = height - 1
	a.m.stepKillVolumes()
	if !bot.Dead {
		t.Fatal("alive 1 m under the barred height")
	}
	if kills := doom.Stats().Value(guidname.StatFinalBlows); kills != 1 {
		t.Errorf("Doomfist has %v final blows, want the fall's 1", kills)
	}
}

// A training bot that falls under the map's kill height dies as a player does (stepKillVolumes), the kill of the
// player who pushed it within the push window (combat.KillBotByWorld), and nobody's without a push.
func TestATrainingBotUnderTheKillHeightDiesTheKillOfItsPusher(t *testing.T) {
	for _, pushed := range []bool{false, true} {
		a, doom, bot := practiceBot(t)
		height, ok := a.m.barredHeight, a.m.barredHeight > barred.Height // port: main's barred height (s150) is glorp's kill height
		if !ok {
			t.Fatal("the Practice Range has no kill height")
		}
		if pushed {
			a.m.combat.RecordPush(nodes.PushRecord{Victim: bot.Entity, Instigator: doom.body, Loadout: guidname.LoadoutRocketPunch})
		}
		bot.Position[1] = height + 1
		a.m.stepKillVolumes()
		if bot.Dead {
			t.Fatal("dead 1 m over the barred height")
		}
		bot.Position[1] = height - 1
		a.m.stepKillVolumes()
		if !bot.Dead {
			t.Fatal("alive 1 m under the barred height")
		}
		if kills := doom.Stats().Value(guidname.StatFinalBlows); kills != map[bool]float64{false: 0, true: 1}[pushed] {
			t.Errorf("pushed %v: Doomfist has %v final blows", pushed, kills)
		}
	}
}

// Meteor Strike keeps him from harm while it is up (graph 0C51 states 76 and 78: STUStatescriptStateInvincible, StateInvincible), and he
// takes a hit again after it: glorp-doom's TestDoomfistIsInvincibleDuringMeteorStrike and ...IsUntargetable..., on main by
// their outcome. glorp-doom also read 0C51 n21/n32 (STUStatescriptStateInvisible) as untargetable; the real name is Set Invisible (main's
// nodes.setInvisible), so that part is not ported.
func TestDoomfistTakesNoHitDuringMeteorStrike(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{4, 0, 0})
	blast := func() float64 {
		before := pr109HealthOf(a, doom)
		a.m.combat.Explode(other, doom.mover.Position, func(float64) float64 { return 10 }, 5)
		return before - pr109HealthOf(a, doom)
	}
	if blast() <= 0 {
		t.Fatal("the blast missed him before his ultimate")
	}
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	a.press(doom, 0, 0, 5, 0, 0)
	safe, hitAfter := 0, false
	for i := 0; i < 500; i++ {
		b := 0
		if i < 5 {
			b = doomUltimate
		}
		if i >= 150 && i < 152 {
			b = doomHandCanon // lands it
		}
		a.press(doom, b, 1, 1, 0, 0)
		if i%20 != 0 {
			continue
		}
		switch lost := blast(); {
		case lost == 0 && !hitAfter:
			safe++
		case lost > 0:
			hitAfter = true
		}
	}
	if safe < 5 || !hitAfter {
		t.Fatalf("blasts taken without harm in the strike %d (want the aim's), hit again after it %v", safe, hitAfter)
	}
}

// Meteor Strike's countdown (graph 0C51 node 176: ceil(#215) of #567) reaches his client: #215 is in his frames for the
// whole aim. Graph 0x1D8 marks its own #215 server-only; with one list for the body, 0C51's was kept from the client,
// which then lost its own every frame (the countdown showed at the start, then went).
func TestDoomfistsMeteorCountdownReachesHisClient(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	sent := 0
	for i := 0; i < 300; i++ {
		b := 0
		if i < 5 {
			b = doomUltimate
		}
		a.press(doom, b, 1, 1, 0, 0)
		snap := doom.bodyScript.Snapshot()
		for id, info := range snap.Instances {
			if info.Graph == 0xC51 && i >= 80 {
				if v, ok := snap.Vars.Get(driver.VarKey{id, 215}); !ok || v.Value == nil {
					t.Fatalf("tick %d: the countdown #215 is not in his frame", i)
				}
				sent++
			}
		}
	}
	if sent == 0 {
		t.Fatal("no aim to check")
	}
}

// The Best Defense gives 75 for a meteor hit (graph 0DDD node 21, the meteor's tag 0x1FD) where an ability hit gives 30.
func TestDoomfistsMeteorStrikeGivesHimBestDefense75(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{4, 0, 0})
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	a.press(doom, 0, 0, 5, 0, 0)
	a.press(doom, doomUltimate, 5, 300, 0, 0)
	before, most := pr109HealthOf(a, other), 0.0
	for i := 0; i < 200; i++ {
		a.press(doom, doomHandCanon, 1, 1, 0, 0) // fire lands it early
		most = math.Max(most, bonusOf(a.m.combat.VitalsOf(doom)))
	}
	if pr109HealthOf(a, other) >= before {
		t.Fatal("the meteor missed")
	}
	if most < 70 || most > 75 {
		t.Fatalf("most shields %v, want 75", most)
	}
}

// The Best Defense: an ability hit gives him 30 shields (graph 0DDD's tagged pool, over his own pools); they fade from a second
// after, and are gone after 12 s.
func TestDoomfistsBestDefenseShieldsHim(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 2})
	before := pr109HealthOf(a, other)
	a.press(doom, doomUppercut, 3, 123, 0, 0) // about 2 s: the shields have started to fade
	if pr109HealthOf(a, other) >= before {
		t.Fatal("the uppercut missed")
	}
	// main counts a part in its kind's Most (combat.Part): his own shields are the flagged ones.
	if v := a.m.combat.VitalsOf(doom); v.Pools().FlaggedMost[world.ShieldsPool] != 0 || v.MostTotal() > 280 {
		t.Fatalf("the own shields changed (%v) or the maximum %v is more than 250 + 30", v.Pools().FlaggedMost[world.ShieldsPool], v.MostTotal())
	}
	shields := bonusOf(a.m.combat.VitalsOf(doom))
	if shields <= 0 || shields > 29 {
		t.Fatalf("shields %v, want 30 less what faded", shields)
	}
	other.mover.Relocate([3]float64{0, 0, 200}) // out of reach
	a.press(doom, 0, 0, 700, 0, 0)
	if v := a.m.combat.VitalsOf(doom); bonusOf(v) != 0 || v.Now[world.ShieldsPool] != 0 || v.Most[world.ShieldsPool] != 0 {
		t.Fatalf("temporary %v, shields %v of %v after 12 s", bonusOf(v), v.Now[world.ShieldsPool], v.Most[world.ShieldsPool])
	}
}

// A swap to another hero while The Best Defense's shields are on leaves the match running: the pool's body is gone, and
// its check ended every tick in a nil player (live, 2026-10-29: Doomfist to Soldier: 76, the match frozen at the pick).
func TestASwapWhileTheBestDefenseShieldsAreOnKeepsTheMatchRunning(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{0, 0, 2})
	a.press(doom, doomUppercut, 3, 30, 0, 0)
	if v := a.m.combat.VitalsOf(doom); bonusOf(v) <= 0 {
		t.Fatal("the uppercut gave no shields")
	}
	// main refuses a client's pick outside the spawn room (select.go refusedOutsideRoom): the swap is the admin's.
	hero, _ := a.m.deps.Heroes.Get(guidname.HeroSoldier76)
	a.m.switchHero(doom, hero)
	a.run(1)
	if doom.hero.GUID != guidname.HeroSoldier76 {
		t.Fatalf("plays %X, want Soldier: 76", doom.hero.GUID)
	}
}

// bonusOf is what the temporary parts hold (glorp-doom's Vitals.Bonus): the pools less the flagged ones.
func bonusOf(v *combat.Vitals) float64 {
	p := v.Pools()
	return p.Now[0] + p.Now[1] + p.Now[2] - p.FlaggedNow[0] - p.FlaggedNow[1] - p.FlaggedNow[2]
}

// A launched training bot's script is told it is in the air (#417) while the push carries it, as a player's is from his
// mover: graph 0E7D, which the uppercut launches on it (0DD8 node 22), reads #417 at node 1 and node 2 (states 0 and
// 1), so it ends at the landing or 0.6 s after takeoff (node 12's Wait), not at node 6's 3 s.
func TestDoomfistsUppercutTellsATrainingBotItIsInTheAir(t *testing.T) {
	game := practice([2]int{1, 0})
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game) })
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pick(doom, guidname.HeroDoomfist)
	a.run(1)
	var bot *bots.Bot
	for _, b := range a.m.bots {
		if b.Team == 1 && !b.Walking() && !b.Shooter() {
			bot = b
			break
		}
	}
	if bot == nil {
		t.Fatal("the Practice Range has no standing red bot")
	}
	here := doom.mover.Position
	bot.Position = [3]float64{here[0], here[1], here[2] + 2}
	a.run(0.2)
	began, ended := -1, -1
	switched, told := false, false
	for i := 0; i < 250; i++ {
		b := 0
		if i < 3 {
			b = doomUppercut
		}
		a.press(doom, b, 1, 1, 0, 0)
		comp := a.m.guns[bot].script.Comp
		inst := comp.Running(0xE7D)
		switch {
		case inst != nil && began < 0:
			began = i
		case inst == nil && began >= 0 && ended < 0:
			ended = i
		}
		if inst != nil {
			for _, s := range inst.States() {
				switched = switched || (s.Index == 1 && s.Active)
			}
		}
		if k := a.m.botFlights[bot]; k != nil && k.mv.Airborne() {
			v := comp.EntityVar(driver.InAir, false)
			told = told || (v != nil && expr.Truthy(v.Value()))
		}
	}
	if began < 0 {
		t.Fatal("the uppercut did not launch graph 0E7D on the bot")
	}
	if !told || !switched {
		t.Fatalf("in the air told %v, 0E7D's state 1 begun %v: want both", told, switched)
	}
	if ended < 0 || ended-began > 45 {
		t.Fatalf("0E7D ran from tick %d to %d, want it gone within 45 ticks (0.6 s after takeoff)", began, ended)
	}
}

// A training bot the slam hits gets 0B4F's stop too, in the mover of its push (botKnock), and still rises.
func TestDoomfistsSlamStopsATrainingBotInTheKnocksFrame(t *testing.T) {
	game := practice([2]int{1, 0})
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game) })
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pick(doom, guidname.HeroDoomfist)
	a.run(1)
	var bot *bots.Bot
	for _, b := range a.m.bots {
		if b.Team == 1 && !b.Walking() && !b.Shooter() {
			bot = b
			break
		}
	}
	if bot == nil {
		t.Fatal("the Practice Range has no standing red bot")
	}
	here := doom.mover.Position
	bot.Position = [3]float64{here[0], here[1], here[2] + 8.22 + 4}
	a.run(0.2)
	start := bot.Position[1]
	peak := start
	stopped := map[int]int{}
	for i := 0; i < 150; i++ {
		b := 0
		if i >= 2 && i < 6 {
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, 0)
		if k := a.m.botFlights[bot]; k != nil {
			slamStops(k.mv, stopped)
		}
		peak = max(peak, bot.Position[1])
	}
	if stopped[33] == 0 || stopped[34] == 0 {
		t.Fatalf("stopped on slot 33 in frame %d, on slot 34 in %d: want both", stopped[33], stopped[34])
	}
	if peak-start < 0.5 {
		t.Fatalf("the bot rose %.2f m, want the slam's lift", peak-start)
	}
}

// A script's sphere cast (Meteor Strike's landing, 0C51 n124: 0.7 m thick from 0.7 m over his feet) that touches the
// floor where it starts meets that floor, not the next one under it: on the Practice Range (54.48, 25.75) it went
// through and the landing put him 20 m down, under the kill height.
func TestASphereCastTouchingTheFloorAtItsStartMeetsIt(t *testing.T) {
	game := practice([2]int{1, 1})
	under := block{-400, 400, -21, -20, -400, 400}
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game, under) })
	w := a.m.raysWorld()
	if w == nil {
		t.Fatal("no world")
	}
	scene := driverCollision{w: w, m: a.m}.PlacementScene() // main's sphere cast (placement.Scene.Sphere)
	for _, y := range []float64{1.7, 1.695, 1.69} {
		hit, ok := scene.Sphere(placement.Cast{Start: placement.Vec{0, float32(y), 0}, End: placement.Vec{0, float32(y) - 50, 0}, Radius: 0.7})
		point := hit.Point
		if !ok || math.Abs(float64(point[1])-1) > 0.02 {
			t.Fatalf("from y %.3f: hit %v at %v, want the floor at 1", y, ok, point)
		}
	}
}

// Meteor Strike landed from the Practice Range's spawn, facing back and 2 s forward, does not kill him (the landing
// sphere above).
func TestDoomfistsMeteorStrikeLandsOnThePracticeRangeFloor(t *testing.T) {
	library := replayCollision(t)
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) { d.Collision = library })
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pick(doom, guidname.HeroDoomfist)
	a.run(1)
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	frame := uint32(200000)
	for i := 0; i < 330; i++ {
		b, f := 0, 0
		switch {
		case i < 5:
			b = doomUltimate
		case i < 125:
			f = 127
		case i == 130:
			b = doomHandCanon // land
		}
		frame++
		doom.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Forward: f, Yaw: 32767, Subframe: commands.NoSubframe}})
		a.run(0.016)
		if a.m.combat.IsDead(doom) {
			t.Fatalf("dead at tick %d at %v", i, doom.mover.Position)
		}
	}
	if y := doom.mover.Position[1]; math.Abs(y-1) > 0.05 {
		t.Fatalf("after the landing his feet are at %.2f, want on the floor at 1", y)
	}
}

// During a MoveTo the owner's client keeps its modifier in its predicted movement state, and compares each record with
// it exactly: the
// flag 0x10 from the frame after the state's enter to the frame it ends in; the block's status (1 flying, 3
// snapped by the step's speed phase, 4 arrived by the end test), progress and still (: the
// place at the step's start replaces the progress once it is the progress distance from it, else still counts up) from
// the activation's place, still 0; +0x10 the bleed's count (zeroed at the activation, one more each step
// that does not arrive). A record without them reset the client's body and re-ran its commands in 95-97% of
// the dive's frames (judge-0145 check 2). The model below steps those rules on the server's own places; the record of
// each frame must be the model's bit for bit (the other fields as the server's).
func TestDoomfistsDiveRecordsCarryTheClientsMoveToBlock(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	base := doom.mover.Position
	doom.mover.Relocate([3]float64{base[0], base[1] + 9, base[2]})
	type frame struct {
		snap   mover.Snapshot
		flying bool
	}
	var frames []frame
	need := -1.0
	for i := range 150 {
		b := 0
		if i >= 1 && i < 4 {
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, 8000)
		history := doom.mover.History()
		state := moveToOf(doom)
		frames = append(frames, frame{history[len(history)-1], state != nil})
		if state != nil && need < 0 {
			need = expr.Float(state.Evaluate(state.Field("m_stuckRadius"), false))
		}
	}
	enter, end := -1, -1
	for i, f := range frames {
		if f.flying && enter < 0 {
			enter = i
		}
		if !f.flying && enter >= 0 && end < 0 {
			end = i
		}
	}
	if enter < 0 || end < 0 || end-enter < 4 {
		t.Fatalf("no dive: entered at command %d, ended at %d", enter, end)
	}
	if frames[end].snap.Position != frames[end-1].snap.Position {
		t.Fatalf("the dive did not arrive by a snap: %v then %v", frames[end-1].snap.Position, frames[end].snap.Position)
	}
	f32 := func(v [3]float64) [3]float32 { return [3]float32{float32(v[0]), float32(v[1]), float32(v[2])} }
	need2 := float32(need) * float32(need)
	var progress [3]float32
	still, count := 0, 0
	for i := enter - 1; i <= end+1; i++ {
		got := correction.Movement(frames[i].snap)
		want := correction.Movement(frames[i].snap)
		want.Flags &^= world.PulledFlag
		want.Pull = nil
		if i > enter && i <= end {
			if i == enter+1 { // the activation: from the place after the enter's frame
				progress, still, count = f32(frames[enter].snap.Position), 0, 0
			}
			status := 1
			if i == end { // snapped by the step before: arrives, no progress test and no bleed
				status = 4
			} else {
				here := f32(frames[i-1].snap.Position)
				d := [3]float32{progress[0] - here[0], progress[1] - here[1], progress[2] - here[2]}
				if d[1]*d[1]+d[0]*d[0]+d[2]*d[2] >= need2 {
					progress, still = here, 0
				} else {
					still++
				}
				count++
				if i == end-1 {
					status = 3
				}
			}
			want.Flags |= world.PulledFlag
			want.AirTicks = count
			want.Pull = &world.PullBlock{Progress: [3]float64{float64(progress[0]), float64(progress[1]), float64(progress[2])},
				Count: uint16(still), Status: uint8(status)}
		}
		tick := uint32(frames[i].snap.Frame)
		gotRecord, err := world.MovementRecord(got, &tick)
		if err != nil {
			t.Fatal(err)
		}
		wantRecord, _ := world.MovementRecord(want, &tick)
		gotBytes, _ := gotRecord.Bytes()
		wantBytes, _ := wantRecord.Bytes()
		if !slices.Equal(gotBytes, wantBytes) {
			t.Errorf("dive frame %d (ended %d): record flags %#x +0x10 %d block %+v; the client's %#x %d %+v",
				i-enter, end-enter, got.Flags, got.AirTicks, got.Pull, want.Flags, want.AirTicks, want.Pull)
		}
	}
}

// The fall (state +832) that the dive's records carry is the client's: gravity adds to it only in the default velocity
// phase, which the client's step skips while the MoveTo takes the phase, so it stays what it was
// at the dive's begin; the clamp after the move keeps it while the dive comes down faster than it, and puts
// it to 0 with the arrival's still body. The server's own step, undone by Carry, had left its fall in the records: the
// client reset the dive on each record from the first one that carried it to the landing (gamecheck 2026-11-02 14:40,
// check 2: records 7008-7021 of the dive from 6981, and so in each dive).
func TestDoomfistsDiveRecordsKeepTheFallOfItsBegin(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	base := doom.mover.Position
	doom.mover.Relocate([3]float64{base[0], base[1] + 9, base[2]})
	var falls []float64
	var stills []bool
	enter, end := -1, -1
	for i := range 150 {
		b := 0
		if i >= 3 && i < 6 { // a few commands of falling first: the dive begins with a fall
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, 8000)
		history := doom.mover.History()
		s := history[len(history)-1]
		falls, stills = append(falls, s.Fall), append(stills, s.Velocity == [3]float64{})
		flying := moveToOf(doom) != nil
		if flying && enter < 0 {
			enter = i
		}
		if !flying && enter >= 0 && end < 0 {
			end = i
		}
	}
	if enter < 0 || end < 0 || falls[enter] == 0 {
		t.Fatalf("no dive begun in a fall: entered at command %d (fall %v), ended at %d", enter, falls[max(enter, 0)], end)
	}
	for i := enter + 1; i <= end; i++ {
		want := falls[enter]
		if i == end && stills[i] {
			want = 0
		}
		if falls[i] != want {
			t.Errorf("dive frame %d (ended %d): the record's fall %v, the client's %v", i-enter, end-enter, falls[i], want)
		}
	}
}

// A dive the map stops short of its point (0B27 st9: no 0.5 m of progress, m_stuckRadius, in 0.1 s, m_stuckTimeout, farther
// than 0.5 m from it) ends as the owner's client ends it. The client's step sets status 2 and returns (: no
// bleed, no speed phase), and the state's tick of that frame aborts st9 (status 2 vt+0x138; it finishes
// it at 4 in the same place, the arrival's frame that logs/dll-game1-20261030-010743 1962/1963 measured): the stop's
// record carries the block with status 2, the next one none. The modifier's end at the next step sets the
// velocity to its exit velocity, as m_enforceEndSpeedOnAbort asks, whatever the status: st9's caps (m_maxTotalSpeedOnEnd 0)
// stop the body, and it falls from rest. The server aborted a frame late (its record carried the block once more) and
// kept the slide's velocity after a stop. The finder cannot be aimed past a shape onto a point behind it (its view and
// clearance casts meet the shape first), so the bench puts the diving body under the stage's floor, 0.6 m short of
// under its point: it rises into the floor and slides along it at under 5 m/s until the stuck time runs out.
func TestDoomfistsStoppedDiveEndsInItsStopsFrameAndLeavesAtRest(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	base := doom.mover.Position
	doom.mover.Relocate([3]float64{base[0], base[1] + 9, base[2]})
	type frame struct {
		snap          mover.Snapshot
		diving, abort bool
	}
	var frames []frame
	moved := false
	for i := range 60 {
		b := 0
		if i >= 1 && i < 4 {
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, 8000)
		state := moveToOf(doom)
		if state != nil && !moved && i >= 4 {
			p := state.Evaluate(state.Field("m_destinationPos"), false).(expr.Vec3)
			doom.mover.Relocate([3]float64{p.X, -2.6, p.Z - 0.6})
			moved = true
		}
		history := doom.mover.History()
		frames = append(frames, frame{history[len(history)-1], state != nil, stateOn(doom.bodyScript.Comp, 0xB27, 54).Active})
	}
	stop := slices.IndexFunc(frames, func(f frame) bool { return f.snap.Pull != nil && f.snap.Pull.Status == 2 })
	if !moved || stop < 1 || stop+3 >= len(frames) {
		t.Fatalf("no stopped dive: moved under the floor %v, the stop's record at command %d", moved, stop)
	}
	was, at := frames[stop-1].snap, frames[stop]
	if was.Pull == nil || at.snap.Flags&world.PulledFlag == 0 || at.snap.Pull.Count != was.Pull.Count+1 ||
		at.snap.Pull.Progress != was.Pull.Progress || at.snap.AirTicks != was.AirTicks {
		t.Errorf("the stop's record: flags %#x +0x10 %d block %+v; the step before %d %+v: want the block with still one up "+
			"and the same progress and count", at.snap.Flags, at.snap.AirTicks, at.snap.Pull, was.AirTicks, was.Pull)
	}
	if !frames[stop-1].diving || at.diving || !at.abort {
		t.Errorf("st9 on before the stop %v, in its frame %v, st54 (the abort plug) on in it %v: want st9 ended and st54 "+
			"begun in the stop's frame", frames[stop-1].diving, at.diving, at.abort)
	}
	for i := stop + 1; i <= stop+3; i++ {
		s := frames[i].snap
		if s.Flags&world.PulledFlag != 0 || s.Pull != nil || s.Velocity[0] != 0 || s.Velocity[2] != 0 {
			t.Errorf("stop frame +%d: flags %#x block %+v velocity %v; the client's: no block, at rest but its fall",
				i-stop, s.Flags, s.Pull, s.Velocity)
		}
	}
}

// A dive held short of its point within the progress distance arrives as the client's end test arrives it (
// .1
// s: 7 steps of 16 ms) with the progress kept, the step sets the exit velocity (st9's caps: at
// rest) and status 4, with no bleed, and the state's tick of that frame finishes st9: the
// landing (st18) begins in it, and the next record has no block. The point lies at the bottom of a slot 0.9 m wide
// (the finder's fit, m_skirtWidth 0.8, passes) that his 0.7 m capsule cannot enter: it rests on the rims 0.47 m over it.
// No behaviour change: the server's arrival (moveTo.arrive) is the client's for this path already (w12).
func TestDoomfistsDiveHeldShortOfItsPointArrivesWhenItsStuckTimeRunsOut(t *testing.T) {
	const x0, x1, z0, z1 = 54.115, 55.015, 51.5 + 30, 56.0 + 30 // the slot, round his x (54.565), along his dive (+30: outOfSpawnRoom)
	a, doom, _ := doomVersusOn(t, [3]float64{200, 0, 0}, func(game catalog.GameMap) *collision.Library {
		var triangles []collision.Triangle9
		for _, b := range []block{{-400, x0, 0, 1, -400, 400}, {x1, 400, 0, 1, -400, 400}, {x0, x1, 0, 1, -400, z0},
			{x0, x1, 0, 1, z1, 400}, {x0, x1, -1, -0.15, z0, z1}} {
			triangles = append(triangles, blockTriangles(b)...)
		}
		masks := make([]uint16, len(triangles))
		for i := range masks {
			masks[i] = collision.Kept
		}
		return stageLibraryOf(t, game, triangles, masks, make([]uint16, len(triangles)))
	})
	base := doom.mover.Position
	doom.mover.Relocate([3]float64{base[0], base[1] + 9, base[2]})
	type frame struct {
		snap            mover.Snapshot
		diving, landing bool
	}
	var frames []frame
	for i := range 80 {
		b := 0
		if i >= 1 && i < 4 {
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, 8000)
		history := doom.mover.History()
		frames = append(frames, frame{history[len(history)-1], moveToOf(doom) != nil,
			stateOn(doom.bodyScript.Comp, 0xB27, 18).Active})
	}
	end := slices.IndexFunc(frames, func(f frame) bool { return f.snap.Pull != nil && f.snap.Pull.Status == 4 })
	if end < 8 || end+1 >= len(frames) {
		t.Fatalf("no arrival: its record at command %d", end)
	}
	at := frames[end]
	for k := 1; k <= 7; k++ { // the stuck steps: progress kept, still counting up to the arrival's 7
		was, now := frames[end-k].snap.Pull, frames[end-k+1].snap.Pull
		if was == nil || was.Status != 1 || now.Count != was.Count+1 || now.Progress != was.Progress {
			t.Fatalf("stuck step %d before the arrival: block %+v then %+v: want status 1, still one up, progress kept",
				k, was, now)
		}
	}
	if at.snap.Pull.Count != 7 || at.snap.AirTicks != frames[end-1].snap.AirTicks || at.snap.Velocity != [3]float64{} {
		t.Errorf("the arrival's record: block %+v +0x10 %d (before %d) velocity %v: want still 7, no bleed, at rest",
			at.snap.Pull, at.snap.AirTicks, frames[end-1].snap.AirTicks, at.snap.Velocity)
	}
	if !frames[end-1].diving || at.diving || !at.landing {
		t.Errorf("st9 on before the arrival %v, in its frame %v, the landing (st18) %v: want st9 finished and st18 begun "+
			"in it", frames[end-1].diving, at.diving, at.landing)
	}
	if next := frames[end+1].snap; next.Flags&world.PulledFlag != 0 || next.Pull != nil {
		t.Errorf("the record after the arrival: flags %#x block %+v, want none", next.Flags, next.Pull)
	}
}

// Meteor Strike's aim walked up onto a step and off its far edge comes down to the floor again: the client makes the
// column again every tick (mover.SetColumn), so the step's height is not kept as the column's floor. Kept, the server
// held him 2 m up past the edge while the client's prediction went down, and the landing's view slide began under him.
func TestDoomfistsMeteorStrikeAimComesDownOffAStep(t *testing.T) {
	step := block{40, 70, 1, 3, stageZ + 4, stageZ + 10} // 2 m over the floor, 4 m ahead, 6 m deep
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0}, step)
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	frame := uint32(200000)
	for i := 0; i < 5; i++ {
		frame++
		doom.TakeCommands([]commands.Command{{Frame: frame, Buttons: doomUltimate, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	on, past := false, math.Inf(1)
	for i := 0; i < 250 && doom.mover.Position[2] < stageZ+16; i++ {
		frame++
		doom.TakeCommands([]commands.Command{{Frame: frame, Forward: 127, Subframe: commands.NoSubframe}})
		a.run(0.016)
		p := doom.mover.Position
		on = on || p[2] > stageZ+5 && p[2] < stageZ+9 && p[1] > 2.5
		if p[2] > stageZ+12 {
			past = math.Min(past, p[1])
		}
	}
	if !doom.mover.TopDown() {
		t.Fatal("the aim ended before the test")
	}
	if !on || math.Abs(past-1) > 0.05 {
		t.Fatalf("on the step %v; past it his feet at %.2f, want back on the floor at 1", on, past)
	}
}

// The column holds the body's ground spring at none (the controller's slot 0x50): when it comes off at the landing the
// feet stay on the floor. The spring the column left was the pogo height under them, a 0.495 m dip for one frame that
// the client did not predict.
func TestDoomfistsMeteorStrikeLandingKeepsHisFeetOnTheFloor(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	frame := uint32(200000)
	for i := 0; i < 250; i++ {
		b := doomUltimate
		if i >= 5 {
			b = 0
		}
		if i == 120 {
			b = doomHandCanon // land
		}
		frame++
		doom.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Subframe: commands.NoSubframe}})
		a.run(0.016)
		if y := doom.mover.Position[1]; y < 0.95 {
			t.Fatalf("feet at %.3f at tick %d, under the floor at 1", y, i)
		}
	}
	if doom.mover.TopDown() {
		t.Fatal("the column is still on: no landing")
	}
}

// While the uppercut's one-frame loop runs (0DD8 state node 57, its wait 58 and STUStatescriptActionBlockRewinding 59; node 61 began it a
// frame ahead) his rewind floor follows the frame: the shots from the past see him no earlier than its last frame.
func TestDoomfistsUppercutKeepsHisRewindFloorAtTheFrame(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{0, 0, 2})
	comp := doom.bodyScript.Comp
	if comp.RewindFloor != 0 {
		t.Fatalf("the rewind floor is %d before the uppercut, want none", comp.RewindFloor)
	}
	last := 0
	for i := range 40 {
		a.press(doom, doomUppercut, min(1, 3-min(i, 3)), 1, 0, 0)
		for _, inst := range comp.Instances() {
			for _, s := range inst.States() {
				if s.Active && inst.Graph.Index == 0xDD8 && s.Node.Pos == 57 {
					last = comp.Frame
				}
			}
		}
	}
	if last == 0 || comp.RewindFloor != last {
		t.Fatalf("the rewind floor is %d, want %d (the loop's last frame)", comp.RewindFloor, last)
	}
}

// The slam's impact (graph 0B27 state 58, the #59 == 3 case of node 20) begins a Wait of 0.6 s (node 165) whose movement
// mod (node 166) sets his collision rank (mover mod 37) to 100: for that time the other characters' bodies do not stop his
// (mover.bodiesToMeet). Before the landing and after the Wait it is 0.
func TestDoomfistsSlamImpactOutranksTheOthersFor0_6s(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	base := doom.mover.Position
	doom.mover.Relocate([3]float64{base[0], base[1] + 6, base[2]})
	landed, first, ranked := -1, -1, 0
	for i := 0; i < 150; i++ {
		b := 0
		if i >= 2 && i < 6 {
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, 7500)
		for _, inst := range doom.bodyScript.Comp.Instances() {
			if inst.Graph.Index == 0xB27 && landed < 0 && inst.State(58) != nil && inst.State(58).Begun != 0 {
				landed = i
			}
		}
		switch rank := doom.mover.Capsule().Priority; rank {
		case 100:
			if first < 0 {
				first = i
			}
			ranked++
		case 0:
		default:
			t.Fatalf("command %d: rank %d", i, rank)
		}
	}
	t.Logf("landed at command %d, rank 100 from %d for %d commands", landed, first, ranked)
	if landed < 0 || first < landed || first > landed+1 {
		t.Fatalf("landed at command %d, rank 100 from %d", landed, first)
	}
	if ranked < 37 || ranked > 39 {
		t.Fatalf("rank 100 for %d commands, want the Wait's 0.6 s (37.5)", ranked)
	}
}

// The finder's casts query as the category his mover queries as (MoverFor) with the communication off too
// (OW174_NO_COMMS), which withholds his body's filter word from his graphs' own entity filters (bodyFilter): 0x08 on
// team 0, 0x10 on team 1, not both teams' 0x18.
func TestDoomfistsFinderQueriesAsHisMoverWithTheCommunicationOff(t *testing.T) {
	for team := range 2 {
		game := practice([2]int{1, 1})
		a := newBenchWith(t, game, func(d *Deps) {
			d.Collision = stageLibrary(t, game)
			d.Settings.NoComms = true
		})
		doom := a.join(1, "Doom", team)
		a.spawn(doom)
		a.pick(doom, guidname.HeroDoomfist)
		a.run(1)
		a.press(doom, 0, 0, 1, 0, 0) // a command gives the script its collision
		// main: FindAim queries as teamCategory(Filter | Team) (driver's TestTheFindersTeamCategoryOfEachFilterWord)
		if w := doom.bodyScript.World; w.Team != teamBit<<doom.team {
			t.Fatalf("team %d with the communication off: the body's world has team bits %#x (filter %#x), want %#x", doom.team,
				w.Team, w.Filter, uint64(teamBit)<<doom.team)
		}
	}
}

// The finder's view and sight tests sweep a sphere, as the client's (nodes.SphereCaster): a 10 cm slit in a wall that a
// ray goes through stops the sphere of the finder's view (0.1 + the skin) and of its sight lines (0.1).
func TestTheFindersSphereDoesNotPassASlitARayDoes(t *testing.T) {
	z0 := stageZ
	wall := []block{{40, 70, 1, 5, z0 + 4, z0 + 4.2}, {40, 70, 5.1, 12, z0 + 4, z0 + 4.2}}
	game := practice([2]int{1, 1})
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game, wall...) })
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pick(doom, guidname.HeroDoomfist)
	a.run(1)
	a.press(doom, 0, 0, 1, 0, 0) // a command gives the script its collision
	// main's finder sweeps its spheres through the placement scene (placement aimFinder.sweep)
	c := driverCollision{w: a.m.raysWorld(), m: a.m}
	from := [3]float64{54.57, 5.05, z0}
	if _, hit := c.RayHit(from, [3]float64{0, 0, 1}, 8, collision.Mover, nil); hit {
		t.Fatal("the ray met the wall: the slit is not where the test thinks")
	}
	scene := c.PlacementScene()
	start := placement.Vec{float32(from[0]), float32(from[1]), float32(from[2])}
	for _, radius := range []float32{0.115, 0.1} {
		if _, hit := scene.Sphere(placement.Cast{Start: start, End: placement.Vec{start[0], start[1], start[2] + 8}, Radius: radius}); !hit {
			t.Fatalf("a sphere of %.3f m went through the 10 cm slit", radius)
		}
	}
}

// Two commands that come between two ticks each get their owner frame: the first's is queued before the second runs, so
// a state that lives for the first alone reaches the client (the slam's finder began at the uppercut's end and ended on
// the next frame's press; sent once a tick, the client never had it on and drew no ring, 2026-10-29 02:05:21).
func TestDoomfistsCommandsBetweenTicksEachGetAnOwnerFrame(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{0, 0, 30})
	box, done := a.boxes[doom], 0
	frame := uint32(200000)
	for range 40 { // the client acknowledges every frame, so the owner frames go as deltas
		frame++
		doom.TakeCommands([]commands.Command{{Frame: frame, Subframe: commands.NoSubframe}})
		a.run(0.016)
		ack(box, &done)
	}
	sent := len(box.entities)
	doom.TakeCommands([]commands.Command{
		{Frame: frame + 1, Subframe: commands.NoSubframe},
		{Frame: frame + 2, Subframe: commands.NoSubframe},
	})
	a.run(0.016)
	chunks := 0
	for _, u := range box.entities[sent:] {
		if u.Entity == doom.body && u.Chunk != nil {
			chunks++
		}
	}
	if chunks != 2 {
		t.Fatalf("the two commands' frames went out as %d owner chunks, want 2", chunks)
	}
}

// Meteor Strike's view pitch #502 goes to his client as its chase's binding: 0C51 st55 (pos 104) chases it to 30 degrees
// on the way up and st53 (pos 101) back to 0 at the end, each under a LimitAim. The client links the chase itself
// , and each frame's binding list
// replaces its links: sent as a plain value, the client's own chase was dropped and the pitch froze at the last frame's
// value when the LimitAim let go (765 units, 4.2 degrees, DLL STATEWATCH2 2026-11-01, lines 52100-52440). So while either
// chase is on every frame that carries #502 carries its binding as the client's link and the start it wrote, not a
// stepped value; after the end no frame leaves a plain pitch other than 0.
func TestTheMeteorStrikeOwnerIsSentTheViewPitchChaseAsABinding(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	box := a.boxes[doom]
	dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	cl, err := dec.BodyForHero(guidname.HeroDoomfist)
	if err != nil {
		t.Fatal(err)
	}
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	comp := doom.bodyScript.Comp
	const pitch = 502
	type chase struct {
		begin int
		start float64 // what the client's link call writes first
	}
	// chases: st55 and st53 on the server, from their last begin; checked: the frames with #502 while the client had the
	// chase on, by state, 0 after the end; entity: the chases' #502 is the entity's
	chases, checked := map[int]chase{}, map[int]int{}
	began, ended, read, entity, meteorID := false, false, 0, false, -1
	for i := 0; i < 700; i++ {
		b := 0
		switch {
		case i < 5:
			b = doomUltimate
		case i >= 120 && i < 122:
			b = doomHandCanon // fire lands it
		}
		a.press(doom, b, 1, 1, 0, 0)
		for _, inst := range comp.Instances() {
			if inst.Graph.Index != 0xC51 {
				continue
			}
			meteorID = inst.ID
			for _, st := range []int{55, 53} {
				s := inst.State(st)
				if !s.Active {
					continue
				}
				if c, ok := chases[st]; !ok || c.begin != s.Start {
					chases[st] = chase{s.Start, expr.Float(s.H.Payload()["cur"])}
				}
				target, ok := expr.Lvalue(s.Field("m_out_Var"))
				if !ok || target.ID != pitch {
					t.Fatalf("0C51 st%d chases %v, want #%d", st, s.Field("m_out_Var"), pitch)
				}
				entity = target.Scope == expr.EntityScope
			}
		}
		for ; read < len(box.entities); read++ {
			u := box.entities[read]
			if u.Chunk != nil && u.Entity == doom.body {
				raw, _ := u.Chunk.Bytes()
				f, err := cl.Apply(raw, u.Chunk.Len())
				if err != nil {
					t.Fatalf("the client cannot read chunk %d: %v", u.ChunkLast, err)
				}
				on := -1 // the chase the client has on after the frame
				for _, st := range []int{55, 53} {
					if cl.On()[[2]int{meteorID, st}] {
						on = st
					}
				}
				began = began || on == 53
				ended = ended || began && on < 0 && !cl.On()[[2]int{meteorID, 52}]
				v, sent := f.EntityVars[pitch]
				if !entity {
					v, sent = decode.Var{}, false
					if inst := f.Instances[meteorID]; inst != nil {
						v, sent = inst.Vars[pitch]
					}
				}
				switch {
				case !sent:
				case on >= 0:
					checked[on]++
					want := decode.Binding{Instance: meteorID, State: on, Above: true, Dynamic: true}
					if !slices.Contains(v.Bindings, want) || expr.Float(v.Value) != chases[on].start {
						t.Errorf("tick %d, st%d on: #%d went as %v with %+v; want the client's link %+v and its start %v",
							i, on, pitch, v.Value, v.Bindings, want, chases[on].start)
					}
				case ended:
					checked[0]++
					if len(v.Bindings) == 0 && expr.Float(v.Value) != 0 {
						t.Errorf("tick %d, after the end: #%d went as the plain %v", i, pitch, v.Value)
					}
				}
			}
			if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
				s.Arrived(u.ChunkLast)
			}
		}
	}
	if checked[55] == 0 || checked[53] == 0 || checked[0] == 0 {
		t.Fatalf("frames with #%d while st55 was on: %d, st53: %d, after the end: %d: the test shows nothing", pitch,
			checked[55], checked[53], checked[0])
	}
}

// While the slam's finder (0B27 st6) is on, its outputs #432 (the ring's point) and #983 go to his client as bindings of
// st6, slots 0 and 1, which the client re-resolves to its own finder, with the
// begin's reset as their values; sent as values, they took the place of the client's own links, as each frame's list
// replaces the client's. Once the finder ends they go as values, the end's: it comes after the dive's begin
// and its n164 (#432 = #431), as TryComplete queues the state's abort after its transition's begin.
func TestDoomfistsSlamFinderSendsItsOutputsAsBindings(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{0, 0, 30})
	on, after := false, false
	for i := range 60 {
		b := 0
		if i < 3 {
			b = doomUppercut
		}
		if i >= 50 {
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, 3000)
		snap := doom.bodyScript.Snapshot()
		for _, inst := range doom.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0xB27 {
				continue
			}
			point, _ := snap.Vars.Get(driver.VarKey{inst.ID, 432})
			found, _ := snap.Vars.Get(driver.VarKey{inst.ID, 983})
			binding := func(slot int) []statescript.Binding {
				return []statescript.Binding{{Instance: inst.ID, State: 6, Slot: slot, Above: true, Dynamic: true}}
			}
			switch {
			case inst.State(6).Active:
				on = true
				if !slices.Equal(point.Bindings, binding(0)) || point.Value != (expr.Vec3{}) ||
					!slices.Equal(found.Bindings, binding(1)) || found.Value != false {
					t.Fatalf("command %d, the finder on: #432 %v, #983 %v; want st6's slots 0 and 1 with the begin's reset", i, point, found)
				}
			case on && i >= 55:
				after = true
				if len(point.Bindings) != 0 || point.Value == nil || point.Value == (expr.Vec3{}) || len(found.Bindings) != 0 || found.Value != true {
					t.Fatalf("command %d, after the dive: #432 %v, #983 %v; want the finder's point and true as values", i, point, found)
				}
			}
		}
	}
	if !on || !after {
		t.Fatalf("the finder was on %v, checked after its end %v", on, after)
	}
}

// A slam held through its cooldown's end begins in the frame the client's own begins in. The server's Ability ends the
// cooldown at its end timer (param 2), its write + 6 s; the client's ends there too while the frames keep its own link,
// the payload giving it the server's last and cur. Each frame's binding list replaces the variable's
// links: a #61 that came with no binding of 0B27 st0 left the client's Ability with
// none, and its update began the cooldown again from the frame's value,
// the output at 16 x CmFD + 15, at the tick ending the next frame, 16 x (CmFD + 1) + 15 (2026-11-01 22:04, 5 of 5
// cooldowns; the held slam began on the server in frames 17085, 18014 and 18956, on the client a frame later each time).
// The client keeps its link only when the binding is its link: the
// m_stackPriorityToSet record's level and above, +41 set. Any other binding replaces it, and the event 4
// that posts begins the cooldown again from the frame's value as having no binding does.
func TestAHeldSlamBeginsInTheClientsFrame(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	box := a.boxes[doom]
	dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	cl, err := dec.BodyForHero(guidname.HeroDoomfist)
	if err != nil {
		t.Fatal(err)
	}
	comp := doom.bodyScript.Comp
	var slam *runtime.Instance
	for _, inst := range comp.Instances() {
		if inst.Graph.Index == 0xB27 {
			slam = inst
		}
	}
	if slam == nil {
		t.Fatal("no instance of graph 0B27")
	}
	ability := slam.State(0).H.(*nodes.Ability)
	own := slam.State(0).StackPriority(slam.State(0).Field("m_stackPriorityToSet")) // the record the client's link takes
	end, clientEnd, read := -1, -1, 0
	feed := func() { // his frames as his client reads them, each acknowledged at once
		for ; read < len(box.entities); read++ {
			u := box.entities[read]
			if u.Chunk != nil && u.Entity == doom.body {
				raw, _ := u.Chunk.Bytes()
				f, err := cl.Apply(raw, u.Chunk.Len())
				if err != nil {
					t.Fatalf("the client cannot read chunk %d: %v", u.ChunkLast, err)
				}
				if inst := f.Instances[slam.ID]; inst != nil && end >= 0 && 16*f.CMFD+15 < end {
					if v, ok := inst.Vars[61]; ok {
						kept := slices.ContainsFunc(v.Bindings, func(b decode.Binding) bool {
							return b.Instance == slam.ID && b.State == 0 && b.Slot == 0 && b.Priority == own.Level &&
								b.Above == own.Above && b.Dynamic
						})
						switch value := expr.Float(v.Value); {
						case kept:
							clientEnd = end
						case value > 0:
							clientEnd = 16*(f.CMFD+1) + 15 + int(math.Round(value*1000))
						}
					}
				}
			}
			if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
				s.Arrived(u.ChunkLast)
			}
		}
	}
	for i := 0; i < 900; i++ {
		buttons := 0
		if i < 3 || (end >= 0 && comp.Now >= end-400) { // a tap, then the slam held from 400 ms before the cooldown's end
			buttons = doomSlam
		}
		a.press(doom, buttons, 1, 1, 0, 0)
		if p := ability.Payload(); end < 0 && expr.Float(p["cur"]) > 0 {
			end = p["last"].(int) + int(math.Round(expr.Float(p["cur"])*1000))
		}
		feed()
		if end >= 0 && ability.Busy() {
			if clientEnd < 0 {
				t.Fatal("no frame gave the client the cooldown: the test shows nothing")
			}
			if comp.Frame != end/16 || comp.Frame != clientEnd/16 {
				t.Errorf("the held slam began in frame %d; the server's cooldown ended at %d (frame %d), the client's at %d (frame %d)",
					comp.Frame, end, end/16, clientEnd, clientEnd/16)
			}
			return
		}
	}
	t.Fatal("the held slam never began")
}

// Hanamura's eave (the user's air slam at 12:52:10 on 2026-10-14, whose explosion did not show): looking past the
// eave, his client's point was its edge (6.23, 7.99, -9.80) where the server's was 1.1 m short. The second-row segment
// touches the edge; the client's standable test takes the nearest triangle within 0.05 m, the roof, where a
// ray under the contact fell past the edge, and the skin lift does not lower a contact above the segment's first end.
func TestDoomfistsSlamFinderTakesAnEavesEdge(t *testing.T) {
	cache := filepath.Join(filepath.Dir(testutil.DataDir(t)), "local", "collision")
	if _, err := os.Stat(filepath.Join(cache, "0165.col")); err != nil {
		t.Skip("no Hanamura collision in local/collision")
	}
	maps, err := catalog.LoadGameMaps(testutil.DataDir(t), installMaps{gamedatatest.Graphs(t), scripttest.Names()})
	if err != nil {
		t.Fatal(err)
	}
	game, ok := maps.Find(guidname.MapHanamura, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Fatal("no Hanamura in the map data")
	}
	a := newBenchWith(t, game, func(d *Deps) {
		lib, err := collision.NewLibrary(testutil.DataDir(t), cache, filepath.Join(cache, "..", "game_path.txt"), testDeps(t).Graphs, quiet{}) // a stale cache is rebuilt
		if err != nil {
			t.Fatal(err)
		}
		mode := game.ModeGUID
		if lib.WorldFor(game.MapGUID, game.Name, true, &mode) == nil {
			t.Fatal("the Hanamura collision did not load")
		}
		d.Collision, d.Bots = lib, &bots.Table{}
	})
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pickBody(doom, guidname.HeroDoomfist)
	for k := 0; k < 6; k++ {
		doom.mover.Relocate([3]float64{-3.08, 8.88, -11.63})
		a.press(doom, 0, 0, 1, 14386, 2226)
	}
	for _, inst := range doom.bodyScript.Comp.Instances() {
		if inst.Graph.Index != 0xB27 {
			continue
		}
		// the late pass's point and found: the finder's outputs #432 and #983 (with no hold, #431 and #1627 stay unwritten)
		point, ok := inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 432, "m_global": 0}, nil).(expr.Vec3)
		found := inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 983, "m_global": 0}, nil)
		if found != true || !ok || math.Hypot(point.X-6.23, point.Z+9.80) > 0.1 || math.Abs(point.Y-7.99) > 0.03 {
			t.Fatalf("found %v at %v, want the eave's edge near (6.23, 7.99, -9.80)", found, point)
		}
		return
	}
	t.Fatal("no slam graph")
}

// The slam finder's second-row drop sweeps the segment to the next sample down as a capsule
// of the view sphere's radius. At the Practice Range platform's edge a ray just past the edge falls to a mover slab
// half a metre under the top (y 4.5, under the edge's bevel), a pocket a body cannot reach; the segment toward the
// platform stops on the edge.
func TestTheFindersSegmentDropStopsOnAPlatformsEdge(t *testing.T) {
	cache := filepath.Join(filepath.Dir(testutil.DataDir(t)), "local", "collision")
	w, err := collision.LoadWorld(filepath.Join(cache, "0688.col"), nil)
	if err != nil {
		t.Skip("no Practice Range collision in local/collision")
	}
	scene := placement.OnWorld(w)
	from, to := placement.Vec{57.06, 6.5, 6.52}, placement.Vec{56.6, 6.5, 6.52}
	below := placement.Vec{from[0], from[1] - 3, from[2]}
	ray, ok := scene.Ray(placement.Cast{Start: from, End: below})
	if !ok || math.Abs(float64(ray.Point[1])-4.5) > 0.02 {
		t.Fatalf("the ray met %v at %.3f, want the slab at 4.5", ok, ray.Point[1])
	}
	hit, met := scene.Sphere(placement.Cast{Start: from, End: below, Radius: 0.115, Segment: placement.Vec{to[0] - from[0], 0, 0}})
	if point := hit.Point; !met || point[1] < 4.8 {
		t.Fatalf("the segment met %v at %v, want the platform's edge (y over 4.8)", met, point)
	}
}

// The dive-stop scenario's air slam on the Practice Range (game run 2026-11-02 19:21, check 20; its commands of
// 19:47:07 to 19:47:09 in testdata/doomfist_uppercut_slam_commands.jsonl). The uppercut's flight ends under a held
// slam, and the finder's hold tick searches in the same update (frame 96706). Its view meets the floor slanting.
// MEASURED (probes FINDORIG and DIVEREC h): the client's #431 was (0x42599100, 0x3F7FFFEC, 0x4212F40D). Its dive's
// first record (frame 96707) put the body at (0x42599100, 0x40D82000, 0x42305600) with the velocity (0, 0xC176AC00,
// 0xC19D7000). The server's search, as the client's, takes the sweep's contact. A ray to where
// the sphere stopped fell short of the floor, 9.3 cm nearer the eye. Its eye has the movement state's spring offset
// ; without it the point is 5 float steps off.
func TestDoomfistsSlamAfterAnUppercutFindsTheClientsPoint(t *testing.T) {
	batches := readCommandLog(t, "testdata/doomfist_uppercut_slam_commands.jsonl", "", "", "")
	var point *expr.Vec3
	var record []float64
	replay(t, batches, quiet{}, func(_ int, p *Player) {
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0xB27 || point != nil {
				continue
			}
			for _, s := range inst.States() {
				if s.Active && s.Index == 9 { // the dive: #431 is the hold tick's point
					v, _ := inst.FindVar(expr.InstanceScope, 431, false).Value().(expr.Vec3)
					point = &v
				}
			}
		}
		for _, s := range p.mover.History() {
			if s.Frame == 96707 && record == nil {
				m := correction.Movement(s)
				record = append(m.Position[:], m.Velocity[:]...)
			}
		}
	})
	if point == nil || record == nil {
		t.Fatalf("no dive in the replay (#431 %v, record of frame 96707 %v)", point, record)
	}
	bits := func(vs ...float64) (out []uint32) {
		for _, v := range vs {
			out = append(out, math.Float32bits(float32(v)))
		}
		return out
	}
	if got, want := bits(point.X, point.Y, point.Z), []uint32{0x42599100, 0x3F7FFFEC, 0x4212F40D}; !slices.Equal(got, want) {
		t.Errorf("#431 %v = %08X, the client's %08X", *point, got, want)
	}
	want := []uint32{0x42599100, 0x40D82000, 0x42305600, 0, 0xC176AC00, 0xC19D7000}
	if got := bits(record...); !slices.Equal(got, want) {
		t.Errorf("the dive's first record %v = %08X, the client's %08X", record, got, want)
	}
}

// Rocket Punch's wall impact (0D07 node 17) is a state of the graph the punch launched on the body it hit, which runs on that
// body after Doomfist dies: a punch that hit before his death still slams its target into the wall, and a kill it makes is his.
// A graph of his own body deals nothing once he is dead (combat.Strike's rule, asked as the strike is given: without it
// the last subtest's strike takes 30).
func TestDoomfistsRocketPunchWallImpactLandsAfterHisDeath(t *testing.T) {
	for _, c := range []struct {
		name      string
		held      int
		hit, lost float64
		dying     bool
	}{
		{"a tap: the punch, then the impact", punchTap, 50, 100, false},
		{"a full charge: 100, then 150 kill a 250 hero", punchFull, 100, 250, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, doom, other := doomVersus(t, [3]float64{0, 0, 3}, wallBehind(2.5))
			before, killed := pr109HealthOf(a, other), false
			for i := 0; i < c.held+120; i++ {
				a.pressVersus(doom, other, doomPunch, c.held-i, 1)
				if lost := before - pr109HealthOf(a, other); !killed && lost > 0 {
					if lost != c.hit {
						t.Fatalf("the first hit took %v, want the punch's %v alone (the impact came in its tick)", lost, c.hit)
					}
					a.m.combat.Kill(doom, nil) // his own death: a kill by the Reaper would heal him (The Reaping)
					killed = true
				}
			}
			if lost := before - pr109HealthOf(a, other); !killed || lost != c.lost {
				t.Errorf("hit %v, took %v, want %v", killed, lost, c.lost)
			}
			if dead := a.m.combat.IsDead(other); dead != c.dying {
				t.Errorf("dead %v, want %v", dead, c.dying)
			}
			if kills := doom.Stats().Value(guidname.StatFinalBlows); kills != map[bool]float64{false: 0, true: 1}[c.dying] {
				t.Errorf("Doomfist has %v final blows", kills)
			}
		})
	}
	t.Run("his own body's graph, once he is dead", func(t *testing.T) {
		a, doom, other := doomVersus(t, [3]float64{0, 0, 3})
		own := stateOn(doom.bodyScript.Comp, 0x0DDD, 0)
		if own == nil {
			t.Fatal("no 0DDD on his body")
		}
		a.m.combat.Kill(doom, nil)
		before := pr109HealthOf(a, other)
		a.m.combat.Modify(own, data.Object{"m_amount": 30.0}, other.body, 1)
		a.pressVersus(doom, other, 0, 0, 2)
		if lost := before - pr109HealthOf(a, other); lost != 0 {
			t.Errorf("the dead Doomfist's own graph took %v", lost)
		}
	})
}

// A target whose movement mods hold its knockback scale (mod 26) at 0 is not lifted by the uppercut's knockback rings
// (0DD8 node 17), and one at 0.7 goes up at 0.7 of the speed: the client's one knockback apply returns
// at a scale of 0 or less and multiplies the push by it otherwise, and the retail server's ModifyHealth
// knockback is taken to do the same (INFERRED: its code is not in the client). Reinhardt's body keeps his at 0.7 from
// its start (00A4 node 28). An immune target gets no knock and no credit from the knock (combat.Modify's knock), but the
// graph the hit launches on its body still credits the push (0E7D node 11). On main a push is the body's own statescript's,
// so glorp-doom's checks of 0E7D node 5's clear (the pushed correction window, Match.watchPushes) have nothing to read
// and are left out.
func TestAKnockbackImmuneTargetIsNotLiftedByTheUppercut(t *testing.T) {
	stage := func(game catalog.GameMap) *collision.Library { return stageLibrary(t, game) }
	rise := func(hero uint64, fortified bool) (top float64, seen *uppercutSeen, credited bool) {
		a, doom, other := doomAgainst(t, hero, [3]float64{0, 0, 2}, stage)
		buttons := 0
		if fortified {
			buttons = fortify
		}
		a.press(other, buttons, 2, 5, 0, 0) // commands of the target's before the hit: a push lands on its next ones
		if s := stateOn(other.bodyScript.Comp, 0x0CF4, 8); fortified && (s == nil || !s.Active) {
			t.Fatal("Fortify's knockback immunity (0CF4 st8) is not on")
		}
		pushedBy := func() bool { r, _, ok := a.m.combat.PushOf(other.body); return ok && r.Instigator == doom.body }
		seen = seeUppercut(other.bodyScript.Comp, pushedBy, func() bool { return false })
		a.onTick = func() { top = max(top, other.mover.Velocity[1]) }
		a.pressVersus(doom, other, doomUppercut, 3, 60)
		a.onTick = nil
		return top, seen, pushedBy()
	}
	full, seen, _ := rise(guidname.HeroReaper, false)
	if full < 5 || !seen.knockCredited {
		t.Fatalf("the Reaper went up at %.2f m/s, the knock credited %v: want the uppercut's lift and its credit", full,
			seen.knockCredited)
	}
	if got, seen, credited := rise(guidname.HeroOrisa, true); got > 0.01 || seen.knockCredited || !credited {
		t.Errorf("Orisa in Fortify went up at %.2f m/s, the knock credited %v, credited in the end %v: want not lifted, no "+
			"credit from the knock, credited by 0E7D", got, seen.knockCredited, credited)
	}
	if got, _, _ := rise(guidname.HeroOrisa, false); math.Abs(got-full) > 1e-3 {
		t.Errorf("Orisa out of Fortify went up at %.3f m/s, want the Reaper's %.3f", got, full)
	}
	if got, _, _ := rise(guidname.HeroReinhardt, false); math.Abs(got-0.7*full) > 1e-3 {
		t.Errorf("Reinhardt went up at %.3f m/s, want 0.7 of the Reaper's %.3f", got, full)
	}
	for _, trapped := range []bool{false, true} {
		a, doom, bot := practiceBot(t)
		here := doom.mover.Position
		bot.Position = [3]float64{here[0], here[1], here[2] + 2}
		a.run(0.2)
		host := a.m.statusHost(bot).script.Comp
		if trapped {
			host.ApplyAura(runtime.Aura{Record: guidname.AuraJunkratTrap, Sender: doom.body, Instigator: doom.body})
			a.run(0.05)
		}
		seen := seeUppercut(host, func() bool { r, _, ok := a.m.combat.PushOf(bot.Entity); return ok && r.Instigator == doom.body },
			func() bool { return false })
		start, peak := bot.Position[1], bot.Position[1]
		for i := 0; i < 60; i++ {
			b := 0
			if i < 3 {
				b = doomUppercut
			}
			a.press(doom, b, 1, 1, 0, 0)
			peak = max(peak, bot.Position[1])
		}
		if lifted := peak-start > 2; lifted == trapped || seen.knockCredited == trapped {
			t.Errorf("a training bot, trapped %v: it rose %.2f m, the knock credited %v (want lifted and credited by the "+
				"knock untrapped; trapped, neither)", trapped, peak-start, seen.knockCredited)
		}
	}
}

// A training bot a push throws high is carried until it lands (its flight, botFlight), not let go in the air after glorp-doom's
// knockLongest (125 ticks), where it hung.
func TestATrainingBotThrownHighIsCarriedUntilItLands(t *testing.T) {
	a, _, bot := practiceBot(t)
	floor := bot.Position[1]
	mv := a.m.botMover(bot)
	if mv == nil {
		t.Fatal("the bot has no flight mover")
	}
	mv.Knock([3]float64{0, 30, 0})
	const knockLongest = 125
	a.run(float64(knockLongest)*0.016 + 0.2)
	if bot.Position[1] < floor+5 {
		t.Fatalf("%.1f m up after %d ticks, want still high in its flight", bot.Position[1]-floor, knockLongest)
	}
	a.run(4)
	if up := bot.Position[1] - floor; math.Abs(up) > 0.1 {
		t.Errorf("%.1f m up 4 s later, want back on the floor", up)
	}
}

// An aura another entity applied pushes a hero (the Reaper) once: glorp-doom's match took its velocity action while the
// body's own kit moves left it, and before both added 00F8's 10 m/s and he went at 20. On main the velocity action is the
// body's statescript's alone; the test keeps the speed. The push's direction #1018 is written just before node 3 runs:
// node 1's STUConfigVarVec3Comp has no model and leaves it unset (a push of 0).
func TestAnotherEntitysAuraPushesAHeroWithoutGraphMovesOnce(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 3})
	comp := other.bodyScript.Comp
	next := comp.Ran
	ran := false
	comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if inst.Aura == hammerPush && node.Pos == 3 {
			inst.FindVar(expr.InstanceScope, 1018, true).SetBase(expr.Vec3{Z: 1})
			ran = true
		}
		next(inst, node)
	}
	a.press(other, 0, 0, 3, 0, 0)
	if comp.ApplyAura(runtime.Aura{Record: hammerPush, Sender: doom.body, Instigator: doom.body}) == nil {
		t.Fatal("aura 0x3D refused")
	}
	for i := 0; i < 3 && other.mover.Velocity == [3]float64{}; i++ {
		a.press(other, 0, 0, 1, 0, 0)
	}
	if !ran {
		t.Fatal("00F8 node 3 never ran")
	}
	if got, want := other.mover.Velocity, [3]float64{0, 0, 10}; got != want {
		t.Errorf("the Reaper goes at %v after the push, want 00F8's %v once", got, want)
	}
}

// Doomfist's slam lands on a railing of the Practice Range (a 12-triangle prop at (90.87879, -2.000001, 14.86225); the
// retries check, run 2026-11-03 12:15:13, logs/dll-game1-20261103-121259.log DIVEREC 9284-9293), where the probe's disc
// meets a vertex that triangles 0, 5, 8 and 9 share, and the ground under him is the cast's witness on the triangle it
// keeps. The client keeps the placement's turn normalised (contacts.BodyTurn; its world held (0, 0x3F73EB77, 0,
// 0x3E9B6C7D) for the data's (0, 0x3F73EB78, 0, 0x3E9B6C7E)), and its mesh sweep walks the prop's BVH front to back
// (straight down: every node's right child first, triangles 10, 11, 8, 9, 4-7, 2, 3, 0, 1), so of equal fractions it
// keeps the first walked. Each step below is the client's own prediction of that frame (its first DIVEREC h line): the
// spring offset and speed after the landing. Before, the server kept triangle 0 of a four-way tie in 9286, 9291 and
// 9292 (speed C039F000, 406D0000; spring BDFAC340), which reset the client three times.
func TestALandingOnARailingKeepsTheTriangleItsClientKept(t *testing.T) {
	library := replayCollision(t)
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
		d.Collision = library
	})
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pickBody(doom, guidname.HeroDoomfist)
	step := func(buttons int) {
		doom.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 2), Yaw: -39, Pitch: 2006, Extra: 55, Buttons: buttons,
			Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	for range 60 {
		step(0)
	}
	if err := a.m.Teleport(doom, [3]float64{90.99, 0.0, 6.88}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		step(0)
	}
	for range 3 {
		step(doomSlam)
	}
	bits := func(v float64) uint32 { return math.Float32bits(float32(v)) }
	for range 60 { // to the landing: the first step with a spring speed
		if doom.mover.SpringSpeed() != 0 {
			break
		}
		step(0)
	}
	for k, want := range [][3]uint32{ // spring, speed, feet y
		{0x3E3EBB30, 0xC07A1000, 0xBF8C8000}, // 9284, the landing
		{0x3DFD3660, 0xC0792000, 0xBF8C8000},
		{0x3D9D8000, 0xC03A0000, 0xBF8C8000}, // 9286: triangle 8
		{0x3D3BB340, 0xBFF6A000, 0xBF8C8000},
		{0x3CD8C000, 0xBF98E000, 0xBF8C8000},
		{0x3C738000, 0xBF354000, 0xBF8C8000},
		{0x3C054D00, 0xBECF8000, 0xBF8C8000},
		{0xBE3B4000, 0x406CF000, 0xBF8C8000}, // 9291: triangle 8
		{0xBDFA8660, 0x40730000, 0xBF8C8000},
		{0xBD9CF340, 0x4037B000, 0xBF8C8000},
	} {
		if k > 0 {
			step(0)
		}
		got := [3]uint32{bits(func() float64 { s, _, _ := doom.mover.Springs(); return s }()), bits(doom.mover.SpringSpeed()), bits(doom.mover.Position[1])}
		if got != want {
			t.Fatalf("frame %d: spring, speed, feet %08X, the client's %08X", 9284+k, got, want)
		}
	}
}

// Rank-pass's control again, record by record against the client's prediction. The client steps its body against the bot
// where it poses it for the step, on the 1/256 m grid, and compares each
// record with that step exactly. The bot stands at x 55.9697265625, sent on the 1/1024 m grid and off the
// 1/256 one, so the client meets it 1 mm further -x. The client's prediction here is the same control with the bot standing
// on its posed place. MEASURED: stepped so from each logged record, the 10-31 15:53 control's records 2058-2069 (the slide)
// differ and 2070-2072 match, as POSWATCH found them; the 11-02 01:53 control gives 16 differing records, its COMP59 count.
// Before, the server met the bot where it stood: the first contact's record (2058) kept its feet but had its velocity 3/1024
// m/s off in x and 1/1024 in z, and every step of the slide failed.
func TestDoomfistSlidesRoundABotWhereHisClientPosesIt(t *testing.T) {
	library := replayCollision(t)
	sent := [3]float64{55.9697265625, 1, 39.23046875}
	if stepGrid(sent) == sent {
		t.Fatal("the bot's place is on the 1/256 m grid: nothing to pose")
	}
	control := func(botAt [3]float64) (records [][2][3]float64, stand [3]float64) {
		a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
			d.Collision = library
		})
		doom := a.join(1, "Doom", 0)
		a.spawn(doom)
		a.pickBody(doom, guidname.HeroDoomfist)
		a.m.rooms = nil // main refuses an enemy bot in the spawn room the Practice Range bench starts in
		frame := uint32(300000)
		step := func(right int) {
			frame++
			doom.TakeCommands([]commands.Command{{Frame: frame, Right: right, Yaw: -32768, Subframe: commands.NoSubframe}})
			a.run(0.016)
		}
		if err := a.m.Teleport(doom, botAt); err != nil {
			t.Fatal(err)
		}
		step(0)
		if _, err := a.m.SpawnBot(doom, guidname.HeroReaper); err != nil {
			t.Fatal(err)
		}
		var bot *Player
		for _, p := range a.m.players {
			if p.bot != nil {
				bot = p
			}
		}
		step(0)
		if err := a.m.Teleport(doom, [3]float64{54.5703125, 1, 34.4296875}); err != nil {
			t.Fatal(err)
		}
		for range 60 {
			step(0)
		}
		for range 40 {
			step(127)
			records = append(records, [2][3]float64{doom.mover.Position, doom.mover.Velocity})
		}
		return records, bot.mover.Position
	}
	server, stand := control(sent)
	client, posed := control(stepGrid(sent))
	if posed[0] != stepGrid(stand)[0] || posed[2] != stand[2] {
		t.Fatalf("the client's bot stands at %v, the server's at %v (posed %v)", posed, stand, stepGrid(stand))
	}
	for i := range server {
		if server[i] != client[i] {
			t.Fatalf("frame %d: the server's record (feet, velocity) %v, the client's step %v", 2052+i, server[i], client[i])
		}
	}
}
