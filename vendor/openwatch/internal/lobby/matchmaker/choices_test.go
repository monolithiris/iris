// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
	"openwatch/internal/services"
)

// mapsToPick are the maps PickMap can give for the card, one for each place Pick can choose.
func mapsToPick(m *Matchmaker, card uint64) []uint64 {
	var out []uint64
	for i, n := 0, 1; i < n; i++ {
		m.Pick = func(count int) int { n = count; return i }
		if game, _, ok := m.PickMap(m.RulesOf(card)); ok {
			out = append(out, game.MapGUID)
		}
	}
	return out
}

func choicesFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "matchmaking.json")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func missing(path string) bool {
	_, err := os.Stat(path)
	return os.IsNotExist(err)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// reloaded fails the test unless a matchmaker that starts from the file has the same pairs and settings as m.
func reloaded(t *testing.T, m *Matchmaker, card uint64) {
	t.Helper()
	next := New(&cardEnv{}, m.maps, m.rules, Settings{ModesPath: m.settings.ModesPath, MapSwaps: m.settings.MapSwaps})
	if !slices.Equal(next.Pairs(card), m.Pairs(card)) || !reflect.DeepEqual(next.Modes(), m.Modes()) {
		t.Errorf("the file gives card %#x\n%+v\nwant\n%+v", card, next.Modes(), m.Modes())
	}
}

func TestAnEventVariantIsPlayedOnceSwitchedOn(t *testing.T) {
	t.Parallel()
	m := withSwaps(t, Settings{ModesPath: choicesFile(t, "")})
	before := m.RulesOf(quickPlay)
	if !reflect.DeepEqual(before, m.rules[quickPlay]) {
		t.Error("a card without choices does not have the data's rules")
	}
	if slices.Contains(mapsToPick(m, quickPlay), hanamuraWinter) {
		t.Error("the variant is played before it is switched on")
	}
	must(t, m.SetPair(quickPlay, hanamuraWinter, 0, true))
	row, _ := m.Card(quickPlay)
	if got := counts(t, m, quickPlay); got != [2]int{20, 27} || !row.Changed {
		t.Errorf("%v pairs, changed %v; want 20 of 27 and changed", got, row.Changed)
	}
	picks := mapsToPick(m, quickPlay)
	if len(picks) != 20 || !slices.Contains(picks, hanamuraWinter) {
		t.Errorf("the maps to pick from are %x, want 20 with the variant", picks)
	}
	reloaded(t, m, quickPlay)
	if fresh := realRules(t); !reflect.DeepEqual(m.rules, fresh) || !reflect.DeepEqual(before, fresh[quickPlay]) {
		t.Error("a choice changed the loaded rules or a list given out before")
	}
}

// Catches: a choice for one mode that a choice for every mode hides, and one that stays when every mode is switched after it.
func TestAChoiceForOneModeCountsBeforeOneForEveryMode(t *testing.T) {
	t.Parallel()
	m, _ := cardsOver(t, headerInstall{}, twoModes(), Settings{ModesPath: choicesFile(t, "")})
	on := func() (out []string) {
		for _, p := range m.Pairs(quickPlay) {
			if p.On {
				out = append(out, p.ModeName)
			}
		}
		return out
	}
	must(t, m.SetPair(quickPlay, hanamura, 0, false))
	if got := on(); got != nil || len(m.RulesOf(quickPlay).Maps) != 0 {
		t.Errorf("on in %v after every mode was switched off", got)
	}
	must(t, m.SetPair(quickPlay, hanamura, modeAssault, true))
	if got := on(); !slices.Equal(got, []string{"Assault"}) || !reflect.DeepEqual(m.RulesOf(quickPlay).Maps, []MapRules{{hanamura, []uint64{modeAssault}}}) {
		t.Errorf("on in %v, want Assault alone", got)
	}
	before := m.Mode(quickPlay).Pairs
	must(t, m.SetPair(quickPlay, hanamura, 0, false))
	if got := m.Mode(quickPlay).Pairs; !slices.Equal(got, []PairSetting{{Map: guid.Format(hanamura)}}) || on() != nil {
		t.Errorf("the choices are %v, want one: off in every mode", got)
	}
	if len(before) != 2 || !before[1].On {
		t.Errorf("a list given out before changed to %v", before)
	}
	must(t, m.OnlyPair(quickPlay, hanamura, 0))
	if got := on(); !slices.Equal(got, []string{"Skirmish", "Assault"}) {
		t.Errorf("only the map, in every mode: on in %v", got)
	}
	must(t, m.OnlyPair(quickPlay, hanamura, modeSkirmish))
	if got := on(); !slices.Equal(got, []string{"Skirmish"}) {
		t.Errorf("only the map, in Skirmish: on in %v", got)
	}
	reloaded(t, m, quickPlay)
}

// Catches: a list of maps of which some are switched and one refused, and a refusal that writes the file.
func TestARefusedChangeChangesNothing(t *testing.T) {
	t.Parallel()
	path := choicesFile(t, "")
	m := withoutUprising(t, Settings{ModesPath: path})
	for name, change := range map[string]func() ([]uint64, error){
		"a menu scene in the list": func() ([]uint64, error) { return m.SetPairs(quickPlay, []uint64{hanamura, menuScene}, 0, false) },
		"an unknown card":          func() ([]uint64, error) { return m.SetPairs(1, nil, 0, true) },
		"only a menu scene":        func() ([]uint64, error) { return nil, m.OnlyPair(quickPlay, menuScene, 0) },
		"only, on an unknown card": func() ([]uint64, error) { return nil, m.OnlyPair(1, hanamura, 0) },
		"the Practice Range":       func() ([]uint64, error) { return m.SetPairs(quickPlay, []uint64{guidname.MapPracticeRange}, 0, true) },
		"off in a mode not played": func() ([]uint64, error) { return m.SetPairs(quickPlay, []uint64{hanamura}, modeHybrid, false) },
	} {
		if maps, err := change(); err == nil || maps != nil {
			t.Errorf("%s: %x, %v; want a nil list and an error", name, maps, err)
		}
	}
	must(t, m.ClearPairs(quickPlay)) // no choices: nothing to do
	must(t, m.ClearPairs(1))
	// "all" on a card with no map is no refusal, and no change either (F4 of #776)
	for _, on := range []bool{false, true} {
		if maps, err := m.SetPairs(scriptedCard, nil, 0, on); err != nil || maps == nil || len(maps) != 0 {
			t.Errorf("all maps of a card without any: %#v, %v; want an empty list", maps, err)
		}
	}
	if len(m.Modes()) != 0 || !missing(path) {
		t.Errorf("the settings are %+v, file missing %v; want none and no file", m.Modes(), missing(path))
	}
}

func TestAllMapsOfACardAreSwitchedAsOneChange(t *testing.T) {
	t.Parallel()
	m := withSwaps(t, Settings{ModesPath: choicesFile(t, "")})
	must(t, m.SetMode(quickPlay, 5, true))
	if !m.CanHost(quickPlay) {
		t.Fatal("Quick Play hosts nothing")
	}
	maps, err := m.SetPairs(quickPlay, nil, 0, false)
	if err != nil || len(maps) != 27 || counts(t, m, quickPlay) != [2]int{0, 27} || m.CanHost(quickPlay) || mapsToPick(m, quickPlay) != nil {
		t.Errorf("all off: %d maps, %v, %v pairs, hosts %v", len(maps), err, counts(t, m, quickPlay), m.CanHost(quickPlay))
	}
	var sorted []uint64
	for _, c := range m.MapChoices() {
		if g, _ := guid.Parse(c.GUID); slices.Contains(maps, g) {
			sorted = append(sorted, g)
		}
	}
	if !slices.Equal(maps, sorted) {
		t.Errorf("the maps %x are not in the catalog's order", maps)
	}
	assault, err := m.SetPairs(quickPlay, nil, modeAssault, true)
	if err != nil || len(assault) == 0 || len(assault) == 27 || counts(t, m, quickPlay)[0] != len(assault) || !m.CanHost(quickPlay) {
		t.Errorf("all in Assault: %d maps, %v, %v pairs on", len(assault), err, counts(t, m, quickPlay))
	}
	reloaded(t, m, quickPlay)
	if _, err := m.SetPairs(quickPlay, nil, 0, true); err != nil || counts(t, m, quickPlay) != [2]int{27, 27} {
		t.Errorf("all on: %v pairs, %v", counts(t, m, quickPlay), err)
	}
	if n := len(m.Mode(quickPlay).Pairs); n != 27 {
		t.Errorf("%d choices are stored, want one for each map", n)
	}
	if maps, err := m.SetPairs(quickPlay, []uint64{hanamura, hanamura}, 0, false); err != nil || !slices.Equal(maps, []uint64{hanamura}) {
		t.Errorf("a map named twice: %x, %v; want it once", maps, err)
	}
	if own := m.Mode(quickPlay); own.PlayersToStart != 5 || !own.FillRunning {
		t.Errorf("the card's other settings are %+v, want 5 players and fill", own)
	}
}

// Catches: a choice from an older server or an edited file that the card cannot play and that is not shown, is played, or cannot be
// taken away; and a choice compared as text, so that one written in small letters is doubled (F5 of #776).
func TestAnUnplayableChoiceIsShownAndCanBeTakenAway(t *testing.T) {
	t.Parallel()
	const saved = `{"0x6300000000000ED": {"players_to_start": 0, "fill_running": false, "pairs": [
		{"map": "0x0800000000000AF0", "on": true}, {"map": "800000000000af0", "mode": "230000000000016", "on": true},
		{"map": "no map", "on": true}, {"map": "0x800000000000165", "mode": "0x230000000000014", "on": false}, {"map": "0x0800000000000751", "on": false}]}}`
	load := func() *Matchmaker {
		return withSwaps(t, Settings{ModesPath: choicesFile(t, strings.ReplaceAll(saved, "0x6300000000000ED", "0x6300000000000ed"))})
	}
	shown := func(m *Matchmaker) (out []Pair) {
		for _, p := range m.Pairs(quickPlay) {
			if p.Unplayable {
				out = append(out, p)
			}
		}
		return out
	}
	m := load()
	pairs := m.Pairs(quickPlay)
	rows := shown(m)
	if len(pairs) != 29 || len(rows) != 2 || !slices.Equal(pairs[27:], rows) {
		t.Fatalf("%d pairs with the unplayable %+v, want 27 and after them two", len(pairs), rows)
	}
	if p := rows[0]; p.Map != guid.Format(menuScene) || p.MapName != "Menu/Paris" || p.Mode != "" || p.ModeName != "every mode" || !p.On || p.Why == "" {
		t.Errorf("the choice for every mode is shown as %+v", p)
	}
	if p := rows[1]; p.Map != guid.Format(menuScene) || p.Mode != guid.Format(modeHybrid) || p.ModeName != "Hybrid" || !p.On || p.Why == "" {
		t.Errorf("the choice for a mode is shown as %+v", p)
	}
	if got := counts(t, m, quickPlay); got != [2]int{18, 27} || slices.Contains(mapsToPick(m, quickPlay), menuScene) || slices.Contains(mapsToPick(m, quickPlay), hanamura) {
		t.Errorf("%v pairs, want 18 of 27, with neither the menu scene nor Hanamura to pick", got)
	}
	if err := m.SetPair(quickPlay, menuScene, 0, true); err == nil {
		t.Error("a menu scene can be switched on")
	}
	// By its mode: the choice for every mode stays. A playable pair written the same way is replaced where the new one goes, at the end.
	must(t, m.SetPair(quickPlay, menuScene, modeHybrid, false))
	must(t, m.SetPair(quickPlay, hanamura, modeAssault, true))
	want := []PairSetting{{Map: "0x0800000000000AF0", On: true}, {Map: "no map", On: true}, {Map: "0x0800000000000751"},
		{Map: guid.Format(menuScene), Mode: guid.Format(modeHybrid)}, {Map: guid.Format(hanamura), Mode: guid.Format(modeAssault), On: true}}
	if got := m.Mode(quickPlay).Pairs; !slices.Equal(got, want) || len(shown(m)) != 1 {
		t.Errorf("the choices are\n%+v\nwant\n%+v", got, want)
	}
	must(t, m.SetPair(quickPlay, menuScene, 0, false))
	if rows := shown(m); rows != nil {
		t.Errorf("still shown: %+v", rows)
	}

	m = load()
	if maps, err := m.SetPairs(quickPlay, nil, modeHybrid, false); err != nil || maps[len(maps)-1] != menuScene || len(shown(m)) != 1 {
		t.Errorf("all off in Hybrid: %x, %v; want the menu scene last and its other choice left", maps, err)
	}
	m = load()
	if maps, err := m.SetPairs(quickPlay, nil, 0, false); err != nil || len(maps) != 28 || maps[27] != menuScene || shown(m) != nil {
		t.Errorf("all off: %d maps, %v, still shown %+v; want 28 with the menu scene last", len(maps), err, shown(m))
	}
	m = load()
	if maps, err := m.SetPairs(quickPlay, nil, 0, true); err != nil || len(maps) != 27 || len(shown(m)) != 2 {
		t.Errorf("all on: %d maps, %v; want the 27 and the unplayable choices as they were", len(maps), err)
	}
}

func TestOnlyOneMapAndTheResetToTheData(t *testing.T) {
	t.Parallel()
	path := choicesFile(t, "")
	m := withSwaps(t, Settings{ModesPath: path})
	must(t, m.OnlyPair(quickPlay, hanamuraWinter, modeAssault))
	if got := counts(t, m, quickPlay); got != [2]int{1, 27} || !slices.Equal(mapsToPick(m, quickPlay), []uint64{hanamuraWinter}) {
		t.Errorf("%v pairs, picks %x; want the one", got, mapsToPick(m, quickPlay))
	}
	reloaded(t, m, quickPlay)
	if m.OnlyPair(quickPlay, hanamura, modeHybrid) == nil || counts(t, m, quickPlay)[0] != 1 {
		t.Error("a refused map changed the card")
	}
	must(t, m.ClearPairs(quickPlay))
	raw, err := os.ReadFile(path)
	if row, _ := m.Card(quickPlay); row.Changed || row.PairsOn != 19 || len(m.Modes()) != 0 || err != nil || strings.TrimSpace(string(raw)) != "{}" {
		t.Errorf("after the reset: %+v, settings %+v, file %q", row, m.Modes(), raw)
	}
}

// Catches: a change of a card's maps that loses its numbers or the bots switch, and one of the numbers that loses the maps.
func TestTheSettingsOfACardOutliveEachOther(t *testing.T) {
	t.Parallel()
	m := withSwaps(t, Settings{ModesPath: choicesFile(t, `{"0x6300000000000ED": {"players_to_start": 3, "fill_running": true, "fill_bots": true}}`)})
	numbers := func(what string, players int, fill bool) {
		t.Helper()
		if own := m.Mode(quickPlay); own.PlayersToStart != players || own.FillRunning != fill || !own.FillBots {
			t.Errorf("%s: %+v, want %d players, fill %v and the bots", what, own, players, fill)
		}
	}
	must(t, m.SetPair(quickPlay, hanamura, 0, false))
	numbers("SetPair", 3, true)
	must(t, m.OnlyPair(quickPlay, hanamuraWinter, 0))
	numbers("OnlyPair", 3, true)
	must(t, m.SetMode(quickPlay, 0, false))
	numbers("SetMode", 0, false)
	if counts(t, m, quickPlay)[0] != 1 {
		t.Error("SetMode lost the choices")
	}
	must(t, m.SetMode(quickPlay, 4, false))
	must(t, m.ClearPairs(quickPlay))
	numbers("ClearPairs", 4, false)
	reloaded(t, m, quickPlay)
	must(t, m.SetMode(quickPlay, 0, false))
	numbers("the bots switch alone", 0, false)

	must(t, m.SetPair(deathmatchCard, hanamura, 0, false))
	must(t, m.SetMode(deathmatchCard, 0, false))
	if own := m.Mode(deathmatchCard); len(own.Pairs) != 1 {
		t.Errorf("SetMode with nothing dropped the entry of a card with choices: %+v", own)
	}
}

// Catches: a form of the file that the servers before and after this code do not both read, and the choices of one Yeti Hunter card
// kept apart from the other's.
func TestTheFileKeepsItsFormAndTheYetiCardsShareIt(t *testing.T) {
	t.Parallel()
	const preferYeti, preferHunter = guidname.TypeCard | 0x5B, guidname.TypeCard | 0x4B
	const form = `{
  "0x63000000000004B": {
    "players_to_start": 0,
    "fill_running": false,
    "pairs": [
      {
        "map": "0x08000000000007FD",
        "on": false
      }
    ]
  },
  "0x6300000000000ED": {
    "players_to_start": 2,
    "fill_running": false,
    "pairs": [
      {
        "map": "0x08000000000006B5",
        "on": true
      },
      {
        "map": "0x0800000000000165",
        "mode": "0x0230000000000014",
        "on": false
      }
    ]
  }
}
`
	path := choicesFile(t, "")
	m := withSwaps(t, Settings{ModesPath: path})
	must(t, m.SetPair(preferYeti, guidname.MapNepalVillageWinter, 0, false))
	must(t, m.SetMode(quickPlay, 2, false))
	must(t, m.SetPair(quickPlay, hanamuraWinter, 0, true))
	must(t, m.SetPair(quickPlay, hanamura, modeAssault, false))
	if raw, err := os.ReadFile(path); err != nil || string(raw) != form {
		t.Errorf("the file is\n%s\n%v; want\n%s", raw, err, form)
	}
	for _, card := range []uint64{preferYeti, preferHunter} {
		if row, _ := m.Card(card); row.Card != guid.Format(card) || !row.Changed || row.PairsOn != 0 || m.CanHost(card) {
			t.Errorf("card %#x: %+v, want the shared choice", card, row)
		}
	}
	reloaded(t, m, quickPlay)
	reloaded(t, m, preferYeti)
}

// Catches: a failed write that is reported as a refusal, or that takes the change back.
func TestAChangeThatCannotBeWrittenIsInForce(t *testing.T) {
	t.Parallel()
	m := withSwaps(t, Settings{ModesPath: filepath.Join(t.TempDir(), "gone", "matchmaking.json")})
	if maps, err := m.SetPairs(quickPlay, []uint64{hanamura}, 0, false); err == nil || !slices.Equal(maps, []uint64{hanamura}) || counts(t, m, quickPlay)[0] != 18 {
		t.Errorf("%x, %v, %v pairs; want the map, the error and the change", maps, err, counts(t, m, quickPlay))
	}
	if err := m.OnlyPair(quickPlay, hanamura, 0); err == nil || counts(t, m, quickPlay)[0] != 1 {
		t.Errorf("OnlyPair: %v, %v pairs", err, counts(t, m, quickPlay))
	}
	if err := m.ClearPairs(quickPlay); err == nil || counts(t, m, quickPlay)[0] != 19 {
		t.Errorf("ClearPairs: %v, %v pairs", err, counts(t, m, quickPlay))
	}
}

// Catches: a change of one card that places the parties of every card again (F20 of #776), or of none.
func TestAChangePlacesThePartiesOfItsCardAgain(t *testing.T) {
	t.Parallel()
	const preferYeti, preferHunter = guidname.TypeCard | 0x5B, guidname.TypeCard | 0x4B
	m := withSwaps(t, Settings{})
	m.Schedule = func(time.Duration, func()) {} // the placing itself is not run: m.popping holds the cards it is asked for
	m.tickets = []*Ticket{{Party: &services.Party{}, Card: quickPlay}, {Party: &services.Party{}, Card: deathmatchCard}, {Party: &services.Party{}, Card: preferHunter}}
	for _, c := range []struct {
		name   string
		pool   uint64
		change func() error
	}{
		{"SetPairs", quickPlay, func() error { return m.SetPair(quickPlay, hanamura, 0, false) }},
		{"OnlyPair", deathmatchCard, func() error { return m.OnlyPair(deathmatchCard, hanamura, 0) }},
		{"ClearPairs", quickPlay, func() error { return m.ClearPairs(quickPlay) }},
		{"the other Yeti Hunter card", preferHunter, func() error { return m.SetPair(preferYeti, guidname.MapNepalVillageWinter, 0, true) }},
	} {
		clear(m.popping)
		must(t, c.change())
		if _, asked := m.popping[c.pool]; len(m.popping) != 1 || !asked {
			t.Errorf("%s: the parties of the cards %v are placed again, want those of %#x alone", c.name, m.popping, c.pool)
		}
	}
	clear(m.popping)
	must(t, m.SetMinimumPlayers(4))
	if len(m.popping) != 3 {
		t.Errorf("a new number for all cards places the parties of %v again, want all three", m.popping)
	}
}

func TestQueuedTellsTheCardThePlayerChose(t *testing.T) {
	t.Parallel()
	const preferYeti = guidname.TypeCard | 0x5B
	m := &Matchmaker{}
	if got := m.Queued(); got == nil || len(got) != 0 {
		t.Errorf("nobody searches: %#v, want an empty map", got)
	}
	m.tickets = []*Ticket{{Card: preferYeti, Members: []Member{{Account: &accounts.Account{ID: 5}}, {Account: &accounts.Account{ID: 6}}}}}
	if got := m.Queued(); len(got) != 2 || got[5] != preferYeti || got[6] != preferYeti {
		t.Errorf("queued %x, want both on the card they chose", got)
	}
}

// Catches: a matchmaker made without New (the package's own tests do) that breaks on what New works out.
func TestAMatchmakerWithoutNewHasNoPlayedMaps(t *testing.T) {
	t.Parallel()
	m := &Matchmaker{rules: twoModes()}
	if rules := m.RulesOf(quickPlay); !reflect.DeepEqual(rules, m.rules[quickPlay]) || m.mapChoices(rules.Maps, rules.Rulesets) != nil {
		t.Errorf("rules %+v", rules)
	}
}

func TestTheListingsAreSortedAndNeverNull(t *testing.T) {
	t.Parallel()
	m := withSwaps(t, Settings{})
	cards := m.Cards()
	key := func(c CardChoice) string {
		return strings.ToLower(strings.ReplaceAll(c.Name, " ", "")) + "\x00" + c.Card
	}
	if len(cards) != 190 || !slices.IsSortedFunc(cards, func(a, b CardChoice) int { return strings.Compare(key(a), key(b)) }) {
		t.Errorf("%d cards, want 190 sorted by name and GUID", len(cards))
	}
	must(t, m.SetPair(quickPlay, hanamura, 0, false))
	byMap := m.MapCards()
	want := map[uint64][]MapCard{}
	for _, c := range m.Cards() {
		card, _ := guid.Parse(c.Card)
		seen := map[uint64]int{}
		for _, p := range m.Pairs(card) {
			g, _ := guid.Parse(p.Map)
			i, ok := seen[g]
			if !ok {
				i = len(want[g])
				seen[g] = i
				want[g] = append(want[g], MapCard{Card: c.Card, Name: c.Name})
			}
			want[g][i].On = want[g][i].On || p.On
		}
	}
	if !reflect.DeepEqual(byMap, want) {
		t.Error("MapCards and the pairs of the cards differ")
	}
	if _, ok := byMap[menuScene]; ok || len(byMap) == 0 {
		t.Error("a map that no card plays has an entry")
	}
	if m.Competitive(quickPlay) || m.Competitive(1) || !m.Competitive(guidname.CardCompetitive6v6EliminationSeason1) {
		t.Error("the competitive flag is not the data's")
	}

	empty := New(&cardEnv{}, nil, nil, Settings{})
	for name, c := range map[string]struct {
		value any
		want  string
	}{
		"Cards": {empty.Cards(), "[]"}, "Pairs": {m.Pairs(1), "[]"}, "CardModes": {m.CardModes(1), "[]"}, "MapModes": {m.MapModes(menuScene), "[]"},
		"MapCards": {empty.MapCards(), "{}"}, "CannotPlay": {empty.CannotPlay(hanamura), "[]"},
	} {
		if raw, err := json.Marshal(c.value); err != nil || string(raw) != c.want {
			t.Errorf("%s with nothing in it is %s, %v; want %s", name, raw, err, c.want)
		}
	}
}

// Catches: a listing or a change that takes m.mu twice or in the wrong order with the state lock, and a race between them.
func TestTheListingsAndTheChangesRunAtOnce(t *testing.T) {
	t.Parallel()
	m, env := cardsOver(t, headerInstall{}, nil, Settings{MapSwaps: allSwaps(t)})
	within(t, 60*time.Second, func() {
		done := make(chan struct{})
		go func() {
			defer close(done)
			for range 20 {
				m.Cards()
				m.Pairs(quickPlay)
				m.MapCards()
			}
		}()
		for i := range 200 {
			env.state.Lock()
			if _, err := m.SetPairs(quickPlay, nil, 0, i%2 == 1); err != nil {
				t.Error(err)
			}
			if n := len(m.RulesOf(quickPlay).Maps); n != 27*(i%2) {
				t.Errorf("change %d: %d maps on", i, n)
			}
			env.state.Unlock()
		}
		<-done
	})
	if got := counts(t, m, quickPlay); got != [2]int{27, 27} {
		t.Errorf("%v pairs at the end, want all 27 on", got)
	}
}
