// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/modescript"
)

func TestControlMapsHostSkirmishWithAuthoredTeamSpawns(t *testing.T) {
	deps := testDeps(t)
	for _, mapGUID := range []uint64{
		guidname.MapBusan, guidname.MapIlios, guidname.MapLijiangTower, guidname.MapNepal, guidname.MapOasis,
	} {
		name, _ := deps.Maps.Name(mapGUID)
		t.Run(name, func(t *testing.T) {
			game, ok := deps.Maps.Find(mapGUID, guidname.ModeSkirmish, "Skirmish", false, []int{6, 6})
			if !ok {
				t.Fatal("the catalog refuses Skirmish")
			}
			control, ok := deps.Maps.Find(mapGUID, guidname.ModeControl, "Control", false, []int{6, 6})
			if !ok || !slices.Equal(game.Spawns, control.Spawns) {
				t.Fatal("Skirmish does not start with the map's first Control spawn rooms")
			}
			var seats [2]int
			for _, spawn := range game.Spawns {
				seats[spawn.Team]++
			}
			if seats != [2]int{6, 6} {
				t.Fatalf("spawn points by team: %v, want six each", seats)
			}

			a := newCustomBench(t, game, Custom{On: true, Owner: 1})
			blue, red := a.join(1, "Blue", 0), a.join(2, "Red", 1)
			for _, player := range []*Player{blue, red} {
				a.ackDelay(player, 2, nil)
				a.spawn(player)
				a.pick(player, strikeHero)
			}
			for end := a.now + 40; a.now < end && !(blue.hasBody && red.hasBody && a.m.controlReleased()); {
				a.run(0.25)
			}
			if a.m.mode == nil || !a.m.controlReleased() {
				t.Fatal("the Skirmish graph did not release control")
			}
			for _, player := range []*Player{blue, red} {
				if !player.hasBody || player.hero.GUID != strikeHero {
					t.Fatalf("%s did not receive the selected hero", player.name)
				}
				tag, ok := a.m.mode.SpawnTag(player.team)
				if !ok || !slices.ContainsFunc(a.m.modePlay.pointList, func(point modescript.Point) bool {
					return slices.Contains(point.Tags, tag) &&
						[3]float64{point.Position.X, point.Position.Y, point.Position.Z} == player.spawn.position
				}) {
					t.Errorf("%s did not spawn at an authored point in the selected section: %v, tag %X", player.name, player.spawn.position, tag)
				}
			}
		})
	}
}
