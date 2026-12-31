// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/gamehost"
)

// Orisa's Halt! (hero graph 0x0CCB) fires its orb with volley n8, which writes the orb's entity to #5875 (m_out_ProjectileID); a
// re-press ends at n28 -> n31 (does #5875 exist?) -> n26, which sends message 0x3F to that entity. The orb's graph 0x0CCC
// takes 0x3F (n0) or the detonation 0x5D4 (n24) -> n5 -> n31 -> n4: TrackTargets n1 (targets #375) -> PlayScript n12 on them
// -> wait n19 (0.4 s) -> PhysicsExplosion n11 (radius 7, impulse -50: a pull to the orb's centre). The bot's 0x0CCE n3 MoveTo
// (speed 20) goes to #431 + norm(self - #431): 1 m short of the orb toward the bot. Re-pressed after 21 frames the orb is over
// the bot (6 m out at eye height), so the pull lifts it 0.65 m and moves it ~0 m on the ground: the test takes either.
func TestTheHaltOrbPullsATrainingBot(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		steps []knockStep
	}{
		{"re-pressed", []knockStep{{btnSecondary, 1}, {0, 20}, {btnSecondary, 1}, {0, 90}}},
		{"left to fly", []knockStep{{btnSecondary, 1}, {0, 250}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			o := runKnockCase(t, knockCase{hero: "Orisa", ability: "Halt!", gap: 6, steps: c.steps})
			if c.name == "left to fly" {
				t.Skip("a full flight ends 100 m out (range " + stuname.M_projectileRange + "), beyond the 7 m pull: the expiry detonation is covered by TestTheHaltCooldownStartsWhenTheOrbIsGone/left_to_fly")
			}
			if o.planar < 0.5 && o.up < 0.5 {
				t.Fatalf("Halt! %s next to a bot 6 m ahead moved it %.2f m (away %.2f, toward %.2f, up %.2f): want the orb's pull n11 (radius 7, -50)", c.name, o.planar, o.away, o.toward, o.up)
			}
		})
	}
}

// Halt State (criterion 0x262A) counts the damage the pulled take: the orb's PlayScript (0x0CCC n12) runs 0x0CCE on each one,
// whose n19 runs the hook 0x0E84 on it for 3 s (Wait n2 1.5 s, then n9 1.5 s); its 0x11 entry n4 sends Orisa 0x5FC with the
// amount for each hit by her side (n6 -> n7), and her 0x0CCB n48 adds it to #7252 (n50) until 1000 (n49 -> n51). A re-press
// within 0.256 s of the first press is dropped by the data itself: the volley waits 0.1 s (n13), and only 0.156 s after its
// begin does n10 -> n14 set #2281, which arms the re-press switch n19 -> n21 -> LogicalButton n6; so the orb flies through the
// bots at 6 m and pulls no one there. Orisa's fusion driver alone fills the counter to about 690 in the window, short of 1000.
func TestTheHaltPullCountsThePulledsDamageForHaltState(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		repress int // frame of the re-press after the first press (16 ms frames)
		counts  bool
	}{{"re-pressed armed", 24, true}, {"re-pressed too early", 10, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil))
			a.m.bots = nil
			p := a.join(1, "Alpha", 0)
			a.spawn(p)
			a.pick(p, heroNamed(t, "Orisa"))
			for i := 0; i < 30*62 && !p.hasBody; i++ {
				a.step()
			}
			if err := a.m.Teleport(p, [3]float64{52, 1, 29}); err != nil { // the open floor out of the spawn room
				t.Fatal(err)
			}
			a.play(p, 0, 1)
			var roadhogs []*Player
			for i := range 3 { // 6 m ahead of her on -z
				info, err := a.m.SpawnBot(p, guidname.HeroRoadhog, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true,
					Place: &gamehost.BotPlace{At: &[3]float64{51 + float64(i), 1, 23}}})
				if err != nil {
					t.Fatal(err)
				}
				for _, b := range a.m.heroBots() {
					if b.entity == info.Entity {
						roadhogs = append(roadhogs, b)
					}
				}
			}
			for i := 0; i < 10*62 && !allBodied(roadhogs); i++ {
				a.step()
			}
			if !allBodied(roadhogs) {
				t.Fatal("the Roadhogs have no bodies")
			}
			a.play(p, 0, 1)
			for _, b := range roadhogs {
				a.m.combat.VitalsOf(b).Now[0] = 50000 // none dies in the window
			}
			frame := p.lastCommand.Frame
			for i := 0; i <= 400; i++ {
				buttons := 0
				switch {
				case i == 0 || i == c.repress:
					buttons = btnSecondary
				case i > c.repress+10:
					buttons = 1 // the fusion driver at the middle one
				}
				frame++
				p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Yaw: -32768, Subframe: commands.NoSubframe}})
				a.run(0.016)
			}
			counted := expr.ToInt(compVar(p.bodyScript.Comp, 7252), 0)
			t.Logf("#7252 after the window: %d", counted)
			switch {
			case c.counts && (counted < 300 || counted >= 1000):
				t.Fatalf("Halt State's counter #7252 is %d after a pull and 6 s of fire at the pulled: want the 3 s window's damage (0x0E84 -> 0x5FC -> n50), under 1000", counted)
			case !c.counts && counted != 0:
				t.Fatalf("a re-press %d frames after the first counted %d: want 0, the re-press is not armed yet (0x0CCB n10 0.156 s after n13 0.1 s)", c.repress, counted)
			}
		})
	}
}

// Halt State on the live street of 2026-11-22 (Eichenwalde, Quick Play card 0x6D, Orisa at 14, -72): the orb flies 9.5 m to
// the wall beside the Roadhogs and sticks there (0x0CCC n24), the re-press 0.46 s after the throw detonates it (n0), its search
// (n1, radius #422) finds the three hero bots, each gets the pull 0x0CCE and the hook 0x0E84, and the 0x11 damage of anyone of
// Orisa's team on them (her own fusion driver and the allied Reapers here, n6) comes back as 0x5FC to #7252 (0x0CCB n48 -> n50)
// until it passes 1000 inside the hook's 3 s (n49 -> n51). A pull the live tests never saw in the log is normal: no line names
// 0x0CCE, and the one engine-order line of its SetKnockerback is printed once a match.
func TestHaltStateOnTheEichenwaldeStreetWithAlliedReapers(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	a := newBenchCard(t, game, 0x6D, serverOnly(func(d *Deps) { d.Collision = library; d.Bots = &bots.Table{} }))
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, heroNamed(t, "Orisa"))
	for i := 0; i < 250*62 && !a.m.modePlay.playing; i++ {
		a.step()
	}
	a.run(1)
	if err := a.m.Teleport(p, [3]float64{14, 6.2, -72}); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 0.5)
	spawn := func(hero uint64, team gamehost.BotTeam, at [3]float64) *Player {
		info, err := a.m.SpawnBot(p, hero, gamehost.BotOptions{Team: team, Passive: true, Place: &gamehost.BotPlace{At: &at}})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				return b
			}
		}
		t.Fatal("no bot for the spawn")
		return nil
	}
	var all, hogs []*Player
	for i := range 3 {
		hogs = append(hogs, spawn(guidname.HeroRoadhog, gamehost.BotEnemy, [3]float64{23 + 0.75*float64(i), 6.2, -72 + float64(i-1)}))
		all = append(all, hogs[i], spawn(guidname.HeroReaper, gamehost.BotSelf, [3]float64{21, 6.2, -73.5 + float64(i)}))
	}
	for i := 0; i < 600 && !allBodied(all); i++ {
		a.step()
	}
	a.play(p, 0, 1)
	for _, b := range hogs {
		a.m.combat.VitalsOf(b).Now[0] = 50000 // alive through the window
	}
	o := p.mover.Position
	yaw := int(math.Round(math.Atan2(24-o[0], -74-o[2]) * 32768 / math.Pi)) // the throw that reaches the wall 9.5 m away
	a.m.TakeProgress()
	pulled := map[uint32]bool{}
	frame := p.lastCommand.Frame
	for i := 0; i <= 260; i++ {
		if i == 36 {
			face := 90.0
			if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Team: gamehost.WhichAlly, All: true},
				Buttons: 1, Ticks: 200, Keep: true, Yaw: &face}); err != nil {
				t.Fatal(err)
			}
		}
		buttons := 0
		switch {
		case i < 5 || (i >= 29 && i < 34):
			buttons = btnSecondary
		case i >= 40:
			buttons = 1
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Yaw: yaw, Subframe: commands.NoSubframe, Extra: 53}})
		a.run(0.016)
		for _, b := range hogs {
			for _, inst := range b.bodyScript.Comp.Instances() {
				if inst.Graph.Index == 0x0CCE {
					pulled[b.entity] = true
				}
			}
		}
	}
	met := false
	for _, pr := range a.m.TakeProgress() {
		for _, id := range pr.Criteria {
			met = met || id == 0x0D8000000000262A
		}
	}
	if len(pulled) != len(hogs) || !met {
		t.Fatalf("pulled %d of %d Roadhogs, #7252 %v, Halt State met %v: want all pulled and the criterion",
			len(pulled), len(hogs), compVar(p.bodyScript.Comp, 7252), met)
	}
}
