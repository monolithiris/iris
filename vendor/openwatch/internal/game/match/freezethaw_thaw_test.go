// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// Freezethaw's body graph 0x1A5A: s22 (n40) is the switch on health exactly 1 and s23 (n42) the state its true side holds
// while the body is frozen; the thaw an ally's 0x1A77 gives is game
// message 0x15FA (n57 -> the heal s46 -> s47 -> s48, whose finished plug aborts the heal filter n58).
const (
	freezethawMode, freezethawCard = 0x0230000000000046, 0x98
	ftBody, ftThaw                 = 0x1A5A, 0x1A77
	ftFrozen                       = 23 // 0x1A5A n42, in the true subgraph of n40 (health == 1.0)
	ftThawing                      = 18 // 0x1A77 n49, the thaw ability (hold interact)
)

// ftScene is a live Freezethaw round on Ecopoint: Antarctica with one human Mei and two passive enemy Mei bots 3 m ahead of
// him, spawned before the round, and a third enemy bot left free so a freeze of both does not end the round.
func ftScene(t *testing.T) (*bench, *Player, []*Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, freezethawMode, "", false, []int{2, 2})
	if !ok {
		if game, ok = testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, freezethawMode, "", false, []int{2, 2}); !ok {
			t.Skip("no Freezethaw data")
		}
	}
	a := newBenchCard(t, game, freezethawCard, serverOnly(func(d *Deps) { d.Bots = &bots.Table{} }))
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroMei)
	var bs []*Player
	for range 2 {
		info, err := a.m.SpawnBot(p, guidname.HeroMei, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				bs = append(bs, b)
			}
		}
	}
	if len(bs) != 2 {
		t.Fatalf("bots %d, want 2", len(bs))
	}
	for sec := 0; sec < 120 && !stateOn(a.m.modePlay.mode.Comp, 0x1A59, 11).Active; sec++ {
		a.run(1)
	}
	if !stateOn(a.m.modePlay.mode.Comp, 0x1A59, 11).Active {
		t.Fatal("the round never began")
	}
	a.run(3)
	at := p.mover.Position
	for i, b := range bs {
		if _, err := a.m.TeleportBots(p, gamehost.BotWhich{Entity: b.entity}, [3]float64{at[0] + 3 + float64(i)*0.8, at[1], at[2] + 3}); err != nil {
			t.Fatal(err)
		}
	}
	// a third enemy, made once the round plays, stays free: the test bots are players of their team, so with every one of them frozen the
	// round ends (0x1A59 s9 n29) and the bodies come back at full health (freezethaw_team_test.go)
	if _, err := a.m.SpawnBot(p, guidname.HeroMei, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true}); err != nil {
		t.Fatal(err)
	}
	a.run(0.5)
	return a, p, bs
}

// ftFreeze brings bot b to 1 health with the bench's hurt (2%) and one icicle (the primary-fire freeze is not needed): the
// frozen state is health exactly 1, which the unkillable floor of the mode gives.
func ftFreeze(t *testing.T, a *bench, p, b *Player) {
	t.Helper()
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{Entity: b.entity}, 0.02); err != nil {
		t.Fatal(err)
	}
	ftIcicle(a, p, b)
	if !ftIsFrozen(b) {
		t.Fatalf("bot not frozen: hp %v", benchHealthOf(a, b))
	}
}

// ftIcicle fires one icicle (secondary fire) at b's chest.
func ftIcicle(a *bench, p, b *Player) {
	there := b.mover.Position
	yaw, pitch, _ := toward(p, [3]float64{there[0], there[1] + 1.0, there[2]})
	a.press(p, 0, 0, 20, yaw, pitch)
	a.press(p, btnSecondary, 3, 60, yaw, pitch)
}

func ftIsFrozen(b *Player) bool {
	inst := instanceOf(b, ftBody)
	return inst != nil && inst.State(ftFrozen).Active
}

func ftIsThawing(b *Player) bool {
	inst := instanceOf(b, ftThaw)
	return inst != nil && inst.State(ftThawing).Active
}

// ftThawBy puts bot by 0.6 m from frozen and has it hold interact (bot.press 0x04) for ticks.
func ftThawBy(t *testing.T, a *bench, p, by, frozen *Player, ticks int) {
	t.Helper()
	there := frozen.mover.Position
	if _, err := a.m.TeleportBots(p, gamehost.BotWhich{Entity: by.entity}, [3]float64{there[0] + 0.6, there[1], there[2]}); err != nil {
		t.Fatal(err)
	}
	a.step()
	turn, _, _ := toward(by, [3]float64{there[0], there[1] + 1.0, there[2]})
	yaw := float64(turn) * 360 / 65536
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Entity: by.entity}, Buttons: btnInteract, Ticks: ticks, Keep: true, Yaw: &yaw}); err != nil {
		t.Fatal(err)
	}
}

// An ally holding interact by a frozen body for the thaw's 2 s thaws it: 0x15FA's heal (0x1A5A s46, 75% of the maximum)
// lands although the frozen body's heal filter (n58, factor 0 on healing taken but 0x293E) is on when it begins, because the
// chain it begins aborts the filter before the heal is taken (nodes modifyHealthState.settles). Before, the heal met the
// filter, the body stayed at 1 and frozen, and the thawer's ability ran out for nothing.
func TestAThawHealsTheFrozenBody(t *testing.T) {
	a, p, bs := ftScene(t)
	frozen, thawer := bs[0], bs[1]
	ftFreeze(t, a, p, frozen)
	ftThawBy(t, a, p, thawer, frozen, 200)
	a.run(0.5)
	if !ftIsThawing(thawer) {
		t.Fatal("the thawer's ability (0x1A77 s18) is not on")
	}
	a.run(2.5)
	if hp := benchHealthOf(a, frozen); hp < 100 || ftIsFrozen(frozen) {
		t.Fatalf("after the thaw: hp %v frozen %v, want 1 + 75%% of 225 and not frozen", hp, ftIsFrozen(frozen))
	}
}

// Thaw-Stopper (criterion 0x81C4): 0x1A5A n151 hears a thawer (global #33100, stacked by 0x1A77 s9/s20 while it thaws) take
// damage, waits 2 command frames (n149) and, when the thawer is then frozen (n148: health == 1 or #888e), tells the attacker
// 0x168A (n152); the attacker's n138 -> n137 counts #33419 and at 3 (n136) gives the criterion. The count is set to 2 first:
// the bench freezes the one thawer once.
func TestThawStopperCountsAThawerFrozenWhileThawing(t *testing.T) {
	a, p, bs := ftScene(t)
	frozen, thawer := bs[0], bs[1]
	ftFreeze(t, a, p, frozen)
	ftThawBy(t, a, p, thawer, frozen, 200)
	a.run(0.5)
	if !ftIsThawing(thawer) {
		t.Fatal("the thawer's ability (0x1A77 s18) is not on")
	}
	mine := instanceOf(p, ftBody)
	mine.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 33419}, true, 2.0)
	criteriaOf(a, p)
	ftFreeze(t, a, p, thawer)
	a.run(0.2)
	count := mine.FindVar(expr.InstanceScope, 33419, false)
	if count == nil || expr.Float(count.Value()) != 3 {
		t.Fatalf("#33419 %v, want 3", count)
	}
	if got := criteriaOf(a, p); !slices.Contains(got, 0x0D800000000081C4) {
		t.Fatalf("criteria %x, want 0x81C4 (Thaw-Stopper)", got)
	}
}

// Thaw-Stopper from a zero count, the way a live player meets it: each break is one thawer frozen while it thaws (a bot
// holding interact, bot.press 0x04, by a frozen mate), and only the third break gives the criterion (n136: #33419 >= 3). The
// scene's free third enemy thaws the frozen thawer between breaks; a body just thawed is invincible and phased out from its
// allies for 2 s (0x15FA n57 -> s79 ChaseVar #215 to #10346 = 2, s80, s77 PhaseOut type 1, s81 #530), so the frozen mate's
// search (s35, radius 3) takes it in, and plays the thaw 0x1A77 on it again, only after that window.
func TestThawStopperNeedsThreeThawersFrozenWhileThawing(t *testing.T) {
	a, p, bs := ftScene(t)
	frozen, thawer := bs[0], bs[1]
	var free *Player
	for _, b := range a.m.heroBots() {
		if b != frozen && b != thawer && b.team == thawer.team {
			free = b
		}
	}
	if free == nil {
		t.Fatal("no free third enemy")
	}
	mine := instanceOf(p, ftBody)
	count := func() float64 {
		if v := mine.FindVar(expr.InstanceScope, 33419, false); v != nil {
			return expr.Float(v.Value())
		}
		return 0
	}
	ftFreeze(t, a, p, frozen)
	criteriaOf(a, p)
	for brk := 1; brk <= 3; brk++ {
		ftThawBy(t, a, p, thawer, frozen, 200)
		a.run(0.5)
		if !ftIsThawing(thawer) {
			t.Fatalf("break %d: the thawer's ability (0x1A77 s18) is not on", brk)
		}
		ftFreeze(t, a, p, thawer)
		a.run(0.2)
		if got := count(); got != float64(brk) {
			t.Fatalf("break %d: #33419 %v", brk, got)
		}
		got := criteriaOf(a, p)
		if want := brk == 3; slices.Contains(got, 0x0D800000000081C4) != want {
			t.Fatalf("break %d: criteria %x, Thaw-Stopper wanted %v", brk, got, want)
		}
		if brk == 3 {
			break
		}
		ftThawBy(t, a, p, free, thawer, 200)
		a.run(3)
		if ftIsFrozen(thawer) || !ftIsFrozen(frozen) {
			t.Fatalf("break %d: thawer frozen %v, its mate frozen %v", brk, ftIsFrozen(thawer), ftIsFrozen(frozen))
		}
		a.run(2.5) // the thawed body's 2 s window
	}
}

// ftGlobal is a global (entity) variable of a player's body.
func ftGlobal(pl *Player, id int) expr.Value {
	if v := pl.bodyScript.Comp.EntityVar(id, false); v != nil {
		return v.Value()
	}
	return nil
}

// Relentless Cold (criterion 0x835C): when a body freezes (0x1A5A n40's true plug n200) while its ultimate runs (#842e),
// n201 sets #33631 and n163 tells the freezer (#18513) 0x169F with it as 0x324; the freezer's n104 -> n202 (#1928) -> n203
// gives the criterion. The bench's enemy bot casts its ultimate (bot-ult, then bot.press 0x20) and is frozen during it.
func TestRelentlessColdCountsAFreezeDuringTheEnemysUltimate(t *testing.T) {
	a, p, bs := ftScene(t)
	target := bs[0]
	if _, err := a.m.FillBotUltimate(p, gamehost.BotWhich{Entity: target.entity}, 1); err != nil {
		t.Fatal(err)
	}
	a.run(1)
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Entity: target.entity}, Buttons: 0x20, Ticks: 10}); err != nil {
		t.Fatal(err)
	}
	a.run(0.5)
	if !expr.Truthy(ftGlobal(target, 842)) {
		t.Skipf("the bot (%s) cast no ultimate: #842e is off", target.hero.Name)
	}
	criteriaOf(a, p)
	ftFreeze(t, a, p, target)
	a.run(0.3)
	if got := criteriaOf(a, p); !slices.Contains(got, 0x0D8000000000835C) {
		t.Fatalf("criteria %x, want 0x835C (Relentless Cold)", got)
	}
}

// Snow Trouble, Friend (criterion 0x81C6): a body thawed by an ally keeps the ally in #33484 (0x1A5A n168 -> n170, from
// 0x15FA's sender); when it then thaws that ally, its 0x1A77 n27 tells itself 0x16A2 with the thawed body (#40) and n171 ->
// n172 -> n173 finds it in #33484. The bench's two bots thaw each other in turn (a bot's criterion has no account to show, so
// the test reads the condition n173 holds on).
func TestSnowTroubleFriendHoldsForAThawOfTheOneWhoThawedYou(t *testing.T) {
	a, p, bs := ftScene(t)
	first, second := bs[0], bs[1]
	ftFreeze(t, a, p, first)
	ftThawBy(t, a, p, second, first, 200)
	a.run(3)
	if ftIsFrozen(first) {
		t.Fatal("the first thaw did not land")
	}
	saved, _ := ftGlobal(first, 33484).(expr.Array)
	if len(saved) != 1 {
		t.Fatalf("#33484 %v, want the thawer", ftGlobal(first, 33484))
	}
	ftFreeze(t, a, p, second)
	ftThawBy(t, a, p, first, second, 200)
	a.run(3)
	if ftIsFrozen(second) {
		t.Fatal("the second thaw did not land")
	}
	v := instanceOf(first, ftBody).FindVar(expr.InstanceScope, 40, false)
	if v == nil || !expr.Equal(v.Value(), saved[0]) {
		t.Fatalf("0x16A2's thawed body #40 %v, want %v (in #33484)", v, saved[0])
	}
}

// A settled heal gives the amount its state gave at its begin: Reaper's Hellfire Shotguns 3 m into an enemy deal 126, and The
// Reaping (0x75: n39 on "damage dealt", n36 sums it into #420, n38 heals 0.35 times #420, whose transition n35 sets #420 to 0
// in the same update) heals him 44.1. Fails while the settled heal reads #420 when it is taken (0 after n35): the matrix's
// Reaper_primary rows of 2026-11-26 had no heal at all.
func TestReapersDamageHealsHim(t *testing.T) {
	game := practice([2]int{1, 1})
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game) })
	reaper := a.join(1, "Reaper", 0)
	target := a.join(2, "Target", 1)
	a.spawn(reaper)
	a.spawn(target)
	a.pick(reaper, guidname.HeroReaper)
	a.pick(target, guidname.HeroRoadhog)
	a.run(1)
	outOfSpawnRoom(reaper)
	here := reaper.mover.Position
	target.mover.Relocate([3]float64{here[0], here[1], here[2] + 3})
	a.run(0.2)
	own, enemy := a.m.combat.VitalsOf(reaper), a.m.combat.VitalsOf(target)
	own.Now[0] = 100
	before, enemyBefore := own.Total(), enemy.Total()
	a.press(reaper, doomHandCanon, 1, 30, 0, 0)
	a.run(0.5)
	dealt, healed := enemyBefore-enemy.Total(), own.Total()-before
	t.Logf("dealt %.1f, healed %.1f", dealt, healed)
	if dealt <= 0 {
		t.Fatal("the shot dealt nothing: the case is not the one this test is for")
	}
	if want := 0.35 * dealt; healed < want-0.5 || healed > want+0.5 {
		t.Errorf("healed %.1f of %.1f dealt, want 0.35 of it (%.1f)", healed, dealt, want)
	}
}
