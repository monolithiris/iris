// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// hogWild is Hog Wild's criterion (graph 0x1EF n32): two environmental kills of enemies knocked by Whole Hog.
const hogWild = 0x0D80000000001C42

// wholeHogTag is the ModifyHealth tag of Whole Hog's volley (0x1C6 n33 m_projectileImpact.m_modifyHealth.m_modifyHealthTags[3])
// that 0x1EF n33 looks for in the fall's blow tags (0x355).
const wholeHogTag = 0x0D80000000000A20

// Whole Hog's pellets knock by a direct impact (combat.knockDirect), and that knock is Roadhog's push with the volley's tags,
// as a blast's knock is: two enemies it knocks and the world then kills (a kill volume, the Ilios well) are his environmental
// kills carrying 0xA20 and 0x142, and 0x1EF n5 -> n6 -> n43 -> n33 -> n37 -> n38 meets Hog Wild at the second. Seen live
// 2026-11-21 (round 10): the direct-impact knock recorded no push, so the fall was "Zenyatta killed Zenyatta" and Hog Wild never
// came. Catches: knockDirect not recording the push, or recording it without the dealt package's tags.
func TestWholeHogsKnockIntoAKillVolumeMeetsHogWild(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil)) // card 7
	a.m.bots = nil
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroRoadhog)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if err := a.m.Teleport(p, [3]float64{52, 1, 25}); err != nil { // the open floor out of the spawn room (botPressBench)
		t.Fatal(err)
	}
	a.play(p, 0, 1)
	var targets []*Player
	for _, x := range []float64{51.6, 52.4} {
		info, err := a.m.SpawnBot(p, guidname.HeroZenyatta, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true,
			Place: &gamehost.BotPlace{At: &[3]float64{x, 1, 22.5}}}) // as Death Blossom's, 2.5 m behind him (he turns to them)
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
	if len(targets) != 2 || !allBodied(targets) {
		t.Fatalf("%d bots with bodies", len(targets))
	}
	a.play(p, 0, 1)
	for _, b := range targets {
		a.m.combat.VitalsOf(b).Now[0] = 100000 // the pellets' damage must not kill them: the world does
	}
	if _, err := a.m.FillUltimate(p, 1); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 0.2)
	a.m.TakeProgress()
	var tags [][]uint64
	a.onTick = func() {
		for _, b := range targets {
			if a.m.combat.IsDead(b) || a.pusherOf(b) != combat.Combatant(p) {
				continue
			}
			push, _, _ := a.m.combat.PushOf(b.body)
			tags = append(tags, push.Tags)
			a.m.killByWorld(b) // the kill volume's kill (stepKillVolumes), at the knock
		}
	}
	const behind = 32768 // yaw: half a turn, along -z
	a.press(p, btnUltimate, 1, 6, behind, 0)
	a.press(p, 0, 0, 190, behind, 0)
	a.onTick = nil
	if len(tags) != 2 {
		t.Fatalf("%d of the 2 bots were pushed by Whole Hog and killed by the world", len(tags))
	}
	for _, got := range tags {
		if !slices.Contains(got, wholeHogTag) {
			t.Errorf("Whole Hog's push carries the tags %X, want its 0xA20 among them", got)
		}
	}
	if kills := p.stats.Value(guidname.StatFinalBlows); kills != 2 {
		t.Errorf("Roadhog has %v final blows, want the two falls", kills)
	}
	got := a.m.TakeProgress()
	met := slices.ContainsFunc(got, func(g gamehost.Progress) bool { return slices.Contains(g.Criteria, hogWild) })
	if !met {
		t.Fatalf("reported %+v, want Hog Wild (%X)", got, uint64(hogWild))
	}
}
