// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// A custom game's Damage Dealt and Damage Received hero settings scale a hit. The common body graph 0033 starts a combat
// modifier (n32 dealt, n33 taken: a factor of the player's #9529 / #9533) when the setting has a value (n36..n39,
// IsValueSpecified), and the strike reads it as any other modifier.
func TestACustomGamesDamageSettingsScaleAHit(t *testing.T) {
	const dealtKey, takenKey = 0x2539, 0x253D
	for _, tc := range []struct {
		name         string
		team0, team1 []gamehost.HeroSetting
		want         float64
	}{
		{"none", nil, nil, 20},
		{"dealt 200%", []gamehost.HeroSetting{floatSetting(dealtKey, 2)}, nil, 40},
		{"received 50%", nil, []gamehost.HeroSetting{floatSetting(takenKey, 0.5)}, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := newCustomBench(t, practice([2]int{1, 1}), CustomOf(gamehost.MapSpec{
				Custom:       true,
				HeroSettings: [2]gamehost.TeamSettings{{General: tc.team0}, {General: tc.team1}},
			}))
			a.m.deps.Collision = beamFloor(t)
			shooter, target := a.join(1, "Soldier", 0), a.join(2, "Reaper", 1)
			for _, p := range []*Player{shooter, target} {
				a.spawn(p)
			}
			a.pick(shooter, guidname.HeroSoldier76)
			a.pick(target, guidname.HeroReaper)
			a.run(1)
			outOfSpawnRoom(shooter)
			here := shooter.mover.Position
			target.mover.Relocate([3]float64{here[0], here[1], here[2] + 10})
			a.play(shooter, 0, 0.2)
			before := benchHealthOf(a, target)
			a.aimed(shooter, btnPrimary, 1200, 1)
			a.play(shooter, 0, 0.25)
			if got := before - benchHealthOf(a, target); got != tc.want {
				t.Errorf("rifle body shot dealt %v, want %v", got, tc.want)
			}
		})
	}
}
