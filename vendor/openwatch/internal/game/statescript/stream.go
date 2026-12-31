// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// Stream is one entity's statescript as one client gets it: the frame numbers of the chunks sent and delivered, and
// the last CmFD. The client applies a chunk only when its last frame is new to it and drops a queued chunk whose range
// a newer chunk covers, so every chunk gets the next number and a chunk with data must arrive before an ack-only delta
// may cover it.
type Stream struct {
	Entity    uint32
	last      int // the last frame number sent
	delivered int // the highest last frame the client has
	dataLast  int // the last chunk that carries data, not only an ack
	cmfd      int
	NextAck   float64 // when the next ack-only delta may go
}

// NewStream is the stream of an entity.
func NewStream(entity uint32) *Stream { return &Stream{Entity: entity} }

// CMFD is the last CmFD given out.
func (s *Stream) CMFD() int { return s.cmfd }

// NextCMFD is the CmFD of the next owner frame: the client skips an owner frame whose CmFD is not larger than the last
// one.
func (s *Stream) NextCMFD(newest int) int {
	s.cmfd = max(newest, s.cmfd+1)
	return s.cmfd
}

// DataInFlight reports whether a chunk with data has been sent that the client has not acknowledged.
func (s *Stream) DataInFlight() bool { return s.delivered < s.dataLast }

// FullFrame is a full frame; it is sent again unchanged when its datagram is lost.
func (s *Stream) FullFrame(frame *bits.Writer) *world.EntityUpdate {
	s.last++
	s.dataLast = s.last
	return s.update(Chunk(frame, 0, s.last), true)
}

// AckDelta is a delta that only moves CmFD on. A later one covers it, so a lost one is not sent again.
func (s *Stream) AckDelta(frame *bits.Writer) *world.EntityUpdate {
	first := s.delivered + 1
	s.last++
	return s.update(Chunk(frame, first, s.last-first), false)
}

// Arrived is told that the client acknowledged the datagram with the chunk that ends at last.
func (s *Stream) Arrived(last int) { s.delivered = max(s.delivered, last) }

func (s *Stream) update(chunk *bits.Writer, resend bool) *world.EntityUpdate {
	update := world.NewEntityUpdate(s.Entity)
	update.Chunk = chunk
	update.ChunkLast = s.last
	update.Stream = s
	update.Resend = resend
	return update
}

// Last is the last frame number sent.
func (s *Stream) Last() int { return s.last }

// DataLast is the last chunk that carries data, not only an ack.
func (s *Stream) DataLast() int { return s.dataLast }

// Delivered is the highest last frame the client has.
func (s *Stream) Delivered() int { return s.delivered }
