// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/statescript"
)

// Catches: a map header (a native Map literal, native Current Map) sent inside a Custom String as it is: the client formats a
// map only from its 002 record (resolving it to its 09F header) and writes nothing it knows for a 09F header. Other
// records (a hero, a mode) and plain values pass unchanged.
func TestAMapHeaderInACustomStringGoesAsItsMap(t *testing.T) {
	t.Parallel()
	lit := Literal{}
	cases := []struct {
		in, want expr.Value
	}{
		{expr.Asset{GUID: 0x079000000000005B}, expr.Asset{GUID: 0x080000000000005B}},
		{expr.Asset{GUID: 0x02E0000000000002}, expr.Asset{GUID: 0x02E0000000000002}},
		{expr.Asset{GUID: 0x023000000000001E}, expr.Asset{GUID: 0x023000000000001E}},
		{"Temple of Anubis", "Temple of Anubis"},
		{expr.F32(3), expr.F32(3)},
	}
	for _, c := range cases {
		if got := clientRecord(lit, c.in, Event{}); got != c.want {
			t.Errorf("clientRecord(%#v) = %#v, want %#v", c.in, got, c.want)
		}
	}
}

// Catches: a Custom String whose input has no wire form (an identifier-keyed map, ValueSendable false) sent as its value map,
// which a frame leaves out, so the HUD text vanished; it goes as the value Number over the server's text instead. A sendable
// Custom String beside it still goes as its own map.
func TestACustomStringWithAnUnsendableInputGoesAsTheServersText(t *testing.T) {
	t.Parallel()
	const id = 0x0D80000000005C14
	ev := Event{X: &Executor{customString: id}}
	text := func(ev Event, args []expr.Value) expr.Value { return "text" }
	unsendable := expr.Map{Items: []expr.MapItem{{Key: expr.Asset{GUID: 0x02E0000000000002}, Value: 1.0}}}
	bad := customText(call{f: text, op: customString, args: []Value{Literal{V: "{0}"}, Literal{V: unsendable}}}, ev)
	if bad.Text != "text" || !statescript.ValueSendable(bad.Value) ||
		bad.Value.Get(expr.Asset{GUID: 0x0D8000000000229A}) != (expr.Asset{GUID: 0x0D80000000004876}) ||
		!reflect.DeepEqual(bad.Value.Get(expr.Asset{GUID: 0x0D80000000004932}), expr.Array{"text"}) {
		t.Errorf("an unsendable Custom String goes as %#v, want the value Number over %q", bad.Value, "text")
	}
	good := customText(call{f: text, op: customString, args: []Value{Literal{V: "{0}"}, Literal{V: 2.0}}}, ev)
	if good.Value.Get(expr.Asset{GUID: 0x0D8000000000229A}) != (expr.Asset{GUID: id}) || !statescript.ValueSendable(good.Value) {
		t.Errorf("a sendable Custom String goes as %#v, want its own value map", good.Value)
	}
}
