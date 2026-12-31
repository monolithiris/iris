// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/server/servertest"
)

// ownerChunk is chunk number last of an owner stream: lead, H = 1, C, CmFD, then what body writes.
func ownerChunk(last int, correction bool, cmfd int, body func(w *bits.Writer)) *servertest.Chunk {
	w := &bits.Writer{}
	w.Bit(false) // lead
	w.Bit(true)  // H
	w.Bit(correction)
	w.VarB(uint64(cmfd))
	body(w)
	return &servertest.Chunk{First: last - 1, Span: 1, Part: -1, Payload: w}
}

// descriptor is a plain instance descriptor of graph g (readDescriptor).
func descriptor(w *bits.Writer, g int) {
	w.Bits(uint64(g), 16)
	for range 4 {
		w.Bit(false)
	}
}

// A C = 1 that confirms a C = 0 change may carry nothing: the instance a server frame made is no record the client's undo
// takes back (the type-5 record, needs the tick's open record +0xA8, which opens only after it applied
// the frames, <), and the confirmation's replay drops every record anyway. One that confirms
// nothing still has to carry something.
func TestControllerConfirmationMayCarryNothing(t *testing.T) {
	const controller, entity = 0x1D8, 0x200
	controllers := map[int]bool{controller: true}
	run := func(chunks ...*servertest.Chunk) (empty *rule) {
		empty = &rule{name: "empty"}
		streams := map[uint32]*controllerStream{}
		for i, c := range chunks {
			controllerChunk("test", i, entity, c, streams, controllers, nil, empty)
		}
		return empty
	}
	full := &servertest.Chunk{First: 0, Span: 1, Part: -1, Payload: func() *bits.Writer {
		w := &bits.Writer{}
		w.Bit(false)
		w.Bit(true)
		w.Bit(false)
		w.VarB(4300)
		w.WU16(1)
		descriptor(w, controller)
		w.WU16(0)
		return w
	}()}
	made := ownerChunk(2, false, 4368, func(w *bits.Writer) { // C = 0: instance 6 made
		w.VarB(0)
		w.WU16(6)
		w.Bit(false) // not gone
		w.Bit(true)  // a descriptor
		descriptor(w, 0x26DB)
		w.WU16(0)
	})
	nothing := func(last, cmfd int) *servertest.Chunk {
		return ownerChunk(last, true, cmfd, func(w *bits.Writer) {
			w.VarB(0)
			w.WU16(0)
			w.Bit(false) // no entity variables
		})
	}
	if e := run(full, made, nothing(3, 4400)); e.failed != 0 || e.checked != 1 {
		t.Errorf("a confirmation carrying nothing: %d of %d failed (%s)", e.failed, e.checked, e.first)
	}
	if e := run(full, nothing(2, 4400)); e.failed != 1 {
		t.Errorf("a C = 1 confirming nothing and carrying nothing: %d failed, want 1", e.failed)
	}
}
