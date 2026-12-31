// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

func TestBioticGraspDamagesEachBasePoolInQuickPlay(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Eichenwalde hybrid")
	}
	a := newBenchCard(t, game, guidname.CardQuickPlay, serverOnly(func(d *Deps) { d.Collision = stageLibrary(t, game) }))
	m := a.join(1, "Moira", 1)
	a.spawn(m)
	a.pick(m, Moira)
	targets := []struct {
		hero uint64
		pool int
		p    *Player
	}{
		{guidname.HeroReaper, world.HealthPool, nil},
		{guidname.HeroReinhardt, world.ArmourPool, nil},
		{guidname.HeroZenyatta, world.ShieldsPool, nil},
	}
	for i, target := range targets {
		p := a.join(uint64(i+2), "Enemy", 0)
		a.spawn(p)
		a.pick(p, target.hero)
		targets[i].p = p
	}
	for i := 0; i < 62*15 && !a.m.modePlay.playing; i++ {
		a.skipIdle(m, 1, stageSetup)
		a.step()
	}
	if !a.m.modePlay.playing || !m.hasBody {
		t.Fatal("Moira did not enter the round")
	}
	m.mover.Relocate([3]float64{14, 1, -72})
	for _, target := range targets {
		p := target.p
		if !p.hasBody {
			t.Fatalf("hero %X did not spawn", target.hero)
		}
		away := p.mover.Position
		p.mover.Relocate([3]float64{14, 1, -64})
		a.run(.3)
		before := a.m.combat.VitalsOf(p).Now[target.pool]
		hold(a, 66, btnSecondary, m, p)
		if after := a.m.combat.VitalsOf(p).Now[target.pool]; after >= before {
			t.Errorf("hero %X pool %d: %.1f before Grasp, %.1f after", target.hero, target.pool, before, after)
		}
		hold(a, 20, 0, m, p)
		p.mover.Relocate(away)
	}
}

// The nameplate graph 0D24 n71..77 asks IsEntityInvisible with the local view as viewer.
func TestFadeHidesMoiraFromEnemiesOnly(t *testing.T) {
	t.Parallel()
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 8}, nil)
	a.m.RemoteMovements(enemy) // The enemy has received Moira's body create.
	box := a.boxes[enemy]
	mark := len(box.entities)
	check := func(fading bool, bits uint64) {
		t.Helper()
		if got := a.m.hiddenBody(m, enemy.body); got != fading || a.m.hiddenBody(m, ally.body) || a.m.hiddenBody(m, m.body) {
			t.Errorf("Fade %v: enemy sees hidden=%v, ally=%v, self=%v", fading, got, a.m.hiddenBody(m, ally.body), a.m.hiddenBody(m, m.body))
		}
		want := wordRecord(t, m, m.teamBit()|m.kindBits()|bits)
		for _, u := range box.entities[mark:] {
			if u.Entity == m.body && u.Op == world.OpUpdate && u.Build != nil && recordEqual(t, u, want) {
				return
			}
		}
		t.Errorf("Fade %v: enemy received no body word with concealment bits %#x", fading, bits)
	}
	everyone(a, m, moiraFade, 0, ally, enemy)
	hold(a, 10, 0, m, ally, enemy)
	check(true, concealBit)
	mark = len(box.entities)
	hold(a, 55, 0, m, ally, enemy)
	check(false, 0)
}
