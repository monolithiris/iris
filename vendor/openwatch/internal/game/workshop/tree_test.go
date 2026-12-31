// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"reflect"
	"strings"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/workshop"
)

// The run-length code: '#N' = N zeros, '@N' = N times "0,", N in 2..9; anything else after '#'/'@' fails.
func TestCompactTextRunLengthCode(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"1#3": "1000", "@3": "0,0,0,", "a@2#2b": "a0,0,00b", "": ""} {
		got, err := workshop.Expand(in)
		if err != nil || got != want {
			t.Errorf("Expand(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"#1", "@", "#x", "@10"[:2] + "@"} {
		if _, err := workshop.Expand(bad); err == nil || !strings.Contains(err.Error(), "decompression failed") {
			t.Errorf("Expand(%q) err = %v, want the decompression error", bad, err)
		}
	}
	for _, s := range []string{"0,0,0,0,0,0,0,0,0,0,0,", "100000000000,0", "v4[{{0,0,0,0}[][]}]"} {
		c := workshop.Compress(s)
		if back, err := workshop.Expand(c); err != nil || back != s {
			t.Errorf("Expand(Compress(%q)) = %q (%q), %v", s, back, c, err)
		}
	}
}

// A hand-written v4 text with every field the reader fills, floats, hex, escapes and spare whitespace/commas.
func TestCompactTextReadsEveryField(t *testing.T) {
	t.Parallel()
	src := " v4 [ {{1, 2, 3, 0x10} [{1,0[{7,1.5,1,0,12[5,0x2A][ 'a\\hb\\a\\^\\'\\n' ,'x']}]}] [{9[]},{0[{0,-2,0,1,-1[][]}]}]} ]  "
	tr, err := workshop.ParseCompact(src)
	if err != nil {
		t.Fatal(err)
	}
	want := &workshop.Tree{Version: 4, Rules: []workshop.TreeRule{{
		Event: workshop.TreeEvent{Event: 1, Team: 2, Player: 3, ID: 16},
		Conditions: []workshop.TreeElement{{Disabled: true, Index: 0, Nodes: []workshop.TreeNode{{
			A: 7, Value: workshop.Float32Value(1.5), F28: true, ValueIndex: 12, Stream: []uint64{5, 42},
			Strings: []string{"a#b@\"'\n", "x"}}}}},
		Actions: []workshop.TreeElement{{Index: 9}, {Index: 0, Nodes: []workshop.TreeNode{{
			Value: workshop.Float32Value(-2), F29: true, ValueIndex: -1}}}},
	}}}
	if !reflect.DeepEqual(tr, want) {
		t.Fatalf("got  %+v\nwant %+v", tr, want)
	}
	back, err := workshop.ParseCompact(tr.Compact())
	if err != nil || !reflect.DeepEqual(back, tr) {
		t.Fatalf("round trip %q: %+v, %v", tr.Compact(), back, err)
	}
	v3 := *tr
	v3.Version = 3
	v3.Rules = []workshop.TreeRule{{Actions: []workshop.TreeElement{{Index: 4, Nodes: []workshop.TreeNode{{Strings: []string{"s"}}, {}}}}}}
	back, err = workshop.ParseCompact(v3.Compact())
	if err != nil || back.Rules[0].Actions[0].Nodes[0].Strings[0] != "s" || back.Rules[0].Actions[0].Nodes[1].Strings[0] != "" {
		t.Fatalf("v3 round trip %q: %+v, %v", v3.Compact(), back, err)
	}
}

// The compact text reader's error messages for the main failure shapes.
func TestCompactTextErrors(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"x4[]":                "expected 'v'",
		"v5[]":                "expected version between 3 and 4",
		"v4[]x":               "unexpected extra characters",
		"v4[{{1,2,3}[][]}]":   "expected number",
		"v4[{{a,2,3,4}[][]}]": "expected integer",
		"v4[{{1,2,3,4}[{1,0[{0,0,0,0,0[]['a]}]}][]}]": "expected '''",
	} {
		if _, err := workshop.ParseCompact(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseCompact(%q) err = %v, want %q", src, err, want)
		}
	}
	if tr, err := workshop.ParseCompact("  "); err != nil || len(tr.Rules) != 0 {
		t.Errorf("blank text: %+v, %v", tr, err)
	}
}

// S2: the synthetic Workshop script through text -> Script -> tree -> compact text -> tree gives the same rules at the element level
// (event index, condition count and disabled flags, action catalogue indices), and the indices name the text's actions.
func TestTheSyntheticArenaRoundTripsThroughTheTree(t *testing.T) {
	t.Parallel()
	_, s := syntheticArena(t)
	cat, _ := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	tr, err := workshop.TreeFromScript(names, s)
	if err != nil {
		t.Fatal(err)
	}
	text := tr.Compact()
	back, err := workshop.ParseCompact(text)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d rules, compact text %d bytes: %.120s", len(back.Rules), len(text), text)
	if len(back.Rules) != len(s.Rules) {
		t.Fatalf("%d rules back, text had %d", len(back.Rules), len(s.Rules))
	}
	actionName := map[int32]string{}
	for n, i := range names.Actions {
		actionName[int32(i)] = n
	}
	eventName := map[int32]string{}
	for n, i := range names.Events {
		eventName[int32(i)] = n
	}
	for i, r := range back.Rules {
		src := s.Rules[i]
		if eventName[r.Event.Event] != src.Event[0] {
			t.Errorf("rule %q: event %d (%q), text %q", src.Name, r.Event.Event, eventName[r.Event.Event], src.Event[0])
		}
		if len(r.Conditions) != len(src.Conditions) || len(r.Actions) != len(src.Actions) {
			t.Errorf("rule %q: %d/%d elements, text %d/%d", src.Name, len(r.Conditions), len(r.Actions), len(src.Conditions), len(src.Actions))
			continue
		}
		for j, c := range r.Conditions {
			if c.Disabled != src.Conditions[j].Disabled {
				t.Errorf("rule %q condition %d: disabled %v", src.Name, j, c.Disabled)
			}
		}
		for j, a := range r.Actions {
			if got, want := actionName[a.Index], workshop.ActionName(src.Actions[j]); got != want {
				t.Errorf("rule %q action %d: index %d = %q, text %q", src.Name, j, a.Index, got, want)
			}
		}
	}
}
