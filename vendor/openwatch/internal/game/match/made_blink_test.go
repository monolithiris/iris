// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// blinkPoint is the tag of the points a roster-made Assassin's arrival blink searches (0x13C3 n68 m_filter, DATA).
const blinkPoint = 0x0D60000000000508

// Catches: a made body's TeleportTo moving nothing (driver.BodyWorld.Teleport took no server moves for a body with no master,
// and nothing put its mover where the graph said), so a roster-made Assassin stood where she was made through her arrival
// blinks and only then walked to her target. By the data (0x13C3, static analysis and the second reading agree): her body graph's
// entry waits 0.5 s (n37), by then #13401 is 1 (n36, 0.25 s) and #1938 holds her controller's target #1650 (0x13C2 n7), so
// n95 begins n68, which finds the nearest point tagged 0x508 within 40 m of the target into #13372; n43 sets #14461, and
// n82's begin on true runs n31 TeleportTo (m_target her own entity, m_locationWS #13372). Then she blinks again after
// #13605 s (Normal 3.5, [3.5] from n38: the client's compare and Wait read a one-element array as its element, float conversion
// case 12), each wait half the last while over 0.1 (n32), and her controller brings her in to pin (0x1157 n23).
// ASSISTED: the player is healed and held in place, and the unit is made by the spawn service's maker at a place the test
// chose (stormMake); the blink's place and time and the pounce are her graphs' own.
func TestARosterMadeAssassinBlinksToAPointNearHerTargetAndPounces(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	p.mover.Relocate([3]float64{-111, 6.84, -99})
	made := [3]float64{-104.04, 6.61, -110.04}
	u := a.stormMake(guidname.HeroAssassin, made, p.feet())
	if u == nil {
		t.Fatal("the Assassin was not made from her roster entry")
	}
	blinkedAt, pinnedAt := -1.0, -1.0
	for start := a.now; a.now-start < 20 && pinnedAt < 0; {
		a.combatHeal(p)
		a.live(0.016, p)
		since := a.now - start
		at := a.unitFeet(u)
		if blinkedAt < 0 && math.Hypot(at[0]-made[0], at[2]-made[2]) > 1 {
			blinkedAt = since
			body := u.Script().Comp.Running(0x13C3)
			point := expr.ToEntity(body.FindVar(expr.EntityScope, 13372, false).Value())
			var found bool
			for _, o := range a.m.deps.Objects.Markers(a.m.maps.MapGUID, a.m.maps.ModeGUID) {
				if o.Entity() != point {
					continue
				}
				found = true
				if !slices.Contains(o.Tags, blinkPoint) {
					t.Errorf("she blinked to a point tagged %X, want 0x508", o.Tags)
				}
				if d := math.Hypot(at[0]-o.Position[0], at[2]-o.Position[2]); d > 0.1 {
					t.Errorf("she stands %.2f m from the point she blinked to", d)
				}
				f := p.feet()
				if d := math.Sqrt(sq(o.Position[0]-f[0]) + sq(o.Position[1]-f[1]) + sq(o.Position[2]-f[2])); d > 40 {
					t.Errorf("the point is %.1f m from her target, want within n68's 40", d)
				}
			}
			if !found {
				t.Errorf("#13372 holds %d, no marker of the map", point)
			}
		}
		pin := u.Script().Comp.Running(0x1157)
		if pin != nil && pin.State(18) != nil && pin.State(18).Active {
			pinnedAt = since
		}
	}
	if blinkedAt < 0.5 || blinkedAt > 0.55 {
		t.Fatalf("she first moved off her place %.3f s after she was made (-1: never in 20 s), want her blink at 0.5 s (n37)", blinkedAt)
	}
	if pinnedAt < 0 {
		t.Fatal("she never pinned the player in 20 s")
	}
	t.Logf("blinked at %.3f s, pinned at %.3f s", blinkedAt, pinnedAt)
}
