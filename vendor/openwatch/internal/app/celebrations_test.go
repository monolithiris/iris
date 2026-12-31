// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/jamgroups"
)

// wantEvent checks the event list and the challenge of an account.
func (r *adminRig) wantEvent(name string, events []string, challenge string, wins int) {
	r.t.Helper()
	p := r.profile(name)
	if !slices.Equal(p.Events, events) || p.Challenge != challenge || p.ChallengeWins != wins {
		r.t.Errorf("%s has the events %q and the challenge %q with %d wins, want %q and %q with %d", name, p.Events, p.Challenge, p.ChallengeWins,
			events, challenge, wins)
	}
}

const (
	week1 = "Tracer's Comic Challenge"
	week2 = "Symmetra's Restoration Challenge"
	week3 = "Kanezaka Challenge"
)

func TestEventSet(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha") // it never played
	var reply eventReply
	r.must(&reply, "event.set", "account", "Alpha", "event", " Halloween ")
	if want := (eventReply{Event: "halloween", Message: "Alpha's event is halloween"}); reply != want {
		t.Errorf("the reply is %+v, want %+v", reply, want)
	}
	r.wantEvent("Alpha", []string{"halloween"}, "", 0)
	r.refused([]string{"lunr", "openwatch admin events"}, "event.set", "account", "Alpha", "event", "lunr")
	r.refused(nil, "event.set", "account", "Alpha")
	r.wantEvent("Alpha", []string{"halloween"}, "", 0)
	r.must(&reply, "event.set", "account", "Alpha", "event", "off")
	if p := r.profile("Alpha"); p.Events == nil || len(p.Events) != 0 || reply.Message != "Alpha's event is off" {
		t.Errorf("the events are %#v and the message is %q", p.Events, reply.Message)
	}
	r.must(&reply, "event.set", "account", "Alpha", "event", "anniversary")
	if reply.Message != "Alpha's event is anniversary, challenge "+week1 {
		t.Errorf("the message is %q", reply.Message)
	}
}

// Catches: an act that makes an account of a name typed wrong.
func TestTheEventActsRefuseAnUnknownAccount(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	files := r.profileFiles()
	r.refused([]string{"Alhpa", "openwatch admin accounts"}, "event.set", "account", "Alhpa", "event", "lunar")
	r.refused([]string{"Alhpa"}, "event.greet", "account", "Alhpa")
	r.refused([]string{"Alhpa"}, "challenge.set", "account", "Alhpa", "challenge", "off")
	r.refused(nil, "event.set", "event", "lunar")
	if now := r.profileFiles(); !slices.Equal(now, files) {
		t.Errorf("the profiles folder has %v, before %v", now, files)
	}
}

func TestAChallengeGoesWithItsEvent(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	event := func(name string) { t.Helper(); r.must(nil, "event.set", "account", "Alpha", "event", name) }
	challenge := func(name, title string) {
		t.Helper()
		var reply string
		if r.must(&reply, "challenge.set", "account", "Alpha", "challenge", name); reply != "Alpha's challenge is "+title {
			t.Errorf("the answer is %q, want the title %q", reply, title)
		}
	}
	event("anniversary")
	r.wantEvent("Alpha", []string{"anniversary"}, week1, 0)
	challenge(" Remix_Symmetra ", week2)
	r.edit("Alpha", func(p *accounts.Profile) { p.ChallengeWins = 5 })
	event("anniversary") // the account's own challenge runs on
	r.wantEvent("Alpha", []string{"anniversary"}, week2, 5)
	challenge("remix_symmetra", week2)
	r.wantEvent("Alpha", []string{"anniversary"}, week2, 5)
	event("lunar")
	r.wantEvent("Alpha", []string{"lunar"}, "", 0)
	challenge("remix_symmetra", week2)
	r.edit("Alpha", func(p *accounts.Profile) { p.ChallengeWins = 5 })
	r.wantEvent("Alpha", []string{"anniversary"}, week2, 5)
	r.refused([]string{"remix_hanzo", "openwatch admin challenges"}, "challenge.set", "account", "Alpha", "challenge", "remix_hanzo")
	r.wantEvent("Alpha", []string{"anniversary"}, week2, 5)
	challenge("off", "off")
	r.wantEvent("Alpha", []string{"anniversary"}, "", 0)
}

func TestTheWeekOfAnEvent(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	set := []string{"account", "Alpha", "event", "anniversary", "week"}
	r.must(nil, "event.set", append(set, "3")...)
	r.wantEvent("Alpha", []string{"anniversary"}, week3, 0)
	r.edit("Alpha", func(p *accounts.Profile) { p.ChallengeWins = 5 })
	for _, week := range []string{"4", "two", "0", "-1"} {
		r.refused(nil, "event.set", append(set, week)...)
	}
	r.refused([]string{"0 weeks"}, "event.set", "account", "Alpha", "event", "lunar", "week", "1")
	r.refused([]string{"off"}, "event.set", "account", "Alpha", "event", "off", "week", "1")
	r.refused([]string{"3 weeks"}, "event.all", "event", "anniversary", "week", "4")
	r.wantEvent("Alpha", []string{"anniversary"}, week3, 5)
	r.must(nil, "event.set", append(set, " 2 ")...)
	r.wantEvent("Alpha", []string{"anniversary"}, week2, 0)
}

func (r *adminRig) templateEvents() []string {
	r.t.Helper()
	template, err := r.Registry.Template()
	if err != nil {
		r.t.Fatal(err)
	}
	return template.Events
}

func TestEventAll(t *testing.T) {
	r := newAdminRig(t)
	client := r.online("Alpha")
	r.player("Bravo", "Later")
	r.must(nil, "event.set", "account", "Bravo", "event", "lunar")
	client.Flush()
	var reply eventReply
	r.must(&reply, "event.all", "event", "winter")
	if want := (eventReply{Event: "winter", Message: "the event of 2 accounts and of new accounts is winter"}); reply != want {
		t.Errorf("the reply is %+v, want %+v", reply, want)
	}
	for _, name := range []string{"Alpha", "Bravo", "Later"} { // Later has its first profile from now
		r.wantEvent(name, []string{"winter"}, "", 0)
	}
	if got := r.templateEvents(); !slices.Equal(got, []string{"winter"}) {
		t.Errorf("new accounts get the events %q", got)
	}
	client.Expect(jamgroups.Events, 38900)
	client.Expect(jamgroups.Events, 38901)
}

// Catches: an event.all that stops at a failed save without saying which accounts have the event, and that new ones have it.
func TestEventAllStopsAtAFailedSave(t *testing.T) {
	r := newAdminRig(t)
	for _, name := range []string{"Ana", "Bea", "Cid"} {
		r.player(name)
		r.must(nil, "event.set", "account", name, "event", "lunar")
	}
	restore := r.blockWrites(filepath.Join(r.Dir, "profiles", "Bea.json"))
	r.refused([]string{`"Bea"`, "1 of 3", "Ana", "new accounts have"}, "event.all", "event", "winter")
	for name, want := range map[string]string{"Ana": "winter", "Bea": "lunar", "Cid": "lunar"} {
		r.wantEvent(name, []string{want}, "", 0)
	}
	if got := r.templateEvents(); !slices.Equal(got, []string{"winter"}) {
		t.Errorf("new accounts get the events %q", got)
	}
	restore()
	r.must(nil, "event.all", "event", "winter")
	r.wantEvent("Cid", []string{"winter"}, "", 0)
	r.edit("Ana", func(p *accounts.Profile) { p.Events[0] = "halloween" })
	r.wantEvent("Cid", []string{"winter"}, "", 0) // the accounts share no list
}

// Catches: a live profile that keeps a change its file never got.
func TestAnEventThatCannotBeSavedIsNotSet(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	account := r.edit("Alpha", func(p *accounts.Profile) { p.Events, p.GreetedEvents = []string{"lunar"}, []int{0x105, 0xEB} })
	before := r.profile("Alpha")
	r.blockWrites(account.Path)
	for _, act := range [][]string{{"event.set", "event", "anniversary"}, {"event.greet"}, {"challenge.set", "challenge", "remix_tracer"}} {
		r.refused([]string{"unchanged"}, act[0], append([]string{"account", "Alpha"}, act[1:]...)...)
		if after := r.profile("Alpha"); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s failed and changed the live profile", act[0])
		}
	}
}

func TestAnEventGreetsAgain(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	greeted := func(event string, celebrations ...int) {
		t.Helper()
		r.edit("Alpha", func(p *accounts.Profile) { p.Events, p.GreetedEvents = eventsOf(event), celebrations })
	}
	left := func(want ...int) {
		t.Helper()
		if got := r.profile("Alpha").GreetedEvents; !slices.Equal(got, want) {
			t.Errorf("the greeted celebrations are %X, want %X", got, want)
		}
	}
	greeted("lunar", 0x105, 0xEB)
	var reply string
	r.must(&reply, "event.greet", "account", "Alpha")
	if !strings.Contains(reply, "Alpha's event greets again") || !strings.Contains(reply, "loot box") {
		t.Errorf("the answer is %q", reply)
	}
	left(0xEB)
	greeted("ow2_credits", 0x123)
	r.must(&reply, "event.greet", "account", "Alpha")
	if strings.Contains(reply, "loot box") {
		t.Errorf("an event without a loot box answers %q", reply)
	}
	left()
	for _, event := range []string{"", "cassidy", "0x105"} {
		greeted(event, 0xF7, 0x105)
		r.refused(nil, "event.greet", "account", "Alpha")
		left(0xF7, 0x105)
	}
}

func eventsOf(event string) []string {
	if event == "" {
		return []string{}
	}
	return []string{event}
}

func TestTheListOfEvents(t *testing.T) {
	r := newAdminRig(t)
	rows := func(args ...string) []map[string]any {
		t.Helper()
		var list []map[string]any
		r.must(&list, "events", args...)
		if len(list) != 15 {
			t.Fatalf("%d events, want 15", len(list))
		}
		return list
	}
	plain := rows()
	if want := map[string]any{"name": "lunar", "celebration": "0x105", "resource_key": "0x188", "greets": true, "available": true,
		"active": false}; !reflect.DeepEqual(plain[1], want) {
		t.Errorf("lunar is %v, want %v", plain[1], want)
	}
	if want := map[string]any{"name": "goodbye", "celebration": "0x128", "greets": false, "available": true,
		"active": false}; !reflect.DeepEqual(plain[0], want) {
		t.Errorf("goodbye is %v, want %v", plain[0], want)
	}
	for _, row := range rows("fields", "all") {
		cards, hasCards := row["cards"].([]any)
		swaps, hasSwaps := row["map_swaps"].([]any)
		if !hasCards || !hasSwaps {
			t.Errorf("%v has the cards %v and the map swaps %v", row["name"], row["cards"], row["map_swaps"])
		}
		switch row["name"] {
		case "goodbye":
			if len(cards)+len(swaps) != 0 {
				t.Errorf("goodbye has the cards %v and the map swaps %v", cards, swaps)
			}
		case "lunar":
			last := map[string]any{"card": "0x06300000000001C3", "name": r.srv.mm.CardName(0x06300000000001C3), "group": 2.0}
			if len(cards) != 4 || !reflect.DeepEqual(cards[3], last) || cards[2].(map[string]any)["group"] != 1.0 || len(swaps) != 4 {
				t.Errorf("lunar has the cards %v and %d map swaps", cards, len(swaps))
			}
			first := swaps[0].(map[string]any)
			if first["base"] != "0x0800000000000662" || first["variant"] != "0x08000000000006B7" || first["base_name"] == "" || first["variant_name"] == "" {
				t.Errorf("lunar's first map swap is %v", first)
			}
		}
	}
	if _, asked := rows("fields", "cards")[0]["map_swaps"]; asked {
		t.Error("the map swaps come unasked")
	}
	r.refused([]string{"cards", "map_swaps"}, "events", "fields", "x")

	r.must(nil, "event.all", "event", "lunar")
	for _, row := range rows() {
		if row["active"] != (row["name"] == "lunar") {
			t.Errorf("new accounts get lunar, and %v says active %v", row["name"], row["active"])
		}
	}
}

func TestTheListOfChallenges(t *testing.T) {
	r := newAdminRig(t)
	var rows []challengeRow
	r.must(&rows, "challenges")
	want := []challengeRow{{"remix_tracer", week1, "0x119", 9, "anniversary"}, {"remix_symmetra", week2, "0x11A", 9, "anniversary"},
		{"remix_kanezaka", week3, "0x11B", 9, "anniversary"}}
	if !slices.Equal(rows, want) {
		t.Errorf("the challenges are %+v, want %+v", rows, want)
	}
}

// Every value is one that the act which sets it takes.
func TestTheFieldsOfAnAccount(t *testing.T) {
	all := map[string]bool{"event": true, "challenge": true, "side": true, "balance": true}
	p := accounts.New()
	if got := profileFields(p, all); got.Event != "off" || got.Challenge != "off" || got.Side != "none" || got.Balance == nil {
		t.Errorf("a new profile has the fields %+v", got)
	}
	if text, err := json.Marshal(profileFields(p, map[string]bool{})); err != nil || string(text) != "{}" {
		t.Errorf("with no field asked for the row gets %s (%v)", text, err)
	}
	p.Events, p.Challenge, p.Side = []string{" Edition_2019 "}, week3, "defend"
	if got := profileFields(p, all); got.Event != "edition_2019" || got.Challenge != "remix_kanezaka" || got.Side != "defend" {
		t.Errorf("the fields are %+v", got)
	}
	p.Events, p.Side = []string{""}, "left"
	if got := profileFields(p, all); got.Event != "off" || got.Side != "none" {
		t.Errorf("the fields are %+v", got)
	}
}
