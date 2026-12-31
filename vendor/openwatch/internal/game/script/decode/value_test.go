// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode_test

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/statescript"
)

// TestIDValueRoundTrip: an id value (tag 9) arrives as sent in both of the client reader's forms: asset GUIDs
// in the type-bits form, ids without type bits in the full form. ReticleVisual (var 0xF10) is
// written by graph 01B/BF8 n4 with Enumeration(type 0x0C8800000000008E, id 0x0D80000000006161), the word 0x008E6161,
// which the type-bits form sent as 0 (golden w29 -> w34).
func TestIDValueRoundTrip(t *testing.T) {
	t.Parallel()
	reticle, ok := expr.EnumerationWord(guidname.SettingsTableReticleType, guidname.IdentifierDefault).(expr.Asset)
	if !ok || reticle.GUID != 0x008E6161 {
		t.Fatalf("ReticleVisual word %v, want 0x008E6161", reticle)
	}
	cases := []struct {
		id   uint64
		full bool
	}{
		{0, false},
		{reticle.GUID, true},
		{guidname.IdentifierDefault, false}, // the entry key itself, a GUID
		{guidname.HeroReaper, false},        // a hero
		{0x0000000100000000, true},          // bits 32..47 the GUID form drops
		{0xFFFF0001FFFFFFFF, true},
	}
	for _, c := range cases {
		w := &bits.Writer{}
		statescript.Asset(c.id).Write(w)
		data, err := w.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		if full := data[0]>>4&1 == 0; full != c.full {
			t.Errorf("%#x: full form %v, want %v", c.id, full, c.full)
		}
		got, err := decode.ReadValue(bits.NewReader(data))
		if err != nil {
			t.Fatalf("%#x: %v", c.id, err)
		}
		if a, _ := got.(expr.Asset); a.GUID != c.id {
			t.Errorf("%#x: read back %v", c.id, got)
		}
	}
}

// Catches: a variable holding a map keyed by variable ids (the wheel's option record 0x74A6 of graph 0x686, n59's text
// #29862.id(2464)) left out of every frame for want of a wire form, so another client evaluated the chat line from nothing and
// posted "Unspecified". The client's array reader reads a map as an array with the keyed bit set: the count, the bit,
// the "one type" bit, then for the first entry a 16-bit key and a
// tagged value, and for each one after it a present bit, a key and a value.
func TestAMapKeyedByVariableIDsRoundTrips(t *testing.T) {
	t.Parallel()
	record := expr.Map{Items: []expr.MapItem{
		{Key: 2464, Value: expr.Asset{GUID: guidname.TextUnderstood}},
		{Key: 1384, Value: expr.Asset{GUID: guidname.IdentifierPingAcknowledge}},
	}}
	if !statescript.ValueSendable(record) {
		t.Fatal("a map keyed by variable ids has no wire form")
	}
	w := &bits.Writer{}
	if err := statescript.WriteValue(w, record); err != nil {
		t.Fatal(err)
	}
	data, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	got, err := decode.ReadValue(bits.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !expr.Same(got, record) {
		t.Errorf("read back %v, want %v", got, record)
	}
	for _, unsendable := range []expr.Value{
		expr.Map{Items: []expr.MapItem{{Key: expr.Asset{GUID: guidname.IdentifierPingAcknowledge}, Value: 1}}}, // a key the 16 bits cannot hold
		expr.Map{Items: []expr.MapItem{{Key: 0x10000, Value: 1}}},
		expr.Map{Items: []expr.MapItem{{Key: -1, Value: 1}}},
	} {
		if statescript.ValueSendable(unsendable) {
			t.Errorf("%v is sendable: the client's key is 16 bits", unsendable)
		}
	}
}

// TestColourValueRoundTrip: a colour (type 9) is written as tag 15, sub-tag 1 and its 32 bits, which the client's reader
// hands the colour setter, and is read back as a colour, not an int.
func TestColourValueRoundTrip(t *testing.T) {
	t.Parallel()
	for _, c := range []expr.Color{0, 0xFF007FFF, 0x00FFFFFF, 0xFFFFFFFF} {
		w := &bits.Writer{}
		if err := statescript.WriteValue(w, c); err != nil {
			t.Fatal(err)
		}
		data, err := w.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		if tag := data[0] & 0xF; tag != 15 {
			t.Errorf("%#x: tag %d, want 15", uint32(c), tag)
		}
		got, err := decode.ReadValue(bits.NewReader(data))
		if err != nil {
			t.Fatalf("%#x: %v", uint32(c), err)
		}
		if got != c {
			t.Errorf("%#x: read back %#v", uint32(c), got)
		}
	}
}
