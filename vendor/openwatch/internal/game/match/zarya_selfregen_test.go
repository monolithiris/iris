// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/world"
)

// Live 2026-11-20 (user): Zarya's shields came back while she kept hurting herself with her grenade. The shield's regeneration
// wait is the hold switch 0x0033 n66, which the server-only entry n4 restarts on the body's "damaged" (message 0x11) unless n9
// refuses the hit (#1764 > 0 and no tag 0x191F in #510). The combat told the body of every hit but its own, so a self hit never
// restarted the wait. She fires at her feet every second for 4 s: her shields must not rise in that time.
func TestZaryasOwnGrenadeRestartsHerShieldRegenerationWait(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 0}
	deps := testDeps(t)
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) }, sceneHero{"Alpha", heroGUID(t, deps, "Zarya"), 0})
	z := s.order[0]
	s.placeFrom(z, z, [3]float64{0, 0, 30})
	s.drive(0.5, actor{z, steady(input{})})
	shields := func() float64 { return s.a.m.combat.Vitals(z.body).Now[world.ShieldsPool] }
	full := shields()
	if full <= 0 {
		t.Fatalf("Zarya has no shields (%v)", full)
	}
	low, hurt := full, false
	for shot := range 4 {
		s.drive(0.016, actor{z, steady(input{buttons: btnSecondary, pitch: 12000})})
		for range 62 {
			s.drive(0.016, actor{z, steady(input{pitch: 12000})})
			now := shields()
			if now < low-1e-6 {
				low, hurt = now, true
			}
			if hurt && now > low+1e-6 {
				t.Fatalf("shot %d: her shields rose from %.1f to %.1f less than a second after her own hit", shot, low, now)
			}
		}
	}
	if !hurt {
		t.Fatalf("her grenade at her feet never took her shields (%.1f of %.1f)", low, full)
	}
}
