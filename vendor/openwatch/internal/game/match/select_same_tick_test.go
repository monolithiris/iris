// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches (live match E073 on Lijiang Tower, 2026-12-31: two teammates picked Ana in one tick and both played her for five minutes):
// the team's hero limit reaches a teammate's list only when the scripts step (0C90 n21 -> n168 -> n112 -> n6), so a second pick of
// the hero that comes before that was tested against the old list.
func TestTwoTeammatesWhoPickAHeroTogetherDoNotBothGetIt(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{2, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	type late struct {
		apart, first, second int  // the ticks between the picks, and those each player's commands stay away after the first
		paused               bool // a pause that ends with the second pick
	}
	cases := map[bool][]late{true: {{apart: 0}, {apart: 1}, {apart: 2}, {apart: 3}},
		false: {{apart: 0}, {apart: 1}, {apart: 2}, {apart: 3}, {apart: 0, first: 4, second: 4}, {apart: 1, first: 4, second: 4}, {apart: 5, first: 8, second: 8}, {apart: 0, first: 8}, {apart: 5, first: 8}, {apart: 0, second: 8}, {apart: 5, second: 8}, {paused: true}}}
	for dead, list := range cases {
		for _, c := range list {
			t.Run(fmt.Sprintf("dead %v, %d ticks apart, commands %d and %d ticks late, paused %v", dead, c.apart, c.first, c.second, c.paused), func(t *testing.T) {
				t.Parallel()
				y := s75NewOn(t, 1, game, 0)
				ana := heroNamed(t, "Ana")
				for _, p := range []*Player{y.me, y.ally} {
					y.a.m.combat.Kill(p, y.foe) // the respawn puts him in the spawn room, where alone a living player picks
				}
				y.press(y.a.m.respawn+1, nil)
				if y.dead(y.me) || y.dead(y.ally) {
					t.Fatal("no respawn")
				}
				if dead {
					y.a.m.combat.Kill(y.ally, y.foe)
					y.press(1, nil)
				}
				y.a.pick(y.ally, ana)
				if c.paused {
					y.a.m.beginPause()
					for range 80 {
						y.a.step()
					}
					y.a.m.pause.resumeAt.Set(0)
				}
				for tick := range max(c.apart, c.first, c.second) + 1 {
					if tick == c.apart {
						y.a.pick(y.me, ana)
					}
					y.a.recorded = map[*Player]bool{y.ally: tick < c.first, y.me: tick < c.second} // the bench sends no commands of these
					y.a.step()
				}
				y.press(1, nil)
				if dead {
					y.press(y.a.m.respawn+3, nil)
				}
				if y.ally.hero.GUID != ana {
					t.Errorf("the first to pick Ana plays %s", y.ally.hero.Name)
				}
				if y.me.hero.GUID == ana {
					t.Error("both teammates play Ana")
				}
				zenyatta := heroNamed(t, "Zenyatta")
				y.a.pick(y.me, zenyatta)
				y.press(1, nil)
				if y.me.hero.GUID != zenyatta {
					t.Errorf("the refused teammate then picked Zenyatta and plays %s", y.me.hero.Name)
				}
			})
		}
	}
}
