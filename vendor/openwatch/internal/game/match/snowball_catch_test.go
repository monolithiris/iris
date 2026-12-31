// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// sdmVersus is Snowball Deathmatch (mode 0x59, card 0x107) on Ecopoint with Ecopoint's own collision: the player plays Mei
// at at, a passive enemy Mei bot stands at bot, and the round is on.
func sdmVersus(t *testing.T, at, bot [3]float64) (*bench, *Player, *Player) {
	t.Helper()
	const snowballDM, ecopoint = 0x0230000000000059, 0x080000000000070D
	game, ok := testDeps(t).Maps.Find(ecopoint, snowballDM, "", false, []int{2})
	if !ok {
		if game, ok = testDeps(t).Maps.Find(ecopoint, snowballDM, "", false, []int{2}); !ok {
			t.Skip("no Snowball Deathmatch data")
		}
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	a := newBenchCard(t, game, 0x107, serverOnly(func(d *Deps) {
		d.Collision = library
		d.Bots = &bots.Table{}
		if os.Getenv(bodyscript.EnvShotLog) == "on" {
			d.Settings.Body = bodyscript.NewSettings(os.Getenv)
		}
	}))
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroMei)
	for i := 0; i < 250*62 && !a.m.modePlay.playing; i++ {
		a.step()
	}
	a.run(1)
	if err := a.m.Teleport(p, at); err != nil {
		t.Fatal(err)
	}
	info, err := a.m.SpawnBot(p, guidname.HeroMei, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true, Place: &gamehost.BotPlace{At: &bot}})
	if err != nil {
		t.Fatal(err)
	}
	var mei *Player
	for _, b := range a.m.heroBots() {
		if b.entity == info.Entity {
			mei = b
		}
	}
	for i := 0; i < 600 && !allBodied([]*Player{mei}); i++ {
		a.step()
	}
	if mei == nil || mei.bodyScript == nil {
		t.Fatal("the Mei bot has no body")
	}
	// the round's start puts the new bot on a spawn of its own within a few seconds (live as on the bench): put it back after
	frame := uint32(200000)
	if p.lastCommand != nil {
		frame = p.lastCommand.Frame
	}
	for range 250 {
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	if _, err := a.m.TeleportBots(p, gamehost.BotWhich{Team: gamehost.WhichEnemy, All: true}, bot); err != nil {
		t.Fatal(err)
	}
	return a, p, mei
}

// Caught You! (0x1F7, criterion 0x6C55, 0xCD4 n138 -> n139): in Snowball Deathmatch 0x2250 adds 0x22F0 to Mei's body, an
// ability on logical button 31 (command bit 0x800, MELEE) whose state s6 (n14) is a DeflectProjectiles (nullify, 90 deg cone,
// a box ahead of the head) for v215 = 0.9 s (n20). A snowball it takes (n14 m_onDeflectionPlug -> n29 -> n19 -> n23) sends
// 0x10F5 {amount 1} to the body: 0xCD4 n158 adds one snowball (v53, capped at v198) and n160 counts the catch in #27734;
// while #27734 > 0 (n140) state s68 (n141) stacks tag 0x6C55 on #27732, the blaster volley's sixth blow tag (n30), and the
// throw takes one off (n81 -> n142, the volley's m_onBeginPlug). The kill by that snowball carries 0x6C55 in the 0x93's blow
// tags (n72 #7287): n74 (snowball 0x238F) -> n138 -> n139. Fails without runtime.Shot.Tagged: the shot's tags were evaluated
// after the begin's plugs had lowered #27734 and ended s68, so the blow carried the five fixed tags only.
func TestCaughtYouCountsAKillWithACaughtSnowball(t *testing.T) {
	a, p, mei := sdmVersus(t, [3]float64{15.2, 7.4, -35.9}, [3]float64{6.2, 7.0, -35.9}) // 9 m apart on a clear line
	blaster := instanceOf(p, 0xCD4)
	if blaster == nil || instanceOf(p, 0x22F0) == nil {
		t.Fatal("Mei's body runs no 0xCD4 or no 0x22F0")
	}
	caught := func() float64 { return expr.ToFloat(blaster.FindVar(expr.InstanceScope, 27734, false).Value(), 0) }
	there := mei.mover.Position
	yaw, pitch, _ := toward(p, [3]float64{there[0], there[1] + 1.2, there[2]})
	a.press(p, 0, 0, 30, yaw, pitch)
	criteriaOf(a, p)
	// the bot throws at the player (its aim at the player's middle) and the player presses melee as it leaves: the catch is
	// open 0.9 s, the snowball (40 m/s) is 0.23 s on its way
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Team: gamehost.WhichEnemy, All: true}, Buttons: btnPrimary, Ticks: 3}); err != nil {
		t.Fatal(err)
	}
	a.press(p, btnMelee, 3, 60, yaw, pitch)
	if caught() != 1 {
		t.Fatalf("#27734 %v after the bot's throw into the catch: want 1 (one caught snowball)", caught())
	}
	a.press(p, btnPrimary, 3, 90, yaw, pitch)
	if hp := benchHealthOf(a, mei); hp > 0 {
		t.Fatalf("the snowball thrown back left the bot at %.0f health", hp)
	}
	if got := criteriaOf(a, p); !slices.Contains(got, 0x0D80000000006C55) {
		t.Fatalf("criteria %x after the kill with the caught snowball: want Caught You! 6C55", got)
	}
}

// Whap! (0x1AD, criterion 0x2389, 0xCD4 n82 -> n83): a snowball kill whose victim stands at least 25 m from #9107, where the
// thrower stood when the throw began (n81, the volley's m_onBeginPlug). The snowball flies at 40 m/s and falls at 9.8
// (n30's m_projectileSpeed, m_projectileMotions): over 26 m it drops about 2 m, so the throw is aimed 4 degrees over the
// victim's middle. The live line (Ecopoint, FFA spots): the thrower at -11.4, 7.0, 7.9, the victim 25.9 m away at
// -15.9, 7.1, -17.61 (the map's line 3 degrees and 3.2 degrees over met the floor short of the bot).
func TestWhapCountsASnowballKillFrom25Metres(t *testing.T) {
	a, p, mei := sdmVersus(t, [3]float64{-11.4, 7.0, 7.9}, [3]float64{-15.9, 7.1, -17.61})
	there := mei.mover.Position
	yaw, pitch, flat := toward(p, [3]float64{there[0], there[1] + 1.0, there[2]})
	if flat < 25 {
		t.Fatalf("the bot stands %.1f m away", flat)
	}
	pitch -= 4 * 65536 / 360
	a.press(p, 0, 0, 30, yaw, pitch)
	criteriaOf(a, p)
	a.press(p, btnPrimary, 3, 80, yaw, pitch)
	if hp := benchHealthOf(a, mei); hp > 0 {
		t.Fatalf("the throw left the bot at %.0f health", hp)
	}
	if got := criteriaOf(a, p); !slices.Contains(got, 0x0D80000000002389) {
		t.Fatalf("criteria %x after a snowball kill at %.1f m: want Whap! 2389", got, flat)
	}
}

// Breached (0x1F5, criterion 0x6C5E, 0xCD4 n152 -> n153): break an enemy's Ice Wall, then kill that enemy. The breaker's
// Eliminated (0x93) of a pillar (004:0932, tag 0x2CB: n72 -> n80 -> n149) writes the pillar's caster (its #8117) to #27741
// (n151) for 0.2 s (n155 -> n154), and s69's TrackTargets (n150, 6 s removal delay) keeps the caster in #16279; a kill of a
// victim in #16279 is the row. The enemy bot builds the wall in two presses as a player does (Ice Wall 0x10, then fire 0x01
// places it, at the player here: 1.7 m behind him). Fails without the pillar in match.eliminatedMade: a wall's death went to
// its own script only.
func TestBreachedCountsTheKillOfAWallsCaster(t *testing.T) {
	for _, late := range []int{0, 38} {
		t.Run(fmt.Sprintf("view %d ms behind", late), func(t *testing.T) { breachedRun(t, late) })
	}
}

func breachedRun(t *testing.T, late int) {
	a, p, mei := sdmVersus(t, [3]float64{15.2, 7.4, -35.9}, [3]float64{6.2, 7.0, -35.9})
	there := mei.mover.Position
	yaw, pitch, _ := toward(p, [3]float64{there[0], there[1] + 1.0, there[2]})
	a.pressLate(p, late, 0, 0, 30, yaw, pitch)
	criteriaOf(a, p)
	made := len(a.m.made.Entities())
	for _, buttons := range []int{btnAbility2, btnPrimary} {
		if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Team: gamehost.WhichEnemy, All: true}, Buttons: buttons, Ticks: 3}); err != nil {
			t.Fatal(err)
		}
		a.pressLate(p, late, 0, 0, 60, yaw, pitch)
	}
	var pillar *entities.Entity
	for _, e := range a.m.made.Entities()[made:] {
		if e.Definition == 0x0400000000000932 && !e.Gone() {
			pillar = e
			break
		}
	}
	if pillar == nil {
		t.Fatal("the Mei bot's Ice Wall made no pillar")
	}
	wy, wp, _ := toward(p, [3]float64{pillar.Position.X, pillar.Position.Y + 0.5, pillar.Position.Z})
	a.pressLate(p, late, 0, 0, 20, wy, wp)
	a.pressLate(p, late, btnPrimary, 3, 40, wy, wp)
	if !pillar.Died() {
		t.Fatal("the snowball did not break the pillar")
	}
	blaster := instanceOf(p, 0xCD4)
	blaster.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 53}, true, 1) // a reload at a pile (TestSnowballDeathmatchPilesRefillTheAmmo)
	a.pressLate(p, late, 0, 0, 10, yaw, pitch)
	a.pressLate(p, late, btnPrimary, 3, 60, yaw, pitch)
	if hp := benchHealthOf(a, mei); hp > 0 {
		t.Fatalf("the throw left the caster at %.0f health", hp)
	}
	if got := criteriaOf(a, p); !slices.Contains(got, 0x0D80000000006C5E) {
		t.Fatalf("criteria %x after breaking the bot's wall and killing it: want Breached 6C5E", got)
	}
}

// pressLate is bench.press with the view the given milliseconds behind the frame (commands.Command.Extra), as a client draws
// the others: a search that rewinds its targets (m_rewindTargetsIfPlayerControlled) looks at them as they stood then.
func (a *bench) pressLate(p *Player, late, buttons, held, ticks, yaw, pitch int) {
	frame := uint32(200000)
	if p.lastCommand != nil {
		frame = p.lastCommand.Frame
	}
	for i := 0; i < ticks; i++ {
		b := 0
		if i < held {
			b = buttons
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe, Extra: late}})
		a.run(0.016)
		if late > 0 {
			a.m.RemoteMovements(p) // the records its client draws the others from (keepRecord)
		}
	}
}
