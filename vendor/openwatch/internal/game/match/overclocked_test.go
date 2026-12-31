// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// overclockedCriterion is Overclocked's statescript criterion (Orisa's Supercharger graph 0x0CF5 n16).
const overclockedCriterion = 0x0D8000000000262B

// Overclocked (criterion 0x262B) counts the damage a single Supercharger adds to the team. Orisa's ultimate throws the device
// (0x0CF5 volley n29, entity 0x174E) whose graph 0x0D00 puts aura 0x04A..27E (graph 0x0D01) on the allies it tracks (n7, n17,
// n8). The aura's damage dealt modifier n7 adds 0.5 and credits PrimaryPossessed(PetMaster(GetOwner)): with GetOwner as the
// aura's owner, the device that applied it, that is Orisa, so the server tells her guidname.MessageDamageAmplified per boosted
// hit; her 0x0CF5 n43 takes its amount (0x74D) into #20345, n15 sums it into #7252 and n14 meets the criterion at 900 (n16).
// An ally Soldier: 76 beside the device fires at three Roadhogs for 15 s. Catches: the credit read on the boosted ally (its
// body has no pet master), which named nobody: the boost added its 50% and #7252 stayed 0 (live, round 20).
func TestASuperchargedAllysDamageCountsForOverclocked(t *testing.T) {
	t.Parallel()
	game := practice([2]int{2, 0})
	lib := floorLibrary(t, game) // the device lands on it (without a floor it falls out of every ally's reach)
	a := newBenchWith(t, game, serverOnly(func(d *Deps) { d.Collision = lib }))
	a.m.bots = nil
	orisa, ally := a.join(1, "Alpha", 0), a.join(2, "Bravo", 0)
	a.spawn(orisa)
	a.spawn(ally)
	a.pick(orisa, heroNamed(t, "Orisa"))
	a.pick(ally, heroNamed(t, "Soldier: 76"))
	for i := 0; i < 30*62 && !(orisa.hasBody && ally.hasBody); i++ {
		a.step()
	}
	for p, at := range map[*Player][3]float64{orisa: {52, 1, 29}, ally: {53.5, 1, 29}} { // the open floor out of the spawn room
		if err := a.m.Teleport(p, at); err != nil {
			t.Fatal(err)
		}
	}
	a.play(orisa, 0, 1)
	var roadhogs []*Player
	for i := range 3 { // 6 m ahead of them on -z
		info, err := a.m.SpawnBot(orisa, guidname.HeroRoadhog, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true,
			Place: &gamehost.BotPlace{At: &[3]float64{52.5 + float64(i)*0.5, 1, 23}}})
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
	for _, b := range roadhogs {
		a.m.combat.VitalsOf(b).Now[0] = 50000 // none dies while the device stands
	}
	if _, err := a.m.FillUltimate(orisa, 1); err != nil {
		t.Fatal(err)
	}
	a.m.TakeProgress()
	fo, fa := orisa.lastCommand.Frame, uint32(400000)
	if ally.lastCommand != nil {
		fa = ally.lastCommand.Frame
	}
	boosted := false
	for i := 0; i < 15*62; i++ {
		ob, ab := 0, 0
		if i < 3 {
			ob = btnUltimate
		}
		if i > 60 { // the device stands by then
			ab = btnPrimary
		}
		fo++
		fa++
		orisa.TakeCommands([]commands.Command{{Frame: fo, Buttons: ob, Yaw: -32768, Subframe: commands.NoSubframe}})
		ally.TakeCommands([]commands.Command{{Frame: fa, Buttons: ab, Yaw: -32768, Subframe: commands.NoSubframe}})
		a.run(0.016)
		boosted = boosted || instanceOf(ally, 0x0D01) != nil
	}
	if !boosted {
		t.Fatal("the ally beside the Supercharger never ran its aura 0x0D01")
	}
	var counted any
	if inst := instanceOf(orisa, 0x0CF5); inst != nil {
		if v := inst.FindVar(expr.InstanceScope, 7252, false); v != nil {
			counted = v.Value()
		}
	}
	t.Logf("Overclocked's #7252 after 14 s of boosted fire: %v", counted)
	if n := expr.ToInt(counted, 0); n < 900 {
		t.Fatalf("Overclocked's sum #7252 is %v after 14 s of an ally's boosted fire: want 900 or more (0x0D01 n7's credit -> 0xD9A -> 0x0CF5 n43 -> n15)", counted)
	}
	met := false
	for _, pr := range a.m.TakeProgress() {
		met = met || slices.Contains(pr.Criteria, overclockedCriterion)
	}
	if !met {
		t.Fatalf("criterion 262B not reported with #7252 at %v", counted)
	}
}
