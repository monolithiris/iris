// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Guards (live 2026-11-21 round 18b, "Nano Boost lands on Ana herself"): the ultimate's 0x0B9E n51 sets #15068 to
// !(STUConfigVarGetGameModeTeamSize() <= 1) ? (team == 4 && mode not 0x18, 0x5A) : (mode not 0x18, 0x5A), and n49 on #15068 skips
// the ally search n14 for n50, which puts owner() in #375: on a team of one place Ana boosts herself. The live test match was
// started with one player a team (admin start ... auto 1), so the boost went to her and never to the ally Reaper. With six places
// the search finds the ally in her crosshair and she stays unboosted.
func TestNanoBoostGoesToAnaOnATeamOfOneAndToTheAllyOnATeamOfSix(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var ana uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == "Ana" && !h.NPC {
			ana = h.GUID
		}
	}
	if ana == 0 {
		t.Skip("no Ana in the data")
	}
	for _, size := range []int{1, 6} {
		game, ok := deps.Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{size, size})
		if !ok {
			t.Skipf("no Eichenwalde hybrid %dv%d", size, size)
		}
		a := newBenchCard(t, game, 0xED, serverOnly(nil))
		p := a.join(1, "Tester", 0)
		a.spawn(p)
		a.pick(p, ana)
		for i := 0; i < 30*62 && !p.hasBody; i++ {
			a.step()
		}
		a.run(2)
		// out of the spawn room
		if err := a.m.Teleport(p, [3]float64{p.mover.Position[0], p.mover.Position[1], p.mover.Position[2] + 12}); err != nil {
			t.Fatal(err)
		}
		a.run(1)
		info, err := a.m.SpawnBot(p, guidname.HeroReaper, gamehost.BotOptions{Team: gamehost.BotSelf, Passive: true,
			Place: &gamehost.BotPlace{Ahead: 3}})
		if err != nil {
			t.Fatal(err)
		}
		var ally *Player
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				ally = b
			}
		}
		for i := 0; i < 10*62 && (ally == nil || !ally.hasBody); i++ {
			a.step()
		}
		a.run(1)
		if _, err := a.m.FillUltimate(p, 1); err != nil {
			t.Fatal(err)
		}
		a.play(p, 0, 0.5)
		a.play(p, btnUltimate, 0.2)
		a.play(p, btnPrimary, 0.5)
		a.play(p, 0, 0.5)
		self, other := runsGraph(p, 0xB9F), runsGraph(ally, 0xB9F)
		if size == 1 && (!self || other) {
			t.Errorf("1v1: Ana boosted %v, the ally %v; want Ana alone (#15068)", self, other)
		}
		if size == 6 && (self || !other) {
			t.Errorf("6v6: Ana boosted %v, the ally in her crosshair %v; want the ally alone", self, other)
		}
	}
}
