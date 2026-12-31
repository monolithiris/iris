// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches (players 2026-12-23, live match DBBC: a player picked Roadhog while dead, later Reinhardt in the spawn room, died, and the
// respawn made Roadhog): a hero picked while dead came through the graph's StateHero, which left the kept pick standing, and it won at
// the next respawn over the hero picked since.
func TestARespawnKeepsTheHeroPickedAfterAPickMadeWhileDead(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{2, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	y := s75NewOn(t, 1, game, 0)
	ana, zenyatta := heroNamed(t, "Ana"), heroNamed(t, "Zenyatta")
	die := func() {
		y.a.m.combat.Kill(y.ally, y.foe)
		y.press(1, nil)
	}
	die()
	y.a.pick(y.ally, ana)
	y.press(y.a.m.respawn+1, nil)
	if y.dead(y.ally) || y.ally.hero.GUID != ana {
		t.Fatalf("the pick made while dead came back as %s (dead %v), want Ana", y.ally.hero.Name, y.dead(y.ally))
	}
	y.a.pick(y.ally, zenyatta)
	y.press(1, nil)
	if y.ally.hero.GUID != zenyatta {
		t.Fatalf("the pick in the spawn room made %s, want Zenyatta", y.ally.hero.Name)
	}
	die()
	y.press(y.a.m.respawn+1, nil)
	if y.dead(y.ally) || y.ally.hero.GUID != zenyatta {
		t.Errorf("he respawned as %s (dead %v), want Zenyatta, his last pick", y.ally.hero.Name, y.dead(y.ally))
	}
}
