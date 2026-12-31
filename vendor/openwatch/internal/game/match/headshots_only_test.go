// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/gamehost"
)

func TestCustomReceiveHeadshotsOnlyFiltersBodyHitsForItsTeam(t *testing.T) {
	const rule = 0x254A
	const code = 0x0D8000000000255B
	a := newCustomBench(t, practice([2]int{1, 1}), CustomOf(gamehost.MapSpec{
		Custom:       true,
		HeroSettings: [2]gamehost.TeamSettings{{}, {General: []gamehost.HeroSetting{{ID: rule, Kind: gamehost.SettingBool, Bits: 1}}}},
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
	if got := target.bodyScript.World.Ruleset(rule); got != true {
		t.Fatalf("target rule %#x = %v, want true", rule, got)
	}
	if got := shooter.bodyScript.World.Ruleset(rule); got == true {
		t.Fatalf("the other team unexpectedly receives headshots only")
	}
	state, found := nodes.CodeValueOf(target.bodyScript.Comp, code)
	if !found || state != true {
		t.Errorf("stock body graph's hit filter %#x = %v (present %v), want true", code, state, found)
	}
	shot := func(pitch int) float64 {
		before := benchHealthOf(a, target)
		a.aimed(shooter, btnPrimary, pitch, 1)
		a.play(shooter, 0, 0.25)
		return before - benchHealthOf(a, target)
	}
	if got := shot(1200); got != 0 {
		t.Errorf("rifle body shot dealt %v, want 0", got)
	}
	if got := shot(0); got != 40 {
		t.Errorf("rifle headshot dealt %v, want 40", got)
	}
	before := benchHealthOf(a, target)
	a.aimed(shooter, btnSecondary, 1200, 1)
	a.play(shooter, 0, 0.6)
	if got := before - benchHealthOf(a, target); got != 80 {
		t.Errorf("Helix body impact and splash dealt %v, want splash alone (80)", got)
	}

	here = shooter.mover.Position
	target.mover.Relocate([3]float64{here[0], here[1], here[2] + 1.75})
	a.play(shooter, 0, 0.2)
	before = benchHealthOf(a, target)
	a.aimed(shooter, hk4Melee, 0, 1)
	a.play(shooter, 0, 0.35)
	if got := before - benchHealthOf(a, target); got != 30 {
		t.Errorf("quick melee dealt %v, want 30", got)
	}
}
