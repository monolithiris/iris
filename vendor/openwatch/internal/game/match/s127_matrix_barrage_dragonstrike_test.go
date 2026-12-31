// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// s127 (OPEN s116 r2: "the matrix ate 51 Barrage rockets but the mech still lost 500 HP"): D.Va's Defense Matrix 0x2CC n9 boxes
// (MEASURED here: four boxes x -1.25..1.25, y -1..1, z 0.8..10.25 m in the eye's own space, cone 180, filter none of 0x145) eat
// every Barrage rocket that flies while they are up; the mech's loss is from the rockets fired after the matrix's own meter ran
// out (the boxes go about 2 s after the press, by 0x2CC's data, while Barrage fires for 3 s), not from rockets past the boxes.
//
// Catches: a rocket fired into the held matrix that still hurts the mech (a box/test that differs from the data's boxes, splash
// from an eaten rocket); and the setup missing (no rocket eaten, or the boxes never dropping inside the Barrage).
func TestS127BarrageHurtsTheMechOnlyAfterTheMatrixDrops(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	s, dva, pharah := mechVersus(t, heroGUID(t, deps, "Pharah"))
	s.placeFrom(pharah, dva, [3]float64{0, 0, 8})
	if _, err := s.a.m.FillUltimate(pharah, 1); err != nil {
		t.Fatal(err)
	}
	mine := input{held: true, buttons: 0x02} // Defense Matrix, held
	s.drive(0.3, actor{dva, steady(mine)}, actor{pharah, steady(input{yaw: 32768})})
	boxesUp := func() bool {
		_, script := dva.steered()
		return script != nil && len(script.DeflectBoxes()) > 0
	}
	if !boxesUp() {
		t.Fatal("the held Defense Matrix has no boxes: the setup misses")
	}
	var lostWhileUp, lostAfter float64
	wasUp, drops, health := true, 0, healthOf(s, dva)
	s.a.onTick = func() {
		up, now := boxesUp(), healthOf(s, dva)
		if wasUp {
			lostWhileUp += health - now // the tick ran with the boxes of the tick before
		} else {
			lostAfter += health - now
		}
		if wasUp && !up {
			drops++
		}
		wasUp, health = up, now
	}
	s.drive(0.05, actor{dva, steady(mine)}, actor{pharah, steady(input{buttons: btnUltimate, yaw: 32768})})
	s.drive(3.5, actor{dva, steady(mine)}, actor{pharah, steady(input{yaw: 32768})})
	t.Logf("mech lost %.0f while the matrix was up, %.0f after it dropped", lostWhileUp, lostAfter)
	if drops == 0 || lostAfter <= 0 {
		t.Fatalf("the matrix never dropped inside the Barrage (drops %d, lost after %.0f): the setup no longer shows the leak's cause", drops, lostAfter)
	}
	if lostWhileUp != 0 {
		t.Errorf("the mech lost %.0f to Barrage while its Defense Matrix boxes were up", lostWhileUp)
	}
}

// s127: Dragonstrike's arrow 034F (Hanzo's 0x0101 n52, a flown projectile: speed 20, range 10) carries the tags 0x412, 0x6B2,
// 0x7D4 and not 0x145 (MEASURED: the 18 definitions tagged 0x145 do not include it), so the matrix's filter (none of 0x145) takes
// it: eaten, its flight never ends (combat.eaten), so its graph 0BA6 never hears message.flight_ended (n5) and never makes the
// dragons 02BA (n1). Open, the arrow ends 10 m out and the dragons are made.
//
// Catches: a matrix that lets the arrow through (a filter that refuses it) or an eaten arrow that still makes the dragons.
func TestS127DefenseMatrixEatsTheDragonstrikeArrow(t *testing.T) {
	t.Parallel()
	const arrow, dragons = guidname.EntityDragonstrikeArrow, guidname.EntityDragonstrike
	run := func(t *testing.T, matrix bool) (lost float64, made bool) {
		s, dva, hanzo := mechVersus(t, heroGUID(t, testDeps(t), "Hanzo"))
		s.placeFrom(hanzo, dva, [3]float64{0, 0, 8})
		for _, tag := range s.a.m.tagsOf(arrow) {
			if tag == guidname.TagUndeflectable {
				t.Fatalf("the arrow %016X carries tag 0x145", uint64(arrow))
			}
		}
		if _, err := s.a.m.FillUltimate(hanzo, 1); err != nil {
			t.Fatal(err)
		}
		mine := input{held: true}
		if matrix {
			mine.buttons = 0x02
		}
		s.drive(0.3, actor{dva, steady(mine)}, actor{hanzo, steady(input{yaw: 32768})})
		h0 := healthOf(s, dva)
		flown := false
		s.a.onTick = func() {
			for _, r := range s.a.m.combat.Rockets() {
				flown = flown || r.Definition == arrow
			}
			for _, e := range s.madeAll() {
				made = made || e.Definition == dragons
			}
		}
		s.drive(0.05, actor{dva, steady(mine)}, actor{hanzo, steady(input{buttons: btnUltimate, yaw: 32768})})
		s.drive(4, actor{dva, steady(mine)}, actor{hanzo, steady(input{yaw: 32768})})
		if !flown {
			t.Fatal("Dragonstrike flew no arrow 034F: the setup misses")
		}
		return h0 - healthOf(s, dva), made
	}
	t.Run("Open", func(t *testing.T) {
		t.Parallel()
		if lost, made := run(t, false); lost <= 0 || !made {
			t.Fatalf("open: the arrow hurt the mech %.0f, dragons made %v", lost, made)
		}
	})
	t.Run("Matrix", func(t *testing.T) {
		t.Parallel()
		if lost, made := run(t, true); lost != 0 || made {
			t.Errorf("matrix: the mech lost %.0f and the dragons were made %v after the arrow flew into the held matrix", lost, made)
		}
	})
}
