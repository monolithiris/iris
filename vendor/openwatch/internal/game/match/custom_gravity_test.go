// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

func TestLowGravityPresetChangesThePlayersMover(t *testing.T) {
	const (
		preset            = 0x0FD000000000006C
		playerGravity     = 0x2564
		projectileGravity = 0x2565
	)
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "Low Gravity", false, []int{1, 1})
	if !ok {
		t.Fatal("King's Row Hybrid is missing")
	}
	game.PremadeRuleset = preset
	custom := Custom{On: true, Owner: 1}
	custom.HeroSettings[1].General = []gamehost.HeroSetting{
		floatSetting(playerGravity, 0.5), floatSetting(projectileGravity, 0),
	}
	a := newCustomBench(t, game, custom)
	a.m.deps.Settings.NoViewerFrames = true
	players := []*Player{a.join(1, "First", 0), a.join(2, "Second", 1)}
	for _, p := range players {
		a.spawn(p)
	}
	a.run(1)
	for _, p := range players {
		a.pick(p, guidname.HeroSoldier76)
	}
	for i := 0; i < 32*62 && (!players[0].hasBody || !players[1].hasBody); i++ {
		a.step()
	}
	a.run(0.5)
	for team, p := range players {
		if !p.hasBody || p.bodyScript == nil {
			t.Fatalf("team %d has no spawned body", team)
		}
		wantGravity := 1.75 * [2]float64{0.25, 0.5}[team]
		if got := p.mover.GravityScale(); got != wantGravity {
			t.Errorf("team %d mover gravity %v, want %v", team, got, wantGravity)
		}
		wantProjectile := [2]float64{0.25, 0}[team]
		if got := p.bodyScript.Comp.EntityVar(projectileGravity, true).Value(); got != wantProjectile {
			t.Errorf("team %d projectile gravity variable %v, want %v", team, got, wantProjectile)
		}
	}
}
