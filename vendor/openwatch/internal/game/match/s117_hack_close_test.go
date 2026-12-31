// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"
)

// hackStatus is the hack's status graph 0x0B1F on a hacked body.
const hackStatus = 0x0B1F

// s117HackAt has Sombra hold her Hack (secondary) at an enemy Soldier dist metres ahead, aimed at height over his feet, and says
// whether he runs the hacked status 0x0B1F within 2 s on the server and in her client's view. off turns her aim that far aside
// (65536 a turn).
func s117HackAt(t *testing.T, dist, height float64, off int) (hacked, seen bool) {
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Sombra", empHero(t, "Sombra"), 0}, sceneHero{"Soldier", empHero(t, "Soldier: 76"), 1})
	so, tg := s.order[0], s.order[1]
	view := viewOf(t, s.a, so)
	acked := 0
	ack := func() { // her client takes each chunk sent (a script stream sends its next chunk after the last one's arrival)
		box := s.a.boxes[so]
		for ; acked < len(box.entities); acked++ {
			if u := box.entities[acked]; u.Stream != nil {
				if a, ok := u.Stream.(interface{ Arrived(int) }); ok {
					a.Arrived(u.ChunkLast)
				}
			}
		}
	}
	s.a.onTick = ack
	s.placeFrom(so, so, [3]float64{0, 0, 30})
	s.placeFrom(tg, so, [3]float64{0, 0, dist})
	s.drive(0.3, actor{so, steady(input{})}, actor{tg, steady(input{yaw: 32768})})
	at := tg.mover.Position
	at[1] += height
	yaw, pitch, flat := toward(so, at)
	s.a.onTick = func() {
		ack()
		hacked = hacked || runsGraph(tg, hackStatus)
		seen = seen || view.Instance(tg.body, hackStatus) != 0
	}
	s.drive(2, actor{so, steady(input{buttons: btnSecondary, yaw: yaw + off, pitch: pitch, held: true})}, actor{tg, steady(input{yaw: 32768})})
	t.Logf("hack at %.1f m (flat %.2f), aimed %.1f m over his feet, %d off: hacked %v, her client sees it %v", dist, flat, height, off, hacked, seen)
	return hacked, seen
}

// Catches: Sombra's Hack that did not take an enemy close to her (s117, user report): she holds it at a Soldier 0.5, 1, 2 and 5 m
// ahead (0.5 m stands 1 m: the bodies part), aimed at his shins, his middle and his head, and he must run the hack's status 0x0B1F each
// time, on the server and in her client. Aimed a quarter turn aside (outside the 45 degree search 0x0B1B n50) he is not hacked.
func TestS117HackTakesACloseEnemy(t *testing.T) {
	for _, d := range []float64{0.5, 1, 2, 5} {
		for _, h := range []float64{0.3, 0.9, 1.6} {
			d, h := d, h
			t.Run(fmt.Sprintf("%.1fm_%.1f", d, h), func(t *testing.T) {
				t.Parallel()
				if hacked, seen := s117HackAt(t, d, h, 0); !hacked || !seen {
					t.Errorf("her Hack at %.1f m aimed %.1f m over his feet: hacked %v, her client sees it %v, want both", d, h, hacked, seen)
				}
			})
		}
	}
	t.Run("aside", func(t *testing.T) {
		t.Parallel()
		if hacked, _ := s117HackAt(t, 2, 0.9, 16384); hacked {
			t.Errorf("her Hack aimed a quarter turn aside of him at 2 m hacked him")
		}
	})
}
