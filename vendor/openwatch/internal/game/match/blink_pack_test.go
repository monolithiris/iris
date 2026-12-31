// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/packs"
)

// Blink crosses the whole pickup volume in one step. The finder in 0x33 n30 must still see the pad.
func TestBlinkTakesAHealthPackAlongItsPath(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 0})
	graphs := testDeps(t).Graphs
	mode, _ := graphs.Mode(game.ModeGUID)
	first, _ := graphs.FirstEntity(game.MapGUID)
	var pad mapobjs.Object
	for _, o := range packs.Pads(graphs, mode, game.MapGUID, first) {
		if _, small := o.Runs(packs.SmallRoot); small && o.Position[1] > 1 {
			pad = o
			break
		}
	}
	if pad.Definition == 0 {
		t.Fatal("no small pack above the test floor")
	}
	at := pad.Position
	for _, tc := range []struct {
		name        string
		ahead, side float64
		heal        float64
	}{
		{"across", 4, 0, 75},
		{"onto", 7.5, 0, 75},
		{"beside", 4, 2, 0},
		{"blocked", 4, 0, 0},
		{"override", 4, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			floor := wallPlane(at, 90)
			if tc.name == "blocked" {
				floor = append(floor, wallPlane([3]float64{at[0], at[1], at[2] - 2}, 0)...)
			}
			s := newSceneTuned(t, game.TeamSizes, func(d *Deps) { d.Collision = solidLibrary(t, game, floor) },
				sceneHero{"Tracer", guidname.HeroTracer, 0})
			p := s.order[0]
			pack := s.a.m.objects.Runner(pad.Entity())
			p.mover.Relocate([3]float64{at[0] + tc.side, at[1], at[2] - tc.ahead})
			s.drive(0.3, actor{p, steady(input{})}) // out of the spawn room, whose heal would pay an update
			hurtBody(s.a, p, 100)
			before := healthOf(s, p)
			if tc.name == "override" {
				p.mover.Dash(mover.Blink{Override: &[3]float64{at[0], at[1], at[2] + 4}})
			} else {
				s.drive(0.05, actor{p, steady(input{buttons: btnShift, forward: 127})})
			}
			s.drive(0.3, actor{p, steady(input{})})
			if past := p.mover.Position[2] > at[2]; past != (tc.name != "blocked") {
				t.Fatalf("unexpected landing %v for pad at %v", p.mover.Position, at)
			}
			if got := healthOf(s, p) - before; got != tc.heal || packs.Here(pack) != (tc.heal == 0) {
				t.Errorf("healed %.0f, pack present %t, want %.0f healing", got, packs.Here(pack), tc.heal)
			}
		})
	}
}
