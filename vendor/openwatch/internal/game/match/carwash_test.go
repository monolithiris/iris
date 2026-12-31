// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// The Car Wash on the live street of 2026-11-22 (Eichenwalde, Quick Play card 0x6D, Symmetra at 14, -72): three Sentry
// Turrets placed around one passive Roadhog 5 m ahead each beam it (0x018F n9 TrackRay -> n3 ModifyHealth), and each beam's
// n16 ApplyAura puts aura 0x026E on it with param 0x09 = the hero responsible (Symmetra). The record's graph is its
// m_applicationScript 0x0BD9, so each turret's application runs its own instance; each one's n2 ArrayKeyCounter adds 1 to
// the Roadhog's global #7738 at key Symmetra, and the third one's n3 (#7738e[#40] >= 3) sends 0x5FE with 0x1C4B to her
// (0x01A3 n15 -> n17). Fails without the per-application instance (one 0x0BD9 for all three, its counter at 1) or without
// the ArrayKeyCounter state (no count at all), the live 3 tries of round 21.
func TestTheCarWashOnTheEichenwaldeStreetWithThreeTurrets(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	a := newBenchCard(t, game, 0x6D, serverOnly(func(d *Deps) { d.Collision = library; d.Bots = &bots.Table{} }))
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, heroNamed(t, "Symmetra"))
	for i := 0; i < 250*62 && !a.m.modePlay.playing; i++ {
		a.step()
	}
	a.run(1)
	if err := a.m.Teleport(p, [3]float64{14, 6.2, -72}); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 0.5)
	at := [3]float64{19, 6.2, -72}
	info, err := a.m.SpawnBot(p, guidname.HeroRoadhog, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true, Place: &gamehost.BotPlace{At: &at}})
	if err != nil {
		t.Fatal(err)
	}
	var hog *Player
	for _, b := range a.m.heroBots() {
		if b.entity == info.Entity {
			hog = b
		}
	}
	for i := 0; i < 600 && !allBodied([]*Player{hog}); i++ {
		a.step()
	}
	a.play(p, 0, 1)
	o := p.mover.Position
	toward := math.Atan2(hog.mover.Position[0]-o[0], hog.mover.Position[2]-o[2]) * 32768 / math.Pi
	a.m.TakeProgress()
	frame := p.lastCommand.Frame
	send := func(buttons, yaw, pitch int, seconds float64) {
		for i := 0; i < int(seconds/0.016); i++ {
			frame++
			b := 0
			if i == 0 {
				b = buttons
			}
			p.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe, Extra: 53}})
			a.run(0.016)
		}
	}
	for _, off := range []float64{-2500, 0, 2500} { // three turrets on the ground before the Roadhog, ~14 deg apart
		send(0, int(toward+off), 2600, 0.3)
		send(btnShift, int(toward+off), 2600, 0.7)
	}
	turrets := 0
	for _, e := range a.m.made.Entities() {
		if e.Definition&0xFFFF == 0x2658 {
			turrets++
		}
	}
	met := false
	most := 0
	for i := 0; i < 250 && !met; i++ { // up to 4 s for the turrets to deploy and acquire
		a.m.combat.VitalsOf(hog).Now[0] = 50000 // alive through the window
		send(0, int(toward), 0, 0.016)
		n := 0
		for _, inst := range hog.bodyScript.Comp.Auras() {
			if inst.Graph.Index == 0x0BD9 {
				n++
			}
		}
		most = max(most, n)
		for _, pr := range a.m.TakeProgress() {
			for _, id := range pr.Criteria {
				met = met || id == 0x0D80000000001C4B
			}
		}
	}
	if !met {
		t.Fatalf("%d turrets, at most %d 0x0BD9 on the Roadhog, #7738 %v, The Car Wash met %v: want 3 and the criterion",
			turrets, most, compVar(hog.bodyScript.Comp, 7738), met)
	}
}
