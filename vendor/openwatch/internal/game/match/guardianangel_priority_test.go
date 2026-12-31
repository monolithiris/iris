// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/jamcodec"
)

// Guardian Angel (0x6E n112-115) uses #7752 to allow the beam and #39095 to prefer the ally in view.
// Mercy keeps her beam on the first ally and turns to the second or away from both.
func TestGuardianAngelPriority(t *testing.T) {
	t.Parallel()
	sizes := [2]int{3, 0}
	library := floorLibrary(t, practice(sizes))
	const turn, away = 16384, 32768
	const beam, facing, neither = "beam", "facing", "neither"
	for _, tc := range []struct {
		name          string
		option, value uint64
		yaw           int
		want          string
	}{
		{"prefer beam", 0, 0, turn, beam},
		{"facing only", 0x1E48, 0, turn, facing},
		{"prefer facing", 0x98B7, 1, turn, facing},
		{"facing only without a target", 0x1E48, 0, away, neither},
		{"prefer facing without a target", 0x98B7, 1, away, beam},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = library },
				sceneHero{"Mercy", guidname.HeroMercy, 0}, sceneHero{"Beam", strikeHero, 0}, sceneHero{"Facing", strikeHero, 0})
			p, a, b := s.order[0], s.order[1], s.order[2]
			s.placeFrom(a, p, [3]float64{0, 0, 10})
			s.placeFrom(b, p, [3]float64{10, 0, 0})
			if tc.option != 0 {
				s.a.m.HeroOptions(p, jamcodec.Message{"+0x78": []any{
					heroOptionEntry(0, 0x0D80000000002090, 0x0D80000000002092),
					heroOptionEntry(0, 0x0D80000000006BB0, 0x0D80000000006BAF),
					heroOptionEntry(guidname.HeroMercy, 0x0D80000000000000|tc.option, tc.value),
					heroOptionEntry(guidname.HeroLucio, guidname.IdentifierLucioHoldForCrossfade, 1),
				}, "+0x90": true, "+0x91": false})
				s.a.m.HeroOptions(p, jamcodec.Message{"+0x78": []any{
					heroOptionEntry(guidname.HeroLucio, guidname.IdentifierLucioBackwardsWallRide, 1),
				}, "+0x90": false, "+0x91": true})
			}
			drive := func(seconds float64, yaw, buttons int) {
				s.drive(seconds, actor{p, steady(input{buttons: buttons, held: true, yaw: yaw})})
			}
			drive(.25, 0, 0)
			drive(.3, 0, btnPrimary)
			drive(.15, tc.yaw, btnPrimary)
			if v := p.bodyScript.Comp.EntityVar(535, false); v == nil || expr.ToEntity(v.Value()) != a.body {
				t.Fatal("Mercy's beam did not stay on the first ally")
			}
			start := p.mover.Position
			drive(.05, tc.yaw, btnPrimary|btnShift)
			target := gaTarget(p)
			drive(.3, tc.yaw, btnPrimary)
			dx, dz := p.mover.Position[0]-start[0], p.mover.Position[2]-start[2]
			if (tc.want == beam && (target != a.body || dz < 3)) ||
				(tc.want == facing && (target != b.body || dx < 3)) ||
				(tc.want == neither && (target != 0 || dx != 0 || dz != 0)) {
				t.Errorf("target %X, moved (%.2f, %.2f), want %s (beam %X, facing %X)", target, dx, dz, tc.want, a.body, b.body)
			}
		})
	}
}
