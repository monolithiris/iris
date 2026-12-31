// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// trooperShotMost is the most a Trooper's rifle shot takes (0x102E's damage at the bench's difficulty is 8 or under).
const trooperShotMost = 8.0

// Catches (the whole Retribution mission at Legendary, lost after director 2195's "End - Phase2 - Brute - Legendary" began): a
// made unit's weapon volley put its shots on its statescript's shot list only as it ended (nodes.WeaponVolley.OnEnd), because the
// made entities' frames run the component (entities.Set.Step, RunFrame) and not the body script's frame, which reports the active
// volleys' shots at the end of each frame (driver.BodyScript). So a Trooper's rifle (0x102E n55: 20 shots a second, a burst of
// some 17) hit for its whole burst in one tick, and the Legendary Heavy Assault's (0x114F n43: two projectiles a shot) put 31 hits
// on two players in one tick, more than either's health. Now a shot leaves in the frame its time falls in. Storm Rising, one
// player as the bench's hero, a Trooper made 12 m off that fires at him. ASSISTED: the player's health is filled before every
// tick, so that each tick's loss is that tick's hits.
func TestAMadeUnitsVolleyShootsEachShotInItsOwnFrame(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	p := players[0]
	a.stormToPlay(players)
	at := p.feet()
	unit := a.stormMake(guidname.HeroTrooper, [3]float64{at[0] + 12, at[1], at[2]}, at)
	if unit == nil {
		t.Fatal("no Trooper")
	}
	worst, total, ticks := 0.0, 0.0, 0
	for end := a.now + 8; a.now < end; {
		v := a.m.combat.VitalsOf(p)
		if v == nil {
			t.Fatal("the player has no health")
		}
		v.Now = v.Most
		before := v.Total()
		a.step()
		if lost := before - v.Total(); lost > 0 {
			worst, total, ticks = max(worst, lost), total+lost, ticks+1
		}
	}
	t.Logf("the Trooper took %.0f health over %d ticks, at most %.0f in one", total, ticks, worst)
	if total == 0 {
		t.Fatal("the Trooper hurt the player in no tick of 8 s")
	}
	// at 20 shots a second a 16 ms tick holds one shot's time, two when one falls on its edge; a rifle shot takes at most 8
	if worst > 2*trooperShotMost || ticks < 5 {
		t.Errorf("the Trooper took %.0f health in one tick, %.0f over %d ticks that hurt: its burst came at once", worst, total, ticks)
	}
}
