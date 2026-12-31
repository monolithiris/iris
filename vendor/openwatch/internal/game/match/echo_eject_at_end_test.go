// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"
)

// Echo ejects from her copy of D.Va's mech with Self-Destruct in the last ticks of Duplicate, and her client acknowledges what it is
// sent some ticks late. Catches: the view of the copy the eject handed her staying after the copy is gone (no state holds it; the
// review of #592), and the controls staying on the mech that is gone, her client never told that she has her own body again.
func TestEchoHasHerOwnBodyAfterAnEjectAtDuplicatesEnd(t *testing.T) {
	t.Parallel()
	const lasts = 1019 // ticks from the press of Duplicate to the tick its copy is gone
	for _, c := range []struct{ before, late int }{{10, 8}, {6, 2}, {6, 8}, {1, 2}} {
		t.Run(fmt.Sprintf("%d ticks before the end, %d late", c.before, c.late), func(t *testing.T) {
			t.Parallel()
			x := dkNew(t, "Echo", "D.Va")
			if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
				t.Fatal(err)
			}
			x.idle(0.2)
			yaw, pitch := x.aim(x.foe)
			x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
			end := x.a.tick + lasts
			x.play(1.6, input{yaw: yaw, pitch: pitch})
			x.idle(1.5)
			d := x.me.driven()
			if d == nil {
				t.Fatal("Echo drives no copy of D.Va's mech")
			}
			mech, pilot := d.pet.ID, d.pet.Maker
			box := x.a.boxes[x.me]
			acked := len(box.entities)
			var sent []int // the tick each entity update after those went in
			ejected, gone := 0, 0
			for x.a.tick < end+60 {
				in := input{yaw: yaw, pitch: pitch}
				if x.a.tick == end-c.before-6 {
					if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
						t.Fatal(err)
					}
				}
				if left := end - c.before - x.a.tick; left > 0 && left <= 2 {
					in.buttons = btnUltimate
				}
				x.drive(0.016, actor{x.me, steady(in)}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{yaw: 32768})})
				for acked+len(sent) < len(box.entities) {
					sent = append(sent, x.a.tick)
				}
				for len(sent) > 0 && x.a.tick-sent[0] >= c.late {
					if a, ok := box.entities[acked].Stream.(interface{ Arrived(int) }); ok {
						a.Arrived(box.entities[acked].ChunkLast)
					}
					acked, sent = acked+1, sent[1:]
				}
				x.me.ackedFrame = max(x.me.ackedFrame, x.a.tick-c.late)
				if ejected == 0 && x.me.held.control != mech {
					ejected = x.a.tick
				}
				if gone == 0 && x.a.m.made.Get(pilot) == nil {
					gone = x.a.tick
				}
			}
			if ejected == 0 || gone <= ejected || gone-ejected > c.before+2 {
				t.Fatalf("ejected at %d, the copy gone at %d: want the eject about %d ticks before", ejected, gone, c.before)
			}
			own := x.me.body
			if x.me.driving != nil || x.me.possessionSlots() != [3]uint32{own, own, own} || x.me.toldView != own {
				t.Errorf("after the Duplicate she drives %v, her slots are %08X and her client was told the view %08X, want her own body %08X",
					x.me.driving != nil, x.me.possessionSlots(), x.me.toldView, own)
			}
		})
	}
}
