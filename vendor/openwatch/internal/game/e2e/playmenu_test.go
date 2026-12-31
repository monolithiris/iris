// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"path/filepath"
	"slices"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// menuLobby is a lobby with a matchmaker for tests of what the menus show. It needs no game install: no match is made.
func menuLobby(t *testing.T) *lobbytest.Harness {
	t.Helper()
	data := testutil.DataDir(t)
	maps, err := catalog.LoadGameMaps(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := matchmaker.LoadRules(filepath.Join(data, "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	return lobbytest.New(t, data, func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), maps, rules, matchmaker.Settings{})
		s.Matchmaker = mm
		handlers.Register(s, mm)
	})
}

// menuLogin logs an account in, with a fixed date and the events, and gives the messages of its login. patched: the client's
// install has the add-on's change.
func menuLogin(t *testing.T, h *lobbytest.Harness, name string, patched bool, events ...string) (*lobbytest.Client, []lobbytest.Received) {
	t.Helper()
	account, err := h.Registry.Get(name)
	if err != nil {
		t.Fatal(err)
	}
	account.Profile.ServerDate, account.Profile.Events = "2022-02-01", events
	if err := account.Save(); err != nil {
		t.Fatal(err)
	}
	client := h.LoginPatched(name, patched)
	testutil.WaitFor(t, name+" logged in", func() bool {
		s := h.Server.SessionOf(account.ID)
		return s != nil && s.LoggedIn()
	})
	return client, client.Flush()
}

// bodies are the values of the messages of one kind, in the order they came.
func bodies(t *testing.T, got []lobbytest.Received, crc, id uint32) []jamcodec.Message {
	t.Helper()
	var out []jamcodec.Message
	for _, m := range got {
		if m.Err != nil {
			t.Fatalf("a message could not be decoded: %v", m.Err)
		}
		if m.CRC == crc && m.ID == id {
			out = append(out, m.Value)
		}
	}
	return out
}

// only is the value of the one message of a kind.
func only(t *testing.T, got []lobbytest.Received, crc, id uint32) jamcodec.Message {
	t.Helper()
	all := bodies(t, got, crc, id)
	if len(all) != 1 {
		t.Fatalf("%d messages %08X/%d, want one", len(all), crc, id)
	}
	return all[0]
}

// firstFields are the values of the field +0x0 of a list's entries.
func firstFields(m jamcodec.Message, list string) []uint64 {
	var out []uint64
	for _, e := range jamcodec.ListAt(m, list) {
		entry, _ := e.(jamcodec.Message)
		out = append(out, jamcodec.UintAt(entry, "+0x0"))
	}
	return out
}

// arcadeCards are the cards of the Arcade a client was sent (39802), after a check that each has its dates and its load.
func arcadeCards(t *testing.T, got []lobbytest.Received) []uint64 {
	t.Helper()
	lists, _ := only(t, got, jamgroups.Arcade, 39802)["+0x78"].(jamcodec.Message)
	cards := firstFields(lists, "+0x0")
	if dates := firstFields(only(t, got, jamgroups.Arcade, 39810), "+0x78"); !slices.Equal(dates, cards) {
		t.Errorf("the dates are of the cards %X, want %X", dates, cards)
	}
	if loads := firstFields(only(t, got, jamgroups.Arcade, 39804), "+0x78"); !slices.Equal(loads, cards) {
		t.Errorf("the loads are of the cards %X, want %X", loads, cards)
	}
	return cards
}

func TestAnOperatorsArcadeReachesTheClient(t *testing.T) {
	h := menuLobby(t)
	client, login := menuLogin(t, h, "Alpha", false)
	before := arcadeCards(t, login)
	if len(before) != 7 || len(slices.Compact(slices.Sorted(slices.Values(before)))) != 7 {
		t.Fatalf("the login lists the cards %X", before)
	}
	arcade := h.Server.Content.Arcade
	for _, step := range []struct {
		name   string
		change func() error
		want   []uint64
	}{
		{"a group in the last slot", func() error { _, _, err := arcade.Choose(7, 0x1A3); return err },
			append(slices.Clone(before[:6]), guidname.TypeCard|0x1A3, guidname.TypeCard|0x25, guidname.TypeCard|0x10C)},
		{"an empty first slot", func() error { _, _, err := arcade.Choose(1, 0); return err },
			append(slices.Clone(before[1:6]), guidname.TypeCard|0x1A3, guidname.TypeCard|0x25, guidname.TypeCard|0x10C)},
		{"no choice", func() error { _, err := arcade.Reset(0); return err }, before},
	} {
		h.Server.LockState()
		err := step.change()
		for _, s := range h.Server.Sessions() {
			s.PushState(nil)
		}
		h.Server.UnlockState()
		if err != nil {
			t.Fatal(err)
		}
		if got := arcadeCards(t, client.Flush()); !slices.Equal(got, step.want) {
			t.Errorf("%s: the cards are %X, want %X", step.name, got, step.want)
		}
	}
}

// A built-in seasonal event sends its celebration record, greeting, and event Arcade cards at login.
func TestABuiltInEventReachesTheClient(t *testing.T) {
	h := menuLobby(t)
	menu := func(name string, events ...string) (records, greetings, cards []uint64) {
		t.Helper()
		_, login := menuLogin(t, h, name, false, events...)
		for _, e := range jamcodec.ListAt(only(t, login, jamgroups.Events, 38900), "+0x78") {
			record, _ := e.(jamcodec.Message)
			records = append(records, jamcodec.UintAt(record, "+0x40"))
		}
		for _, m := range bodies(t, login, jamgroups.Events, 38901) {
			record, _ := m["+0x78"].(jamcodec.Message)
			greetings = append(greetings, jamcodec.UintAt(record, "+0x40"))
		}
		return records, greetings, arcadeCards(t, login)
	}
	plainRecords, plainGreetings, plain := menu("Plain")
	if len(plainRecords) != 0 || len(plainGreetings) != 0 {
		t.Errorf("Plain: records %X, greetings %X, want none", plainRecords, plainGreetings)
	}
	const lunar2022 = guidname.TypeCelebration | 0x105
	records, greetings, lunar := menu("Lunar", "lunar")
	if !slices.Equal(records, []uint64{lunar2022}) || !slices.Equal(greetings, []uint64{lunar2022}) {
		t.Errorf("Lunar: records %X, greetings %X, want %X", records, greetings, []uint64{lunar2022})
	}
	if slices.Equal(lunar, plain) {
		t.Errorf("Lunar: cards %X equal plain cards", lunar)
	}
}

// ownedItems are the items each hero owns in a hero catalogue (24900).
func ownedItems(t *testing.T, got []lobbytest.Received) map[uint64][]uint64 {
	t.Helper()
	owned := map[uint64][]uint64{}
	for _, e := range jamcodec.ListAt(only(t, got, jamgroups.HeroCatalog, 24900), "+0x80") {
		record, _ := e.(jamcodec.Message)
		owned[jamcodec.UintAt(record, "+0x30")] = firstFields(record, "+0x0")
	}
	return owned
}

func TestItemsGivenAndTakenReachTheClient(t *testing.T) {
	h := menuLobby(t)
	client, login := menuLogin(t, h, "Alpha", false)
	before := ownedItems(t, login)
	collection := h.Server.Content.Collection
	account, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	// change edits the account's profile, sends it and gives what the client was sent.
	change := func(edit func(p *accounts.Profile) (announce []uint64)) []lobbytest.Received {
		t.Helper()
		h.Server.LockState()
		h.Server.PushProfile(account, edit(account.Profile))
		h.Server.UnlockState()
		return client.Flush()
	}
	const hero = guidname.HeroTracer
	var skins []uint64
	for _, item := range collection.Select(content.Filter{Hero: hero, OnlyHero: true, Kind: "Skin"}) {
		skins = append(skins, item.GUID)
	}
	start := slices.IndexFunc(skins, func(skin uint64) bool { return slices.Contains(before[hero], skin) })
	if start < 0 {
		t.Fatal("the hero starts with no skin of the catalogue")
	}

	var given []uint64
	got := change(func(p *accounts.Profile) []uint64 { given = collection.Give(p, skins); return given })
	if len(given) == 0 || len(given) > lobby.MaxAnnounced {
		t.Fatalf("%d skins were given", len(given))
	}
	after := ownedItems(t, got)
	var announced []uint64
	for _, m := range bodies(t, got, jamgroups.HeroCatalog, 24901) {
		announced = append(announced, jamcodec.UintAt(m, "+0x80"))
	}
	if !slices.Equal(slices.Sorted(slices.Values(announced)), slices.Sorted(slices.Values(given))) {
		t.Errorf("%d items were announced, want the %d given", len(announced), len(given))
	}
	for _, skin := range skins {
		if !slices.Contains(after[hero], skin) {
			t.Errorf("the client does not own the skin %X", skin)
		}
	}
	for other, items := range after {
		if other != hero && !slices.Equal(items, before[other]) {
			t.Errorf("hero %X owns %X, before %X", other, items, before[other])
		}
	}

	got = change(func(p *accounts.Profile) []uint64 {
		taken, kept := collection.Take(p, append(slices.Clone(given), skins[start]))
		if len(taken) != len(given) || !slices.Equal(kept, skins[start:start+1]) {
			t.Errorf("%d of %d items were taken and %X was kept", len(taken), len(given), kept)
		}
		return nil
	})
	if now := ownedItems(t, got)[hero]; !slices.Equal(now, before[hero]) {
		t.Errorf("after the taking the hero owns %X, want %X", now, before[hero])
	}

	got = change(func(p *accounts.Profile) []uint64 {
		var all []uint64
		for _, item := range collection.Select(content.Filter{}) {
			all = append(all, item.GUID)
		}
		given = collection.Give(p, all)
		return given
	})
	if n := len(bodies(t, got, jamgroups.HeroCatalog, 24901)); len(given) <= lobby.MaxAnnounced || n != 0 {
		t.Errorf("%d items were given and %d announced", len(given), n)
	}
	owned := ownedItems(t, got)
	for _, item := range given {
		if owner := collection.ListHero(item); owner != 0 && !slices.Contains(owned[owner], item) {
			t.Fatalf("the client does not own %X of the hero %X", item, owner)
		}
	}
	record, _ := only(t, got, jamgroups.ProgressionIn, 24300)["+0x78"].(jamcodec.Message)
	mine := firstFields(record, "+0x30")
	for _, item := range given {
		if collection.ListHero(item) == 0 && !slices.Contains(mine, item) {
			t.Fatalf("the client does not own %X", item)
		}
	}
}
