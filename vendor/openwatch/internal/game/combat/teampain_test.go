// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/world"
)

// Catches: team pain as the plain sum of all a body ever did to made bodies, with no cap, decay or kill bonus. The install's
// settings 0x0CA0000000000128 give a cap of 2400, a decay of 20 a second, 100 for a kill held 90 s (DATA); how they combine is
// INFERRED (teampain.go). A body that hurts made bodies for 1000 is held at 800 ten seconds later; 2000 more is capped at 2400,
// and a kill then adds nothing over the cap; 100 s on the damage has decayed to 400 and the kill's bonus has lapsed; a second
// kill holds 100 for 90 s after the damage is gone.
func TestTeamPainDecaysIsCappedAndHoldsAKillsBonusForItsTimeout(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	if s := TeamPainSettingsOf(store); s != (TeamPainSettings{Max: 2400, DecayRate: 20, KillBonus: 100, KillTimeout: 90}) {
		t.Fatalf("settings %+v", s)
	}
	c := &Combat{cfg: Config{Graphs: store}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}}
	shooter := shooterOf{team: 0}
	hurt := func(now, dealt float64, kills bool) {
		c.now = now
		v := NewVitals(9, 3000, 0, 0)
		if kills {
			v.Now[world.HealthPool] = 0
		}
		c.petHurt(shooter, Subject{Entity: 9, Vitals: v, Pet: true}, dealt, Package{}, false, false)
	}
	read := func(now, want float64) {
		t.Helper()
		c.now = now
		if got := c.TeamPainFrom(shooter.Body()); math.Abs(got-want) > 1e-9 {
			t.Errorf("at %v s: team pain %v, want %v", now, got, want)
		}
	}
	hurt(1, 1000, false)
	read(11, 800)
	hurt(11, 2000, false)
	read(11, 2400)
	hurt(11, 0, true)
	read(11, 2400)
	read(111, 400)
	hurt(111, 0, true)
	read(111, 500)
	read(200, 100)
	read(202, 0)
	if got := c.TeamPainFrom(2); got != 0 {
		t.Errorf("a body that did nothing: %v", got)
	}
}

// What has run out reads as none and is let go of: a hit reaction's hold once its time has passed, and team pain once its damage
// has decayed and its kills are past the timeout. Every read stays as it was with everything kept, also when a body let go of is
// hurt again.
func TestSpentHoldsAndTeamPainAreLetGo(t *testing.T) {
	s := TeamPainSettings{Max: 2400, DecayRate: 20, KillBonus: 100, KillTimeout: 90}
	kept, spent := &Combat{painSettings: &s}, &Combat{painSettings: &s}
	for step := range 400 {
		for _, c := range []*Combat{kept, spent} {
			c.now = float64(step)
			if step%7 == 0 && step < 350 {
				foe := uint32(step / 7 % 30) // new bodies, then the first ones again
				c.addTeamPain(foe, 50)
				if step%21 == 0 && step < 200 {
					c.addTeamKill(foe)
				}
				if c.reactedUntil == nil {
					c.reactedUntil = map[uint32]float64{}
				}
				c.reactedUntil[foe] = c.now + 1.5
			}
		}
		spent.forgetSpent()
		for foe := uint32(0); foe < 30; foe++ {
			if a, b := kept.TeamPainFrom(foe), spent.TeamPainFrom(foe); a != b {
				t.Fatalf("at %d s the pain from %d is %v, %v with everything kept", step, foe, b, a)
			}
			if a, b := kept.now < kept.reactedUntil[foe], spent.now < spent.reactedUntil[foe]; a != b {
				t.Fatalf("at %d s the hold of %d is %v, %v with everything kept", step, foe, b, a)
			}
		}
	}
	if len(kept.teamPain) == 0 || len(kept.reactedUntil) == 0 {
		t.Fatal("nothing was kept to let go of")
	}
	if len(spent.teamPain) != 0 || len(spent.reactedUntil) != 0 {
		t.Errorf("kept %d pains and %d holds that ran out", len(spent.teamPain), len(spent.reactedUntil))
	}
}
