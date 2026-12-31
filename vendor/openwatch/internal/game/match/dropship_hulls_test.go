// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Catches (PR #395 review: the hulls of a model's bones hang on their skeleton parents, so a clip's root track reaches them): the
// escape dropship (definition 0x229B) flies its landing clip as an animated mover (0x146E n10, m_usage AnimatedMoverCtrl): the
// match moves the ship itself along the clip's root track (stepDropship), so its hulls must not take that track a second time.
// DATA: its hulls stand within 13.8 m of the model's centre (its bounding sphere); the track starts 118.6 m from its end.
func TestRetributionsDropshipHullsFlyWithTheShipOnce(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Retribution")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	a := newBenchCard(t, game, guidname.CardRetributionStoryNormal, serverOnly(func(d *Deps) { d.Collision = library }))
	p := a.join(1, "A", 0)
	a.spawn(p)
	var ship *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Definition == guidname.EntityDropship {
			ship = r
		}
	}
	if ship == nil {
		t.Fatal("no dropship object")
	}
	a.runToPlay()
	a.live(2, p)
	ship.Comp.SendMessage(guidname.MessageDropshipFlyIn, &runtime.Params{ByID: map[int]expr.Value{}}, 0)
	checked, worst := 0, 0.0
	for end := a.now + 18; a.now < end; {
		a.live(0.5, p)
		if !ship.Flown {
			continue
		}
		for i := range a.m.solids {
			s := &a.m.solids[i]
			if s.object.Entity() != ship.Entity() || s.slide == nil || !s.slide.built {
				continue
			}
			checked++
			centre := [3]float64{(s.low[0] + s.high[0]) / 2, (s.low[1] + s.high[1]) / 2, (s.low[2] + s.high[2]) / 2}
			d := unitDist(centre, ship.Position)
			worst = max(worst, d)
			if d > 16 {
				t.Fatalf("the ship's hulls stand round %.1f, %.1f m from the ship at %.1f (clip %X at %.2f s)", centre, d, ship.Position,
					s.slide.alias, s.slide.elapsed)
			}
		}
	}
	if checked == 0 {
		t.Fatal("the ship's hulls were never posed by its clips")
	}
	t.Logf("%d poses, the hulls' box centre at most %.2f m from the ship", checked, worst)
}
