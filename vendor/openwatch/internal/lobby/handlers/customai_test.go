// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

func addAI(a *player, team int32, difficulty uint8) jamcodec.Message {
	a.Send(jamgroups.GameRequest, 24003, jamcodec.Message{"+0x78": []any{
		jamcodec.Message{"+0x0": uint64(guidname.HeroSoldier76), "+0x8": team, "+0xC": difficulty},
	}})
	return a.Expect(jamgroups.MatchLobby, 53002).Value
}

func TestRoomAIRowsSwapAndRemovedIDsAreNotReused(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	addAI(a, services.CustomFreeForAllTeam, 1)
	if got := len(f.room(a).AI); got != 0 {
		t.Fatalf("added %d FFA AI to a team room", got)
	}
	addAI(a, 0, 1)
	addAI(a, 1, 1)
	room := f.room(a)
	first, second := room.AI[0].ID, room.AI[1].ID
	if room.Slots[first].Slot != 1 || room.Slots[second].Team != 1 {
		t.Fatalf("AI overwrote a player seat: %+v", room.Slots)
	}
	a.Send(jamgroups.GameRequest, 24005, jamcodec.Message{"+0x78": jamcodec.ID16(first), "+0x88": jamcodec.ID16(second)})
	roster := a.Expect(jamgroups.MatchLobby, 53002)
	rows := jamcodec.ListAt(roster.Value, "+0x78")
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want one human and two AI", len(rows))
	}
	for _, raw := range rows[1:] {
		row := raw.(jamcodec.Message)
		if jamcodec.UintAt(row, "+0xA0") != guidname.HeroSoldier76 || jamcodec.UintAt(row, "+0xAD") != 1 {
			t.Fatalf("AI row lacks native hero/difficulty: %+v", row)
		}
	}
	room = f.room(a)
	if room.Slots[first].Team != 1 || room.Slots[second].Team != 0 {
		t.Fatalf("AI swap failed: %+v", room.Slots)
	}
	a.Send(jamgroups.GameRequest, 24004, jamcodec.Message{"+0x88": jamcodec.ID16(first)})
	a.Expect(jamgroups.MatchLobby, 53002)
	addAI(a, 1, 1)
	room = f.room(a)
	if len(room.AI) != 2 || room.AI[1].ID == first || room.AI[1].ID == second {
		t.Fatalf("removed AI identity reused: %+v", room.AI)
	}
}

func TestFreeForAllAddAIAndFillEmptySlots(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settled(a)
	a.Flush()

	const seats = 8
	settings := roomSettingsOf(f, a)
	entry := jamcodec.ListAt(settings, "+0x0")[0].(jamcodec.Message)
	entry["+0x138"] = uint64(guidname.MapTempleOfAnubis)
	mode := jamcodec.MessageAt(entry, "+0x0")
	mode["+0xA8"], mode["+0xB0"] = uint64(guidname.RulesetDeathmatch), uint64(guidname.ModeDeathmatch)
	mode["+0xC0"] = []any{jamcodec.Message{"+0x60": uint8(4), "+0x61": uint8(seats)}}
	settings["+0x0"], settings["+0x18"] = []any{entry}, []any{mode}
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	initial := a.Expect(jamgroups.MatchLobby, 53002).Value
	if got := f.room(a).FFASeats(); got != seats {
		t.Fatalf("got %d FFA seats, want %d", got, seats)
	}
	if got := len(jamcodec.ListAt(initial, "+0x78")); got != 1 {
		t.Fatalf("got %d rows before Add AI, want one human row", got)
	}

	one := addAI(a, services.CustomFreeForAllTeam, 1)
	if got := len(jamcodec.ListAt(one, "+0x78")); got != 2 {
		t.Fatalf("got %d rows after adding one AI, want one human and one AI", got)
	}
	// The client clamps Count to open slots and sends one 24003 per bot.
	var roster jamcodec.Message
	for range seats - 2 {
		roster = addAI(a, services.CustomFreeForAllTeam, 2)
	}
	rows := jamcodec.ListAt(roster, "+0x78")
	room := f.room(a)
	if len(rows) != seats || len(room.AI) != seats-1 {
		t.Fatalf("got %d rows and %d AI, want %d rows and %d AI", len(rows), len(room.AI), seats, seats-1)
	}
	want := make([]gamehost.AISpec, len(room.AI))
	for i, ai := range room.AI {
		row := rows[i+1].(jamcodec.Message)
		id := jamcodec.UintAt(jamcodec.MessageAt(jamcodec.MessageAt(row, "+0x0"), "+0x0"), "+0x0")
		section, team, slot := jamcodec.UintAt(row, "+0xAC"), jamcodec.UintAt(row, "+0xA8"), jamcodec.UintAt(row, "+0xAF")
		if id != ai.ID || section != uint64(services.SectionTeams) || team != services.CustomFreeForAllTeam || slot != uint64(i+1) {
			t.Fatalf("AI %X sits in FFA roster row %+v", ai.ID, row)
		}
		difficulty := 2
		if i == 0 {
			difficulty = 1
		}
		want[i] = gamehost.AISpec{ID: ai.ID, Hero: guidname.HeroSoldier76, Team: (i + 1) % 2, Difficulty: difficulty}
	}
	spec := startedSpec(f, a)
	if !spec.FreeForAll || spec.Fill || !slices.Equal(spec.CustomAI, want) {
		t.Fatalf("got FFA %v, automatic fill %v and AI %+v, want FFA with explicit AI %+v", spec.FreeForAll, spec.Fill, spec.CustomAI, want)
	}
}

// Start sends the AI seated on a team to the room's match, with their hero, team and difficulty, for the game server
// to play; an AI with the spectators stays in the room.
func TestStartSendsTheSeatedAIToTheMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	addAI(a, 1, 1)
	addAI(a, 1, 1)
	seated, spectator := f.room(a).AI[0].ID, f.room(a).AI[1].ID
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{"+0x78": jamcodec.ID16(spectator), "+0x88": uint8(2), "+0x89": uint8(2), "+0x8A": uint8(0)})
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	spec, ok := f.h.Game.MatchSpec(matchOf(f, a))
	if !ok {
		t.Fatal("no match")
	}
	want := []gamehost.AISpec{{ID: seated, Hero: guidname.HeroSoldier76, Team: 1, Difficulty: 1}}
	if !slices.Equal(spec.CustomAI, want) {
		t.Fatalf("got AI %+v in the match, want %+v", spec.CustomAI, want)
	}
}

func TestCustomStartWithOnlyASpectator(t *testing.T) {
	for _, tc := range []struct {
		name string
		bots int
	}{{"empty teams", 0}, {"AI teams", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			a := f.login("Alpha")
			createRoom(a, "Room")
			a.Expect(jamgroups.MatchLobby, 53002)
			a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
				"+0x78": id16(a.account), "+0x88": uint8(services.SectionSpectators), "+0x89": uint8(2), "+0x8A": uint8(0),
			})
			a.Expect(jamgroups.MatchLobby, 53002)
			for team := range tc.bots {
				addAI(a, int32(team), 1)
			}
			spec := startedSpec(f, a)
			games, err := f.h.Game.Snapshot(t.Context())
			if err != nil || len(games) != 1 || len(games[0].Players) != 1 || games[0].Players[0].Team-1 != gamehost.SpectatorTeam ||
				spec.Owner != a.account.ID || len(spec.CustomAI) != tc.bots {
				t.Fatalf("owner %d, AI %v, games %v, error %v", spec.Owner, spec.CustomAI, games, err)
			}
		})
	}
}

func TestCustomStartWithoutAPlayerOrSpectatorIsRefused(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
		"+0x78": id16(a.account), "+0x88": uint8(services.SectionUnassigned), "+0x89": uint8(0), "+0x8A": uint8(0),
	})
	a.Expect(jamgroups.MatchLobby, 53002)
	addAI(a, 1, 1)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.ChatIn, 20400)
	if f.room(a).Match != [2]int64{} {
		t.Fatal("started a match without a human client")
	}
}
