// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/data"
	"openwatch/internal/gamehost"
)

// petHealCharge has Mercy (team 0) heal a body that stands for an ally (a pet: D.Va's mech, Echo's Duplicate copy, B.O.B.)
// with a ModifyHealth heal of 50 from a state of her ultimate charge graph 0x0B8B, the hurt pet at half its pools; it answers
// what the pet took and how much her charge grew.
func petHealCharge(t *testing.T, s *scene, mercy *Player, pet uint32, actors ...actor) (given, gained float64) {
	t.Helper()
	m := s.a.m
	if m.combat.LowerTo(pet, 0.5) <= 0 {
		t.Fatalf("the pet %#x took no damage: it is no combat body", pet)
	}
	v := m.combat.VitalsAt(pet)
	if v == nil {
		t.Fatalf("the pet %#x has no pools", pet)
	}
	state := stateOn(mercy.bodyScript.Comp, 0x0B8B, 0)
	if state == nil {
		t.Fatal("no 0x0B8B on Mercy's body")
	}
	before, c0 := v.Total(), ultCharge(mercy.bodyScript)
	m.combat.Modify(state, data.Object{"m_behavior": 0, "m_amount": 50.0}, pet, 1)
	s.drive(0.05, actors...)
	return v.Total() - before, ultCharge(mercy.bodyScript) - c0
}

// chargedBy reports whether a charge gain is the heal (a passive tick of 5 may fall in the window).
func chargedBy(gained, given float64) bool {
	return math.Abs(gained-given) < 1e-3 || math.Abs(gained-given-5) < 1e-3
}

// Catches: a heal into a body a player drives that is not his own (D.Va's mech, Echo's Duplicate copy) giving the healer no
// ultimate charge, where the same heal on a hero's body gives its amount (U-0148: Mercy's beam on a mech, ~0%; on Roadhog
// 3% -> 18%). 0x0B8B n31 (message 0x44: amount #499, tags #659, healed #536) -> n32 adds #499 * #9532 * #13022 to #342e; the
// graph leaves out only the tags 0x292 and 0x25A (n34, n80), a healed entity whose #17625 is set (n85: B.O.B., 0x1537 n145,
// the only writer) and a healer whose ultimate runs (n35, #842e): it has no test of whether the healed is a hero's own body.
// A pet's heal was given in combat.modifyMade, which healed the pools and told the healer nothing.
func TestHealingAnAllysPetChargesTheHealerAsStockDoes(t *testing.T) {
	t.Parallel()
	t.Run("D.Va's mech", func(t *testing.T) {
		t.Parallel()
		s := newSceneTuned(t, [2]int{2, 1}, nil, sceneHero{"Alpha", heroNamed(t, "D.Va"), 0},
			sceneHero{"Mercy", heroNamed(t, "Mercy"), 0}, sceneHero{"Bravo", heroNamed(t, "Soldier: 76"), 1})
		s.acked = map[*Player]int{}
		dva, mercy, foe := s.order[0], s.order[1], s.order[2]
		all := []actor{{dva, steady(input{})}, {mercy, steady(input{})}, {foe, steady(input{})}}
		for i := 0; i < 30 && dva.driven() == nil; i++ {
			s.drive(0.1, all...)
		}
		d := dva.driven()
		if d == nil {
			t.Fatal("D.Va's controls never reached the mech")
		}
		s.drive(0.5, all...)
		given, gained := petHealCharge(t, s, mercy, d.pet.ID, all...)
		if given <= 0 {
			t.Fatalf("the heal gave the mech %.1f", given)
		}
		if !chargedBy(gained, given) {
			t.Errorf("Mercy healed the mech %.1f, her charge grew %.3f: want the healing (+5 for a passive tick)", given, gained)
		}
	})
	t.Run("Echo's Duplicate copy", func(t *testing.T) {
		t.Parallel()
		s := newSceneTuned(t, [2]int{2, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Echo"), 0},
			sceneHero{"Mercy", heroNamed(t, "Mercy"), 0}, sceneHero{"Bravo", heroNamed(t, "Ashe"), 1})
		s.acked = map[*Player]int{}
		echo, mercy, foe := s.order[0], s.order[1], s.order[2]
		s.placeFrom(echo, echo, [3]float64{0, 0, 30})
		s.placeFrom(foe, echo, [3]float64{0, 0, 10})
		if _, err := s.a.m.FillUltimate(echo, 1); err != nil {
			t.Fatal(err)
		}
		rest := []actor{{mercy, steady(input{})}, {foe, steady(input{})}}
		s.drive(0.2, append([]actor{{echo, steady(input{})}}, rest...)...)
		for i := 0; i < 120 && echo.driven() == nil; i++ {
			in := input{}
			if i == 0 {
				in.buttons = btnUltimate
			}
			s.drive(0.016, append([]actor{{echo, steady(in)}}, rest...)...)
		}
		d := echo.driven()
		if d == nil {
			t.Fatal("Duplicate never gave Echo a copy to drive")
		}
		all := append([]actor{{echo, steady(input{})}}, rest...)
		s.drive(0.2, all...)
		given, gained := petHealCharge(t, s, mercy, d.pet.ID, all...)
		if given <= 0 {
			t.Fatalf("the heal gave the copy %.1f", given)
		}
		if !chargedBy(gained, given) {
			t.Errorf("Mercy healed Echo's copy %.1f, her charge grew %.3f: want the healing (+5 for a passive tick)", given, gained)
		}
	})
	t.Run("B.O.B.", func(t *testing.T) {
		t.Parallel()
		s := newSceneTuned(t, [2]int{2, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Ashe"), 0},
			sceneHero{"Mercy", heroNamed(t, "Mercy"), 0}, sceneHero{"Bravo", heroNamed(t, "Soldier: 76"), 1})
		s.acked = map[*Player]int{}
		ashe, mercy, foe := s.order[0], s.order[1], s.order[2]
		s.placeFrom(ashe, ashe, [3]float64{0, 0, 30})
		s.placeFrom(foe, ashe, [3]float64{0, 0, 40})
		if _, err := s.a.m.FillUltimate(ashe, 1); err != nil {
			t.Fatal(err)
		}
		rest := []actor{{mercy, steady(input{})}, {foe, steady(input{})}}
		s.drive(0.2, append([]actor{{ashe, steady(input{})}}, rest...)...)
		s.drive(0.1, append([]actor{{ashe, steady(input{buttons: btnUltimate})}}, rest...)...)
		all := append([]actor{{ashe, steady(input{})}}, rest...)
		s.drive(1, all...)
		bob := bobOf(s)
		if bob == nil {
			t.Fatal("no B.O.B. after Ashe's ultimate")
		}
		given, gained := petHealCharge(t, s, mercy, bob.ID, all...)
		if given <= 0 {
			t.Fatalf("the heal gave B.O.B. %.1f", given)
		}
		if gained > 5+1e-3 {
			t.Errorf("Mercy healed B.O.B. %.1f, her charge grew %.3f: want none (0x0B8B n85 on his #17625)", given, gained)
		}
	})
}

// Catches: Mercy's beam (0x006B n62 puts aura 04A:0019 on its target #468) not healing an ally D.Va's hurt mech or not
// charging her ultimate with it, as it does on a hero's body (U-0148: on Roadhog 3% -> 18% in ~4.8 s).
func TestMercysBeamHealsAnAllysMechAndChargesHer(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{2, 1})) },
		sceneHero{"Alpha", heroNamed(t, "D.Va"), 0}, sceneHero{"Mercy", heroNamed(t, "Mercy"), 0},
		sceneHero{"Bravo", heroNamed(t, "Soldier: 76"), 1})
	s.acked = map[*Player]int{}
	dva, mercy, foe := s.order[0], s.order[1], s.order[2]
	idle := func(in input) []actor {
		return []actor{{dva, steady(input{})}, {mercy, steady(in)}, {foe, steady(input{})}}
	}
	for i := 0; i < 30 && dva.driven() == nil; i++ {
		s.drive(0.1, idle(input{})...)
	}
	d := dva.driven()
	if d == nil {
		t.Fatal("D.Va's controls never reached the mech")
	}
	s.placeFrom(dva, dva, [3]float64{0, 0, 30})
	s.placeFrom(mercy, dva, [3]float64{0, 0, -4})
	s.placeFrom(foe, dva, [3]float64{0, 0, 40})
	s.drive(0.5, idle(input{})...)
	m := s.a.m
	if m.combat.LowerTo(d.pet.ID, 0.4) <= 0 {
		t.Fatal("the mech took no damage")
	}
	v := m.combat.VitalsAt(d.pet.ID)

	before, c0 := v.Total(), ultCharge(mercy.bodyScript)

	s.drive(3, idle(input{buttons: 0x01, held: true})...)
	given, gained := v.Total()-before, ultCharge(mercy.bodyScript)-c0
	t.Logf("mech healed %.1f, Mercy's charge grew %.1f", given, gained)
	if given < 60 {
		t.Fatalf("Mercy's beam healed the mech %.1f in 3 s, want her 60 a second", given)
	}
	if gained < given {
		t.Errorf("Mercy healed the mech %.1f, her charge grew %.1f: want at least the healing", given, gained)
	}
}

// Catches: the same beam on the mech of an ally hero bot D.Va (the autotest's "bot dva passive,ally"), which the bot drives.
func TestMercysBeamHealsAnAllyBotsMechAndChargesHer(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Bots = &bots.Table{} })
	mercy := a.join(1, "Mercy", 0)
	a.spawn(mercy)
	a.pick(mercy, heroNamed(t, "Mercy"))
	for i := 0; i < 30*62 && !mercy.hasBody; i++ {
		a.step()
	}
	if err := a.m.Teleport(mercy, [3]float64{52, 1, 25}); err != nil {
		t.Fatal(err)
	}
	a.play(mercy, 0, 1)
	at := mercy.mover.Position
	at[2] += 2
	info, err := a.m.SpawnBot(mercy, heroNamed(t, "D.Va"), gamehost.BotOptions{Team: gamehost.BotSelf, Passive: true,
		Place: &gamehost.BotPlace{At: &at}})
	if err != nil {
		t.Fatal(err)
	}
	var dva *Player
	for _, b := range a.m.heroBots() {
		if b.entity == info.Entity {
			dva = b
		}
	}
	for i := 0; i < 10*62 && (dva == nil || dva.driven() == nil); i++ {
		a.step()
	}
	if dva == nil || dva.driven() == nil {
		t.Fatal("the bot D.Va never drove her mech")
	}
	a.play(mercy, 0, 0.5)
	d := dva.driven()
	if a.m.combat.LowerTo(d.pet.ID, 0.4) <= 0 {
		t.Fatal("the bot's mech took no damage")
	}
	v := a.m.combat.VitalsAt(d.pet.ID)
	before, c0 := v.Total(), ultCharge(mercy.bodyScript)
	t.Logf("mercy at %v yaw %d, mech at %v", mercy.mover.Position, mercy.mover.Yaw, d.mover.Position)
	yaw := yawToward(mercy.mover.Position, d.mover.Position)
	frame := mercy.lastCommand.Frame
	for range 187 { // the fire held, aimed at the mech
		frame++
		mercy.TakeCommands([]commands.Command{{Frame: frame, Yaw: yaw, Buttons: 0x01, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	given, gained := v.Total()-before, ultCharge(mercy.bodyScript)-c0
	t.Logf("mech healed %.1f, Mercy's charge grew %.1f", given, gained)
	if given < 60 {
		t.Fatalf("Mercy's beam healed the bot's mech %.1f in 3 s, want her 60 a second", given)
	}
	if gained < given {
		t.Errorf("Mercy healed the bot's mech %.1f, her charge grew %.1f: want at least the healing", given, gained)
	}
}
