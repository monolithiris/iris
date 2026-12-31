// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package world

import (
	"math"
	"testing"

	"openwatch/internal/bits"
)

func TestChunkRoomMatchesFrameFit(t *testing.T) {
	breaks := make([]BreakByte, MaxBreakBytes)
	for i := range breaks {
		breaks[i] = BreakByte{Index: uint8(i), Value: 0xFF}
	}
	for _, index := range []uint32{0, 1, 255, 256, 65535, 65536, 1<<29 - 1} {
		for tag := range uint32(8) {
			entity := tag<<29 | index
			for _, maxBytes := range []int{64, 1200} {
				room := ChunkRoom(entity, maxBytes)
				var chunk bits.Writer
				for range room {
					chunk.Bit(true)
				}
				update := &EntityUpdate{Entity: entity, Chunk: &chunk}
				fit := func() Written {
					written, err := FrameFitBreaks(math.MaxUint32, math.MaxUint32, 0xF, nil, nil, []*EntityUpdate{update}, breaks, maxBytes)
					if err != nil {
						t.Fatalf("entity %#x, %d bytes: %v", entity, maxBytes, err)
					}
					return written
				}
				if got := fit(); len(got.Sent) != 1 || len(got.Payload) != maxBytes {
					t.Fatalf("entity %#x, %d bytes: a %d-bit chunk gives %d sent updates and %d bytes", entity, maxBytes, room, len(got.Sent), len(got.Payload))
				}
				chunk.Bit(true)
				if got := fit(); len(got.Sent) != 0 || len(got.Oversized) != 1 {
					t.Fatalf("entity %#x, %d bytes: a %d-bit chunk gives %d sent and %d oversized updates", entity, maxBytes, room+1, len(got.Sent), len(got.Oversized))
				}
			}
		}
	}
	if got := ChunkRoom(math.MaxUint32, 0); got != 0 {
		t.Fatalf("empty frame has room for %d bits", got)
	}
}

func TestChunkRoomUsesNoAllocation(t *testing.T) {
	if allocs := testing.AllocsPerRun(100, func() { ChunkRoom(0xE0010000, 1200) }); allocs != 0 {
		t.Fatalf("ChunkRoom allocates %g times per call", allocs)
	}
}

func BenchmarkChunkRoom(b *testing.B) {
	ids := [...]uint32{0x800000FF, 0xA0000100, 0xE0010000}
	var room int
	b.ReportAllocs()
	for b.Loop() {
		for _, id := range ids {
			room += ChunkRoom(id, 1200)
		}
	}
	if room == 0 {
		b.Fatal("no room for any chunk")
	}
}
