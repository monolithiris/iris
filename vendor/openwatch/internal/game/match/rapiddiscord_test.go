// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
)

const (
	auraDiscord      = 0x04A0000000000045 // Orb of Discord on the target (0x176 n6), application graph 0x178
	auraDiscordDeath = 0x04A0000000000270 // a Discorded enemy's death, on Zenyatta (graph 0xBE1, 8 s a death)
	rapidDiscord     = 0x0D80000000001C4D // 0xBE1 n1, behind n0 (#223 >= 4)
)

// Rapid Discord is four Discorded enemies dead within 8 s: 0x178 n9 (the 0x0F of aura 0x45) -> n0 the target's #478 (dead)
// -> n6 StateModifyHealth puts aura 0x270 on #27, the aura's owner (OwnerVar, the sender: Zenyatta); 0xBE1 counts its
// applications in force (#223, 8 s life each) and asks the criterion at 4. The kill need not be Zenyatta's. A guard test
// (it passed when written, 2026-11-21): the 0xBE1 gate had a unit test (TestAnAurasApplicationsInForceReachItsGraph), the
// 0x178 death switch and the owner link had none. Catches: 0x45's owner not the sender, #478 not set before 0x178 looks
// (or m_auraEndsOnDeath ending 0x45 before its death switch runs), 0x270 not reaching Zenyatta's body, its criterion dropped.
func TestFourDiscordedDeathsInEightSecondsMeetRapidDiscord(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil)) // card 7
	a.m.bots = nil
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroZenyatta)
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
	a.m.TakeProgress()
	discords := func() int {
		n := 0
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Aura == auraDiscordDeath && !inst.Stopped {
				for _, v := range inst.Vars() {
					if v.ID == runtime.ApplicationsVar {
						n = int(expr.Float(v.Base()))
					}
				}
			}
		}
		return n
	}
	for i, b := range targets {
		if b.bodyScript.Comp.ApplyAura(runtime.Aura{Record: auraDiscord, Sender: p.body, Instigator: p.body}) == nil {
			t.Fatalf("aura 0x45 refused on bot %d", i)
		}
		a.play(p, 0, 0.3)
		if !a.m.combat.Kill(b, p) {
			t.Fatalf("bot %d did not die", i)
		}
		a.play(p, 0, 0.5)
		if got := discords(); got != i+1 {
			t.Fatalf("after %d Discorded deaths Zenyatta's aura 0x270 counts %d applications", i+1, got)
		}
		if i < 3 && len(a.m.TakeProgress()) != 0 {
			t.Fatalf("Rapid Discord reported after %d deaths", i+1)
		}
	}
	got := a.m.TakeProgress()
	if !slices.ContainsFunc(got, func(g gamehost.Progress) bool { return slices.Contains(g.Criteria, rapidDiscord) }) {
		t.Fatalf("reported %+v, want Rapid Discord (%X)", got, uint64(rapidDiscord))
	}
}
