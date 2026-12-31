// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: a player's Heavy Assault whose charge ends at the first rise of the floor (0x1408 n168, a cast over the navigation, met
// the floor itself); Reinhardt's charge, which casts none, runs the same ways of the practice range.
func TestAPlayersHeavyAssaultChargesAsFarAsReinhardt(t *testing.T) {
	t.Parallel()
	library, err := installedLibrary(t)
	if err != nil {
		t.Skip(err)
	}
	mode := uint64(guidname.ModePracticeRange)
	library.WorldFor(guidname.MapPracticeRange, "Practice Range", true, &mode)
	for i, way := range []struct {
		at  [3]float64
		yaw int
	}{{[3]float64{50.9, 1.1, 28.35}, 0}, {[3]float64{50.9, 1.1, 28.35}, 32768}, {[3]float64{49.1, 1.1, 20.7}, 40960}} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			run := func(hero uint64) float64 {
				s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", chargeHero, 0})
				p := s.order[0]
				s.drive(1, actor{p, steady(input{})})
				if hero != chargeHero {
					s.a.m.SwitchHero(p, hero)
					s.drive(1.5, actor{p, steady(input{})})
				}
				if p.hero.GUID != hero {
					t.Fatalf("plays %s", p.hero.Name)
				}
				p.mover.Relocate(way.at)
				yaw := wrapYaw(way.yaw)
				s.drive(0.6, actor{p, steady(input{yaw: yaw})})
				from := p.mover.Position
				s.drive(0.1, actor{p, steady(input{yaw: yaw, buttons: btnShift, held: true})})
				s.drive(4.5, actor{p, steady(input{yaw: yaw})})
				return flat(from, p.mover.Position)
			}
			heavy, rein := run(guidname.HeroHeavyAssault), run(chargeHero)
			t.Logf("HEAVY ran %.1f m, Reinhardt %.1f m", heavy, rein)
			if rein < 10 || heavy < rein-1 {
				t.Errorf("the Heavy Assault ran %.1f m where Reinhardt ran %.1f m", heavy, rein)
			}
		})
	}
}
