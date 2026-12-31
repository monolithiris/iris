// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Short Fuse (criterion 0x460A, Ashe's 0x14FD n34) on the live street of 2026-11-22 (Eichenwalde, Quick Play card 0x6D): Ashe
// throws the Dynamite from the clip roof (y 32.5) over the street at a Soldier bot below; it sticks at (18.0, 4.8, -53.7) about
// 1.4 s after the throw. She is put 31 or 42 m away on the roof and shoots it scoped: the shot is a Struck (0xC8) on the
// Dynamite from its owner, whose graph 0x1502 n29 starts the blast (n3/n4) and sends her 0xC52 (n54), on which 0x14FD n38
// writes #680 = |her place - the Dynamite's (vG9762, from 0xC48 n33)|. The blast kills the bot hurt to 2 %, and her
// Eliminated (0x93 n30) with the blast's tag 0x445F (n29), mode playing (n36) and #680 >= 30 (n35) meets the criterion.
// The spot at z -30 has no clear line to the Dynamite (the shot misses), so it is not one of the cases. From the throw spot
// (14, 32.5, -50) the Dynamite is 28.2 m away: a shot from there does not count.
func TestShortFuseOnTheEichenwaldeStreetFromTheRoof(t *testing.T) {
	for _, c := range []struct {
		name string
		from [3]float64
		met  bool
	}{{"31 m", [3]float64{18, 32.5, -39.5}, true}, {"42 m", [3]float64{18, 32.5, -22.5}, true}, {"28 m, the throw spot", [3]float64{14, 32.5, -50}, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			shortFuseFromTheRoof(t, c.from, c.met)
		})
	}
}

func shortFuseFromTheRoof(t *testing.T, from [3]float64, want bool) {
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	a := newBenchCard(t, game, 0x6D, serverOnly(func(d *Deps) { d.Collision = library; d.Bots = &bots.Table{} }))
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, heroNamed(t, "Ashe"))
	for i := 0; i < 250*62 && !a.m.modePlay.playing; i++ {
		a.step()
	}
	a.run(1)
	if err := a.m.Teleport(p, [3]float64{14, 6.2, -72}); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 0.5)
	street := [3]float64{14, 6.2, -72}
	info, err := a.m.SpawnBot(p, guidname.HeroSoldier76, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true, Place: &gamehost.BotPlace{At: &street}})
	if err != nil {
		t.Fatal(err)
	}
	var foe *Player
	for i := 0; i < 600 && foe == nil; i++ {
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity && b.hasBody {
				foe = b
			}
		}
		a.step()
	}
	if foe == nil {
		t.Fatal("the Soldier bot has no body")
	}
	if err := a.m.Teleport(p, [3]float64{14, 32.5, -50}); err != nil { // the roof over the street
		t.Fatal(err)
	}
	a.play(p, 0, 0.5)
	frame := p.lastCommand.Frame
	send := func(buttons, yaw, pitch int, seconds float64) {
		for range int(seconds / 0.016) {
			frame++
			p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe, Extra: 53}})
			a.run(0.016)
		}
	}
	yaw, pitch, _ := toward(p, street)
	send(0, yaw, pitch, 0.2)
	send(0x10, yaw, pitch, 0.05) // the Dynamite
	var dynamite [3]float64
	stuck := false
	for i := 0; i < 120 && !stuck; i++ {
		send(0, yaw, pitch, 0.016)
		last := dynamite
		for _, m := range a.m.made.Entities() {
			if m.Definition&0xFFFF == 0x2533 && !m.Gone() {
				dynamite = [3]float64{m.Position.X, m.Position.Y, m.Position.Z}
			}
		}
		stuck = i > 20 && last == dynamite
	}
	if !stuck {
		t.Fatalf("the Dynamite never came to rest (last at %v)", dynamite)
	}
	if _, err := a.m.TeleportBots(p, gamehost.BotWhich{Team: gamehost.WhichEnemy, All: true}, [3]float64{dynamite[0] + 2.6, dynamite[1] + 0.2, dynamite[2]}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{Team: gamehost.WhichEnemy, All: true}, 0.02); err != nil {
		t.Fatal(err)
	}
	if err := a.m.Teleport(p, from); err != nil {
		t.Fatal(err)
	}
	a.m.TakeProgress()
	yaw, pitch, _ = toward(p, [3]float64{dynamite[0], dynamite[1] + 0.1, dynamite[2]})
	send(0, yaw, pitch, 0.1)
	send(btnSecondary, yaw, pitch, 0.6)
	send(btnSecondary|btnPrimary, yaw, pitch, 0.1) // scoped, at the Dynamite
	send(0, yaw, pitch, 0.5)
	met := false
	for _, pr := range a.m.TakeProgress() {
		for _, id := range pr.Criteria {
			met = met || id == 0x0D8000000000460A
		}
	}
	if !a.m.combat.IsDead(foe) || met != want {
		t.Fatalf("from %v the Dynamite at %v: bot dead %v, #680 %v, Short Fuse met %v: want the shot blast's kill and met %v",
			p.mover.Position, dynamite, a.m.combat.IsDead(foe), compVar(p.bodyScript.Comp, 680), met, want)
	}
}
