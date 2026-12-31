// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
	"openwatch/internal/testutil"
)

const (
	quickPlay      = guidname.CardQuickPlay
	deathmatchCard = guidname.TypeCard | 0x105
	horizonCard    = guidname.TypeCard | 0x32 // one Assault map
	scriptedCard   = guidname.TypeCard | 0x28 // Uprising (All Heroes): one mode, on one map
	namelessCard   = guidname.TypeCard | 0xAE

	hanamura       = guidname.TypeMap | 0x165
	hanamuraWinter = guidname.TypeMap | 0x6B5
	numbaniVariant = guidname.TypeMap | 0x751 // a variant of an event the server does not run
	menuScene      = guidname.TypeMap | 0xAF0 // "Menu/Paris"

	modeAssault  = guidname.TypeMode | 0x14
	modeSkirmish = guidname.TypeMode | 0x10
	modeHybrid   = guidname.TypeMode | 0x16
)

// cardEnv keeps the warnings. Nobody is connected and there is no game server.
type cardEnv struct {
	Env
	state    sync.Mutex
	mu       sync.Mutex
	warnings []string
}

func (e *cardEnv) StateLock() sync.Locker { return &e.state }
func (e *cardEnv) Infof(string, ...any)   {}
func (e *cardEnv) Warnf(format string, args ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.warnings = append(e.warnings, fmt.Sprintf(format, args...))
}

func (e *cardEnv) warned() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.warnings)
}

// partInstall is headerInstall without some maps, without the spawn points of others, and with event names of its own.
type partInstall struct {
	headerInstall
	lacks, spawnless map[uint64]bool
	events           map[uint64]string
	read             func() // runs at each question for a map or its spawn points
}

func (i partInstall) Has(g uint64) bool {
	if i.read != nil {
		i.read()
	}
	return !i.lacks[g]
}
func (i partInstall) EventName(g uint64) string { return i.events[g] }
func (i partInstall) TeamSpawns(g, mode uint64) []catalog.Spawn {
	if i.read != nil {
		i.read()
	}
	if i.spawnless[g] {
		return nil
	}
	return i.headerInstall.TeamSpawns(g, mode)
}

func realRules(t *testing.T) map[uint64]QueueRules {
	t.Helper()
	rules, err := LoadRules(filepath.Join(testutil.DataDir(t), "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// allSwaps are the event variants of every event the server can run, as internal/app gives them.
func allSwaps(t *testing.T) []catalog.MapSwap {
	t.Helper()
	byKind, err := catalog.LoadMapSwaps(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	var out []catalog.MapSwap
	for _, kind := range catalog.EventKinds() {
		out = append(out, byKind[kind]...)
	}
	return out
}

// cardsOver is a Matchmaker over the client's map list in this install, with these rules (nil: the data's).
func cardsOver(t *testing.T, install catalog.Install, rules map[uint64]QueueRules, s Settings) (*Matchmaker, *cardEnv) {
	t.Helper()
	gameMaps, err := catalog.LoadGameMaps(testutil.DataDir(t), install)
	if err != nil {
		t.Fatal(err)
	}
	if rules == nil {
		rules = realRules(t)
	}
	env := &cardEnv{}
	return New(env, gameMaps, rules, s), env
}

// withSwaps is cardsOver with the whole install, the data's rules and all event variants.
func withSwaps(t *testing.T, s Settings) *Matchmaker {
	t.Helper()
	s.MapSwaps = allSwaps(t)
	m, _ := cardsOver(t, headerInstall{}, nil, s)
	return m
}

// withoutUprising is withSwaps over an install that lacks Uprising's map: scriptedCard has no map there.
func withoutUprising(t *testing.T, s Settings) *Matchmaker {
	t.Helper()
	s.MapSwaps = allSwaps(t)
	m, _ := cardsOver(t, partInstall{lacks: map[uint64]bool{guidname.MapKingsRowArchives: true}}, nil, s)
	return m
}

// twoModes are rules with one card that plays Hanamura in two modes, which no card of the data does with any map.
func twoModes() map[uint64]QueueRules {
	return map[uint64]QueueRules{quickPlay: {
		Name: "Two Modes",
		Rulesets: []Ruleset{
			{Mode: modeSkirmish, ModeName: "Skirmish", TeamSizes: []int{6, 6}},
			{Mode: modeAssault, ModeName: "Assault", TeamSizes: []int{6, 6}},
		},
		Maps: []MapRules{{Map: hanamura}},
	}}
}

// counts are how many of the card's pairs are on and how many there are, which both listings must say.
func counts(t *testing.T, m *Matchmaker, card uint64) [2]int {
	t.Helper()
	row, ok := m.Card(card)
	if !ok {
		t.Fatalf("card %#x is not known", card)
	}
	on := 0
	for _, p := range m.Pairs(card) {
		if p.On && !p.Unplayable {
			on++
		}
	}
	if on != row.PairsOn {
		t.Errorf("card %#x: %d pairs on in Card, %d in Pairs", card, row.PairsOn, on)
	}
	return [2]int{row.PairsOn, row.Pairs}
}

// within fails the test when f has not returned in time: a lock taken twice would else hang the whole run.
func within(t *testing.T, limit time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatal("it does not return: a deadlock")
	}
}

// Catches: a map called played by what its header lists (menu scenes), an event variant that is not, and one that is although its event
// never runs.
func TestTheQueueDataAndTheEventsSayWhatTheGamePlays(t *testing.T) {
	t.Parallel()
	with, _ := cardsOver(t, headerInstall{}, nil, Settings{MapSwaps: allSwaps(t)})
	without, _ := cardsOver(t, headerInstall{}, nil, Settings{})
	for m, want := range map[*Matchmaker]int{with: 64, without: 54} {
		n := 0
		for g := range m.played {
			if m.isPlayed(g) {
				n++
			}
		}
		if n != want {
			t.Errorf("%d maps are played, want %d", n, want)
		}
	}
	for _, g := range []uint64{numbaniVariant, catalog.PracticeRange.MapGUID, menuScene} {
		if modes := with.MapModes(g); modes == nil || len(modes) != 0 {
			t.Errorf("map %#x has the modes %#v, want an empty list", g, modes)
		}
	}
	if modes := with.MapModes(hanamuraWinter); len(modes) == 0 || modes[0] != (MapMode{guid.Format(modeAssault), "Assault"}) {
		t.Errorf("Hanamura (Winter) has the modes %v with its event, want Assault first", modes)
	}
	if modes := without.MapModes(hanamuraWinter); len(modes) != 0 {
		t.Errorf("Hanamura (Winter) has the modes %v without its event", modes)
	}
	for g, modes := range with.played {
		if !slices.IsSorted(modes) || len(slices.Compact(slices.Clone(modes))) != len(modes) {
			t.Errorf("map %#x: the modes %x are not in order, each once", g, modes)
		}
	}
	for card, want := range map[uint64][2][2]int{
		quickPlay: {{19, 27}, {19, 21}}, deathmatchCard: {{31, 42}, {31, 31}}, horizonCard: {{1, 6}, {1, 5}},
	} {
		if got := [2][2]int{counts(t, with, card), counts(t, without, card)}; got != want {
			t.Errorf("card %#x has the pairs on and in all %v with and without events, want %v", card, got, want)
		}
	}
}

// Catches: a variant of a variant, a base that is itself only a variant, and the order of the swaps changing what is played.
func TestAVariantIsPlayedAsItsPlayedBasesAlone(t *testing.T) {
	t.Parallel()
	rules := map[uint64]QueueRules{1: {
		Rulesets: []Ruleset{{Mode: 7}, {Mode: 5}},
		Maps:     []MapRules{{Map: 10}, {Map: 11, Modes: []uint64{9}}, {Map: 21, Modes: []uint64{3}}},
	}}
	swaps := []catalog.MapSwap{{Base: 10, Variant: 20}, {Base: 20, Variant: 30}, {Base: 10, Variant: 21}, {Base: 11, Variant: 21}, {Base: 99, Variant: 40}}
	for range 2 {
		played := playedModes(rules, swaps)
		for g, want := range map[uint64][]uint64{10: {5, 7}, 11: {9}, 20: {5, 7}, 21: {3, 5, 7, 9}, 30: nil, 40: nil} {
			if !slices.Equal(played[g], want) {
				t.Errorf("map %d is played in %v, want %v", g, played[g], want)
			}
		}
		slices.Reverse(swaps)
	}
	if !slices.Equal(rules[1].Maps[1].Modes, []uint64{9}) || rules[1].Maps[0].Modes != nil {
		t.Errorf("the rules changed: %v", rules[1].Maps)
	}
}

// Catches: a map without modes left out or off, and a mode shown twice for a card with two rulesets of it.
func TestAMapWithoutModesIsPlayedInEachModeOfItsCardOnce(t *testing.T) {
	t.Parallel()
	rules := twoModes()
	r := rules[quickPlay]
	r.Rulesets = append(r.Rulesets, Ruleset{Mode: modeSkirmish, ModeName: "Second", TeamSizes: []int{3, 3}, FreeForAll: true})
	rules[quickPlay] = r
	m, _ := cardsOver(t, headerInstall{}, rules, Settings{})
	want := []Pair{
		{Map: guid.Format(hanamura), MapName: "Hanamura", Mode: guid.Format(modeSkirmish), ModeName: "Skirmish", On: true},
		{Map: guid.Format(hanamura), MapName: "Hanamura", Mode: guid.Format(modeAssault), ModeName: "Assault", On: true},
	}
	if got := m.Pairs(quickPlay); !slices.Equal(got, want) {
		t.Errorf("pairs %+v, want %+v", got, want)
	}
	modes := m.CardModes(quickPlay)
	if len(modes) != 2 || modes[0].Name != "Skirmish" || modes[0].FreeForAll || !slices.Equal(modes[0].TeamSizes, []int{6, 6}) || modes[0].Pairs != 1 || modes[0].Why != "" {
		t.Fatalf("modes %+v, want Skirmish as its first ruleset has it, then Assault", modes)
	}
	modes[0].TeamSizes[0] = 99
	if r.Rulesets[0].TeamSizes[0] != 6 {
		t.Error("the listing hands out the rules' own team sizes")
	}
	if m.ModeLabel(quickPlay, modeSkirmish) != "Skirmish" || m.ModeLabel(quickPlay, modeHybrid) != guid.Format(modeHybrid) || m.ModeLabel(1, modeHybrid) != guid.Format(modeHybrid) {
		t.Error("a mode's label is not the first ruleset's name, else the GUID")
	}
}

// Catches: a card that no map can be hosted for without its reason, and the wrong reason for each cause.
func TestTheReasonNamesTheCause(t *testing.T) {
	t.Parallel()
	m := withSwaps(t, Settings{})
	if modes := withoutUprising(t, Settings{}).CardModes(scriptedCard); len(modes) != 1 || modes[0].Pairs != 0 || !strings.Contains(modes[0].Why, "no map") || modes[0].Name != guid.Format(guidname.ModeUprisingAllHeroes) {
		t.Errorf("Uprising (All Heroes) has the modes %+v, want one without a map, with the reason, named by its GUID", modes)
	}
	unplayed := twoModes()
	r := unplayed[quickPlay]
	r.Maps[0].Modes = []uint64{modeAssault}
	small, _ := cardsOver(t, headerInstall{}, unplayed, Settings{})
	if modes := small.CardModes(quickPlay); modes[0].Pairs != 0 || modes[0].Why == "" || modes[1].Pairs != 1 {
		t.Errorf("modes %+v, want a reason for the mode that has hosts but no played map", modes)
	}
	lacking, _ := cardsOver(t, partInstall{lacks: map[uint64]bool{hanamura: true}}, nil, Settings{})
	spawnless, _ := cardsOver(t, partInstall{spawnless: map[uint64]bool{hanamura: true}}, nil, Settings{})
	for _, c := range []struct {
		name          string
		m             *Matchmaker
		card, g, mode uint64
		want          string
	}{
		{"a menu scene", m, quickPlay, menuScene, 0, "main menu"},
		{"a menu scene in a mode its header lists", m, quickPlay, menuScene, modeHybrid, "main menu"},
		{"a map not played in the mode", m, quickPlay, hanamura, modeHybrid, "only in Skirmish, Assault"},
		{"a mode the card does not have", m, deathmatchCard, hanamura, modeAssault, "does not have that mode"},
		{"a card without the map's modes", m, scriptedCard, hanamura, 0, "Assault"},
		{"a map the install lacks", lacking, quickPlay, hanamura, 0, "installed"},
		{"a map without spawn points", spawnless, quickPlay, hanamura, modeAssault, "spawn points"},
	} {
		err := c.m.SetPair(c.card, c.g, c.mode, true)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), guid.Format(c.g)) || strings.HasSuffix(err.Error(), ".") {
			t.Errorf("%s: %v, want a refusal with the map that says %q", c.name, err, c.want)
		}
	}
	for name, m := range map[string]*Matchmaker{"lacks": lacking, "has no spawn points for": spawnless} {
		if got := counts(t, m, quickPlay); got != [2]int{18, 20} {
			t.Errorf("Quick Play has %v pairs in an install that %s Hanamura, want 18 of 20", got, name)
		}
	}
}

// Catches: the reasons of two servers with the same data that differ, as a map read in random order makes them.
func TestTheReasonsOfTwoServersAreTheSame(t *testing.T) {
	t.Parallel()
	texts := map[string]bool{}
	for range 8 {
		m := New(&cardEnv{}, nil, realRules(t), Settings{})
		m.maps, _ = catalog.LoadGameMaps(testutil.DataDir(t), headerInstall{})
		err := m.SetPair(scriptedCard, hanamura, 0, true)
		if err == nil {
			t.Fatal("a card plays a map in none of its modes")
		}
		texts[err.Error()] = true
	}
	if len(texts) != 1 {
		t.Errorf("the same refusal has %d texts: %v", len(texts), slices.Collect(maps.Keys(texts)))
	}
}

// Catches: the maps of a card worked out at each use, which reads the install again, and worked out with m.mu held, which stops every
// player's messages (F1 of #776).
func TestTheMapsOfACardAreWorkedOutOnceAndOffTheLock(t *testing.T) {
	t.Parallel()
	var m *Matchmaker
	reads, locked := 0, 0
	install := partInstall{read: func() {
		reads++
		if m == nil {
			return
		}
		if !m.mu.TryLock() {
			locked++
			return
		}
		m.mu.Unlock()
	}}
	m, _ = cardsOver(t, install, nil, Settings{MapSwaps: allSwaps(t)})
	if _, err := m.SetPairs(quickPlay, nil, 0, true); err != nil {
		t.Fatal(err)
	}
	m.Cards()
	m.MapCards()
	if reads == 0 || locked != 0 {
		t.Fatalf("the install was read %d times, %d of them with m.mu held, want none of them", reads, locked)
	}
	reads = 0
	m.Cards()
	m.MapCards()
	m.Pairs(quickPlay)
	if _, err := m.SetPairs(quickPlay, nil, 0, false); err != nil {
		t.Fatal(err)
	}
	m.RulesOf(quickPlay)
	if reads != 0 {
		t.Errorf("the install was read %d more times for cards already worked out", reads)
	}
}
