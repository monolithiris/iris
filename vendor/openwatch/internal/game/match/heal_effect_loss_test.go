// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"
)

// Catches (user 2026-12-08: "baptiste healing direct hit doesn't play healing effect ... sometimes it bugs out and doesn't play",
// a hurt real player, seen by Baptiste): his grenade's heal plays 18EB on the healed body, whose heal effect n4 (state 2) lasts
// 0.35 s. A body's statescript goes to another viewer only when its states change, or lazily every LazyTicks; a lost chunk
// changed neither, so the 18EB states went again only after the effect had ended, and that viewer never saw it. And when every
// chunk that had the state on was lost and the loss was known only after it ended (a long round trip), no delta of the body as it
// is could carry it any more: the client is owed it (driver.Stream.Owed) and gets it a round trip late.
//
// With a third of the unresent deltas lost (s73Scene.loss), known lost a round trip after they went (ackAfter), each grenade's 18EB
// instance whose state 2 the server turned on must have it on in a chunk Baptiste's client applies. Measured on main over 40
// grenades: 2 never shown at a round trip of 0 ticks, 1 at 20, 1 at 45 (720 ms); with the fix none, up to 60 ticks.
func TestALostChunkStillShowsTheOthersBaptistesHealEffect(t *testing.T) {
	t.Parallel()
	for _, rtt := range []int{0, 20, 45} { // ticks before the client's ack or loss comes back
		t.Run(fmt.Sprintf("rtt %d", rtt), func(t *testing.T) {
			t.Parallel()
			x := s73New(t, "Baptiste", true)
			sent := map[*Player][]int{}
			on := map[int]bool{} // the 18EB instances whose state 2 the server had on
			for shot := 0; shot < 40; shot++ {
				x.a.m.combat.VitalsOf(x.ally).Damage(150)
				side := 1 - 2*(shot%2)
				for i := 0; i < 62; i++ {
					at := x.ally.mover.Position
					at[1] += 1.2
					yaw, pitch := aimFromEye(x.me, at)
					in := input{yaw: yaw, pitch: pitch}
					if i == 5 {
						in.buttons = btnSecondary
					}
					x.drive(0.016, actor{x.me, steady(in)}, actor{x.ally, steady(input{side: side})}, actor{x.foe, steady(input{yaw: 32768})})
					x.ackAfter(sent, rtt)
					snap := x.a.m.combat.Observers().SnapshotOf(x.ally)
					for _, e := range snap.States.Flat() {
						if e.Key[1] == 2 && e.Value.Active && snap.Instances[e.Key[0]].Graph == 0x18EB {
							on[e.Key[0]] = true
						}
					}
				}
			}
			for i := 0; i < 150; i++ { // every owed state goes
				x.drive(0.016, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{yaw: 32768})})
				x.ackAfter(sent, rtt)
			}
			if len(on) < 30 {
				t.Fatalf("only %d of 40 grenades turned the heal effect on", len(on))
			}
			if x.drops[x.me] == 0 {
				t.Fatal("no delta to Baptiste was lost: the case tests nothing")
			}
			shown := map[int]bool{}
			if e := x.views[0].Entity(x.ally.body); e != nil {
				for _, a := range e.Applied {
					for id, in := range a.Frame.Instances {
						if st, ok := in.States[2]; ok && st.Active {
							shown[id] = true
						}
					}
				}
			}
			for id := range on {
				if !shown[id] {
					t.Errorf("the heal effect of 18EB instance %d was on on the server, but Baptiste's client never had it on", id)
				}
			}
		})
	}
}

// ackAfter acknowledges what reached each client, and reports the lost deltas lost, rtt ticks after they went: the client's ack
// comes back a round trip later (client.go acked).
func (x *s73Scene) ackAfter(sent map[*Player][]int, rtt int) {
	for _, p := range x.order {
		box := x.a.boxes[p]
		sent[p] = append(sent[p], len(box.entities))
		n := len(sent[p]) - 1 - rtt
		if n < 0 {
			continue
		}
		for ; x.acks[p] < sent[p][n]; x.acks[p]++ {
			i := x.acks[p]
			u := box.entities[i]
			if x.s73Lost(p, i) {
				u.Stream.(interface{ Lost(int) }).Lost(u.ChunkLast)
			} else if a, ok := u.Stream.(interface{ Arrived(int) }); ok && u.Stream != nil {
				a.Arrived(u.ChunkLast)
			}
		}
	}
}
