// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
)

// clientLookup is the client's map lookup: from slot key % count, the next slots until the key (its slot) or an
// empty one (key 0) or back at the start (-1).
func clientLookup(keys []uint16, key uint16) int {
	n := len(keys)
	if n == 0 {
		return -1
	}
	start := int(key) % n
	for i := start; ; {
		if keys[i] == 0 {
			return -1
		}
		if keys[i] == key {
			return i
		}
		if i = (i + 1) % n; i == start {
			return -1
		}
	}
}

// Catches: a map the client cannot look its keys up in, or a wire form its container reader does not take: the slots are a full
// table every key is found in by the client's probe, a key that is not there is not found, and the map round-trips through
// the decoder (the reader's order: count, keyed, untagged, slots with presence bits after the first).
func TestAMapGoesAsTheClientsKeyedTable(t *testing.T) {
	m := expr.Map{Items: []expr.MapItem{
		{Key: expr.Asset{GUID: 0x0D8000000000229A}, Value: expr.Asset{GUID: 0x0D80000000004876}},
		{Key: expr.Asset{GUID: 0x0D80000000004932}, Value: expr.Array{"Hello", expr.Entity{ID: 0xA0000100}}},
		{Key: 3, Value: 150.0},
		{Key: 6, Value: true}, // 6 % 4 == 0x229A % 4 == 0x4932 % 4 == 2: collisions the probe moves on
	}}
	slots := mapSlots(m)
	keys := make([]uint16, len(slots))
	for i, s := range slots {
		keys[i], _ = mapKey(s.Key)
	}
	for _, item := range m.Items {
		k, _ := mapKey(item.Key)
		if at := clientLookup(keys, k); at < 0 || !expr.Equal(slots[at].Value, item.Value) {
			t.Fatalf("key %#x: slot %d of %v", k, at, keys)
		}
	}
	if at := clientLookup(keys, 0x4E90); at >= 0 {
		t.Fatalf("an absent key found at %d", at)
	}
	w := &bits.Writer{}
	if err := WriteValue(w, m); err != nil {
		t.Fatal(err)
	}
	data, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	back, err := decode.ReadValue(bits.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := back.(expr.Map)
	if !ok || len(got.Items) != len(m.Items) {
		t.Fatalf("read back %#v", back)
	}
	for i, item := range got.Items {
		k, _ := mapKey(slots[i].Key)
		if item.Key != int(k) || !expr.Equal(item.Value, slots[i].Value) {
			t.Fatalf("slot %d read back as %v = %v, want %#x = %v", i, item.Key, item.Value, k, slots[i].Value)
		}
	}
}

// Catches: Workshop parameters sent as plain values, which the client's GetCGLogicValue refuses (it takes a map):
// each parameter of 0x4933 goes as the value Number over the server's value; nothing and Null (entity 0) go as nothing; other
// variables pass.
func TestWorkshopParametersGoToTheClientAsNumberMaps(t *testing.T) {
	args := expr.Array{expr.Entity{ID: 0xA0000100}, "Hello A", nil, expr.Entity{}}
	got, ok := ClientValue(nil, 0x4933, args, nil).(expr.Array)
	if !ok || len(got) != 4 || got[2] != nil || got[3] != nil {
		t.Fatalf("got %#v", got)
	}
	for i, want := range args[:2] {
		m, ok := got[i].(expr.Map)
		if !ok || !expr.Equal(m.Get(expr.Asset{GUID: workshopValueKey}), expr.Asset{GUID: workshopNumber}) ||
			!expr.Equal(m.Get(expr.Asset{GUID: workshopInputsKey}), expr.Array{want}) || !ValueSendable(m) {
			t.Fatalf("parameter %d: %#v", i, got[i])
		}
	}
	if v := ClientValue(nil, 0x1D8E, args, nil); !expr.Equal(v, args) {
		t.Fatalf("another variable changed: %#v", v)
	}
	other := expr.Map{Items: []expr.MapItem{{Key: expr.Asset{GUID: 0x0D80000000000188}, Value: 1}}}
	if ValueSendable(other) || VarSendable(0x2822, other) {
		t.Fatal("a map keyed by identifiers other than a Workshop parameter or the event map is sendable")
	}
	if !VarSendable(workshopEventVar, expr.Map{}) || !VarSendable(workshopEventVar, expr.Map{Items: []expr.MapItem{{Key: expr.Asset{GUID: 0x0D80000000000188}, Value: expr.Entity{ID: 1}}}}) {
		t.Fatal("the event map is not sendable")
	}
}

// Catches: a colour (Custom Color) with no wire form. The client's tagged reader reads a colour from tag 15,
// sub-tag 1, and 32 bits.
func TestAColourGoesAsTheClientsColourValue(t *testing.T) {
	w := &bits.Writer{}
	if err := WriteValue(w, expr.Color(0xFFD580FF)); err != nil {
		t.Fatal(err)
	}
	data, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(data)
	if tag, sub := r.Bits(4), r.Bits(3); tag != 15 || sub != 1 {
		t.Fatalf("tag %d sub-tag %d, want 15 / 1", tag, sub)
	}
	back, err := decode.ReadValue(bits.NewReader(data))
	if err != nil || back != expr.Color(0xFFD580FF) {
		t.Fatalf("read back %#v, %v", back, err)
	}
}

// Catches: a Workshop text the clients format (expr.ClientText) sent in a form the client cannot read. Through
// STUConfigVarGetCGLogicValue (0x4933, a copy read so) it goes as its value map; read as it is, as the server's text.
func TestATextTheClientsFormatGoesAsItsValueMapOrItsText(t *testing.T) {
	m := ValueMap(0x0D80000000005C14, expr.Array{"{0}", NumberMap(expr.Asset{GUID: 0x0750000000000002})})
	text := &expr.ClientText{Text: "Ana", Value: m}
	got, ok := ClientValue(nil, 0x4933, expr.Array{text, 2.0}, nil).(expr.Array)
	if !ok || len(got) != 2 || !expr.Equal(got[0], m) || !expr.Equal(got[1], NumberMap(2.0)) {
		t.Fatalf("parameters go as %#v", got)
	}
	if !ValueSendable(m) {
		t.Fatal("a Custom String's value map is not sendable")
	}
	var a, b bits.Writer
	if err := WriteValue(&a, text); err != nil {
		t.Fatal(err)
	}
	if err := WriteValue(&b, "Ana"); err != nil {
		t.Fatal(err)
	}
	da, _ := a.Bytes()
	db, _ := b.Bytes()
	if string(da) != string(db) {
		t.Fatalf("a text read as it is writes %x, want the string's %x", da, db)
	}
}
