// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Live 2026-11-20 (user): Junkrat's passive, Total Mayhem, left no grenades where he died. His 0x022A takes the death (message 0x3E,
// n1 -> n35 -> n36 -> n12) and begins the volleys n10, n11 and n13, whose m_allowShotsWhileDead says they fire while their owner is dead
// . The combat dropped every shot of a dead player before it
// looked at the volley. Killed, he must throw them.
func TestJunkratsGrenadesLeaveWhereHeDies(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 0}
	deps := testDeps(t)
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) }, sceneHero{"Alpha", heroGUID(t, deps, "Junkrat"), 0})
	j := s.order[0]
	s.placeFrom(j, j, [3]float64{0, 0, 30})
	s.drive(0.5, actor{j, steady(input{})})
	before := len(s.a.m.combat.Projectiles().Shots())
	if !s.a.m.combat.Kill(j, nil) {
		t.Fatal("Junkrat did not die")
	}
	most := 0
	for range 30 {
		s.drive(0.016, actor{j, steady(input{})})
		most = max(most, len(s.a.m.combat.Projectiles().Shots())-before)
	}
	if most == 0 {
		t.Fatal("Junkrat died and threw no grenades (Total Mayhem, 0x022A n10/n11/n13)")
	}
	t.Logf("%d grenades in flight at most", most)
}
