// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// possessionCase is how the bench's client acknowledges a made body's statescript chunks: whether a chunk's datagram is lost
// (lost) and, for a lost full frame, whether the transport sends it again (the full frame's Resend) or the client is left to a
// later chunk's acknowledgement. Every other record is acknowledged a round trip (pingTrip) after it was queued.
type possessionCase struct {
	name string
	lost func(n int, u *world.EntityUpdate) bool // n numbers the body's chunks from 0
	// resend sends a lost chunk with Resend again, acknowledged a round trip later; else the stream is told Lost
	resend bool
}

// madeBodyPossession makes a Nulltrooper 20 m from the viewer on a client that acknowledges as the case says, runs 2 s, and
// gives the tick the 44 naming the body was queued (-1: never), the tick of the first acknowledgement of a chunk of the body
// (-1: none) and how many chunks of the body went.
func madeBodyPossession(t *testing.T, c possessionCase) (possessedAt, firstAck, sent int) {
	t.Helper()
	a, p := earlierUprisingBench(t)
	viewOf(t, a, p)
	box := a.boxes[p]
	var body uint32
	possessedAt, firstAck = -1, -1
	acked, chunks, prev := 0, 0, a.onTick
	type later struct {
		u  *world.EntityUpdate
		at int
	}
	var again []later
	tell := func(u *world.EntityUpdate) {
		if s, ok := u.Stream.(interface{ Arrived(int) }); ok && u.Stream != nil {
			s.Arrived(u.ChunkLast)
			if u.Entity == body && u.Chunk != nil && firstAck < 0 {
				firstAck = a.tick
			}
		}
	}
	a.onTick = func() {
		if prev != nil {
			prev()
		}
		for ; acked < len(box.entities) && box.ticks[acked] <= a.tick-pingTrip; acked++ {
			u := box.entities[acked]
			if body == 0 || u.Entity != body || u.Chunk == nil {
				tell(u)
				continue
			}
			n := chunks
			chunks++
			switch {
			case !c.lost(n, u):
				tell(u)
			case c.resend && u.Resend:
				again = append(again, later{u, a.tick + pingTrip})
			default:
				if s, ok := u.Stream.(interface{ Lost(int) }); ok {
					s.Lost(u.ChunkLast)
				}
			}
		}
		kept := again[:0]
		for _, l := range again {
			if l.at <= a.tick {
				tell(l.u)
			} else {
				kept = append(kept, l)
			}
		}
		again = kept
	}
	at := p.feet()
	const nulltrooper = 0x040000000000184A
	made, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: nulltrooper, Maker: GameModeEntity, HasTeam: true, Team: 1,
		Position: expr.Vec3{X: at[0] + 20, Y: at[1], Z: at[2]}})
	if !ok {
		t.Fatal("no Nulltrooper")
	}
	body = made
	var controller uint32
	for _, e := range a.m.made.Entities() {
		if e.Pawn == body {
			controller = e.ID
		}
	}
	a.run(2)
	if link, filed := clientPossessors(t, box)[body]; filed && link.controller == controller {
		possessedAt = box.ticks[link.at]
	}
	for _, u := range box.entities {
		if u.Entity == body && u.Chunk != nil {
			sent++
		}
	}
	return possessedAt, firstAck, sent
}

// Catches: a made unit's possession update (the controller's 44) going before its client has the body's first statescript
// frame, or never once that frame's datagram was lost: f3e41cbbf holds the 44 until the client acknowledged a chunk of the body
// (observers.Observers.Has, the stream's base), INFERRED order (the plate's name override, 0x0D1D n6, is filed only after the
// frame). The ways a client comes to have the frame: (1) its full frame acknowledged; (2) the full frame's datagram lost and the
// frame sent again (Resend), acknowledged a round trip later. A later chunk cannot stand in for it: the observers send another
// client no delta of a body before its full frame is acknowledged (observers.Observers.frames), so (3) with the full frame lost
// and not sent again, no other chunk goes and the 44 is held. The transport sends a lost full frame again for as long as the
// body lives (server.Client, lost records with Resend; driver.BodyScript.Retire clears it), so a connected client ends in (2).
func TestAMadeUnitsPossessionWaitsForTheFirstChunkTheClientAcknowledges(t *testing.T) {
	for _, c := range []possessionCase{
		{name: "first frame acknowledged", lost: func(int, *world.EntityUpdate) bool { return false }},
		{name: "first frame lost and sent again", lost: func(n int, _ *world.EntityUpdate) bool { return n == 0 }, resend: true},
	} {
		possessed, firstAck, _ := madeBodyPossession(t, c)
		switch {
		case firstAck < 0:
			t.Errorf("%s: no chunk of the body was acknowledged", c.name)
		case possessed < 0:
			t.Errorf("%s: the controller's 44 never named the body (first acknowledgement at tick %d)", c.name, firstAck)
		case possessed < firstAck:
			t.Errorf("%s: the 44 went at tick %d, before the first acknowledgement at %d", c.name, possessed, firstAck)
		}
		t.Logf("%s: first acknowledgement at tick %d, the 44 at %d", c.name, firstAck, possessed)
	}
	possessed, _, sent := madeBodyPossession(t, possessionCase{name: "first frame lost for good",
		lost: func(n int, _ *world.EntityUpdate) bool { return n == 0 }})
	if possessed >= 0 || sent != 1 {
		t.Errorf("first frame lost and not sent again: the 44 at tick %d (-1: held), %d chunks of the body went; want it held "+
			"and the full frame alone", possessed, sent)
	}
}
