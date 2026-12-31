// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package commands

import (
	"encoding/hex"
	"slices"
	"testing"

	"openwatch/internal/bits"
)

// The client's record writer writes the count as 0 when its buffer holds no command (+0x4D8 < 1) and then no command:
// a record of 32 bits, latency, key flags and the count. Live 2026-11-03 (match FC87, 11:21:29.152, Mugi right after his
// respawn) sent it eight times and the server refused each one ("0 commands"). The payload is the log's; the record starts at
// bit 256, after the messages.
func TestARecordOfNoCommandIsReadAsNone(t *testing.T) {
	payload, err := hex.DecodeString("03b69f000000010a7806000002000000d091fae5f2b00000d81a5ae6f2b00000410000002a02000000")
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(payload)
	for range 4 {
		r.Bits(64)
	}
	got, err := Read(r)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("%d commands, want none", len(got))
	}
	if r.Pos() != 256+1+32+32 {
		t.Errorf("reader at bit %d, want %d (after the record's 32 bits)", r.Pos(), 256+1+32+32)
	}
}

func commandPacket(t testing.TB, count int, frame uint32) ([]byte, int) {
	t.Helper()
	var record bits.Writer
	record.Bits(0, 24) // latency, key flags
	record.Bits(uint64(count), 8)
	record.Bits(uint64(frame), 32)
	record.Bits(0b101111, 6) // compact throttle, direction 5
	record.Signed(1876, 16)
	record.Signed(-687, 16)
	record.Bits(0, 24) // buttons
	record.Bits(0, 8)  // action
	record.Bits(53, 16)
	for i := 1; i < count; i++ {
		record.Bit(false) // next frame
		record.Bit(i%3 == 0)
		if i%3 == 0 {
			record.Bit(false) // same throttle
			record.Bit(false) // same pitch
			record.Bit(true)  // yaw changes
			record.Bit(true)  // small yaw delta
			record.Signed(-3, 8)
			record.Bits(0, 3) // same extra, buttons and action
		}
	}
	var packet bits.Writer
	packet.Bits(0, 5) // message channel precedes the input record
	packet.Bit(true)
	packet.Bits(uint64(record.Len()), 32)
	packet.Append(&record)
	data, err := packet.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return data, packet.Len()
}

func TestReadIntoReusesScratchWithoutChangingAcceptedCommands(t *testing.T) {
	packet, end := commandPacket(t, MaxCommands, 1024)
	reader := bits.NewReader(packet)
	reader.Bits(5)
	want, err := Read(reader)
	if err != nil {
		t.Fatal(err)
	}
	var scratch [MaxCommands]Command
	reader = bits.NewReader(packet)
	reader.Bits(5)
	got, err := ReadInto(reader, scratch[:0])
	if err != nil || !slices.Equal(got, want) || reader.Pos() != end {
		t.Fatalf("scratch read has %d commands through bit %d: %v", len(got), reader.Pos(), err)
	}
	if &got[0] != &scratch[0] {
		t.Fatal("the read did not reuse the caller's scratch")
	}
	var queue Queue
	accepted := queue.Take(got, nil)

	packet, end = commandPacket(t, 1, 2048)
	reader = bits.NewReader(packet)
	reader.Bits(5)
	next, err := ReadInto(reader, scratch[:0])
	if err != nil || len(next) != 1 || reader.Pos() != end {
		t.Fatalf("scratch read has %d commands through bit %d: %v", len(next), reader.Pos(), err)
	}
	if &next[0] != &scratch[0] || next[0].Frame != 2048 || next[0].Follows != 0 || cap(next) != 1 {
		t.Fatal("the shorter record did not correctly reuse the scratch")
	}
	if want[0].Frame != 1024 || !slices.Equal(accepted, want) {
		t.Fatal("the second decode changed owned commands")
	}
}

func TestReadIntoHandlesShortScratch(t *testing.T) {
	packet, end := commandPacket(t, 2, 1024)
	reader := bits.NewReader(packet)
	reader.Bits(5)
	dst := make([]Command, 1)
	got, err := ReadInto(reader, dst)
	if err != nil || len(got) != 2 || reader.Pos() != end || &got[0] == &dst[0] {
		t.Fatalf("read with short scratch returned %d commands through bit %d: %v", len(got), reader.Pos(), err)
	}
}

// Catches: a click's sub-frame data read in the wrong place or order. A command with the sub-frame button (0x10000) carries, after
// its action, the 8-bit sub-frame and the aim at the click, yaw first. MEASURED on 1.5 million live commands (match 81F3,
// 2026-12-20): each click's aim lies between the frame before's aim and its own frame's, at the sub-frame's share of the step
// (median 23 units off the frame's, ~17000 with the two angles swapped). A later command that keeps the button carries it again.
func TestAClickReadsItsSubframeAndAimYawFirst(t *testing.T) {
	var record bits.Writer
	record.Bits(0, 24) // latency, key flags
	record.Bits(2, 8)
	record.Bits(500, 32)
	record.Bit(false) // no throttles
	record.Signed(1876, 16)
	record.Signed(-687, 16)
	record.Bits(Fire|subframe, 24)
	record.Bits(0, 8)
	record.Bits(64, 8) // the click's sub-frame and aim
	record.Signed(1860, 16)
	record.Signed(-690, 16)
	record.Bits(53, 16)
	record.Bit(false) // the next frame
	record.Bit(true)  // changed
	record.Bit(false) // same throttles
	record.Bit(false) // same pitch
	record.Bit(true)  // yaw changes
	record.Bit(true)  // small yaw delta
	record.Signed(10, 8)
	record.Bits(0, 3) // same extra, buttons and action: the button stays, so a click follows
	record.Bits(255, 8)
	record.Signed(1886, 16)
	record.Signed(-687, 16)
	var packet bits.Writer
	packet.Bit(true)
	packet.Bits(uint64(record.Len()), 32)
	packet.Append(&record)
	data, err := packet.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Read(bits.NewReader(data))
	if err != nil || len(got) != 2 {
		t.Fatalf("%d commands: %v", len(got), err)
	}
	first, second := got[0], got[1]
	if !first.HasClick || first.Subframe != 64 || first.ClickYaw != 1860 || first.ClickPitch != -690 || first.Extra != 53 {
		t.Errorf("first: %+v, want the click at sub-frame 64 aimed 1860, -690 and extra 53 after it", first)
	}
	if yaw, pitch := first.Aim(); yaw != 1860 || pitch != -690 {
		t.Errorf("first aims %d, %d: a shot takes the click's aim", yaw, pitch)
	}
	if !second.HasClick || second.Subframe != 255 || second.ClickYaw != 1886 || second.Yaw != 1886 {
		t.Errorf("second: %+v, want its own click at sub-frame 255", second)
	}
}

// The view delay and the click's lead are the client's: round((1 - sub-frame/255) * frame ms) on top of
// the extra, and a lead only with a click.
func TestAClicksSubframeMovesItsViewAndLead(t *testing.T) {
	for _, c := range []struct {
		sub   int
		click bool
		view  float64
		lead  float64
	}{{0, true, 0.116, 0.016}, {128, true, 0.108, 0.008}, {255, true, 0.100, 0}, {NoSubframe, false, 0.100, 0}} {
		command := Command{Extra: 100, Subframe: c.sub, HasClick: c.click, Yaw: 5, Pitch: 6, ClickYaw: 7, ClickPitch: 8}
		if got := command.ViewDelay(16000); got != c.view {
			t.Errorf("sub-frame %d: view delay %v, want %v", c.sub, got, c.view)
		}
		if got := command.ClickLead(16000); got != c.lead {
			t.Errorf("sub-frame %d: lead %v, want %v", c.sub, got, c.lead)
		}
		if yaw, _ := command.Aim(); (yaw == 7) != c.click {
			t.Errorf("sub-frame %d (click %v): aims yaw %d", c.sub, c.click, yaw)
		}
	}
}

func TestQueueRejectsUnsolicitedBackwardJumpReplay(t *testing.T) {
	t.Parallel()
	var q Queue
	first := q.New([]Command{{Frame: 5000}, {Frame: 5001}})
	if len(first) != 2 || q.LastFrame() != 5001 {
		t.Fatalf("initial take = %v, last = %d", first, q.LastFrame())
	}

	// An arbitrary backward frame jump (>1024 frames behind) must NOT reset the queue mid-match.
	for _, replay := range [][]Command{
		{{Frame: 1}, {Frame: 2}, {Frame: 3}},
		{{Frame: 1000}, {Frame: 1001}},
		{{Frame: 5000}, {Frame: 5001}},
	} {
		if got := q.New(replay); len(got) != 0 {
			t.Fatalf("backward replay %v was accepted: %v", replay, got)
		}
		if q.LastFrame() != 5001 {
			t.Fatalf("LastFrame mutated to %d after rejected backward replay", q.LastFrame())
		}
	}

	// Normal monotonic continuation still works.
	next := q.New([]Command{{Frame: 5001}, {Frame: 5002}})
	if len(next) != 1 || next[0].Frame != 5002 || q.LastFrame() != 5002 {
		t.Fatalf("monotonic continuation failed: got %v, last %d", next, q.LastFrame())
	}
}

func TestQueueResetAllowsServerInitiatedRestart(t *testing.T) {
	t.Parallel()
	var q Queue
	q.New([]Command{{Frame: 5000}})
	q.Reset()
	if q.LastFrame() != 0 || q.Received() != 0 {
		t.Fatalf("after Reset: LastFrame=%d Received=%d, want 0/0", q.LastFrame(), q.Received())
	}
	got := q.New([]Command{{Frame: 1}, {Frame: 2}})
	if len(got) != 2 || q.LastFrame() != 2 {
		t.Fatalf("after explicit Reset, low frames rejected: got %v, last %d", got, q.LastFrame())
	}
}

func TestPaceTakeRejectedCountsRejections(t *testing.T) {
	t.Parallel()
	p := Pace{Rate: 1, MaxStep: 64, MaxCredit: 96, ClientLead: 16}
	if !p.Admit(100, 100) {
		t.Fatal("initial command rejected")
	}
	if n := p.TakeRejected(); n != 0 {
		t.Fatalf("TakeRejected = %d after admitted command, want 0", n)
	}
	for f := uint32(200); f < 205; f++ {
		if p.Admit(f, 100) {
			t.Fatalf("future frame %d admitted past ClientLead", f)
		}
	}
	if n := p.TakeRejected(); n != 5 {
		t.Fatalf("TakeRejected = %d, want 5", n)
	}
	if n := p.TakeRejected(); n != 0 {
		t.Fatalf("second TakeRejected = %d, want 0 after reset", n)
	}
}
