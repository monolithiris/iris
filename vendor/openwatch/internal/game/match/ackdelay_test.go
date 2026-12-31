// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/world"
)

// pingTrip is a remote client's round trip in ticks: 14 ticks of 16 ms, about 230 ms (the live reports of 2026-11-03).
const pingTrip = 14

// ackDelay makes the bench's client of p acknowledge every record it is sent trip ticks after it was queued, as the transport
// tells a server whose client is that far away (server.Client.acked): the record's stream is told Arrived. lose, when set, says
// that a record's datagram was lost: a record that goes no more (no Resend) has its stream told Lost (server.tellLost), one
// that goes again is acknowledged a round trip later. It runs after the onTick the bench has when it is called. Use it for any
// wait on an acknowledgement, so that a test covers a client whose round trip is longer than the wait's retry gap.
func (a *bench) ackDelay(p *Player, trip int, lose func(*world.EntityUpdate) bool) {
	box := a.boxes[p]
	if box == nil {
		a.t.Fatalf("%s has no client box", p.name)
	}
	acked, prev := 0, a.onTick
	type later struct {
		item *world.EntityUpdate
		at   int
	}
	var again []later
	tell := func(u *world.EntityUpdate) {
		if s, ok := u.Stream.(interface{ Arrived(int) }); ok && u.Stream != nil {
			s.Arrived(u.ChunkLast)
		}
	}
	a.onTick = func() {
		if prev != nil {
			prev()
		}
		for ; acked < len(box.entities) && box.ticks[acked] <= a.tick-trip; acked++ {
			u := box.entities[acked]
			switch {
			case lose == nil || !lose(u):
				tell(u)
			case u.Resend:
				again = append(again, later{u, a.tick + trip})
			default:
				if s, ok := u.Stream.(interface{ Lost(int) }); ok && u.Stream != nil {
					s.Lost(u.ChunkLast)
				}
			}
		}
		kept := again[:0]
		for _, l := range again {
			if l.at <= a.tick {
				tell(l.item)
			} else {
				kept = append(kept, l)
			}
		}
		again = kept
	}
}
