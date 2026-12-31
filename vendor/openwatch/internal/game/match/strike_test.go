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

// Strike on the live street of 2026-11-22 (Eichenwalde, Quick Play card 0x6D, Wrecking Ball at 14, -72): ball form (shift),
// one second's roll toward the wall at 24, -74, then the claw (secondary fire, command bit 0x02 = logical button 29; the ability's
// start cooldown of about 4 s after the pick is over) held with forward: the claw catches the wall on its first frame
// (0x14E4 #435, n68 pushes #15250), the swing takes the ball to 16 to 20 m/s, so 0x1203's SpeedPhase #15252 is 3 and its
// Fireball n58 runs; five passive Roadhogs on the swing's exit are each hit once (50 of 600) inside 2 s, #16279 reaches 4 and
// n127 sends 0x3F98. Pins that the server reaches the Fireball on a real map with no help. The roll must start in ball form:
// Roll (shift) toggles the form, and the claw (also from tank form) leaves him in ball form, so a shift after a claw puts him
// back in tank form. The live tries of 2026-11-22 (round 23) each began so: the input replay of that match walks them at
// 5.5 m/s (tank form; the ball rolls at 10), the claw catches late and the Fireball (n58, logged as its search) runs 3 to 8
// frames with the Roadhogs out of its cone; that replay puts the body where the live log has it.
func TestStrikeOnTheEichenwaldeStreetWithTheClaw(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	a := newBenchCard(t, game, 0x6D, serverOnly(func(d *Deps) { d.Collision = library; d.Bots = &bots.Table{} }))
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroWreckingBall)
	for i := 0; i < 250*62 && !a.m.modePlay.playing; i++ {
		a.step()
	}
	a.run(1)
	if err := a.m.Teleport(p, [3]float64{14, 6.2, -72}); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 5) // past the start cooldown
	var foes []*Player
	for _, at := range [][3]float64{{26.5, 6.2, -71.5}, {27.5, 6.2, -72.8}, {29.2, 6.2, -73.4}, {28.4, 6.2, -73.9}, {30.4, 6.2, -72.9}} {
		info, err := a.m.SpawnBot(p, guidname.HeroRoadhog, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true, Place: &gamehost.BotPlace{At: &at}})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				foes = append(foes, b)
			}
		}
	}
	for i := 0; i < 600 && !allBodied(foes); i++ {
		a.step()
	}
	o := p.mover.Position
	yaw := int(math.Round(math.Atan2(24-o[0], -74-o[2]) * 32768 / math.Pi))
	a.m.TakeProgress()
	frame := p.lastCommand.Frame
	fastest := 0.0
	send := func(buttons, forward int, seconds float64) {
		for i := 0; i < int(seconds/0.016); i++ {
			frame++
			p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Forward: forward, Yaw: yaw, Subframe: commands.NoSubframe, Extra: 53}})
			a.run(0.016)
			fastest = max(fastest, math.Hypot(p.mover.Velocity[0], p.mover.Velocity[2]))
		}
	}
	send(btnShift, 0, 0.05)
	send(0, 127, 1)
	send(btnSecondary, 127, 2.5)
	met := false
	for _, pr := range a.m.TakeProgress() {
		for _, id := range pr.Criteria {
			met = met || id == 0x0D80000000003F98
		}
	}
	if !met {
		t.Fatalf("fastest %.1f m/s, #16279 %v, Strike met %v: want 15+ and the criterion", fastest, compVar(p.bodyScript.Comp, 16279), met)
	}
}
