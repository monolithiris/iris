// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/guid"
)

func TestTheForcedMapOfTheLastRunIsTakenOverOrDropped(t *testing.T) {
	t.Parallel()
	persisted := 0
	for _, c := range []struct {
		name string
		g    uint64
		want uint64
		warn string
	}{
		{"none", 0, 0, ""},
		{"a played map", hanamura, hanamura, ""},
		{"a menu scene", menuScene, 0, "Menu/Paris (" + guid.Format(menuScene) + ")"},
		{"a map the client does not have", 0x0800000000009999, 0, "0x0800000000009999"},
	} {
		m, env := cardsOver(t, headerInstall{}, nil, Settings{ForcedMap: c.g, Persist: func() error { persisted++; return nil }})
		warned := env.warned()
		if m.ForcedMap() != c.want || (c.warn == "") != (len(warned) == 0) || c.warn != "" && (len(warned) != 1 || !strings.Contains(warned[0], c.warn) || !strings.HasPrefix(warned[0], "[MM] ")) {
			t.Errorf("%s: forced %#x with the warnings %q", c.name, m.ForcedMap(), warned)
		}
	}
	env := &cardEnv{}
	if m := New(env, nil, nil, Settings{}); m.ForcedMap() != 0 || env.warned() != nil {
		t.Error("no maps and no forced map: a warning")
	}
	if m := New(env, nil, nil, Settings{ForcedMap: hanamura}); m.ForcedMap() != 0 || len(env.warned()) != 1 {
		t.Errorf("no maps and a forced map: forced %#x, warnings %q", m.ForcedMap(), env.warned())
	}
	if persisted != 0 {
		t.Errorf("the start wrote the operator's file %d times", persisted)
	}
}

func TestSetMapForcesAPlayedMapAndTakesItAway(t *testing.T) {
	t.Parallel()
	m, _ := cardsOver(t, headerInstall{}, nil, Settings{})
	for _, none := range []string{"", "none", "Random", " off ", "default", " NONE"} {
		if name, err := m.SetMap("0x800000000000165"); err != nil || name != "Hanamura" || m.ForcedMap() != hanamura || m.ForcedMapName() != "Hanamura" {
			t.Fatalf("Hanamura: %q, %v, forced %#x", name, err, m.ForcedMap())
		}
		if name, err := m.SetMap(none); err != nil || name != "" || m.ForcedMap() != 0 || m.ForcedMapName() != "" {
			t.Errorf("%q: %q, %v, forced %#x; want none", none, name, err, m.ForcedMap())
		}
	}
	if _, err := m.SetMap("hanamura"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"menu/paris", guid.Format(menuScene), "no such map"} {
		if name, err := m.SetMap(text); err == nil || name != "" || m.ForcedMap() != hanamura || strings.HasSuffix(err.Error(), ".") {
			t.Errorf("%q: %q, %v, forced %#x; want a refusal and the old map", text, name, err, m.ForcedMap())
		}
	}
}

// Catches: the operator's file written with m.mu held (the writer asks the matchmaker and hangs) or before the value is set, and a
// failed write that is not told or that takes the change back.
func TestWhatTheOperatorSetsIsKept(t *testing.T) {
	t.Parallel()
	full := errors.New("the disk is full")
	var m *Matchmaker
	var fail error
	var wrote []any
	m, _ = cardsOver(t, headerInstall{}, nil, Settings{Persist: func() error {
		wrote = append(wrote, m.ForcedMap(), m.MinimumPlayers())
		return fail
	}})
	within(t, 20*time.Second, func() {
		if _, err := m.SetMap("Hanamura"); err != nil {
			t.Error(err)
		}
		if err := m.SetMinimumPlayers(3); err != nil {
			t.Error(err)
		}
		fail = full
		const text = "set, but not kept for the next start: the disk is full" // docs/ADMIN-PROTOCOL.md
		if name, err := m.SetMap("Numbani"); !errors.Is(err, full) || err.Error() != text || name != "Numbani" || m.ForcedMapName() != "Numbani" {
			t.Errorf("%q, %v, forced %q", name, err, m.ForcedMapName())
		}
		if err := m.SetMinimumPlayers(5); !errors.Is(err, full) || err.Error() != text || m.MinimumPlayers() != 5 {
			t.Errorf("%v, %d players", err, m.MinimumPlayers())
		}
		if name, err := m.SetMap("none"); !errors.Is(err, full) || name != "" || m.ForcedMap() != 0 {
			t.Errorf("%q, %v, forced %#x", name, err, m.ForcedMap())
		}
		m.SetMap("menu/paris")
	})
	if want := []any{uint64(hanamura), 0, uint64(hanamura), 3, uint64(0x08000000000001D4), 3, uint64(0x08000000000001D4), 5, uint64(0), 5}; !reflect.DeepEqual(wrote, want) {
		t.Errorf("the writer read %v, want %v", wrote, want)
	}
}

func TestTheForcedMapGoesBeforeTheCardsOwn(t *testing.T) {
	t.Parallel()
	m, env := cardsOver(t, headerInstall{}, nil, Settings{MapSwaps: allSwaps(t), ForcedMap: hanamura})
	must(t, m.SetPair(quickPlay, hanamura, 0, false))
	if picks := mapsToPick(m, quickPlay); !slices.Equal(picks, []uint64{hanamura}) || env.warned() != nil {
		t.Errorf("picks %x with the warnings %q, want the forced map though the card has it off", picks, env.warned())
	}
	yeti := mapsToPick(m, yetiPreferHunter)
	if warned := env.warned(); len(yeti) != 1 || yeti[0] == hanamura || len(warned) != 1 || !strings.Contains(warned[0], "Hanamura ("+guid.Format(hanamura)+")") ||
		!strings.Contains(warned[0], "Yeti Hunter") {
		t.Errorf("a card without the map's modes picks %x with the warnings %q, want its own map and one warning", yeti, warned)
	}
	// The cards CannotPlay lists are those PickMap leaves the forced map out for. The operator's choices do not matter.
	cannot := m.CannotPlay(hanamura)
	listed := map[string]bool{}
	for _, c := range cannot {
		listed[c.Card] = true
	}
	for card := range m.rules {
		if picks := mapsToPick(m, card); listed[guid.Format(card)] == slices.Contains(picks, hanamura) {
			t.Errorf("card %#x: listed %v, picks %x", card, listed[guid.Format(card)], picks)
		}
	}
	key := func(c CardRef) string { return plainName(c.Name) + "\x00" + c.Card }
	if len(cannot) != 100 || !slices.IsSortedFunc(cannot, func(a, b CardRef) int { return strings.Compare(key(a), key(b)) }) {
		t.Errorf("%d cards cannot play Hanamura, want 100 sorted by name", len(cannot))
	}
	for _, g := range []uint64{0, menuScene, catalog.PracticeRange.MapGUID} {
		if n := len(m.CannotPlay(g)); n != 190 {
			t.Errorf("%d cards cannot play map %#x, want all 190", n, g)
		}
	}
}
