// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/testutil"
)

// entryIDs are the ids of a list, each a number or a message with "+0x0".
func entryIDs(list []any) []uint64 {
	var out []uint64
	for _, v := range list {
		if m, ok := v.(jamcodec.Message); ok {
			v = m["+0x0"]
		}
		id, _ := jamcodec.Uint(v)
		out = append(out, id)
	}
	return out
}

// loggedIn waits for the account's session to be logged in and returns what the client got by then.
func loggedIn(t *testing.T, h *lobbytest.Harness, c *lobbytest.Client, name string) []lobbytest.Received {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if sess := h.Server.SessionOf(accounts.ID(name)); sess != nil && sess.LoggedIn() {
			return c.Flush()
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s was not logged in\n%s", name, h.Log.Text())
		}
	}
}

// lastMessage is the value of the last message of a group and id, nil for none.
func lastMessage(got []lobbytest.Received, group, id uint32) jamcodec.Message {
	for i := len(got) - 1; i >= 0; i-- {
		if got[i].CRC == group && got[i].ID == id {
			return got[i].Value
		}
	}
	return nil
}

// TestEndToEndSeason reads the competitive state a client gets, at login and after the operator chooses the newest season.
func TestEndToEndSeason(t *testing.T) {
	src := gamedatatest.Source(t)
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	seasons, err := catalog.LoadSeasons(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	of := map[uint64]int{} // card -> season
	newest := 0
	for n, s := range seasons {
		newest = max(newest, n)
		of[s.Card] = n
	}
	h := menuLobby(t)

	// named reports whether the string asset holds the season's number as a whole number.
	named := func(id uint64, season int) bool {
		t.Helper()
		text, err := src.Open(id)
		if err != nil || len(text) < 2 {
			return false
		}
		return regexp.MustCompile(`(^|\D)` + strconv.Itoa(season) + `(\D|$)`).MatchString(strings.Trim(string(text[2:]), "\x00"))
	}
	judge := func(got []lobbytest.Received, chosen int) {
		t.Helper()
		state := lastMessage(got, jamgroups.Ranked, 36300)
		if state == nil {
			t.Error("season_not_pushed: no 36300")
			return
		}
		current := jamcodec.UintAt(state, "+0x78")
		number, ok := of[current]
		if !ok || chosen != 0 && current != seasons[chosen].Card {
			t.Errorf("season_card_wrong: +0x78 is %016X, season chosen %d", current, chosen)
			return
		}
		season := seasons[number]
		entries := map[uint64]jamcodec.Message{}
		for _, raw := range jamcodec.ListAt(state, "+0x98") {
			entry, _ := raw.(jamcodec.Message)
			card := jamcodec.UintAt(entry, "+0x18")
			entries[card] = entry
			if later, ok := of[card]; ok && later > number {
				t.Errorf("season_later_listed: card %016X of season %d", card, later)
			}
		}
		cards := []uint64{season.Card}
		if season.OpenCard != 0 {
			cards = append(cards, season.OpenCard)
		}
		running := entryIDs(jamcodec.ListAt(state, "+0xB0"))
		for _, card := range cards {
			entry := entries[card]
			if entry == nil {
				t.Errorf("season_entry_missing: %016X", card)
				continue
			}
			for _, key := range []string{"+0x40", "+0x48"} {
				if !named(jamcodec.UintAt(entry, key), number) {
					t.Errorf("season_name_wrong: %s of card %016X does not name season %d", key, card, number)
				}
			}
			if !slices.Contains(running, card) {
				t.Errorf("season_not_running: %016X", card)
			}
		}
		if entry := entries[season.Card]; entry != nil {
			if jamcodec.IntAt(entry, "+0x118") != int64(number) {
				t.Errorf("season_number_wrong: +0x118 is %d, want %d", jamcodec.IntAt(entry, "+0x118"), number)
			}
			if children := entryIDs(jamcodec.ListAt(entry, "+0xF8")); !slices.Equal(children, cards[1:]) {
				t.Errorf("season_open_link: the card's +0xF8 is %X, want %X", children, cards[1:])
			}
		}
		if open := entries[season.OpenCard]; season.OpenCard != 0 && open != nil && jamcodec.UintAt(open, "+0xF0") != season.Card {
			t.Errorf("season_open_link: the open card's +0xF0 is %016X", jamcodec.UintAt(open, "+0xF0"))
		}
		menu := lastMessage(got, jamgroups.Arcade, 39802)
		var listed []uint64
		for _, raw := range jamcodec.ListAt(jamcodec.MessageAt(menu, "+0x78"), "+0xD0") {
			card, _ := raw.(jamcodec.Message)
			listed = append(listed, jamcodec.UintAt(card, "+0x0"))
		}
		if !slices.Equal(listed, cards) {
			t.Errorf("season_menu_wrong: 39802 +0xD0 is %X, want %X", listed, cards)
		}
	}

	client := h.Login("Alpha")
	judge(loggedIn(t, h, client, "Alpha"), 0)
	h.Server.LockState()
	err = h.Server.Content.Ranked.Choose(newest, func(card uint64) (catalog.SeasonCard, bool, error) { return src.SeasonRecord(reg, card) })
	if err == nil {
		for _, sess := range h.Server.Sessions() {
			if sess.LoggedIn() {
				sess.PushState(nil)
			}
		}
	}
	h.Server.UnlockState()
	if err != nil {
		t.Fatal(err)
	}
	judge(client.Flush(), newest)
}
