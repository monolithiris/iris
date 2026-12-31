// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
)

// Seismic Slam's damage (graph 0xB27, df1): #476 from #10472, which the ChaseVar n40 runs from 1 toward 125 at 100/s while the
// slam lasts, so a body at the landing spot loses 1 + 100 x (the time from n40's begin to the hit), at most 125. The air dive's
// length varies with the height (the same pitch finds a farther point from higher up) and the ground leap's with where it
// lands; both must give that amount. MEASURED (df3): n40 runs from the press to the landing (ground 30 ticks = 0.48 s on the
// flat, air 3 m 38 ticks, air 6 m 40 ticks) and the bot loses #476 = 1 + 100 x that run within a tick (48.9, 63.3, 66.5) some
// 7-8 ticks after the landing: 0.59 s from the press on the flat, as the live ground slam (48.9 in 0.60 s, df1). slamOnce places Doomfist gap metres before a standing Practice Range bot and height
// metres over the floor, slams with the pitch, and gives the health the bot lost, n40's run time up to the hit, and where the
// body ended.
func slamOnce(t *testing.T, gap, height float64, pitch int) (lost, chase float64, hit bool, end [3]float64) {
	t.Helper()
	const (
		slamBtn = 0x10
		chaseN  = 40
		tick    = 0.016
	)
	const doomfist = guidname.HeroDoomfist
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = testDeps(t).Bots, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "Doom", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	drive := ackedDrive(s, p)
	s.a.pick(p, doomfist)
	drive(1, nil)
	bot := standingEnemyBot(t, s)
	subject, ok := s.a.m.combat.Resolve(bot.Entity)
	if !ok {
		t.Fatalf("combat knows no bot %08X", bot.Entity)
	}
	yaw := faceBotFrom(s, p, bot, gap, 1, 0)
	drive(0.3, &input{yaw: yaw})
	at := p.mover.Position
	p.mover.Relocate([3]float64{at[0], 1 + height, at[2]})
	health := subject.Vitals.Total()
	began, ended := -1, -1
	var v476, v10472 any
	for i := 0; i < 120; i++ {
		in := &input{yaw: yaw, pitch: pitch}
		if i >= 1 && i < 4 {
			in.buttons = slamBtn
		}
		drive(tick, in)
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0xB27 {
				continue
			}
			for _, st := range inst.States() {
				if st.Active && st.Node.Pos == chaseN && began < 0 {
					began = i
				}
				if !st.Active && st.Node.Pos == chaseN && began >= 0 && ended < 0 {
					ended = i
				}
			}
		}
		if now := subject.Vitals.Total(); !hit && now < health-0.5 {
			lost, hit = health-now, true
			for _, inst := range p.bodyScript.Comp.Instances() {
				if inst.Graph.Index == 0xB27 {
					for _, v := range inst.Vars() {
						switch v.ID {
						case 476:
							v476 = v.Value()
						case 10472:
							v10472 = v.Value()
						}
					}
				}
			}
			t.Logf("hit at tick %d: #476 %v #10472 %v, n40 ended tick %d", i, v476, v10472, ended)

		}
	}
	if began >= 0 && ended > began {
		chase = float64(ended-began) * tick
	}
	t.Logf("bot at %v, n40 ran ticks %d..%d", bot.Position, began, ended)
	return lost, chase, hit, p.mover.Position
}

func TestSeismicSlamDamageIsOnePlusHundredTimesTheSlamTime(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		gap    float64
		height float64
		pitch  int
	}{
		{"ground near", 10, 0, 0},
		{"ground far", 12, 0, 0},
		{"air 3 m", 16, 3, 3000},
		{"air 6 m", 17, 6, 3000},
		{"air 6 m steep", 12.5, 6, 6000},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			lost, chase, hit, end := slamOnce(t, c.gap, c.height, c.pitch)
			if !hit {
				t.Fatalf("the bot %.0f m ahead lost nothing (body ended at %v)", c.gap, end)
			}
			want := math.Min(125, 1+100*chase)
			t.Logf("%s: lost %.1f after %.3f s of n40 (want %.1f)", c.name, lost, chase, want)
			if math.Abs(lost-want) > 100*0.016+0.5 {
				t.Fatalf("the bot lost %.1f after %.3f s of slam, want 1 + 100 x t = %.1f (within a tick)", lost, chase, want)
			}
		})
	}
}
