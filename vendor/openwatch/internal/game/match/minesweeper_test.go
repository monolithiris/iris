// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// Mine Sweeper on the live street of 2026-11-22 (Eichenwalde, Quick Play card 0x6D, Winston at 14, -72): a passive enemy
// Symmetra bot 5 m ahead places a Sentry Turret (shift, 004:2658, 30 health) and is moved away; Winston holds the Tesla
// Cannon on it. The Tesla's search (0x00FE n25) takes it and its damage kills it, and Winston's 0x00FE n146 hears the
// Eliminated (0x93) of it: the victim passes the kind 0x8000 (n151), the blow's tags hold the Tesla's 0x3BF (n149) and the
// turret carries tag 0x41 (n150), so #6966 counts it (n152; 10 give 0x1C43, n153 -> n148). Fails without
// combat.PetEliminated: a made entity's death was told to its own script only, so the count never moved (round 21).
func TestMineSweeperCountsATeslaKillOfASentryTurret(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	a := newBenchCard(t, game, 0x6D, serverOnly(func(d *Deps) { d.Collision = library; d.Bots = &bots.Table{} }))
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, heroNamed(t, "Winston"))
	for i := 0; i < 250*62 && !a.m.modePlay.playing; i++ {
		a.step()
	}
	a.run(1)
	if err := a.m.Teleport(p, [3]float64{14, 6.2, -72}); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 0.5)
	at := [3]float64{19, 6.2, -72}
	info, err := a.m.SpawnBot(p, heroNamed(t, "Symmetra"), gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true, Place: &gamehost.BotPlace{At: &at}})
	if err != nil {
		t.Fatal(err)
	}
	var symmetra *Player
	for _, b := range a.m.heroBots() {
		if b.entity == info.Entity {
			symmetra = b
		}
	}
	for i := 0; i < 600 && !allBodied([]*Player{symmetra}); i++ {
		a.step()
	}
	a.play(p, 0, 4) // her kit's start cooldown
	enemies := gamehost.BotWhich{Team: gamehost.WhichEnemy, All: true}
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: enemies, Buttons: btnShift, Ticks: 3}); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 1.5)
	if _, err := a.m.TeleportBots(p, enemies, [3]float64{19, 6.2, -78}); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 1)
	var turret uint32
	var aim [3]float64
	for _, e := range a.m.made.Entities() {
		if e.Definition&0xFFFF == 0x2658 && !e.Died() {
			turret, aim = e.ID, [3]float64{e.Position.X, e.Position.Y + 0.2, e.Position.Z}
		}
	}
	if turret == 0 {
		t.Fatal("the Symmetra bot placed no Sentry Turret")
	}
	yaw, pitch, _ := toward(p, aim)
	frame := p.lastCommand.Frame
	for i := 0; i < 125; i++ { // 2 s of Tesla Cannon
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: btnPrimary, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe, Extra: 53}})
		a.run(0.016)
	}
	hp, _ := madeHost{a.m}.Health(turret)
	var count expr.Value
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == 0xFE {
			if v := inst.FindVar(0, 6966, false); v != nil {
				count = v.Value()
			}
		}
	}
	if hp[0] > 0 || expr.ToFloat(count, 0) != 1 {
		t.Fatalf("turret health %v, Mine Sweeper's #6966 %v: want the turret dead and the count at 1", hp, count)
	}
}
