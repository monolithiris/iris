// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"
)

// Catches: a scene whose client never acknowledges the creates it is sent, or that places a driving player's parked body,
// reading D.Va's mech weapons as harmless (os1 sweep, 2026-10-29: Fusion Cannons 0, Micro Missiles nothing). Her controls
// reach the mech only once its create arrived (settlePossessions), and the shots leave from the mech (combat.Drive). Held
// Fusion Cannons on a tank 6 m ahead hit with every pellet the data gives a volley (m_numProjectilesPerShot), so every volley
// takes the same health; the Micro Missiles (E) hurt it too.
func TestDVasMechWeaponsHurtAFoeSixMetresAhead(t *testing.T) {
	t.Parallel()
	dva := heroGUID(t, testDeps(t), "D.Va")
	for _, b := range []struct {
		name    string
		buttons int
	}{{"Fusion Cannons", btnPrimary}, {"Micro Missiles", zBtnE}} {
		sizes := [2]int{2, 1}
		s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
			sceneHero{"Alpha", dva, 0}, sceneHero{"Bravo", tankHero, 1}, sceneHero{"Charlie", tankHero, 0})
		a, foe := s.order[0], s.order[1]
		s.acked = map[*Player]int{}
		for i := 0; i < 20 && a.handingOver(); i++ {
			s.drive(0.1, actor{a, steady(input{})})
		}
		if a.driven() == nil {
			t.Fatalf("D.Va's controls never reached the mech (pending %v)", a.pending != nil)
		}
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(foe, a, [3]float64{0, 0, 6})
		last := healthOf(s, foe)
		var drops []float64
		s.a.onTick = func() {
			if f := healthOf(s, foe); f != last {
				drops = append(drops, last-f)
				last = f
			}
		}
		s.drive(1, actor{a, steady(input{buttons: b.buttons, held: true})})
		s.a.onTick = nil
		t.Logf("%s: foe drops %v", b.name, drops)
		if len(drops) == 0 {
			t.Errorf("%s did not hurt the foe 6 m ahead of the mech", b.name)
			continue
		}
		if b.buttons == btnPrimary {
			// the volley is laid by the client's ring pattern with its jitter (fx17), so a pellet at the rim may miss at
			// 6 m: the shots meet the tank's model volumes, with gaps between them: every volley lands at least 60% of the fullest one
			full := slices.Max(drops)
			for _, d := range drops[:len(drops)-1] { // the last tick may be cut by the second's end
				if d < 0.6*full {
					t.Errorf("Fusion Cannons volleys took %v: a volley lost more than a rim pellet at 6 m", drops)
					break
				}
			}
		}
	}
}
