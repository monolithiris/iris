// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
	"openwatch/internal/lobby/matchmaker"
)

const notKeptText = "set, but not kept for the next start"

type shownCard struct {
	Card  cardRow
	Pairs []matchmaker.Pair
}

// pairsOf are the pairs of Quick Play, and with a map only that map's that can be played.
func (r *adminRig) pairsOf(mapID string) (pairs []matchmaker.Pair) {
	r.t.Helper()
	var reply shownCard
	r.must(&reply, "card", "card", guid.Format(guidname.CardQuickPlay))
	for _, p := range reply.Pairs {
		if mapID == "" || p.Map == mapID && !p.Unplayable {
			pairs = append(pairs, p)
		}
	}
	return pairs
}

// twoMaps are the GUIDs and names of two maps of Quick Play.
func (r *adminRig) twoMaps() (a, b matchmaker.Pair) {
	r.t.Helper()
	pairs := r.pairsOf("")
	a = pairs[0]
	for _, p := range pairs {
		if p.Map != a.Map && !p.Unplayable {
			return a, p
		}
	}
	r.t.Fatal("Quick Play has one map")
	return
}

func on(pairs []matchmaker.Pair) (n int) {
	for _, p := range pairs {
		if p.On {
			n++
		}
	}
	return n
}

func TestMatchSet(t *testing.T) {
	r := newAdminRig(t)
	card := guid.Format(guidname.CardQuickPlay)
	for _, c := range [][]string{{"players", "65"}, {"players", "-1"}, {"players", "x"}, {}, {"players", "2", "fill", "on"},
		{"players", "2", "card", card, "fill", "x"}, {"players", "2", "card", "No Such Card"}} {
		r.refused(nil, "match.set", c...)
	}
	r.must(nil, "match.set", "players", " 4 ")
	r.must(nil, "match.set", "players", "1", "card", strings.ToLower(card), "fill", "ON")
	var reply matchReply
	r.must(&reply, "match")
	if reply.PlayersToStart != 4 || len(reply.Cards) != 1 || reply.Cards[0].Card != card || reply.Cards[0].PlayersToStart != 1 || !reply.Cards[0].FillRunning {
		t.Errorf("the numbers are %+v", reply)
	}
	r.must(nil, "match.set", "players", "0", "card", card, "fill", "off")
	if got := r.must(nil, "match"); got != `{"players_to_start":4,"cards":[]}` {
		t.Errorf("after the card's own numbers are gone: %s", got)
	}
	r.blockWrites(r.srv.kept.path)
	r.refused([]string{notKeptText}, "match.set", "players", "7")
	r.blockWrites(filepath.Join(r.paths.Local, "matchmaking.json"))
	r.refused([]string{notKeptText}, "match.set", "players", "3", "card", card)
	r.must(&reply, "match")
	if reply.PlayersToStart != 7 || reply.Cards[0].PlayersToStart != 3 {
		t.Errorf("after the failed writes: %+v", reply)
	}
}

func TestCardShowsRowsPairsOrBoth(t *testing.T) {
	r := newAdminRig(t)
	var rows struct{ Cards []map[string]json.RawMessage }
	r.must(&rows, "card")
	count := len(rows.Cards)
	if count < 100 || rows.Cards[0]["pair_list"] != nil {
		t.Errorf("%d cards, the first is %s", count, rows.Cards[0])
	}
	r.must(&rows, "card", "card", " All ")
	withPairs := 0
	for _, c := range rows.Cards {
		if c["pair_list"] != nil {
			withPairs++
		}
	}
	if len(rows.Cards) != count || withPairs < 100 {
		t.Errorf("%d of %d cards list their pairs", withPairs, len(rows.Cards))
	}
	var one shownCard
	r.must(&one, "card", "card", guid.Format(guidname.CardQuickPlay))
	if one.Card.Pairs != len(one.Pairs) || one.Card.PairsOn != on(one.Pairs) || one.Card.Name == "" || one.Card.Pairs == 0 {
		t.Errorf("Quick Play is %+v with %d pairs", one.Card, len(one.Pairs))
	}
	r.refused(nil, "card", "card", "No Such Card")
	r.refused([]string{"hostable_why"}, "card", "fields", "size")
	r.must(&one, "card", "card", guid.Format(guidname.CardQuickPlay), "fields", "all")
	if len(one.Card.Modes) == 0 || one.Card.Competitive == nil || *one.Card.Competitive || one.Card.Shown == "" || one.Card.Live == nil || !*one.Card.Live || one.Card.HostableWhy == nil {
		t.Errorf("Quick Play with every field is %+v", one.Card)
	}
	r.must(&rows, "card", "fields", "hostable_why")
	for _, c := range rows.Cards {
		if c["hostable_why"] == nil || c["modes"] != nil {
			t.Fatalf("a field that was asked for is missing, or one that was not is there: %s", c)
		}
	}
}

func TestCardMaps(t *testing.T) {
	r := newAdminRig(t)
	card := guid.Format(guidname.CardQuickPlay)
	a, b := r.twoMaps()
	set := func(state, maps string, more ...string) (reply cardChange) {
		t.Helper()
		r.must(&reply, "card.maps", append([]string{"card", card, "state", state, "map", maps}, more...)...)
		return reply
	}
	reply := set("Off", a.MapName)
	if reply.Map != a.Map || reply.Maps != nil || reply.On || on(r.pairsOf(a.Map)) != 0 || on(r.pairsOf(b.Map)) == 0 || !strings.Contains(reply.Message, a.MapName) {
		t.Errorf("one map off: %+v", reply)
	}
	reply = set("off", a.Map+" ; "+b.Map)
	if reply.Map != "" || !slices.Equal(reply.Maps, []string{a.Map, b.Map}) || on(r.pairsOf(b.Map)) != 0 || !strings.Contains(reply.Message, "2 maps") {
		t.Errorf("two maps off: %+v", reply)
	}
	set("on", b.Map, "mode", b.Mode)
	if got := on(r.pairsOf(b.Map)); got != 1 {
		t.Errorf("%d pairs of a map that was switched on in one mode", got)
	}
	before := r.pairsOf("")
	for _, maps := range []string{a.Map + ";;" + b.Map, a.Map + ";" + strings.ToLower(a.Map), "", ";", a.Map + ";No Such Map", a.Map + ";" + r.sceneMap()} {
		r.refused(nil, "card.maps", "card", card, "state", "on", "map", maps)
	}
	r.refused(nil, "card.maps", "card", card, "state", "maybe", "map", a.Map)
	r.refused(nil, "card.maps", "state", "off", "map", a.Map) // one card of the table has no name, and nobody means it
	r.refused(nil, "card.maps", "card", card, "state", "on", "map", a.Map, "mode", "No Such Mode")
	if !slices.Equal(r.pairsOf(""), before) {
		t.Error("a refusal switched a pair")
	}
	if reply = set("on", "ALL"); len(reply.Maps) < 10 || on(r.pairsOf("")) != len(r.pairsOf("")) {
		t.Errorf("all maps on: %+v", reply)
	}
	r.must(nil, "card.reset", "card", card)
	if got := r.must(nil, "match"); got != `{"players_to_start":0,"cards":[]}` {
		t.Errorf("after the reset: %s", got)
	}
	r.must(nil, "card.reset", "card", card) // it has no choices now
}

// sceneMap is a map that the game plays in no mode.
func (r *adminRig) sceneMap() string {
	r.t.Helper()
	for _, m := range r.srv.mm.MapChoices() {
		if id, _ := guid.Parse(m.GUID); len(r.srv.mm.MapModes(id)) == 0 {
			return m.GUID
		}
	}
	r.t.Fatal("the game plays every map")
	return ""
}

// Catches: a change of a card that holds but was not written, answered as done or as refused.
func TestCardChoicesThatCannotBeWrittenHoldUntilTheEnd(t *testing.T) {
	r := newAdminRig(t)
	card := guid.Format(guidname.CardQuickPlay)
	a, b := r.twoMaps()
	r.blockWrites(filepath.Join(r.paths.Local, "matchmaking.json"))
	r.refused([]string{notKeptText}, "card.maps", "card", card, "state", "off", "map", a.Map)
	if on(r.pairsOf(a.Map)) != 0 {
		t.Error("the map is still on")
	}
	r.refused([]string{notKeptText}, "card.only", "card", card, "map", b.Map, "mode", b.Mode)
	if on(r.pairsOf("")) != 1 || on(r.pairsOf(b.Map)) != 1 {
		t.Errorf("%d pairs are on, want the one of %s", on(r.pairsOf("")), b.MapName)
	}
	if text := r.refused(nil, "card.only", "card", card, "map", r.sceneMap()); strings.Contains(text, "not kept") {
		t.Errorf("a refusal reads like a change: %q", text)
	}
	r.refused([]string{"but not kept for the next start"}, "card.reset", "card", card)
	if on(r.pairsOf("")) < 2 {
		t.Error("the card still plays one pair after the reset")
	}
}

func TestCardOnly(t *testing.T) {
	r := newAdminRig(t)
	card := guid.Format(guidname.CardQuickPlay)
	_, b := r.twoMaps()
	var reply cardChange
	r.must(&reply, "card.only", "card", card, "map", b.Map, "mode", b.ModeName)
	if reply.Map != b.Map || reply.Mode != b.Mode || !reply.On || on(r.pairsOf("")) != 1 {
		t.Errorf("one mode: %+v, %d pairs on", reply, on(r.pairsOf("")))
	}
	reply = cardChange{}
	r.must(&reply, "card.only", "card", card, "map", b.Map)
	if reply.Mode != "" || on(r.pairsOf("")) != len(r.pairsOf(b.Map)) {
		t.Errorf("every mode: %+v, %d pairs on", reply, on(r.pairsOf("")))
	}
}

func TestMaps(t *testing.T) {
	r := newAdminRig(t)
	var reply struct {
		Maps         []map[string]json.RawMessage
		PictureError string `json:"picture_error"`
	}
	r.must(&reply, "maps")
	if len(reply.Maps) < 50 || len(reply.Maps[0]) != 2 {
		t.Errorf("%d maps, the first is %s", len(reply.Maps), reply.Maps[0])
	}
	r.must(&reply, "maps", "fields", "all")
	for _, m := range reply.Maps {
		if m["modes"] == nil || m["cards"] == nil || m["picture"] != nil {
			t.Fatalf("a map with every field and no install is %s", m)
		}
	}
	if reply.PictureError == "" {
		t.Error("nothing says why there are no pictures")
	}
	r.refused([]string{"modes, cards, picture"}, "maps", "fields", "size")
}

func (r *adminRig) arcadeSlots() []arcadeSlot {
	r.t.Helper()
	var reply arcadeReply
	r.must(&reply, "arcade")
	if len(reply.Slots) != 7 || reply.Capacity != 7 || reply.Account != "template" {
		r.t.Fatalf("the Arcade is %+v", reply)
	}
	return reply.Slots
}

func TestArcadeSet(t *testing.T) {
	r := newAdminRig(t)
	client := r.online("Alpha")
	first := r.arcadeSlots()[0]
	scene := guid.Format(guidname.MapTempleOfAnubis)
	for _, c := range [][2]string{{"0", "none"}, {"8", "none"}, {"x", "none"}, {"", "none"}, {"1", scene}, {"1", "No Such Card"}, {"1", ""}} {
		r.refused(nil, "arcade.set", "slot", c[0], "group", c[1])
	}
	client.Flush()
	type change struct {
		Slot, Pushed int
		Group, Name  string
		MovedFrom    int `json:"moved_from"`
		Relogin      *bool
		Message      string
		Note         string
	}
	var reply change
	text := r.must(&reply, "arcade.set", "slot", "2", "group", "None")
	if reply.Slot != 2 || reply.Pushed != 1 || reply.Relogin == nil || *reply.Relogin || strings.Contains(text, `"group"`) || reply.Note == "" {
		t.Errorf("an empty slot: %s", text)
	}
	if s := r.arcadeSlots()[1]; s.Group != "" || s.Why != content.WhyOperator || s.Own == nil {
		t.Errorf("slot 2 is %+v", s)
	}
	if len(client.Flush()) == 0 {
		t.Error("the connected player was sent nothing")
	}
	reply = change{}
	r.must(&reply, "arcade.set", "slot", "2", "group", first.Group)
	if s := r.arcadeSlots()[1]; reply.Group != first.Group || s.Group != first.Group || s.Why != content.WhyOperator {
		t.Errorf("the group of slot 1 in slot 2: %+v, %+v", reply, s)
	}
	reply = change{}
	r.must(&reply, "arcade.set", "slot", "3", "group", first.Group)
	if reply.MovedFrom != 2 || r.arcadeSlots()[2].Group != first.Group || !strings.Contains(reply.Message, "slot 2") {
		t.Errorf("a group that moves: %+v", reply)
	}
	if text = r.must(nil, "arcade.reset", "slot", "3"); !strings.Contains(text, `"reset":1`) || !strings.Contains(text, `"slot":3`) {
		t.Errorf("the reset of a slot: %s", text)
	}
	if text = r.must(nil, "arcade.reset"); strings.Contains(text, `"reset"`) || !strings.Contains(text, `"message"`) {
		t.Errorf("a reset without choices: %s", text)
	}
	if s := r.arcadeSlots()[0]; s.Group != first.Group || s.Why == content.WhyOperator {
		t.Errorf("slot 1 after the reset is %+v", s)
	}
}

// Catches: players who are not sent a choice that holds, because it could not be written.
func TestAnArcadeChoiceThatCannotBeWrittenIsShownAllTheSame(t *testing.T) {
	r := newAdminRig(t)
	client := r.online("Alpha")
	client.Flush()
	restore := r.blockWrites(r.srv.kept.path)
	r.refused([]string{notKeptText}, "arcade.set", "slot", "2", "group", "none")
	if len(client.Flush()) == 0 {
		t.Error("the connected player was sent nothing")
	}
	if s := r.arcadeSlots()[1]; s.Why != content.WhyOperator {
		t.Errorf("slot 2 is %+v", s)
	}
	restore()
	r.must(nil, "arcade.reset")
}

func TestArcadeOfAnAccount(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	var reply arcadeReply
	r.must(&reply, "arcade", "account", "Alpha", "fields", "all")
	groups := map[string]bool{}
	for _, c := range reply.Candidates {
		groups[strings.SplitN(c.Source, ":", 2)[0]] = true
		if c.Slot != 0 && reply.Slots[c.Slot-1].Group != c.Group {
			t.Errorf("%s says it is in slot %d, which has %s", c.Name, c.Slot, reply.Slots[c.Slot-1].Name)
		}
	}
	if reply.Account != "Alpha" || reply.Event != "off" || !groups["card"] || !groups["event"] || len(groups) < 4 {
		t.Errorf("account %q, event %q, sources %v", reply.Account, reply.Event, groups)
	}
	r.refused([]string{"all"}, "arcade", "fields", "slots")
}

func TestSeason(t *testing.T) {
	r := newAdminRig(t)
	client := r.online("Alpha")
	var reply seasonReply
	text := r.must(&reply, "season")
	if reply.Season.Season != content.DefaultSeason || reply.Default != content.DefaultSeason || !reply.Season.Current || reply.Season.Card.Record != recordData {
		t.Errorf("the season is %+v", reply.Season)
	}
	if reply.Install == "" || reply.Season.Card.Name.Text != "" || strings.Contains(text, "null") {
		t.Errorf("without an install: %q, name %q", reply.Install, reply.Season.Card.Name.Text)
	}
	good, without := 0, 0
	for _, c := range reply.Choices {
		switch {
		case c.Record == recordNone:
			without = c.Season
		case !c.Current:
			good = c.Season
		}
	}
	if good == 0 || without == 0 {
		t.Fatalf("the choices are %+v", reply.Choices)
	}
	for _, n := range []int{99, without} {
		r.refused(nil, "season.set", "season", itoa(n))
	}
	r.refused(nil, "season.set", "season", "x")
	client.Flush()
	for _, n := range []int{good, good} { // the second time it runs already
		var set struct {
			Season  seasonRow
			Pushed  int
			Message string
		}
		r.must(&set, "season.set", "season", itoa(n))
		if set.Season.Season != n || set.Pushed != 1 || set.Message == "" || r.srv.lobby.Content.Ranked.Current().Number != n {
			t.Errorf("season %d: %+v", n, set)
		}
	}
	if len(client.Flush()) == 0 {
		t.Error("the connected player was sent nothing")
	}
	r.blockWrites(r.srv.kept.path)
	r.refused([]string{notKeptText}, "season.set", "season", itoa(content.DefaultSeason))
	if n := r.srv.lobby.Content.Ranked.Current().Number; n != content.DefaultSeason {
		t.Errorf("season %d runs after the failed write", n)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// Catches: a season shown as runnable although the record of its open queue card is missing.
func TestASeasonsRecordIsTheWorstOfItsCards(t *testing.T) {
	for _, c := range []struct{ main, open, want string }{
		{recordData, "", recordData}, {recordData, recordNone, recordNone}, {recordNone, recordData, recordNone},
		{recordInstall, recordData, recordInstall}, {recordData, recordInstall, recordInstall}, {recordInstall, recordNone, recordNone},
	} {
		r := seasonRecords{main: cardRecord{from: c.main}, open: cardRecord{from: c.open}}
		if got := r.from(); got != c.want {
			t.Errorf("%s and %s: %s, want %s", c.main, c.open, got, c.want)
		}
	}
}

func TestTheKeptSeasonRunsAgain(t *testing.T) {
	r := newAdminRig(t)
	ranked := r.srv.lobby.Content.Ranked
	running := func() int { return ranked.Current().Number }
	for _, n := range []int{0, content.DefaultSeason} {
		r.srv.restoreSeason(n, r.Log)
		if running() != content.DefaultSeason || strings.Contains(r.Log.Text(), "!") {
			t.Errorf("restoring %d: season %d runs, the log is %s", n, running(), r.Log.Text())
		}
	}
	r.srv.restoreSeason(3, r.Log)
	if running() != 3 {
		t.Errorf("season %d runs, want 3", running())
	}
	if err := ranked.Choose(content.DefaultSeason, func(uint64) (catalog.SeasonCard, bool, error) { return catalog.SeasonCard{}, false, nil }); err != nil {
		t.Fatal(err)
	}
	r.srv.restoreSeason(99, r.Log)
	if running() != content.DefaultSeason || !strings.Contains(r.Log.Text(), "! The competitive season 99 kept from the last run cannot run") {
		t.Errorf("season %d runs, the log is %s", running(), r.Log.Text())
	}
}
