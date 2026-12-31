// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"errors"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// A chunk that is too long for one datagram goes in parts, and the client joins them.
//
// Its header reader 0x996450 knows a part by the part bit. Parts that have the same range can wait in its queue together:
// a new chunk takes out the waiting ones inside its range, except those of exactly that range with another part number (0xa08f00). The
// update 0xa0e630 joins first in every frame (0xa0fe30): for a queued part with the last bit and the number p it looks for the parts 0 to
// p of the same first and last, makes one chunk of their payloads in order, with part -1, and removes them. Then it frees
// everything that ends at or before the last chunk it applied. Only a chunk with part -1 whose first is at most that last + 1 is
// applied, so nothing of a chunk is until its last missing part is there.

// ChunkHead is the header of a chunk or of a part of one.
type ChunkHead struct {
	First, Span int
	Part        int // -1: a whole chunk
	Last        bool
	Size        int // the payload's bits
}

// ReadChunkHead reads a header and leaves r at the payload.
func ReadChunkHead(r *bits.Reader) (ChunkHead, error) {
	head := ChunkHead{First: int(r.WU32()), Span: int(r.VarB()), Part: -1}
	if r.Bit() {
		head.Part = int(r.WU16())
		head.Last = r.Bit()
	}
	head.Size = int(r.VarB())
	if r.Err() != nil {
		return head, r.Err()
	}
	if head.Size > r.Left() {
		return head, errf("a chunk's payload of %d bits, of which %d are there", head.Size, r.Left())
	}
	return head, nil
}

// ReadChunk is the header and a copy of the payload of a chunk or a part.
func ReadChunk(chunk *bits.Writer) (ChunkHead, *bits.Writer, error) {
	raw, err := chunk.Bytes()
	if err != nil {
		return ChunkHead{}, nil, err
	}
	r := bits.NewReader(raw)
	head, err := ReadChunkHead(r)
	if err != nil {
		return head, nil, err
	}
	payload := &bits.Writer{}
	copyBits(payload, r, head.Size)
	return head, payload, r.Err()
}

func copyBits(w *bits.Writer, r *bits.Reader, n int) {
	for n > 0 {
		k := min(n, 32)
		w.Bits(r.Bits(k), k)
		n -= k
	}
}

// SplitChunk is a chunk as parts of at most room bits each; a chunk that fits is returned as it is, alone.
func SplitChunk(chunk *bits.Writer, room int) ([]*bits.Writer, error) {
	if chunk.Len() <= room {
		return []*bits.Writer{chunk}, nil
	}
	raw, err := chunk.Bytes()
	if err != nil {
		return nil, err
	}
	r := bits.NewReader(raw)
	head, err := ReadChunkHead(r)
	if err != nil {
		return nil, err
	}
	if head.Part >= 0 {
		return nil, errors.New("statescript: a part of a chunk cannot be split again")
	}
	// the largest header a part can have: the widest number, and a size field as wide as for room itself
	var empty, size, none bits.Writer
	size.VarB(uint64(max(room, 0)))
	none.VarB(0)
	each := room - (chunkPart(&empty, head.First, head.Span, 0xFFFF, true).Len() - none.Len() + size.Len())
	if each <= 0 {
		return nil, errf("no room for a part's payload in %d bits", room)
	}
	count := (head.Size + each - 1) / each
	if count > 1<<16 {
		return nil, errf("a chunk of %d bits needs %d parts", chunk.Len(), count)
	}
	out := make([]*bits.Writer, count)
	for k := range out {
		payload := &bits.Writer{}
		copyBits(payload, r, min(each, head.Size-k*each))
		out[k] = chunkPart(payload, head.First, head.Span, k, k == count-1)
	}
	return out, r.Err()
}

// Parts is an update as the updates that carry its chunk in parts, each of which fits a frame of maxBytes alone; the update itself
// when its chunk fits, or when it holds more than a chunk.
func Parts(u *world.EntityUpdate, maxBytes int) ([]*world.EntityUpdate, error) {
	room := world.ChunkRoom(u.Entity, maxBytes)
	if u.Chunk == nil || u.Op != 0 || u.Movement != nil || u.Ch2 != nil || u.Chunk.Len() <= room {
		return []*world.EntityUpdate{u}, nil
	}
	chunks, err := SplitChunk(u.Chunk, room)
	if err != nil {
		return nil, err
	}
	whole := &partsArrival{stream: u.Stream, last: u.ChunkLast, came: make([]bool, len(chunks))}
	out := make([]*world.EntityUpdate, len(chunks))
	for k, c := range chunks {
		out[k] = &world.EntityUpdate{Entity: u.Entity, Chunk: c, ChunkLast: u.ChunkLast, Resend: u.Resend, Late: u.Late, Stream: partArrival{whole, k}}
	}
	return out, nil
}

// partsArrival is what the parts of one chunk share: the stream to tell, the chunk's last frame and the parts that came.
type partsArrival struct {
	stream any
	last   int
	came   []bool
	told   bool
}

// partArrival is a part's place in the transport's hooks, which would otherwise tell the stream of each part as of a chunk.
type partArrival struct {
	whole *partsArrival
	part  int
}

// Arrived implements the transport's arrival hook: the stream hears of the chunk once, when all its parts have come. A part that
// was lost is sent again where the update would be.
func (p partArrival) Arrived(int) {
	w := p.whole
	w.came[p.part] = true
	for _, came := range w.came {
		if !came {
			return
		}
	}
	if s, ok := w.stream.(interface{ Arrived(int) }); ok && !w.told {
		w.told = true
		s.Arrived(w.last)
	}
}

// SentIn implements the transport's send hook: the part went in the datagram of packet frame tick (driver.Stream.SentIn). Each
// part tells it, so the stream keeps the newest, the late side. Assumption: the client stamps the chunk it joins with the frame
// of one of its parts (KNOWN-GAPS gap-unverified-readings).
func (p partArrival) SentIn(_, tick int) {
	if s, ok := p.whole.stream.(interface{ SentIn(int, int) }); ok {
		s.SentIn(p.whole.last, tick)
	}
}

// Dropped implements the transport's drop hook: a part that could not be sent drops the whole chunk. Each dropped part says so.
func (p partArrival) Dropped(int) {
	if s, ok := p.whole.stream.(interface{ Dropped(int) }); ok {
		s.Dropped(p.whole.last)
	}
}

// Lost implements the transport's loss hook: the part's datagram was lost and it goes no more, or a newer delta took the chunk's
// place, so the chunk never arrives whole.
func (p partArrival) Lost(int) {
	if s, ok := p.whole.stream.(interface{ Lost(int) }); ok {
		s.Lost(p.whole.last)
	}
}
