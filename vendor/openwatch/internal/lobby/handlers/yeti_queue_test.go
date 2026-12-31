// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

const testPreferHunter, testPreferYeti = uint64(0x063000000000004B), uint64(0x063000000000005B)

func searchYetiHunter(p *player, card uint64) {
	p.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(card)})
	p.Expect(jamgroups.Queue, 44201)
}

func TestYetiHunterPreferencesStartOneHuntWithTwoPlayers(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	yeti, hunter := f.login("Alpha"), f.login("Bravo")
	entries := []struct {
		player *player
		card   uint64
	}{
		{yeti, testPreferYeti},
		{hunter, testPreferHunter},
	}
	for _, entry := range entries {
		searchYetiHunter(entry.player, entry.card)
		if entry.player == yeti {
			testutil.WaitFor(t, "the Yeti preference searching", func() bool {
				return f.mm.Queued()[yeti.account.ID] == entry.card
			})
		}
	}
	for _, entry := range entries {
		left := entry.player.Expect(jamgroups.Queue, 44202)
		key := jamcodec.MessageAt(left.Value, "+0x78")
		if card := jamcodec.UintAt(jamcodec.MessageAt(key, "+0x0"), "+0x0"); card != entry.card {
			t.Fatalf("queue left for card %X, want %X", card, entry.card)
		}
		entry.player.Expect(jamgroups.Handoff, 20600)
	}
	match := matchOf(f, yeti)
	if matchOf(f, hunter) != match {
		t.Fatal("the Yeti and hunter got separate matches")
	}
	if spec, ok := f.h.Game.MatchSpec(match); !ok || spec.ModeGUID != guidname.ModeYetiHunter ||
		spec.MapGUID != guidname.MapNepalVillageWinter || spec.FreeForAll || spec.TeamSizes != [2]int{1, 5} {
		t.Fatalf("Yeti Hunter spec = %+v, want Nepal Village (Winter) with one Yeti seat and five hunter seats", spec)
	}
	if team := joinedOf(f, yeti.account.ID, match).Team; team != 0 {
		t.Errorf("Yeti preference got team %d, want the Yeti's team 0", team)
	}
	if team := joinedOf(f, hunter.account.ID, match).Team; team != 1 {
		t.Errorf("hunter preference got team %d, want the hunters' team 1", team)
	}
}

func TestYetiHunterOpenHuntFillsThePreferredSeat(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	first, hunter, next := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	searchYetiHunter(first, testPreferYeti)
	searchYetiHunter(hunter, testPreferHunter)
	first.Expect(jamgroups.Handoff, 20600)
	hunter.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, hunter)
	if _, err := f.h.Game.TakeOut(context.Background(), first.account.ID, match, "test"); err != nil {
		t.Fatal(err)
	}
	searchYetiHunter(next, testPreferYeti)
	next.Expect(jamgroups.Handoff, 20600)
	if matchOf(f, next) != match {
		t.Fatal("the replacement did not join the waiting hunt")
	}
	if team := joinedOf(f, next.account.ID, match).Team; team != 0 {
		t.Fatalf("Yeti preference joined team %d while its preferred seat was open", team)
	}
}

func TestYetiHunterSamePreferenceStartsWithBothTeams(t *testing.T) {
	t.Parallel()
	for _, option := range []struct {
		name string
		card uint64
	}{{"Prefer Yeti", testPreferYeti}, {"Prefer Hunter", testPreferHunter}} {
		t.Run(option.name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
			a, b := f.login("Alpha"), f.login("Bravo")
			searchYetiHunter(a, option.card)
			searchYetiHunter(b, option.card)
			a.Expect(jamgroups.Handoff, 20600)
			b.Expect(jamgroups.Handoff, 20600)
			match := matchOf(f, a)
			if matchOf(f, b) != match {
				t.Fatal("players got separate hunts")
			}
			teams := [2]int{joinedOf(f, a.account.ID, match).Team, joinedOf(f, b.account.ID, match).Team}
			if teams != [2]int{0, 1} && teams != [2]int{1, 0} {
				t.Fatalf("teams = %v, want one Yeti and one hunter", teams)
			}
		})
	}
}

func TestYetiHunterPreferencesShareTheConfiguredStartMinimum(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
	if got := f.mm.PlayersToStart(testPreferYeti); got != 2 {
		t.Errorf("Yeti Hunter minimum with server-wide minimum 1 = %d, want 2", got)
	}
	for _, setting := range []struct {
		card uint64
		want int
	}{{testPreferYeti, 4}, {testPreferHunter, 3}} {
		if err := f.mm.SetMode(setting.card, setting.want, true); err != nil {
			t.Fatal(err)
		}
		for _, card := range []uint64{testPreferHunter, testPreferYeti} {
			if got := f.mm.PlayersToStart(card); got != setting.want || !f.mm.FillsRunning(card) {
				t.Errorf("card %X minimum after setting card %X = %d, filling %t; want %d and filling", card,
					setting.card, got, f.mm.FillsRunning(card), setting.want)
			}
		}
	}
}

func TestYetiHunterKeepsSavedSettingsFromBothPreferences(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "matchmaking.json")
	saved := `{
		"0x063000000000004B": {"fill_running": false},
		"0x063000000000005B": {"players_to_start": 3, "fill_running": true, "fill_bots": true,
			"pairs": [{"map": "0x08000000000007FD", "on": false}]}
	}`
	if err := os.WriteFile(path, []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, matchmaker.Settings{ModesPath: path})
	for _, card := range []uint64{testPreferHunter, testPreferYeti} {
		mode := f.mm.Mode(card)
		if mode.PlayersToStart != 3 || mode.FillRunning || !mode.FillBots || f.mm.CanHost(card) {
			t.Errorf("card %X settings = %+v, want the saved minimum, explicit false for backfill, bots and disabled map", card, mode)
		}
	}
	if contents, err := os.ReadFile(path); err != nil || string(contents) != saved {
		t.Fatalf("reading the legacy settings changed them: %q, %v", contents, err)
	}
	if err := f.mm.SetPair(testPreferYeti, guidname.MapNepalVillageWinter, 0, true); err != nil {
		t.Fatal(err)
	}
	for _, card := range []uint64{testPreferHunter, testPreferYeti} {
		if !f.mm.CanHost(card) {
			t.Errorf("card %X cannot host after the Yeti preference enabled its map", card)
		}
	}
}
