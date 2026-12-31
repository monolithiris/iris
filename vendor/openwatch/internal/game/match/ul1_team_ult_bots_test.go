// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
)

// ul1Bots runs one hero's ultimate on the Practice Range with the range's own friendly training bot 3 m ahead of the hero (and
// the other bots as they stand), and gives the pools the bots hold after it.
func ul1Bots(t *testing.T, hero string, friendly bool) (gained map[*bots.Bot][3]float64, ally *Player) {
	t.Helper()
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), nil), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, heroNamed(t, hero))
	drive := ackedDrive(s, p)
	drive(2, nil)
	var target *bots.Bot
	for _, b := range s.a.m.bots {
		if (b.Team == p.team) == friendly && !b.Dead && b.Position[1] < 0 {
			target = b
			break
		}
	}
	if target == nil {
		t.Skip("no such range bot")
	}
	at := target.Position
	if err := s.a.m.Teleport(p, [3]float64{at[0], 1, at[2] - 3}); err != nil {
		t.Fatal(err)
	}
	drive(0.5, nil)
	for i := 0; i < 5; i++ {
		drive(0.016, nil)
	}
	t.Logf("before: grounded pos %.1f,%.1f,%.1f", p.mover.Position[0], p.mover.Position[1], p.mover.Position[2])
	if _, err := s.a.m.FillUltimate(p, 1); err != nil {
		t.Fatal(err)
	}
	drive(0.2, nil)
	for i := 0; i < 94; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnUltimate
		}
		drive(0.016, &in)
	}
	gained = map[*bots.Bot][3]float64{}
	for _, b := range s.a.m.bots {
		v, _ := s.a.m.bodyPools(b.Entity)
		gained[b] = v.Now
		t.Logf("range bot %s team %d at %.1f,%.1f,%.1f (player %.1f,%.1f,%.1f): pools %v", b.Name, b.Team, b.Position[0], b.Position[1], b.Position[2],
			p.mover.Position[0], p.mover.Position[1], p.mover.Position[2], v.Now)
	}
	t.Logf("target %s; player pools %.0f auras %d", target.Name, healthNow(s.a, p), len(p.bodyScript.Comp.Auras()))
	gained[nil] = func() [3]float64 { v, _ := s.a.m.bodyPools(target.Entity); return v.Now }()
	return gained, nil
}

// Catches: a HealthPool state a team ultimate's aura runs in a training bot's script (Lucio's Sound Barrier shields, Brigitte's Rally
// armour) was dropped: Combat.BeginPool found the body only among the players' (bodyOf), so the range's own Friendly Bots
// gained nothing while a hero bot ally did (ul1, user: "Brigitte's and Lucio's ult stopped working on training bots").
// Asserts the friendly training bot nearest the hero holds the shield pool (Sound Barrier, 750 at the start) / armour (Rally),
// and the enemy training bots hold none.
func TestATeamUltimateReachesTheRangesFriendlyTrainingBots(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		hero string
		pool int // 1 armour, 2 shields
		min  float64
	}{{"L\u00facio", 2, 400}, {"Brigitte", 1, 20}} {
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			got, _ := ul1Bots(t, c.hero, true)
			best := 0.0
			for b, v := range got {
				if b == nil {
					continue
				}
				if b.Team != 0 && v[c.pool] > 0 {
					t.Errorf("enemy training bot holds pool %d = %.0f", c.pool, v[c.pool])
				}
				best = max(best, v[c.pool])
			}
			if best < c.min {
				t.Errorf("no friendly training bot holds pool %d >= %.0f (best %.0f)", c.pool, c.min, best)
			}
		})
	}
}
