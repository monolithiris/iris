// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: a beam tapped for less than its update period (0.2 s) dealing no damage at all, however often it is tapped (issue
// #681): the lasting ModifyHealth counted each period from its own begin, so no update ever fell inside a tap. The update
// frames are picked by a hash of the node and the entity, so taps of 5 frames, each 11 frames apart, meet some of them. Held,
// the beam deals its rate: at least that of all but one update.
func TestATappedBeamDealsDamage(t *testing.T) {
	t.Parallel()
	for _, h := range []struct {
		name   string
		guid   uint64
		button int
	}{{"Symmetra", 0x02E0000000000016, btnPrimary}, {"Zarya", 0x02E0000000000068, btnPrimary}, {"Moira", 0x02E00000000001A2, btnSecondary}} {
		t.Run(h.name, func(t *testing.T) {
			dealt := func(on, period int) float64 {
				s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
					sceneHero{"A", h.guid, 0}, sceneHero{"B", tankHero, 1})
				p, foe := s.order[0], s.order[1]
				s.placeFrom(p, p, [3]float64{0, 0, 30})
				s.placeFrom(foe, p, [3]float64{0, 0, 4})
				at := foe.mover.Position
				at[1]++
				yaw, pitch, _ := toward(p, at)
				from := 0.0
				for i := range 30 + 11*16 {
					in := input{held: true, yaw: yaw, pitch: pitch}
					if i == 30 {
						from = healthOf(s, foe)
					}
					if i >= 30 && (i-30)%period < on {
						in.buttons = h.button
					}
					s.drive(0.016, actor{p, steady(in)}, actor{foe, steady(input{})})
				}
				return from - healthOf(s, foe)
			}
			tapped, held := dealt(5, 11), dealt(1, 1)
			t.Logf("tapped %.0f, held %.0f", tapped, held)
			if tapped <= 0 {
				t.Errorf("taps of 0.08 s dealt %.0f, want some damage", tapped)
			}
			// each update is paid whole (payUpdate), so the taps may be one update of 12 frames above their share of the 176
			if tapped > held*(5.0/11+12.0/176) {
				t.Errorf("taps dealt %.0f, more than their share of the held beam's %.0f and one update", tapped, held)
			}
		})
	}
}

// Catches: a beam that charges for the time it was on before it hit (Zarya's 0x241 n28 begins before the hit).
func TestZaryasBeamTapDoesNotChargeForTimeOffTarget(t *testing.T) {
	t.Parallel()
	z := newZaryaScene(t, false, [3]float64{0, 0, 6})
	z.play(0.5, input{})
	before := healthOf(z.scene, z.other)
	z.play(4*0.016, input{buttons: btnPrimary, held: true, yaw: 20000})
	z.play(0.016, input{buttons: btnPrimary, held: true})
	z.play(0.2, input{})
	if got := before - healthOf(z.scene, z.other); got > 75*12*0.016+0.01 {
		t.Errorf("one frame on target dealt %.2f damage, want at most one update", got)
	}
}
