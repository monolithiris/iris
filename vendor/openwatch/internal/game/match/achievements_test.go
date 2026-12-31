// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/gamehost"
)

const reaperUltCriterion = 0x0D80000000001B63 // the statescript criterion of Reaper's Death Blossom achievement (0x44 n44 names it)

// In a queue match a graph's ask that names an achievement's criterion for a player's body is reported at once, each once;
// one that names no achievement's is not, and neither is a bot's. A match with no queue card (the Practice Range, an
// operator's map) and a custom game report nothing.
func TestAQueueMatchReportsTheAchievementsCriteria(t *testing.T) {
	a := newBenchWith(t, practice([2]int{1, 1}), serverOnly(nil)) // card 7
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.run(1)
	a.m.TakeProgress()

	a.m.speak(nodes.Speech{Speaker: p.entity, Criterion: reaperUltCriterion})
	a.m.speak(nodes.Speech{Speaker: p.entity, Criterion: 0x0D80000000000001})
	got := a.m.TakeProgress()
	if len(got) != 1 || got[0].Account != 1 || got[0].Match != a.m.ID() || len(got[0].Criteria) != 1 || got[0].Criteria[0] != reaperUltCriterion ||
		got[0].Card != 7 || got[0].Ranked || got[0].VersusAI {
		t.Fatalf("reported %+v", got) // with the match's card: the lobby counts the Quick or Competitive Play ones by it
	}
	if again := a.m.TakeProgress(); len(again) != 0 {
		t.Fatalf("taken twice: %+v", again)
	}
	// a graph that asks the same criterion again (the payload's 0x1225 n92 every second past 60 s) is told once a match
	a.m.speak(nodes.Speech{Speaker: p.entity, Criterion: reaperUltCriterion})
	if again := a.m.TakeProgress(); len(again) != 0 {
		t.Fatalf("the same criterion reported again in the match: %+v", again)
	}

	for _, card := range []uint64{0, 7} {
		b := newBenchCard(t, practice([2]int{1, 1}), card, serverOnly(nil))
		if card != 0 {
			b.m.custom.On = true
		}
		q := b.join(2, "Beta", 0)
		b.spawn(q)
		b.run(1)
		b.m.speak(nodes.Speech{Speaker: q.entity, Criterion: reaperUltCriterion})
		if got := b.m.TakeProgress(); len(got) != 0 {
			t.Fatalf("card %d, custom %v: reported %+v", card, b.m.custom.On, got)
		}
	}
}

// Reaper's Death Blossom achievement from a real Death Blossom: four hero bots killed within one Death Blossom reach Reaper's
// graph as the engine's "Eliminated" (0x44 n23 counts them while the ultimate's stack is up, n43 at 4) and its Criteria
// action n44 asks for the achievement's criterion, which the match reports.
func TestDeathBlossomsFourKillsMeetItsAchievement(t *testing.T) {
	a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil)) // card 7
	a.m.bots = nil
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroReaper)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if err := a.m.Teleport(p, [3]float64{52, 1, 25}); err != nil { // the open floor out of the spawn room (botPressBench)
		t.Fatal(err)
	}
	a.play(p, 0, 1)
	var targets []*Player
	for i := range 4 {
		info, err := a.m.SpawnBot(p, guidname.HeroTracer, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true,
			Place: &gamehost.BotPlace{At: &[3]float64{50.5 + float64(i), 1, 23}}})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				targets = append(targets, b)
			}
		}
	}
	for i := 0; i < 10*62 && !allBodied(targets); i++ {
		a.step()
	}
	if len(targets) != 4 || !allBodied(targets) {
		t.Fatalf("%d bots with bodies", len(targets))
	}
	a.play(p, 0, 1)
	if _, err := a.m.FillUltimate(p, 1); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 0.2)
	for _, b := range targets {
		a.m.combat.VitalsOf(b).Now[0] = 10 // one tick of the blossom each
	}
	a.m.combat.VitalsOf(p).Now[0] = 100000
	a.m.TakeProgress()
	a.play(p, btnUltimate, 0.1)
	a.play(p, 0, 1)
	if kills := p.stats.Value(guidname.StatFinalBlows); kills != 4 {
		t.Fatalf("%v final blows, want 4", kills)
	}
	got := a.m.TakeProgress()
	if len(got) != 1 || len(got[0].Criteria) != 1 || got[0].Criteria[0] != reaperUltCriterion {
		t.Fatalf("reported %+v", got)
	}
}

func allBodied(ps []*Player) bool {
	for _, p := range ps {
		if !p.hasBody {
			return false
		}
	}
	return len(ps) > 0
}

// The live run of 2026-11-16 (Quick Play card 0xED, Eichenwalde): Reaper picked by the admin pick, four passive enemy Zenyatta bots
// put in front of him by the admin bot command, his ultimate filled and a Death Blossom that kills all four. In the attackers'
// setup it reports nothing, as live: Reaper's 0x44 counts the kills toward the criterion (n46 -> n45 -> n41) only while his entity
// variable 7059 is on, which 0xBA4 stacks (n11) only under the mode's playing message 0x694 (n13 -> n27, until 0x713), and Hybrid
// holds that message only from its playing stage on. The same blossom once the match plays reports the criterion.
func TestDeathBlossomInTheSetupMeetsNothingAndOnceTheMatchPlaysItDoes(t *testing.T) {
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	a := newBenchCard(t, game, 0xED, serverOnly(nil))
	p := a.join(1, "Tester", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	a.run(15)
	a.m.SwitchHero(p, guidname.HeroReaper) // the admin pick
	for i := 0; i < 20*62 && (p.hero.GUID != guidname.HeroReaper || !p.hasBody); i++ {
		a.step()
	}
	if p.hero.GUID != guidname.HeroReaper || !p.hasBody {
		t.Fatal("no Reaper body after the admin pick")
	}
	a.run(2)
	// out of the spawn room, where the bots have room in front of him
	if err := a.m.Teleport(p, [3]float64{p.mover.Position[0], p.mover.Position[1], p.mover.Position[2] + 12}); err != nil {
		t.Fatal(err)
	}
	a.run(1)
	blossom := func() []gamehost.Progress {
		t.Helper()
		var bots []*Player
		for i := range 4 {
			info, err := a.m.SpawnBot(p, guidname.HeroZenyatta, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true,
				Place: &gamehost.BotPlace{Ahead: 2.5, Right: float64(i) - 1.5}}) // the admin bot command's spawn
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range a.m.heroBots() {
				if b.entity == info.Entity {
					bots = append(bots, b)
				}
			}
		}
		for i := 0; i < 10*62 && !allBodied(bots); i++ {
			a.step()
		}
		a.run(1)
		if _, err := a.m.FillUltimate(p, 1); err != nil {
			t.Fatal(err)
		}
		a.play(p, 0, 0.5)
		a.m.TakeProgress()
		before := p.stats.Value(guidname.StatFinalBlows)
		a.play(p, btnUltimate, 0.1)
		a.play(p, 0, 3)
		if kills := p.stats.Value(guidname.StatFinalBlows) - before; kills != 4 {
			t.Fatalf("the blossom made %v final blows, want 4", kills)
		}
		a.m.RemoveBots(p)
		return a.m.TakeProgress()
	}
	if a.m.modePlay.playing {
		t.Fatal("the match plays already: no setup to try")
	}
	if got := blossom(); len(got) != 0 {
		t.Fatalf("in the setup the blossom reported %+v", got)
	}
	for i := 0; i < 120*62 && !a.m.modePlay.playing; i++ {
		a.step()
	}
	if !a.m.modePlay.playing {
		t.Fatal("the match never plays")
	}
	a.run(2)
	if got := blossom(); len(got) != 1 || got[0].Criteria[0] != reaperUltCriterion {
		t.Fatalf("once the match plays the blossom reported %+v", got)
	}
}

const stormEarthFireCriterion = 0x0D80000000001C3F // Reinhardt's Storm, Earth and Fire (0xBE n71 names it)

// Catches: Reinhardt's Earthshatter, Fire Strike and Charge on one knocked-down enemy meeting nothing. The criterion (0xBE n71)
// needs the victim's #1643, raised by its knock-down 0x224E (n155 -> n154) only when the launch's tags #1017 (0xBE n116's
// override, the list [0x654]) hold 0x654; an override map that gave a list's first item made #510 a single tag, "contains" was
// false and #1643 never rose. The enemy stands 6.5 m ahead: the wave's victim (#375, held in #7581 by n86), not the point-blank
// one (#468, which the wave's filter leaves out). Fire Strike lands first; Charge's pin (0x83 n12) then ends the knock-down,
// and its impact counts the same tick. Charge must start once Fire Strike's recovery is over and reach him inside the 2.6 s window
// (#215 + 0.1), so a few start ticks are tried.
func TestEarthshatterFireStrikeAndChargeMeetStormEarthAndFire(t *testing.T) {
	hero := heroNamed(t, "Reinhardt")
	for _, charge := range []int{124, 126, 128, 130, 132} {
		sizes := [2]int{1, 1}
		s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
			sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1})
		a, foe := s.order[0], s.order[1]
		s.acked = map[*Player]int{}
		if _, err := s.a.m.FillUltimate(a, 1); err != nil {
			t.Fatal(err)
		}
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(foe, a, [3]float64{-6.5, 0, 0}) // he faces -x (yaw -16384)
		idle := actor{foe, steady(input{})}
		s.drive(0.5, actor{a, steady(input{yaw: -16384})}, idle)
		s.a.m.TakeProgress()
		for i := range 260 {
			b := 0
			switch {
			case i < 3:
				b = btnUltimate
			case i >= 56 && i < 59:
				b = btnAbility2 // Fire Strike
			case i >= charge && i < charge+3:
				b = btnShift // Charge
			}
			s.drive(0.016, actor{a, steady(input{held: true, buttons: b, yaw: -16384})}, idle)
		}
		for _, p := range s.a.m.TakeProgress() {
			for _, c := range p.Criteria {
				if c == stormEarthFireCriterion {
					t.Logf("met with Charge at tick %d", charge)
					return
				}
			}
		}
	}
	t.Fatal("Earthshatter, Fire Strike and Charge on one knocked-down enemy met no Storm, Earth and Fire")
}
