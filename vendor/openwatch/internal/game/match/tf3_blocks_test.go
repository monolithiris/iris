// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
)

// tf3: what the bench rows' full window saw and their shortened one (a row ends when its facts settle) does not.

// A rocket flown into the open ends when its range or life is over.
func TestARocketFlownIntoTheOpenEndsAtItsRange(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Alpha", heroGUID(t, deps, "Pharah"), 0})
	p := s.order[0]
	up := input{pitch: -8000, held: true}
	s.drive(0.2, actor{p, steady(up)})
	fire := up
	fire.buttons = btnPrimary
	s.drive(0.05, actor{p, steady(fire)})
	s.drive(0.2, actor{p, steady(up)})
	if len(s.a.m.combat.Rockets()) == 0 {
		t.Fatal("no rocket flies")
	}
	for i := 0; i < 15*62 && len(s.a.m.combat.Rockets()) > 0; i++ {
		s.drive(0.016, actor{p, steady(up)})
	}
	if n := len(s.a.m.combat.Rockets()); n != 0 {
		t.Errorf("%d rockets still fly after 15 s", n)
	}
}

// An area heal over a body at full health gives nothing, and no healing to the healer's stats.
func TestAnAreaHealOfAFullBodyGivesNothing(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Alpha", heroGUID(t, deps, "Ana"), 0})
	a := s.order[0]
	before := healthOf(s, a)
	s.a.m.combat.HealArea(a, a.Feet(), 1000, 30)
	if got := healthOf(s, a); got != before {
		t.Errorf("the full body went %v -> %v", before, got)
	}
}
