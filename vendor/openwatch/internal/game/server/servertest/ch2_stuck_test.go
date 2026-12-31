// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"slices"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/projectiles"
)

// TestAStuckProjectileStateCarriesTheStickBlock: the ch2 state a stick sends reads back, through the record's tail (the
// client's reader), as stuck on the body at the offset until the let-go frame, held still, with its stick count.
func TestAStuckProjectileStateCarriesTheStickBlock(t *testing.T) {
	const carrier = 0x80000000 | 1<<29 | 0x1234
	w := projectiles.Stick(100, [3]float64{1, 2, 3}, projectiles.Stuck{Sticks: 1, Until: 400, Carrier: carrier, Offset: [3]float64{0.25, 1.5, -0.5}})
	c, err := readCh2(bits.NewReader(prefixed(w)))
	if err != nil {
		t.Fatal(err)
	}
	s := c.State
	if s == nil || s.Finished || s.Stuck == nil {
		t.Fatalf("state %+v: want an alive stuck state", s)
	}
	if s.Frame != 100 || s.Stuck.Sticks != 1 || s.Stuck.Until != 400 || s.Stuck.Carrier != carrier || s.Stuck.Offset != [3]float32{0.25, 1.5, -0.5} {
		t.Fatalf("state %+v", s)
	}
	if s.Velocity == nil || *s.Velocity != [3]float32{} || s.Position != [3]float32{1, 2, 3} {
		t.Fatalf("state %+v: want held at the stick point", s)
	}
}

// Catches: a stuck state that named no body. The shooter's copy holds its own hit on a body (m_delayCollisionEffectsBasedOnLatency on the projectile's
// visual: queues it at +0xD60) until the first state comes; plays it only for an id in that state's list
// +176 and drops it otherwise, so Echo's Sticky Bombs stuck on a body drew nothing while those on a wall glowed. A wall
// names none.
func TestAStuckStateNamesTheBodyItStuckTo(t *testing.T) {
	const carrier = 0x80000000 | 1<<29 | 0x1234
	for _, c := range []struct {
		carrier uint32
		want    []uint32
	}{{carrier, []uint32{carrier}}, {0, nil}} {
		got, err := readCh2(bits.NewReader(prefixed(projectiles.Stick(100, [3]float64{1, 2, 3}, projectiles.Stuck{Until: 400, Carrier: c.carrier, Struck: c.want}))))
		if err != nil {
			t.Fatal(err)
		}
		if got.State == nil || !slices.Equal(got.State.Struck, c.want) {
			t.Fatalf("carrier %#x: state %+v, want struck %#x", c.carrier, got.State, c.want)
		}
	}
}

// prefixed is the channel as an entity block carries it: its run bit, then what Stick wrote.
func prefixed(w *bits.Writer) []byte {
	out := &bits.Writer{}
	out.Bit(true)
	out.AppendAt(w, 0)
	data, _ := out.Bytes()
	return data
}

// Catches: the stuck direction (+0x1A0) written bit-aligned after its bit, where the client's byte view reads its
// two u16 from the next byte of the payload: the facing read back as a wall's normal from every bit offset of the channel.
func TestAStuckDirectionReadsBackFromTheNextPayloadByte(t *testing.T) {
	yaw, pitch := projectiles.PackDirection([3]float64{-1, 0, 0})
	for lead := range 8 {
		w := projectiles.Stick(100, [3]float64{1, 2, 3}, projectiles.Stuck{Until: 400, Offset: [3]float64{1, 2, 3}, Direction: [3]float64{-1, 0, 0}})
		out := &bits.Writer{}
		out.Bits(0, lead)
		out.Bit(true)
		out.AppendAt(w, 0)
		data, _ := out.Bytes()
		r := bits.NewReader(data)
		r.Bits(lead + 1) // the lead and the channel's run bit
		c, err := readCh2(r)
		if err != nil {
			t.Fatalf("lead %d: %v", lead, err)
		}
		if c.State == nil || c.State.Stuck == nil || c.State.Stuck.Facing != [2]uint16{yaw, pitch} {
			t.Fatalf("lead %d: state %+v, want facing %d %d", lead, c.State, yaw, pitch)
		}
	}
	if yaw != 0x8000-16384 || pitch != 0x8000 {
		t.Fatalf("(-1, 0, 0) packs as %#x %#x, want a quarter turn back (0x4000) and level (0x8000)", yaw, pitch)
	}
}
