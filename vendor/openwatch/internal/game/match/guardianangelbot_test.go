// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
)

// Live on the Practice Range (w59) Guardian Angel did not fly: the allies there are the Friendly Bots, not a player, and
// TestGuardianAngelFliesMercyToTheAlly only had a player ally. 0x6E n118 aims at (#536 + lead) - owner(): the match's facts
// answered a bot's velocity (the lead) but not its feet, so the bot stood at the world's origin to Mercy's graph, the gap
// #680 was out of n110's range and n1 MoveTo never began.
func TestGuardianAngelFliesMercyToAFriendlyTrainingBot(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 1})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Collision = library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "Mercy", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, heroGUID(t, deps, "Mercy"))
	drive := ackedDrive(s, p)
	drive(1, nil)
	mv := p.mover
	m := s.a.m
	var ally *bots.Bot
	for _, b := range m.bots {
		if !b.Dead && m.friendlyBot(p, b) {
			ally = b
			break
		}
	}
	if ally == nil {
		t.Skip("no Friendly Bot in the data")
	}
	for _, b := range m.bots { // the others out of the way
		if b != ally {
			b.Place([3]float64{mv.Position[0] + 50, mv.Position[1], mv.Position[2] - 50}, [3]float64{}, 0, m.tick)
		}
	}
	ally.Place([3]float64{mv.Position[0], mv.Position[1], mv.Position[2] + 10}, [3]float64{}, 0, m.tick) // yaw 0: forward is +z
	drive(0.1, nil)
	start := mv.Position
	best := math.Inf(1)
	for i := range 60 { // ~1 s
		in := input{}
		if i < 2 {
			in.buttons = 0x08 // the first ability (Shift)
		}
		drive(0.016, &in)
		d := [3]float64{ally.Position[0] - mv.Position[0], ally.Position[1] - mv.Position[1], ally.Position[2] - mv.Position[2]}
		best = math.Min(best, math.Sqrt(d[0]*d[0]+d[1]*d[1]+d[2]*d[2]))
	}
	moved := mv.Position[2] - start[2]
	t.Logf("moved %.2f m, closest gap %.2f m", moved, best)
	if moved < 6 || best > 3 {
		t.Errorf("Mercy flew %.2f m (closest %.2f m) toward the Friendly Bot 10 m ahead: Guardian Angel did not fly", moved, best)
	}
}
