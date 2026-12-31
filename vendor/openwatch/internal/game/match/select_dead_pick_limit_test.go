// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches (user 2026-12-07, live match B164: one player picked Wrecking Ball while dead, a teammate picked him 0.6 s later and
// both played him): the team's hero limit (0C90 n112 -> #10476, n6's block list) counts a dead teammate's pick, which 0C90 n21
// broadcasts as GetEntityHero of his controller while his pawn is dead. And a dead player's pick of a hero a living teammate
// plays is refused.
func TestTheHeroLimitCountsAPickMadeWhileDead(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{2, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	t.Run("ALivingTeammateTakesTheDeadPick", func(t *testing.T) {
		t.Parallel()
		y := s75NewOn(t, 1, game, 0)
		ana := heroNamed(t, "Ana")
		y.a.m.combat.Kill(y.ally, y.foe)
		y.press(1, nil)
		y.a.pick(y.ally, ana)
		y.press(0.3, nil)
		if !y.ally.picked.IsSet() || y.ally.picked.Get() != ana {
			t.Fatalf("the dead teammate's pick of Ana was not stored")
		}
		y.a.pick(y.me, ana)
		y.press(y.a.m.respawn+3, nil)
		if y.dead(y.ally) || y.ally.hero.GUID != ana {
			t.Fatalf("the teammate came back as %s (dead %v), want Ana", y.ally.hero.Name, y.dead(y.ally))
		}
		if y.me.hero.GUID == ana {
			t.Errorf("both teammates play Ana: the living one took the hero a dead teammate picked")
		}
	})
	t.Run("TheDeadTakeALivingTeammatesHero", func(t *testing.T) {
		t.Parallel()
		y := s75NewOn(t, 1, game, 0)
		held := y.me.hero.GUID
		y.a.m.combat.Kill(y.ally, y.foe)
		y.press(1, nil)
		y.a.pick(y.ally, held)
		y.press(y.a.m.respawn+3, nil)
		if y.ally.hero.GUID == held {
			t.Errorf("both teammates play %s: a dead player's pick of a living teammate's hero was taken", y.me.hero.Name)
		}
	})
}
