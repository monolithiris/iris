// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

type arrivals struct{ arrived []int }

func (a *arrivals) Arrived(last int) { a.arrived = append(a.arrived, last) }

func TestAChunkGoesInPartsAndArrivesOnce(t *testing.T) {
	payload := &bits.Writer{}
	for i := range 3000 {
		payload.Bits(uint64(i*7)&0x1FF, 9)
	}
	stream := &arrivals{}
	u := &world.EntityUpdate{Entity: 0x80000005, Chunk: Chunk(payload, 100, 4), ChunkLast: 104, Stream: stream}
	parts, err := Parts(u, 1000)
	if err != nil || len(parts) < 2 {
		t.Fatalf("%d parts, %v", len(parts), err)
	}
	joined := &bits.Writer{}
	for k, p := range parts {
		if room := world.ChunkRoom(u.Entity, 1000); p.Chunk.Len() > room {
			t.Errorf("part %d has %d bits, the room is %d", k, p.Chunk.Len(), room)
		}
		head, piece, err := ReadChunk(p.Chunk)
		if err != nil || head.First != 100 || head.Span != 4 || head.Part != k || head.Last != (k == len(parts)-1) {
			t.Fatalf("part %d: %+v, %v", k, head, err)
		}
		joined.Append(piece)
		if len(stream.arrived) != 0 {
			t.Fatalf("the stream heard of the chunk before part %d", k)
		}
		p.Stream.(partArrival).Arrived(0)
	}
	if !joined.Equal(payload) {
		t.Error("the parts' payloads are not the chunk's")
	}
	parts[0].Stream.(partArrival).Arrived(0)
	if len(stream.arrived) != 1 || stream.arrived[0] != 104 {
		t.Errorf("the stream heard %v", stream.arrived)
	}
	if _, err := SplitChunk(parts[0].Chunk, 100); err == nil {
		t.Error("a part was split again")
	}
}
