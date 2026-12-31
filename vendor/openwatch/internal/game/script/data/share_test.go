// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package data

import (
	"reflect"
	"testing"
)

func same(a, b any) bool {
	return reflect.ValueOf(a).UnsafePointer() == reflect.ValueOf(b).UnsafePointer()
}

// Two objects or lists with the same members decode as one, which OnShared sees once; any other member keeps them apart.
func TestDecodeSharedGivesCopiesAsOne(t *testing.T) {
	defer func(was func(Object)) { OnShared = was }(OnShared)
	seen := 0
	OnShared = func(o Object) {
		if o["$"] == "A" {
			seen++
			o["\x00added"] = seen // as expr.compileShared adds its reading
		}
	}
	v, err := DecodeShared([]byte(`{"x": {"$": "A", "v": 1, "l": [1, {"k": "s"}]},
		"y": {"$": "A", "v": 1, "l": [1, {"k": "s"}]},
		"n": {"$": "A", "v": "1", "l": [1, {"k": "s"}]},
		"m": {"$": "A", "v": 1, "l": [1, {"k": "s"}], "w": null},
		"e": [], "f": []}`))
	if err != nil {
		t.Fatal(err)
	}
	o := v.(Object)
	x, y, n, m := o["x"].(Object), o["y"].(Object), o["n"].(Object), o["m"].(Object)
	if !same(x, y) {
		t.Fatal("x and y have the same members but are two maps")
	}
	if same(x, n) || same(x, m) {
		t.Fatal("a number and a string, or one more member, were taken as the same")
	}
	if !same(x["l"], n["l"]) || !same(x["l"].(List)[1], m["l"].(List)[1]) {
		t.Fatal("lists or their objects with the same members were not shared")
	}
	if seen != 3 || x["\x00added"] != 1 {
		t.Fatalf("OnShared ran %d times (want once for each of x, n and m), x holds %v", seen, x["\x00added"])
	}
	if l := x["l"].(List); cap(l) != len(l) {
		t.Fatalf("a shared list has room to grow: len %d cap %d, an append would write into it", len(l), cap(l))
	}
	if len(o["e"].(List)) != 0 || len(o["f"].(List)) != 0 {
		t.Fatal("empty lists changed")
	}
}

// With ShareIdentical off every object is its own, as before.
func TestDecodeSharedWithoutSharing(t *testing.T) {
	defer func() { ShareIdentical = true }()
	ShareIdentical = false
	v, err := DecodeShared([]byte(`{"x": {"v": 1}, "y": {"v": 1}}`))
	if err != nil {
		t.Fatal(err)
	}
	if o := v.(Object); same(o["x"], o["y"]) {
		t.Fatal("shared with ShareIdentical off")
	}
}
