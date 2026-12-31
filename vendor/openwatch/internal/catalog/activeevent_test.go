// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import (
	"reflect"
	"slices"
	"testing"

	"openwatch/internal/testutil"
)

func TestOneEventRunsAtATime(t *testing.T) {
	for _, tc := range []struct {
		name  string
		names []string
		want  uint64 // celebration; 0: no event
	}{
		{"the first name", []string{"lunar", "halloween"}, 0x105},
		{"capitals and spaces", []string{" LUNAR "}, 0x105},
		{"1.74's own", []string{"summer"}, 0xEB},
		{"no name", nil, 0},
		{"an empty name", []string{""}, 0},
		{"an unknown name", []string{"lunr", "halloween"}, 0},
		{"a raw celebration id", []string{"0x11a"}, 0x11A},
		{"a celebration's GUID", []string{"0x0430000000000105"}, 0x105},
		{"no number", []string{"0x"}, 0},
		{"no hex number", []string{"0xzz"}, 0},
		{"celebration 0", []string{"0x0"}, 0},
		{"no celebration's index", []string{"0x10105"}, 0},
		{"another type's GUID", []string{"0x0250000000000105"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, patched := range []bool{false, true} {
				def, ok := ActiveEvent(tc.names, patched)
				if got := def.Celebration; ok != (tc.want != 0) || got != tc.want {
					t.Errorf("patched %v: got %X (%v), want %X", patched, got, ok, tc.want)
				}
			}
		})
	}
	lunar, _ := ActiveEvent([]string{"lunar"}, false)
	if lunar.Kind != KindLunar || lunar.ResourceKey != 0x188 {
		t.Errorf("lunar has the type %X and the resource key %X", lunar.Kind, lunar.ResourceKey)
	}
	raw, _ := ActiveEvent([]string{"0x105"}, false)
	if want := (EventDef{Celebration: 0x105, Box: -1}); !reflect.DeepEqual(raw, want) {
		t.Errorf("a raw celebration is %+v, want %+v", raw, want)
	}
}

func TestTheEditionOfAType(t *testing.T) {
	for kind, want := range map[uint64]string{0: "", 0x26E3: "", KindLunar: "lunar", KindAnniversary: "anniversary"} {
		if got, ok := Edition(kind); got.Name != want || ok != (want != "") {
			t.Errorf("the edition of %X is %q (%v), want %q", kind, got.Name, ok, want)
		}
	}
	if got, want := EventKinds(), []uint64{0x237C, 0x212E, 0x2168, 0x2428, 0x212F, 0x2427}; !slices.Equal(got, want) {
		t.Errorf("the types %X, want %X", got, want)
	}
}

func TestThePresetsAreTheGamesCelebrations(t *testing.T) {
	want := []struct {
		name                   string
		celebration, key, kind uint64
		box                    int
		splash                 bool
		rewards                []uint64
	}{
		{"goodbye", 0x128, 0, 0, -1, false, nil},
		{"lunar", 0x105, 0x188, 0x237C, 4, false, []uint64{0x0D5A, 0x4F50}},
		{"halloween", 0xFB, 0x181, 0x212E, 2, false, []uint64{0x0C23}},
		{"winter", 0xFF, 0x185, 0x2168, 3, false, []uint64{0x0D0B}},
		{"anniversary", 0x118, 0x198, 0x2428, 6, false, []uint64{0x0EC3}},
		{"anniversary_remix_1", 0x10E, 0, 0x2428, 6, false, []uint64{0x0EC3}},
		{"anniversary_remix_2", 0x112, 0, 0x2428, 6, false, []uint64{0x0EC3}},
		{"summer", 0xEB, 0x178, 0x212F, 1, false, []uint64{0x0B2F}},
		{"archives", 0xA8, 0x169, 0x2427, 5, false, []uint64{0x0EC2}},
		{"reaper", 0x104, 0x189, 0, -1, false, []uint64{0x4DC7, 0x4EF3, 0x4FCF}},
		{"cassidy", 0xF7, 0x17F, 0, -1, false, nil},
		{"malevento", 0xFA, 0, 0, -1, false, nil},
		{"owl", 0x125, 0, 0, -1, false, nil},
		{"watchpoint", 0x126, 0, 0, -1, false, nil},
		{"ow2_credits", 0x123, 0, 0, -1, true, nil},
	}
	if len(EventPresets) != len(want) {
		t.Fatalf("%d presets, want %d", len(EventPresets), len(want))
	}
	for i, w := range want {
		p := EventPresets[i]
		if p.Name != w.name || p.Celebration != w.celebration || p.ResourceKey != w.key || p.Kind != w.kind || p.Box != w.box ||
			p.Splash != w.splash || p.Patched || !slices.Equal(p.Rewards, w.rewards) {
			t.Errorf("preset %d is %+v, want %+v", i, p, w)
		}
	}
}

// A profile keeps a challenge by its title, so the titles never change.
func TestTheHeroChallenges(t *testing.T) {
	items, err := LoadItems(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct {
		name, title string
		celebration uint64
	}{
		{"remix_tracer", "Tracer's Comic Challenge", 0x119},
		{"remix_symmetra", "Symmetra's Restoration Challenge", 0x11A},
		{"remix_kanezaka", "Kanezaka Challenge", 0x11B},
	} {
		c := EventChallenges("anniversary")[i]
		record := EventDef{Celebration: want.celebration, Box: -1}
		if c.Name != want.name || c.Title != want.title || !reflect.DeepEqual(c.Event, record) {
			t.Errorf("week %d is %+v, want %+v", i+1, c, want)
		}
		rewards, _ := ChallengeRewardIDs(c.Title)
		for i, kind := range []string{"Icon", "Spray", "Skin"} {
			if item := items.Get(rewards[i]); item == nil || item.Type != kind {
				t.Errorf("%s: reward %d, %X, is %+v, want a %s", c.Name, i, rewards[i], item, kind)
			}
		}
	}
	if len(Challenges) != 3 {
		t.Errorf("%d challenges, want 3", len(Challenges))
	}
}
