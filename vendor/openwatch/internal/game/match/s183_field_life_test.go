// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// s183: the Immortality Field's life (1762) does not depend on who it reaches. Its end is the n16 Wait (state 7, 5 s): its
// end plug runs n3 (effect) -> n51 Wait (state 23, 0.5 s) -> n1 STUStatescriptActionDestroyEntity, its transition n2 only on the field's own
// var 478; the 025:3F entry removes it and the server-only 025:EC hurts it. The reach lists (n13 state 4 -> n14's play
// 0x1763, n31 state 15 -> n37 -> the 4 s / 3 s voice Waits n33, n35) feed nothing on that chain. Catches: a teammate leaving
// n13's reach for a frame and returning, over and over, ending the 5 s Wait (and so the field) early.
func TestS183FieldLivesItsTimeWhileATeammateFlickers(t *testing.T) {
	t.Parallel()
	x := s73New(t, "Baptiste", false)
	x.play(0.05, input{buttons: btnAbility2, pitch: 4000})
	born, ended := -1, -1
	watch := func() {
		for _, e := range x.madeAll() {
			if e.Definition&0xFFFF != 0x29A9 || e.Gone() {
				continue
			}
			for _, inst := range e.Component().Instances() {
				if inst.Stopped || inst.Graph == nil || inst.Graph.Index != 0x1762 {
					continue
				}
				now := e.Component().Now
				if born < 0 {
					born = now
				}
				if st := inst.MadeState(7); ended < 0 && (st == nil || !st.Active) {
					ended = now
				}
			}
		}
	}
	at := x.ally.mover.Position
	for i := 0; i < 62*6; i++ {
		if i >= 60 && i < 60+150 && i%3 == 0 {
			x.placeFrom(x.ally, x.me, [3]float64{0, 0, 40})
		} else {
			x.ally.mover.Relocate(at)
		}
		x.idle(0.016)
		watch()
	}
	if born < 0 {
		t.Fatal("no field")
	}
	if ended < 0 {
		t.Fatal("the field's 5 s Wait (1762 state 7) never ended")
	}
	if life := ended - born; life < 4900 {
		t.Errorf("the field's 5 s Wait ended %d ms after the field began, while the teammate flickered", life)
	}
}
