// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/content"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
	"openwatch/internal/testutil"
)

// createRoom is Create Game for a custom game room, as the client sends it.
func createRoom(a *player, name string) {
	a.Send(jamgroups.GameRequest, 24000, jamcodec.Message{"+0x78": uint64(1), "+0x80": name, "+0xA8": uint64(4)})
}

// room is the custom game room of the account's party, read under the state lock; nil when it has none.
func (f *fixture) room(p *player) *services.CustomRoom {
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	if room := f.h.Server.Social.PartyOf(p.account).Custom; room != nil {
		copied := *room // with its own seats and guests, which the server goes on changing
		copied.Slots, copied.Guests = maps.Clone(room.Slots), slices.Clone(room.Guests)
		return &copied
	}
	return nil
}

func TestCreateGameMakesARoomWithoutLoadingAMap(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Alpha's Game")
	context53000 := a.Expect(jamgroups.MatchLobby, 53000)
	lobbyState := jamcodec.MessageAt(context53000.Value, "+0x78")
	pair := jamcodec.ListAt(jamcodec.MessageAt(lobbyState, "+0x30"), "+0x0")
	if got := jamcodec.UintAt(lobbyState, "+0x60"); got != 1 || len(pair) != 2 {
		t.Fatalf("got lobby type %d and id %v, want type 1 and a room id", got, pair)
	}
	room := f.room(a)
	if room == nil {
		t.Fatal("the party has no room")
	}
	low, _ := jamcodec.Uint(pair[0])
	high, _ := jamcodec.Uint(pair[1])
	if got := [2]uint64{low, high}; got != room.ID {
		t.Fatalf("got room id %v in 53000, want %v", got, room.ID)
	}
	bindings := a.Expect(jamgroups.CustomGames, 23310)
	info := jamcodec.MessageAt(bindings.Value, "+0x88")
	identity := jamcodec.MessageAt(jamcodec.MessageAt(info, "+0x0"), "+0x0")
	if got := jamcodec.UintAt(identity, "+0x0"); got != a.account.ID {
		t.Fatalf("got leader %X in the room's header, want %X", got, a.account.ID)
	}
	if got := jamcodec.UintAt(info, "+0x78"); got != room.ID[0] {
		t.Fatalf("got active room %X, want %X", got, room.ID[0])
	}
	if got := len(jamcodec.ListAt(room.Settings, "+0x0")); got == 0 {
		t.Fatal("got a room without maps, want the Quick Play maps")
	}
	if p, _ := f.h.Game.PlayerOf(context.Background(), a.account.ID); p != nil {
		t.Fatal("making the room put the player in a match")
	}
}

// A team's name (24019 kinds 2 and 3) and color (kinds 4 and 5) reach the bindings' team list, where the client's Team
// 1 and Team 2 labels find them by +0x18; a color that is no STUTeamColor GUID is refused.
func TestTeamNamesAndColorsReachTheBindingsTeamList(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.CustomGames, 23310)
	const color = guidname.TeamColor19
	teams := func(kind uint64, text string, value uint64) map[int64]jamcodec.Message {
		t.Helper()
		a.Send(jamgroups.GameRequest, 24019, jamcodec.Message{"+0x78": kind, "+0x80": text, "+0xA8": value})
		byTeam := map[int64]jamcodec.Message{}
		for _, raw := range jamcodec.ListAt(a.Expect(jamgroups.CustomGames, 23310).Value, "+0x138") {
			entry := raw.(jamcodec.Message)
			byTeam[jamcodec.IntAt(entry, "+0x18")] = entry
		}
		return byTeam
	}
	got := teams(3, " Blue ", 0)
	if len(got) != 1 || jamcodec.StringAt(got[1], "+0x20") != "Blue" {
		t.Fatalf("got teams %v after naming Team 2, want Team 2 named Blue", got)
	}
	a.Send(jamgroups.GameRequest, 24019, jamcodec.Message{"+0x78": uint64(4), "+0x80": "", "+0xA8": uint64(guidname.TextTeam1)})
	got = teams(2, "Red", 0)
	if jamcodec.StringAt(got[0], "+0x20") != "Red" || jamcodec.UintAt(got[0], "+0x10") != 0 {
		t.Fatalf("got Team 1 %v, want Red without the refused color", got[0])
	}
	got = teams(4, "", color)
	if jamcodec.UintAt(got[0], "+0x10") != color || jamcodec.StringAt(got[1], "+0x20") != "Blue" {
		t.Fatalf("got teams %v, want Team 1's color 0x%X and Team 2 still Blue", got, uint64(color))
	}
}

// The room's queue after the 23304 carries every map of the room, the one it plays next first, and every mode: the
// client edits what it was given there, and with one map and one mode the first edit cut the room down to them. The
// last part says none follows, or the queue never closes.
func TestCreateSendsTheRoomsQueueEveryMapAndModeAndClosesIt(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	f.h.Server.LockState()
	f.mm.Pick = func(n int) int { return n - 1 } // the list's last map plays next, so the order is tested
	f.h.Server.UnlockState()
	a := f.login("Alpha")
	createRoom(a, "Room")
	var maps, modes []uint64
	var more []bool
	for _, m := range a.Flush() {
		if m.CRC != jamgroups.CustomGames {
			continue
		}
		switch m.ID {
		case 23305:
			maps = append(maps, jamcodec.UintAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0x138"))
			more = append(more, m.Value["+0x1B8"] == true)
		case 23306:
			modes = append(modes, jamcodec.UintAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0xB0"))
			more = append(more, m.Value["+0x1B0"] == true)
		case 23307:
			more = append(more, m.Value["+0xA0"] == true)
		}
	}
	room := f.room(a)
	roomMaps, roomModes := jamcodec.ListAt(room.Settings, "+0x0"), jamcodec.ListAt(room.Settings, "+0x18")
	if len(roomMaps) < 2 || len(roomModes) < 2 {
		t.Fatalf("the room has %d maps and %d modes: the test proves nothing", len(roomMaps), len(roomModes))
	}
	if len(maps) != len(roomMaps) || maps[0] != room.MapGUID {
		t.Errorf("the room's queue got maps %X, want the room's %d with its next map %X first", maps, len(roomMaps), room.MapGUID)
	}
	if len(modes) != len(roomModes) {
		t.Errorf("the room's queue got modes %X, want the room's %d", modes, len(roomModes))
	}
	for i, m := range more {
		if m != (i < len(more)-1) {
			t.Fatalf("part %d of %d of the room's queue says more follows: %v", i+1, len(more), m)
		}
	}
}

// A room with no mode entry for the mode its next map plays (an edit left it out) starts that map with the map's own
// copy of its mode, not with the first mode entry's team sizes and settings.
func TestStartTakesNoOtherModesEntry(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	_, mode := chosenMode(f, a)
	room := f.room(a)
	f.h.Server.LockState()
	var others []any
	for _, raw := range jamcodec.ListAt(room.Settings, "+0x18") {
		if entry := raw.(jamcodec.Message); jamcodec.UintAt(entry, "+0xB0") != jamcodec.UintAt(mode, "+0xB0") {
			for _, team := range jamcodec.ListAt(entry, "+0xC0") {
				team.(jamcodec.Message)["+0x61"] = uint8(1)
			}
			others = append(others, entry)
		}
	}
	room.Settings["+0x18"] = others
	f.h.Server.UnlockState()
	if len(others) == 0 {
		t.Fatal("the room has one mode: the test proves nothing")
	}
	if spec := startedSpec(f, a); spec.TeamSizes != [2]int{6, 6} {
		t.Errorf("got team sizes %v, want the map's own mode's [6 6], not another mode's [1 1]", spec.TeamSizes)
	}
}

func TestCreateGivesEveryPartyMemberTheRoomContext(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.join(a, b)
	createRoom(a, "Room")
	for _, member := range []*player{a, b} {
		state := member.Expect(jamgroups.MatchLobby, 53000)
		block := jamcodec.MessageAt(state.Value, "+0x78")
		if got := jamcodec.UintAt(block, "+0x60"); got != 1 {
			t.Fatalf("%s got lobby type %d, want custom", member.account.Name, got)
		}
		member.Expect(jamgroups.CustomGames, 23310)
		if p, _ := f.h.Game.PlayerOf(context.Background(), member.account.ID); p != nil {
			t.Fatalf("Create put %s in a match before Start", member.account.Name)
		}
	}
}

func TestLeaveClosesTheRoomAndANewOneCanBeMade(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "First")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	a.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}, "+0x88": false, "+0x89": false,
	})
	a.Expect(jamgroups.CustomGames, 23311)
	a.Expect(jamgroups.MatchLobby, 53003)
	if f.room(a) != nil {
		t.Fatal("got a room after Leave, want none")
	}
	createRoom(a, "Second")
	a.Expect(jamgroups.CustomGames, 23310)
	if f.room(a) == nil {
		t.Fatal("got no room after a second Create Game")
	}
}

func TestStartSendsTheSeatedPlayersToOneMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	roster := a.Expect(jamgroups.MatchLobby, 53002)
	rows := jamcodec.ListAt(roster.Value, "+0x78")
	if len(rows) != 1 {
		t.Fatalf("got %d roster rows, want the leader's", len(rows))
	}
	if row := rows[0].(jamcodec.Message); jamcodec.UintAt(row, "+0xA8") != 0 || jamcodec.UintAt(row, "+0xAC") != 0 {
		t.Fatalf("got the leader at team %d, section %d; want team 0 of the teams", jamcodec.UintAt(row, "+0xA8"), jamcodec.UintAt(row, "+0xAC"))
	}
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	first := matchOf(f, a)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": f.room(a).Settings})
	a.Expect(jamgroups.CustomGames, 23312)
	if matchOf(f, a) != first {
		t.Fatal("a second Start made a second match")
	}
}

func TestAStartUploadAloneDoesNotStartTheMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps, modes := jamcodec.ListAt(settings, "+0x0"), jamcodec.ListAt(settings, "+0x18")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(1), "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": maps[0], "+0x1B8": true})
	a.Send(jamgroups.CustomLaunch, 40804, jamcodec.Message{"+0x78": modes[0], "+0x1B0": false})
	a.Expect(jamgroups.MatchLobby, 53002)
	if p, _ := f.h.Game.PlayerOf(context.Background(), a.account.ID); p != nil {
		t.Fatal("the upload started a match without Start")
	}
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
}

// A new room balances no teams after its matches (Team Balancing Off) until its owner sets it: the room's lobby rules
// run after every match now that the game server tells the lobby of its finish, and an every-match shuffle would move
// the players of a room that never asked for it.
func TestANewRoomShufflesNoTeams(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	if got := jamcodec.UintAt(jamcodec.MessageAt(f.room(a).Settings, "+0x1D0"), "+0x0"); got != handlers.NeverPerformRule {
		t.Fatalf("got a new room's team shuffle rule %d, want %d (Off)", got, handlers.NeverPerformRule)
	}
}

// Catches: a new room that sends its players back to the room after every match (Return To Lobby After A Game). An Escort
// or Assault match with no one on the objective ends after one attack, about 6 minutes in, and testers took that for the
// game sending them home in the middle of play (2026-11-25). A new room plays the mirror match (the teams swapped) and then
// goes back to the room and on to the next map, as a retail room does (INFERRED: the client holds no default object; a
// retail settings code leaves out these lines at those values).
func TestANewRoomPlaysTheMirrorMatchBeforeTheRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := f.room(a).Settings
	team, maps := jamcodec.MessageAt(settings, "+0x1D0"), jamcodec.MessageAt(settings, "+0x1E0")
	if got := jamcodec.UintAt(maps, "+0x8"); got != handlers.OnMapFinishBackToLobbyRule {
		t.Errorf("got a new room's Return To Lobby %d, want %d (After A Mirror Match)", got, handlers.OnMapFinishBackToLobbyRule)
	}
	if got := jamcodec.UintAt(maps, "+0x4"); got != handlers.OnMapFinishMapChangeRule {
		t.Errorf("got a new room's Map Rotation %d, want %d (After A Mirror Match)", got, handlers.OnMapFinishMapChangeRule)
	}
	if team["+0xC"] != true {
		t.Errorf("got a new room's Swap Teams After Match %v, want true", team["+0xC"])
	}
}

// An edit's map parts all reach the room at the default fan-out bound: one dropped there would be lost from the room.
func TestAnEditsPartsPassTheFanOutBound(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	mapEntry := jamcodec.ListAt(f.room(a).Settings, "+0x0")[0].(jamcodec.Message)
	n := 2 * f.h.Server.Settings.FanOutBurst
	for i := range n {
		entry := jamcodec.Clone(mapEntry).(jamcodec.Message)
		entry["+0x138"] = uint64(0x0800000000020000 + i)
		a.Send(jamgroups.GameRequest, 24009, jamcodec.Message{"+0x78": entry, "+0x1B8": i < n-1})
	}
	a.Flush()
	room := f.room(a)
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	kept := 0
	for _, raw := range jamcodec.ListAt(room.Settings, "+0x0") {
		if id := jamcodec.UintAt(raw.(jamcodec.Message), "+0x138"); id >= 0x0800000000020000 && id < 0x0800000000020000+uint64(n) {
			kept++
		}
	}
	if kept != n {
		t.Errorf("the room kept %d of the edit's %d map parts", kept, n)
	}
}

// Edits in a row each send every map again (some 130 parts after each 24008): their parts count against the bulk bucket,
// not the request bound, which eight edits in 10 s passed and dropped 512 of the editor's and Start's parts (live
// 2026-11-28 10:25, deeznut's room). The last part of a run past the request burst still reaches the room.
func TestEditsInARowKeepEveryPartPastTheRequestBound(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	mapEntry := jamcodec.ListAt(f.room(a).Settings, "+0x0")[0].(jamcodec.Message)
	n := 2 * f.h.Server.Settings.RequestBurst
	last := uint64(0x0800000000030000)
	for i := range n {
		entry := jamcodec.Clone(mapEntry).(jamcodec.Message)
		entry["+0x138"] = uint64(0x0800000000020000 + i%130) // the same 130 maps, edit after edit
		if i == n-1 {
			entry["+0x138"] = last
		}
		a.Send(jamgroups.GameRequest, 24009, jamcodec.Message{"+0x78": entry, "+0x1B8": i < n-1})
	}
	a.Flush()
	room := f.room(a)
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	for _, raw := range jamcodec.ListAt(room.Settings, "+0x0") {
		if jamcodec.UintAt(raw.(jamcodec.Message), "+0x138") == last {
			return
		}
	}
	t.Errorf("the room lost the last of %d map parts sent in a row (request burst %d)", n, f.h.Server.Settings.RequestBurst)
}

// A Start upload or a settings edit longer than any client's is dropped: a room's lists stay within the bound.
func TestARoomsListsStayWithinTheirBound(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	f.h.Server.Settings.FanOutBurst = 10000 // every edit reaches its handler; the room's own bound is what is tested
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	mapEntry := jamcodec.ListAt(settings, "+0x0")[0].(jamcodec.Message)
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(1), "+0xB0": settings, "+0x408": true})
	for range 300 {
		a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": mapEntry, "+0x1B8": true})
	}
	for i := range 300 {
		entry := jamcodec.Clone(mapEntry).(jamcodec.Message)
		entry["+0x138"] = uint64(0x0800000000010000 + i) // a map of its own: each is added, none replaced
		a.Send(jamgroups.GameRequest, 24009, jamcodec.Message{"+0x78": entry, "+0x1B8": true})
	}
	a.Flush()
	room := f.room(a)
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	if room.Launch != nil {
		t.Errorf("an upload of 300 maps is kept (%d), want it dropped", len(jamcodec.ListAt(room.Launch, "+0x0")))
	}
	if n := len(jamcodec.ListAt(room.Settings, "+0x0")); n > 256 {
		t.Errorf("the room's map list has %d entries, want at most 256", n)
	}
}

// An edit ends with the editor's snapshot, which the client keeps as the room's settings and checks a mode's switch on:
// it holds every map the edit sent, the one the room plays next first, not that one alone.
func TestTheSnapshotAfterAnEditKeepsEveryMap(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := roomSettingsOf(f, a)
	maps, modes := jamcodec.ListAt(settings, "+0x0")[:3], jamcodec.ListAt(settings, "+0x18")
	workshop := f.room(a).Workshop()
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	for _, entry := range maps {
		a.Send(jamgroups.GameRequest, 24009, jamcodec.Message{"+0x78": entry, "+0x1B8": true})
	}
	for _, entry := range modes {
		a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": entry, "+0x1B0": true})
	}
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x78": workshop["+0x0"], "+0x168": workshop["+0xF0"], "+0x191": false})
	var sent []uint64
	for _, m := range a.Flush() {
		switch {
		case m.CRC == jamgroups.CustomGames && m.ID == 23312:
			sent = nil
		case m.CRC == jamgroups.CustomGames && m.ID == 23313:
			sent = append(sent, jamcodec.UintAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0x138"))
		}
	}
	next := jamcodec.UintAt(maps[0].(jamcodec.Message), "+0x138")
	if len(sent) != len(maps) || sent[0] != next {
		t.Fatalf("the snapshot after the edit has maps %X, want the edit's %d with %X first", sent, len(maps), next)
	}
}

func TestAMoveSeatsTheMemberOnATeamOrWithTheSpectators(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	settings := a.Expect(jamgroups.MatchLobby, 53001)
	block := jamcodec.MessageAt(jamcodec.MessageAt(settings.Value, "+0x78"), "+0x0")
	if got := jamcodec.UintAt(jamcodec.MessageAt(block, "+0x260"), "+0x8"); got != 6 {
		t.Fatalf("got %d spectator rows, want 6", got)
	}
	a.Expect(jamgroups.MatchLobby, 53002)
	for _, tc := range []struct {
		name          string
		section, team uint8
	}{
		{"to team 1", 0, 1}, {"to the spectators", 2, 2}, {"back to team 0", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
				"+0x78": id16(a.account), "+0x88": tc.section, "+0x89": tc.team, "+0x8A": uint8(0),
			})
			roster := a.Expect(jamgroups.MatchLobby, 53002)
			row := jamcodec.ListAt(roster.Value, "+0x78")[0].(jamcodec.Message)
			if team, section := jamcodec.UintAt(row, "+0xA8"), jamcodec.UintAt(row, "+0xAC"); team != uint64(tc.team) || section != uint64(tc.section) {
				t.Fatalf("got team %d, section %d; want %d, %d", team, section, tc.team, tc.section)
			}
		})
	}
}

func TestAMoveToAPlaceTheRoomDoesNotHaveIsRefused(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{"+0x78": id16(a.account), "+0x88": uint8(0), "+0x89": uint8(3), "+0x8A": uint8(0)})
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{"+0x78": id16(a.account), "+0x88": uint8(0), "+0x89": uint8(1), "+0x8A": uint8(6)})
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{"+0x78": id16(a.account), "+0x88": uint8(0), "+0x89": uint8(1), "+0x8A": uint8(2)})
	roster := a.Expect(jamgroups.MatchLobby, 53002)
	row := jamcodec.ListAt(roster.Value, "+0x78")[0].(jamcodec.Message)
	if team, slot := jamcodec.UintAt(row, "+0xA8"), jamcodec.UintAt(row, "+0xAF"); team != 1 || slot != 2 {
		t.Fatalf("got team %d slot %d after two bad moves and a good one, want team 1 slot 2", team, slot)
	}
}

// restartRefusing is a game host that cannot make a match again in place (RestartMatch).
type restartRefusing struct{ gamehost.GameHost }

func (restartRefusing) RestartMatch(context.Context, gamehost.MatchID, gamehost.MapSpec, []gamehost.PlayerSpec) error {
	return gamehost.ErrRestartElsewhere
}

// Back to the room keeps the room for the next match; so does a Restart that the game server cannot make in place (on
// another map, say), which goes through the room.
func TestTheRoomOutlivesItsMatch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		action  uint64
		restart bool
	}{
		{"a restart through the room starts a new match", 3, true}, {"back to the room keeps the room", 4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			f.h.Server.Game = restartRefusing{f.h.Game}
			a := f.login("Alpha")
			createRoom(a, "Room")
			a.Expect(jamgroups.MatchLobby, 53002)
			id := f.room(a).ID
			a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
			a.Expect(jamgroups.Handoff, 20600)
			match := matchOf(f, a)
			f.h.Game.Connect(a.account.ID)
			f.h.Server.LockState()
			handlers.GameJoined(f.h.Server, joinedOf(f, a.account.ID, match))
			f.h.Server.UnlockState()
			state := a.Expect(jamgroups.MatchLobby, 53000)
			if got := jamcodec.UintAt(jamcodec.MessageAt(state.Value, "+0x78"), "+0x60"); got != 1 {
				t.Fatalf("got match lobby type %d in the room's match, want 1", got)
			}
			a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": tc.action})
			testutil.WaitFor(t, "the player sent back", func() bool {
				home, _ := f.h.Game.GoingHome(context.Background(), a.account.ID, match)
				return home
			})
			f.h.Game.Disconnect(a.account.ID)
			f.h.Server.LockState()
			handlers.GameLeft(f.h.Server, gamehost.Left{Account: a.account.ID, Match: match})
			f.h.Server.UnlockState()
			if tc.restart {
				a.Expect(jamgroups.Handoff, 20600)
				if matchOf(f, a) == match {
					t.Fatal("Restart kept the old match")
				}
			} else {
				a.Expect(jamgroups.MatchLobby, 53002)
				if p, _ := f.h.Game.PlayerOf(context.Background(), a.account.ID); p != nil {
					t.Fatalf("the player is still in %v", p.Match)
				}
			}
			if room := f.room(a); room == nil || room.ID != id {
				t.Fatal("the room is gone after its match")
			}
		})
	}
}

func TestAPlayerWhoJoinsThePartyJoinsTheRoomOnTheSmallerTeam(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.CustomGames, 23310)
	f.join(a, b)
	b.Expect(jamgroups.MatchLobby, 53000)
	b.Expect(jamgroups.CustomGames, 23304)
	b.Expect(jamgroups.CustomGames, 23310)
	want := services.CustomSlot{Section: services.SectionTeams, Team: 1, Slot: 0}
	if got := f.room(a).Slots[b.account.ID]; got != want {
		t.Fatalf("got %s at %+v, want %+v", b.account.Name, got, want)
	}
}

func TestAMemberWhoLeavesTheRoomLeavesItAloneAndTheRoomStays(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.join(a, b)
	createRoom(a, "Room")
	b.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}, "+0x88": false, "+0x89": false,
	})
	b.Expect(jamgroups.CustomGames, 23311)
	b.Expect(jamgroups.MatchLobby, 53003)
	testutil.WaitFor(t, "Bravo out of the party", func() bool { return f.members(a.account) == 1 })
	room := f.room(a)
	if room == nil {
		t.Fatal("got no room after a member left, want the leader's room to stay")
	}
	if _, seated := room.Slots[b.account.ID]; seated {
		t.Fatal("the member who left still has a place in the room")
	}
}

// Start Game Mode arrives as 24018 action 5, as a press of the in-match menu's button sent it in game.
func TestStartGameModeStartsTheRoomsMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, a.account.ID, match))
	f.h.Server.UnlockState()
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(5)})
	testutil.WaitFor(t, "the game mode to start", func() bool { return f.h.Game.GameModeStarted(match) })
}

// End Match is 24018 action 2 (INFERRED: endAction): the room's match is ended on the game server.
func TestEndMatchEndsTheRoomsMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(2)})
	testutil.WaitFor(t, "the match to end", func() bool { return f.h.Game.EndedEarly(match) })
}

func TestTheGameBrowserListsARoomAndJoinPutsThePlayerInIt(t *testing.T) {
	for _, join := range []struct {
		name  string
		group uint32
		id    uint32
	}{{"join request", jamgroups.GameRequest, 24020}, {"match lobby request", jamgroups.MatchLobbyOut, 52900}} {
		t.Run(join.name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			a, b := f.login("Alpha"), f.login("Bravo")
			createRoom(a, "Alpha's Game")
			a.Expect(jamgroups.CustomGames, 23310)
			b.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
			games := jamcodec.ListAt(b.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88")
			if len(games) != 1 {
				t.Fatalf("got %d listed games, want Alpha's room", len(games))
			}
			listed := jamcodec.MessageAt(games[0].(jamcodec.Message), "+0x0")
			if got := jamcodec.StringAt(listed, "+0x100"); got != "Alpha's Game" {
				t.Fatalf("got the title %q, want Alpha's Game", got)
			}
			b.Send(join.group, join.id, jamcodec.Message{"+0x78": jamcodec.MessageAt(listed, "+0x98")})
			joined := b.Expect(jamgroups.CustomGames, 23320)
			if got := jamcodec.UintAt(joined.Value, "+0x78"); got != 0 {
				t.Fatalf("got join result %d, want 0", got)
			}
			room := f.room(a)
			if _, seated := room.Slots[b.account.ID]; !seated || len(room.Guests) != 1 {
				t.Fatalf("got Bravo seated %v with %d guests, want Bravo seated as the room's guest", seated, len(room.Guests))
			}
			if got := f.members(a.account); got != 1 {
				t.Fatalf("got %d members in Alpha's party, want Alpha alone: a room's guest keeps their own party", got)
			}
		})
	}
}

// The room's Invite names a friend by account or a typed BattleTag (24001); Accept sends back the room id 23302 gave.
func TestARoomInviteThatIsAcceptedSeatsTheInviteeAsAGuest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		invite func(b *player) jamcodec.Message
	}{
		{"by account", func(b *player) jamcodec.Message { return jamcodec.Message{"+0x78": id16(b.account)} }},
		{"by typed name", func(b *player) jamcodec.Message { return jamcodec.Message{"+0x88": b.account.BattleTag()} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			a, b := f.login("Alpha"), f.login("Bravo")
			createRoom(a, "Alpha's Game")
			a.Expect(jamgroups.CustomGames, 23310)
			a.Send(jamgroups.GameRequest, 24001, tc.invite(b))
			invite := b.Expect(jamgroups.CustomGames, 23302).Value
			if got := jamcodec.UintAt(jamcodec.MessageAt(jamcodec.MessageAt(invite, "+0x78"), "+0x0"), "+0x0"); got != a.account.ID {
				t.Fatalf("got the inviter %X, want Alpha %X", got, a.account.ID)
			}
			b.Send(jamgroups.GameRequest, 24006, jamcodec.Message{"+0x78": jamcodec.MessageAt(invite, "+0xE0")})
			b.Expect(jamgroups.CustomGames, 23304)
			if room := f.room(a); len(room.Guests) != 1 || room.Guests[0] != b.account {
				t.Fatalf("got guests %v, want Bravo", room.Guests)
			}
		})
	}
}

// A room that closes withdraws its invites (23303 with its id), so that no client keeps one to accept.
func TestARoomThatClosesWithdrawsItsInvites(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	a.Send(jamgroups.GameRequest, 24001, jamcodec.Message{"+0x78": id16(b.account)})
	room := jamcodec.MessageAt(b.Expect(jamgroups.CustomGames, 23302).Value, "+0xE0")
	a.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{"+0x78": room, "+0x88": false, "+0x89": false})
	withdrawn := b.Expect(jamgroups.CustomGames, 23303).Value
	if got, want := jamcodec.ListAt(jamcodec.MessageAt(withdrawn, "+0x78"), "+0x0"), jamcodec.ListAt(room, "+0x0"); !slices.Equal(got, want) {
		t.Fatalf("got the withdrawn room %v, want the invite's %v", got, want)
	}
}

// settled returns once the lobby has handled what the player sent so far: it handles a session's requests in order, so the
// answer to a later request means the earlier ones are done. Another session's request is not ordered after them: a
// setting one player saves must be settled before another player's request that reads it.
func settled(p *player) {
	p.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
	p.Expect(jamgroups.GameBrowser, 40603)
}

// invited reports whether the target got a room invite from what the inviter sent so far.
func invited(inviter, target *player) bool {
	inviter.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
	inviter.Expect(jamgroups.GameBrowser, 40603) // the lobby handles a session's requests in order: the invite is done
	return len(messagesOf(target.Flush(), jamgroups.CustomGames, 23302)) > 0
}

// The owner's Custom Game Members Can Invite (saved value E0614D) off leaves inviting to the owner.
func TestMembersCanInviteOffLeavesInvitingToTheOwner(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	b.Send(jamgroups.GameRequest, 24001, jamcodec.Message{"+0x78": id16(c.account)})
	if !invited(b, c) {
		t.Fatal("a guest's invite did not reach Charlie while Alpha never saved the option")
	}
	a.Send(jamgroups.SocialOut, 22204, jamcodec.Message{"+0x78": []any{
		jamcodec.Message{"+0x0": int64(0), "+0x8": int64(content.CustomGameMembersCanInviteKey)},
	}})
	settled(a)
	b.Send(jamgroups.GameRequest, 24001, jamcodec.Message{"+0x78": id16(c.account)})
	if invited(b, c) {
		t.Fatal("a guest's invite reached Charlie, want it refused: Alpha turned Members Can Invite off")
	}
	a.Send(jamgroups.GameRequest, 24001, jamcodec.Message{"+0x78": id16(c.account)})
	if !invited(a, c) {
		t.Fatal("the owner's invite did not reach Charlie")
	}
}

// Receive Custom Game Invites From set to Friends (Social block +0xE = 1) takes invites from friends only.
func TestInvitesFromFriendsTakesOnlyFriendsInvites(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, c := f.login("Alpha"), f.login("Charlie")
	c.Send(jamgroups.SocialOut, 22202, jamcodec.Message{"+0x78": jamcodec.Message{"+0xE": uint64(1)}})
	settled(c)
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	a.Send(jamgroups.GameRequest, 24001, jamcodec.Message{"+0x78": id16(c.account)})
	if invited(a, c) {
		t.Fatal("Alpha's invite reached Charlie, who takes invites from friends only")
	}
	f.h.Server.LockState()
	c.account.Profile.Friends = append(c.account.Profile.Friends, "Alpha")
	f.h.Server.UnlockState()
	a.Send(jamgroups.GameRequest, 24001, jamcodec.Message{"+0x78": id16(c.account)})
	if !invited(a, c) {
		t.Fatal("Alpha's invite did not reach Charlie, whose friend Alpha is")
	}
}

func TestAnAcceptFromAPlayerInAnotherRoomJoinsNothing(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	createRoom(b, "Bravo's Game")
	b.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	b.Send(jamgroups.GameRequest, 24006, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
	b.Expect(jamgroups.GameBrowser, 40603) // the lobby handles a session's requests in order: the accept is done
	if room := f.room(a); len(room.Guests) != 0 {
		t.Fatalf("got guests %v in Alpha's room, want none: Bravo is in a room", room.Guests)
	}
}

func TestAGuestWhoLeavesTheRoomLeavesOnlyTheRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	b.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}, "+0x88": false, "+0x89": false,
	})
	b.Expect(jamgroups.CustomGames, 23311)
	room := f.room(a)
	if room == nil {
		t.Fatal("got no room after the guest left, want Alpha's room to stay")
	}
	if _, seated := room.Slots[b.account.ID]; seated || len(room.Guests) != 0 {
		t.Fatal("the guest who left still has a place in the room")
	}
}

func TestTheRosterMenuMovesHandsOverAndRemovesAGuest(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
		"+0x78": jamcodec.ID16(b.account.ID), "+0x88": uint64(2), "+0x89": uint64(3), "+0x8A": uint64(255),
	})
	want := services.CustomSlot{Section: services.SectionSpectators, Team: 2, Slot: 0}
	testutil.WaitFor(t, "Bravo with the spectators", func() bool { return f.room(a).Slots[b.account.ID] == want })
	a.Send(jamgroups.GameRequest, 24014, jamcodec.Message{"+0x78": jamcodec.ID16(b.account.ID)})
	testutil.WaitFor(t, "Bravo owning the room", func() bool { return f.room(a).Owner == b.account })
	b.Send(jamgroups.GameRequest, 24014, jamcodec.Message{"+0x78": jamcodec.ID16(a.account.ID)})
	testutil.WaitFor(t, "Alpha owning the room again", func() bool { return f.room(a).Owner == a.account })
	a.Send(jamgroups.GameRequest, 24002, jamcodec.Message{"+0x78": jamcodec.ID16(b.account.ID)})
	b.Expect(jamgroups.CustomGames, 23311)
	if room := f.room(a); len(room.Guests) != 0 {
		t.Fatal("the removed guest is still in the room")
	}
}

func TestAGuestOwnerWhoRemovesTheLastMemberSeesTheNewRoster(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	a.Send(jamgroups.GameRequest, 24014, jamcodec.Message{"+0x78": jamcodec.ID16(b.account.ID)})
	testutil.WaitFor(t, "Bravo owning the room", func() bool { return f.room(a).Owner == b.account })
	b.Send(jamgroups.GameRequest, 24002, jamcodec.Message{"+0x78": jamcodec.ID16(a.account.ID)})
	a.Expect(jamgroups.CustomGames, 23311)
	// Earlier rosters (Make Owner's) may still be queued: the newest one counts.
	rows := 0
	for range 4 {
		if rows = len(jamcodec.ListAt(b.Expect(jamgroups.MatchLobby, 53002).Value, "+0x78")); rows == 1 {
			return
		}
	}
	t.Fatalf("got %d roster rows after the removal, want Bravo's alone", rows)
}

func TestAPlayerWhoJoinsARoomWhoseMatchIsOnJoinsTheMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, a.account.ID, match))
	f.h.Server.UnlockState()
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.Handoff, 20600)
	if got := matchOf(f, b); got != match {
		t.Fatalf("got Bravo in match %v, want the room's %v", got, match)
	}
}

func TestARoomWhoseCreatorLeavesStaysListedForTheGuestWhoOwnsIt(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	a.Send(jamgroups.GameRequest, 24014, jamcodec.Message{"+0x78": jamcodec.ID16(b.account.ID)})
	testutil.WaitFor(t, "Bravo owning the room", func() bool { return f.room(a).Owner == b.account })
	a.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}, "+0x88": false, "+0x89": false,
	})
	a.Expect(jamgroups.CustomGames, 23311)
	testutil.WaitFor(t, "the room on Bravo's party", func() bool { return f.room(b) != nil && f.room(b).ID == id })
	a.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
	if games := jamcodec.ListAt(a.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88"); len(games) != 1 {
		t.Fatalf("got %d listed games for Alpha, want the room Bravo owns", len(games))
	}
}

func TestAnyoneInARoomMayUseTheTeamCommands(t *testing.T) {
	// No account may use the chat commands here: .team1 and .team2 are anyone's in a room.
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.CustomGames, 23310)
	if got := f.say(a, ".team2"); got == ".team2" {
		t.Fatal("got .team2 as chat, want it run as a command")
	}
}

func TestLeaveGameInTheMatchLeavesTheCustomGame(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, a.account.ID, match))
	f.h.Server.UnlockState()
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.Handoff, 20600)
	b.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{uint64(match[0]), uint64(match[1])}}, "+0x88": false, "+0x89": false,
	})
	b.Expect(jamgroups.CustomGames, 23311)
	if room := f.room(a); room == nil || len(room.Guests) != 0 {
		t.Fatal("got the guest still in the room after Leave Game, want them out and the room kept")
	}
}

// speedTwice is the hero setting Movement Speed (0x2531, a float) at 200%, as a settings entry carries it.
var speedTwice = jamcodec.Message{"+0x0": uint64(math.Float32bits(2)), "+0x4": uint64(0x2531), "+0x6": uint64(2)}

// genjiItem is Genji's (hero index 0x29) settings on a team: Movement Speed at 200%.
func genjiItem() jamcodec.Message {
	return jamcodec.Message{"+0x0": []any{jamcodec.Clone(speedTwice)}, "+0x18": uint64(0x29)}
}

// roomSettingsOf is a copy of the room's settings, as the editor sends them whole (24008).
func roomSettingsOf(f *fixture, a *player) jamcodec.Message {
	f.t.Helper()
	room := f.room(a)
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	return jamcodec.Clone(room.Settings).(jamcodec.Message)
}

// chosenMode is the index and a copy of the room's mode entry that Start plays: the one of its first map's mode.
func chosenMode(f *fixture, a *player) (int, jamcodec.Message) {
	f.t.Helper()
	room := f.room(a)
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	mapEntry := jamcodec.ListAt(room.Settings, "+0x0")[0].(jamcodec.Message)
	mode := jamcodec.UintAt(jamcodec.MessageAt(mapEntry, "+0x0"), "+0xB0")
	for i, raw := range jamcodec.ListAt(room.Settings, "+0x18") {
		if entry := raw.(jamcodec.Message); jamcodec.UintAt(entry, "+0xB0") == mode {
			return i, jamcodec.Clone(entry).(jamcodec.Message)
		}
	}
	f.t.Fatal("the room has no mode entry of its map's mode")
	return 0, nil
}

// startedSpec starts the room and is the match spec it made.
func startedSpec(f *fixture, a *player) gamehost.MapSpec {
	f.t.Helper()
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	spec, ok := f.h.Game.MatchSpec(matchOf(f, a))
	if !ok {
		f.t.Fatal("no match")
	}
	return spec
}

// One hero's settings, which the editor sends on their own (24011: {item, entry index, team index, more}), reach the
// room's match on their team; the editor gets them back (23315) and the room's queue after its mode (23307).
func TestOneHerosSettingsFromTheEditorReachTheRoomsMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	index, _ := chosenMode(f, a)
	a.Send(jamgroups.GameRequest, 24011, jamcodec.Message{
		"+0x78": genjiItem(), "+0x98": uint64(index), "+0x9C": uint64(1), "+0xA0": false,
	})
	if echo := a.Expect(jamgroups.CustomGames, 23315); jamcodec.UintAt(jamcodec.MessageAt(echo.Value, "+0x78"), "+0x18") != 0x29 {
		t.Fatalf("got %v on the editor's queue, want Genji's settings", echo.Value)
	}
	if part := a.Expect(jamgroups.CustomGames, 23307); jamcodec.UintAt(part.Value, "+0x9C") != 1 {
		t.Fatalf("got %v on the room's queue, want Genji's settings on team 2", part.Value)
	}
	want := gamehost.HeroSetting{ID: 0x2531, Kind: gamehost.SettingFloat, Bits: math.Float32bits(2)}
	got := startedSpec(f, a).HeroSettings[1].Heroes[guidname.HeroGenji]
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got Genji's settings %+v on team 2, want %+v", got, want)
	}
}

// Start's upload carries one hero's settings after the modes (40805), and the match plays with them.
func TestAStartUploadsHeroSettingsReachTheMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	_, mode := chosenMode(f, a)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	mapEntry := jamcodec.ListAt(settings, "+0x0")[0]
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(1), "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": mapEntry, "+0x1B8": true})
	a.Send(jamgroups.CustomLaunch, 40804, jamcodec.Message{"+0x78": mode, "+0x1B0": true})
	a.Send(jamgroups.CustomLaunch, 40805, jamcodec.Message{"+0x78": genjiItem(), "+0x98": uint64(0), "+0x9C": uint64(0), "+0xA0": false})
	a.Flush()
	if got := startedSpec(f, a).HeroSettings[0].Heroes[guidname.HeroGenji]; len(got) != 1 {
		t.Fatalf("got Genji's settings %+v on team 1, want the uploaded one", got)
	}
}

// The room's mode entry gives the match its team sizes (team +0x61) and its mode settings (+0xD8).
func TestTheModeEntryGivesTheMatchItsTeamSizesAndModeSettings(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	_, mode := chosenMode(f, a)
	teams := jamcodec.ListAt(mode, "+0xC0")
	teams[0].(jamcodec.Message)["+0x61"], teams[1].(jamcodec.Message)["+0x61"] = uint8(2), uint8(3)
	mode["+0xD8"] = []any{jamcodec.Message{"+0x0": uint64(0x25CB), "+0x4": uint64(0x25C8), "+0x6": uint64(3)}} // Game Mode Start: Manual
	a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": mode, "+0x1B0": false})
	a.Expect(jamgroups.CustomGames, 23314)
	spec := startedSpec(f, a)
	if spec.Owner != a.account.ID {
		t.Errorf("got owner %X in the match spec, want the room's owner %X, who may pause it", spec.Owner, a.account.ID)
	}
	if spec.TeamSizes != [2]int{2, 3} {
		t.Errorf("got team sizes %v, want [2 3]", spec.TeamSizes)
	}
	want := []gamehost.HeroSetting{{ID: 0x25C8, Kind: gamehost.SettingEnum, Bits: 0x25CB}}
	if !slices.Equal(spec.ModeRules, want) {
		t.Errorf("got mode settings %+v, want %+v", spec.ModeRules, want)
	}
}

// The room's Minimum Latency (CGOptions.minimumLatencyNS, settings +0x1C8) reaches the match.
func TestTheRoomsMinimumLatencyReachesTheMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := f.room(a).Settings
	f.h.Server.LockState()
	settings["+0x1C8"] = int64(80_000_000)
	f.h.Server.UnlockState()
	if got := startedSpec(f, a).MinimumLatencyNS; got != 80_000_000 {
		t.Fatalf("got a minimum latency of %d ns in the match spec, want the room's 80 ms", got)
	}
}

// A mode turned off on the Modes screen (bit 0 of +0x108 clear) stays off in the room and in the editor's answer.
func TestAModeTurnedOffStaysOff(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	_, mode := chosenMode(f, a)
	mode["+0x108"] = uint8(0)
	a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": mode, "+0x1B0": false})
	if got := jamcodec.UintAt(jamcodec.MessageAt(a.Expect(jamgroups.CustomGames, 23314).Value, "+0x78"), "+0x108"); got != 0 {
		t.Errorf("the editor's answer has flags %d, want 0", got)
	}
	room := f.room(a)
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	for _, raw := range jamcodec.ListAt(room.Settings, "+0x18") {
		if e := raw.(jamcodec.Message); jamcodec.UintAt(e, "+0xA8") == jamcodec.UintAt(mode, "+0xA8") && jamcodec.UintAt(e, "+0x108") != 0 {
			t.Errorf("the room's mode has flags %d, want 0", jamcodec.UintAt(e, "+0x108"))
		}
	}
}

func TestAModeWithoutPlayableSeatsRefusesTheStart(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	_, mode := chosenMode(f, a)
	for _, team := range jamcodec.ListAt(mode, "+0xC0") {
		team.(jamcodec.Message)["+0x61"] = uint8(0)
	}
	a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": mode, "+0x1B0": false})
	a.Expect(jamgroups.CustomGames, 23314)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	if got := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value); !strings.HasPrefix(got, "Cannot start the custom game: ") {
		t.Fatalf("custom start notice = %q", got)
	}
	if p, _ := f.h.Game.PlayerOf(context.Background(), a.account.ID); p != nil {
		t.Fatal("got a match with one player on a team of none")
	}
}

func TestRandomDuelsReseatsAFullTeamAndStarts(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settled(a)
	a.Flush()
	room := f.room(a)
	original := jamcodec.Clone(room.Settings).(jamcodec.Message)
	b.Send(jamgroups.GameRequest, 24020, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{room.ID[0], room.ID[1]}},
	})
	b.Expect(jamgroups.CustomGames, 23320)
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
		"+0x78": id16(b.account), "+0x88": uint8(0), "+0x89": uint8(0), "+0x8A": uint8(1),
	})
	a.Expect(jamgroups.MatchLobby, 53002)

	settings := jamcodec.Clone(original).(jamcodec.Message)
	mapEntry := jamcodec.ListAt(settings, "+0x0")[0].(jamcodec.Message)
	mapEntry["+0x138"] = uint64(guidname.MapEcopointAntarctica)
	mode := jamcodec.MessageAt(mapEntry, "+0x0")
	mode["+0xA8"], mode["+0xB0"] = uint64(0x0FD0000000000068), uint64(guidname.ModeElimination)
	mode["+0xC0"] = []any{
		jamcodec.Message{"+0x60": uint8(0), "+0x61": uint8(1)},
		jamcodec.Message{"+0x60": uint8(1), "+0x61": uint8(1)},
	}
	settings["+0x0"], settings["+0x18"] = []any{mapEntry}, []any{mode}
	for _, preset := range []struct {
		settings jamcodec.Message
		seats    uint64
	}{{settings, 1}, {original, 6}, {settings, 1}} {
		a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": preset.settings})
		roster := a.Expect(jamgroups.MatchLobby, 53002).Value
		byAccount := map[uint64][3]int64{}
		for _, raw := range jamcodec.ListAt(roster, "+0x78") {
			record := raw.(jamcodec.Message)
			card := jamcodec.MessageAt(record, "+0x0")
			id := jamcodec.UintAt(jamcodec.MessageAt(card, "+0x0"), "+0x0")
			byAccount[id] = [3]int64{jamcodec.IntAt(record, "+0xAC"), jamcodec.IntAt(record, "+0xA8"), jamcodec.IntAt(record, "+0xAF")}
		}
		if alpha, ok := byAccount[a.account.ID]; !ok || alpha != [3]int64{0, 0, 0} || byAccount[b.account.ID] != [3]int64{0, 1, 0} {
			t.Fatalf("got roster %v, want Alpha in team 0 and Bravo in team 1", byAccount)
		}
		b.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
		listed := jamcodec.ListAt(b.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88")
		if len(listed) != 1 {
			t.Fatalf("got %d rooms in the browser, want one", len(listed))
		}
		entry := jamcodec.MessageAt(listed[0].(jamcodec.Message), "+0x0")
		if jamcodec.UintAt(entry, "+0xCB") != preset.seats || jamcodec.UintAt(entry, "+0xCC") != preset.seats {
			t.Fatalf("browser got team sizes %d and %d, want %d and %d", jamcodec.UintAt(entry, "+0xCB"),
				jamcodec.UintAt(entry, "+0xCC"), preset.seats, preset.seats)
		}
	}
	spec := startedSpec(f, a)
	b.Expect(jamgroups.Handoff, 20600)
	if spec.ModeGUID != guidname.ModeElimination || spec.TeamSizes != [2]int{1, 1} {
		t.Fatalf("got mode %X, seats %v, want Elimination with one seat per team", spec.ModeGUID, spec.TeamSizes)
	}
}

// A free-for-all mode (Deathmatch, which its queue card plays free for all) starts a free-for-all match of its teams'
// sizes together.
func TestAFreeForAllModeStartsAFreeForAllMatch(t *testing.T) {
	const (
		anubis     = guidname.MapTempleOfAnubis
		deathmatch = guidname.ModeDeathmatch
		dmRuleset  = guidname.RulesetDeathmatch
	)
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	_, mode := chosenMode(f, a)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	mapEntry := jamcodec.ListAt(settings, "+0x0")[0].(jamcodec.Message)
	mapEntry["+0x138"] = uint64(anubis)
	setup := jamcodec.MessageAt(mapEntry, "+0x0")
	setup["+0xA8"], setup["+0xB0"] = uint64(dmRuleset), uint64(deathmatch)
	mode["+0xA8"], mode["+0xB0"] = uint64(dmRuleset), uint64(deathmatch)
	mode["+0xC0"] = []any{jamcodec.Message{"+0x60": uint8(4), "+0x61": uint8(8)}}
	settings["+0x0"], settings["+0x18"] = []any{mapEntry}, []any{mode}
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	a.Expect(jamgroups.CustomGames, 23312)
	spec := startedSpec(f, a)
	if !spec.FreeForAll || spec.TeamSizes[0] != 8 || spec.ModeGUID != deathmatch {
		t.Fatalf("got mode 0x%X, free for all %v, sizes %v; want Deathmatch free for all of 8", spec.ModeGUID, spec.FreeForAll, spec.TeamSizes)
	}
}

func TestFreeForAllEditKeepsRoomRosterAndAcceptsNativeMoves(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settled(a)
	a.Flush()

	room := f.room(a)
	original := jamcodec.Clone(room.Settings).(jamcodec.Message)
	settings := jamcodec.Clone(original).(jamcodec.Message)
	mapEntry := jamcodec.ListAt(settings, "+0x0")[0].(jamcodec.Message)
	mode := jamcodec.MessageAt(mapEntry, "+0x0")
	mapEntry["+0x138"] = uint64(guidname.MapTempleOfAnubis)
	mode["+0xA8"], mode["+0xB0"] = uint64(guidname.RulesetDeathmatch), uint64(guidname.ModeDeathmatch)
	mode["+0xC0"] = []any{jamcodec.Message{"+0x60": uint8(4), "+0x61": uint8(8)}}
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings, "+0x3D0": true})
	a.Send(jamgroups.GameRequest, 24009, jamcodec.Message{"+0x78": mapEntry, "+0x1B8": true})
	a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": mode, "+0x1B0": true})
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x191": false})

	row := func(message jamcodec.Message, field string, account uint64, section, team, slot int64) {
		t.Helper()
		for _, raw := range jamcodec.ListAt(message, field) {
			record, _ := raw.(jamcodec.Message)
			id := jamcodec.UintAt(jamcodec.MessageAt(jamcodec.MessageAt(record, "+0x0"), "+0x0"), "+0x0")
			if id != account {
				continue
			}
			got := [3]int64{jamcodec.IntAt(record, "+0xAC"), jamcodec.IntAt(record, "+0xA8"), jamcodec.IntAt(record, "+0xAF")}
			if got != [3]int64{section, team, slot} {
				t.Fatalf("account %X row is %v, want %v", account, got, [3]int64{section, team, slot})
			}
			return
		}
		t.Fatalf("account %X is missing from the roster", account)
	}
	row(a.Expect(jamgroups.MatchLobby, 53002).Value, "+0x78", a.account.ID, 0, 2, 0)
	b.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
	listed := jamcodec.ListAt(b.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88")
	if len(listed) != 1 {
		t.Fatalf("got %d rooms in the browser, want one", len(listed))
	}
	entry := jamcodec.MessageAt(listed[0].(jamcodec.Message), "+0x0")
	if jamcodec.UintAt(entry, "+0xCB") != 0 || jamcodec.UintAt(entry, "+0xCC") != 0 || jamcodec.UintAt(entry, "+0xCD") != 8 {
		t.Fatalf("browser got team sizes %d and %d and FFA capacity %d, want 8 FFA seats", jamcodec.UintAt(entry, "+0xCB"),
			jamcodec.UintAt(entry, "+0xCC"), jamcodec.UintAt(entry, "+0xCD"))
	}

	b.Send(jamgroups.GameRequest, 24020, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{room.ID[0], room.ID[1]}}})
	joined := b.Expect(jamgroups.CustomGames, 23320).Value
	row(joined, "+0x4F0", a.account.ID, 0, 2, 0)
	row(joined, "+0x4F0", b.account.ID, 0, 2, 1)
	a.Expect(jamgroups.MatchLobby, 53002)

	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{"+0x78": id16(a.account), "+0x88": uint8(0), "+0x89": uint8(2), "+0x8A": uint8(7)})
	row(a.Expect(jamgroups.MatchLobby, 53002).Value, "+0x78", a.account.ID, 0, 2, 7)
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{"+0x78": id16(b.account), "+0x88": uint8(2), "+0x89": uint8(2), "+0x8A": uint8(0)})
	moved := a.Expect(jamgroups.MatchLobby, 53002).Value
	row(moved, "+0x78", a.account.ID, 0, 2, 7)
	row(moved, "+0x78", b.account.ID, 2, 2, 0)

	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": original})
	back := a.Expect(jamgroups.MatchLobby, 53002).Value
	row(back, "+0x78", a.account.ID, 0, 1, 3)
	row(back, "+0x78", b.account.ID, 2, 2, 0)
}

// inPlace sets OW174_RESTART=inplace on the fixture's lobby: a Restart makes the match again in place.
func inPlace(f *fixture) {
	f.h.Server.Switches = func(name string) string { return map[string]string{handlers.RestartSwitch: "inplace"}[name] }
}

// With OW174_RESTART=inplace, Restart with the settings Start had makes the room's match again in place: the players
// stay in it, with no trip to the room.
func TestRestartMakesTheMatchAgainInPlace(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	inPlace(f)
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(3)})
	testutil.WaitFor(t, "the restart", func() bool { return f.h.Game.Restarts(match) == 1 })
	if home, _ := f.h.Game.GoingHome(context.Background(), a.account.ID, match); home || matchOf(f, a) != match {
		t.Fatalf("got the player sent home %v, in %v; want them kept in %v", home, matchOf(f, a), match)
	}
	if notice := a.Expect(jamgroups.CustomGames, 23319); jamcodec.UintAt(notice.Value, "+0x78") != guidname.TextRestarted {
		t.Fatalf("the room's notice is text %X, want 0E3B: Custom game match restarted by moderator.", jamcodec.UintAt(notice.Value, "+0x78"))
	}
}

// A Restart reloads, as the retail one does: the game leaves the match, and the new match's handoff follows soon after
// it is back (restartLeaveWait, or OW174_RESTART=leave:MS), not after the room's three seconds.
func TestARestartHandsTheGameToANewMatchSoonAfterItLeft(t *testing.T) {
	if handlers.RestartSwitch != bodyscript.EnvRestart {
		t.Fatalf("the lobby reads %s, the switches have %s", handlers.RestartSwitch, bodyscript.EnvRestart)
	}
	for _, value := range []string{"", "leave:100"} {
		t.Run("OW174_RESTART="+value, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			f.h.Server.Switches = func(name string) string { return map[string]string{handlers.RestartSwitch: value}[name] }
			a := f.login("Alpha")
			createRoom(a, "Room")
			a.Expect(jamgroups.MatchLobby, 53002)
			a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
			a.Expect(jamgroups.Handoff, 20600)
			match := matchOf(f, a)
			events := f.h.Game.Events()
			f.h.Game.Connect(a.account.ID)
			f.h.Server.LockState()
			handlers.GameJoined(f.h.Server, (<-events).(gamehost.Joined))
			f.h.Server.UnlockState()
			a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(3)})
			testutil.WaitFor(t, "the game sent out of the match", func() bool {
				home, _ := f.h.Game.GoingHome(context.Background(), a.account.ID, match)
				return home
			})
			f.h.Game.Disconnect(a.account.ID)
			back := time.Now()
			f.h.Server.LockState()
			handlers.GameLeft(f.h.Server, (<-events).(gamehost.Left))
			f.h.Server.UnlockState()
			a.Expect(jamgroups.Handoff, 20600)
			if waited := time.Since(back); waited > time.Second {
				t.Fatalf("the new match's handoff came %v after the game was back, want well under a second", waited)
			}
			if f.h.Game.Restarts(match) != 0 {
				t.Fatal("the match was made again in place")
			}
		})
	}
}

// With OW174_RESTART=inplace, a mode setting changed in the room after Start: the games hold Start's setup from its
// 20300, which a restart in place does not send again, so the restart goes through the room, where the next Start gives
// them the new one.
func TestARestartAfterTheSettingsChangedGoesThroughTheRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	inPlace(f)
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	_, mode := chosenMode(f, a)
	mode["+0xD8"] = []any{jamcodec.Message{"+0x0": uint64(0x25CB), "+0x4": uint64(0x25C8), "+0x6": uint64(3)}} // Game Mode Start: Manual
	a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": mode, "+0x1B0": false})
	a.Expect(jamgroups.CustomGames, 23314)
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": roomSettingsOf(f, a)}) // the editor's whole settings, as each edit sends
	if notice := a.Expect(jamgroups.CustomGames, 23319); jamcodec.UintAt(notice.Value, "+0x78") != guidname.TextSettingsLater {
		t.Fatalf("the room's notice is text %X, want 0E3C: Custom game settings updated, will take effect next match.",
			jamcodec.UintAt(notice.Value, "+0x78"))
	}
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(3)})
	testutil.WaitFor(t, "the trip to the room", func() bool {
		home, _ := f.h.Game.GoingHome(context.Background(), a.account.ID, match)
		return home
	})
	if n := f.h.Game.Restarts(match); n != 0 {
		t.Fatalf("the match was made again in place %d times, want none: the games would keep Start's setup", n)
	}
	f.h.Server.LockState()
	restart := f.h.Server.Social.PartyOf(a.account).Custom.Restart
	f.h.Server.UnlockState()
	if !restart {
		t.Fatal("the room does not start again once its player is back")
	}
}

// setLobbyRules sets the room's lobby rules (team rules at +0x1D0, map rules at +0x1E0) as the editor would.
func setLobbyRules(f *fixture, a *player, shuffle uint64, swap bool, nextMap, mapChange, back uint64) {
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	room := f.h.Server.Social.PartyOf(a.account).Custom
	team := jamcodec.MessageAt(room.Settings, "+0x1D0")
	team["+0x0"], team["+0xC"] = int32(shuffle), swap
	maps := jamcodec.MessageAt(room.Settings, "+0x1E0")
	maps["+0x0"], maps["+0x4"], maps["+0x8"] = int32(nextMap), int32(mapChange), int32(back)
}

// finish is the game server's report that the room's match is over by its rules.
func finish(f *fixture, match gamehost.MatchID) {
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	handlers.GameFinished(f.h.Server, gamehost.Finished{Match: match})
}

// After a match that is over, the room's lobby rules decide: back to the room after every match (the client's first
// value), or with Return to Lobby never the match made again in place, and with Map Rotation after every match the next
// map of the list, which the games load through the room. Swap Teams puts the players on the other team.
func TestTheLobbyRulesDecideWhatComesAfterAMatch(t *testing.T) {
	for _, c := range []struct {
		name               string
		mapChange, back    uint64
		swap               bool
		wantHome, wantNext bool
		wantRestarts       int
		inPlace            bool // OW174_RESTART=inplace
	}{
		{"back to the room after every match", 3, 1, false, true, false, 0, false},
		{"never back, same map: the games load it again", 3, 3, true, true, false, 0, false},
		{"never back, same map, in place: made again", 3, 3, true, false, false, 1, true},
		{"never back, next map every match: the games load it", 1, 3, false, true, true, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			if c.inPlace {
				inPlace(f)
			}
			a := f.login("Alpha")
			createRoom(a, "Room")
			a.Expect(jamgroups.MatchLobby, 53002)
			first := jamcodec.UintAt(jamcodec.ListAt(f.room(a).Settings, "+0x0")[0].(jamcodec.Message), "+0x138")
			setLobbyRules(f, a, 3, c.swap, 1, c.mapChange, c.back)
			a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
			a.Expect(jamgroups.Handoff, 20600)
			match := matchOf(f, a)
			f.h.Game.Connect(a.account.ID)
			finish(f, match)
			home, _ := f.h.Game.GoingHome(context.Background(), a.account.ID, match)
			room := f.room(a)
			if home != c.wantHome || f.h.Game.Restarts(match) != c.wantRestarts {
				t.Fatalf("sent home %v, %d restarts; want %v, %d", home, f.h.Game.Restarts(match), c.wantHome, c.wantRestarts)
			}
			if next := room.MapGUID != 0 && room.MapGUID != first; next != c.wantNext {
				t.Fatalf("the room's next map is 0x%X (first 0x%X): moved on %v, want %v", room.MapGUID, first, next, c.wantNext)
			}
			if team := room.Slots[a.account.ID].Team; c.swap != (team == 1) {
				t.Fatalf("Alpha sits on team %d after the match, swap teams %v", team, c.swap)
			}
		})
	}
}

// A new room tells its members the maps the server can host (23301), among them every map the room offers, and no
// training map, as the login does; the login's own 23301 lists every map header.
func TestANewRoomNamesTheMapsTheServerCanHost(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	all := len(jamcodec.ListAt(a.Expect(jamgroups.CustomGames, 23301).Value, "+0x78"))
	createRoom(a, "Room")
	hostable := a.Expect(jamgroups.CustomGames, 23301)
	maps := jamcodec.ListAt(hostable.Value, "+0x78")
	if len(maps) == 0 || len(maps) >= all || len(jamcodec.ListAt(hostable.Value, "+0x90")) != 0 {
		t.Fatalf("got %d maps of the login's %d and %v training maps, want the hostable ones and none", len(maps), all, hostable.Value["+0x90"])
	}
	offered := map[uint64]bool{}
	for _, m := range maps {
		g, _ := jamcodec.Uint(m)
		offered[g] = true
	}
	for _, raw := range jamcodec.ListAt(f.room(a).Settings, "+0x0") {
		if g := jamcodec.UintAt(raw.(jamcodec.Message), "+0x138"); !offered[g] {
			t.Errorf("the room offers map 0x%X, which 23301 leaves out", g)
		}
	}
}

// 24019 kind 1 names the owner's room, within 64 characters; another kind names nothing.
func TestTheOwnerNamesTheRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.CustomGames, 23310) // the new room's
	named := func(kind uint64, text string) {
		a.Send(jamgroups.GameRequest, 24019, jamcodec.Message{"+0x78": kind, "+0x80": text, "+0xA8": uint64(0)})
	}
	shown := func() string {
		return jamcodec.StringAt(jamcodec.MessageAt(a.Expect(jamgroups.CustomGames, 23310).Value, "+0x88"), "+0x88")
	}
	named(1, " Alpha's Game ")
	if got := shown(); got != "Alpha's Game" {
		t.Fatalf("the room's bindings name it %q, want Alpha's Game", got)
	}
	named(2, "Team Red")
	if got := shown(); got != "Alpha's Game" {
		t.Fatalf("the bindings after Team 1's name name the room %q, want Alpha's Game", got)
	}
	named(1, "Fag's shit Game") // #750
	if got := shown(); got != "***'s **** Game" {
		t.Errorf("the room is shown as %q, want its bad words as asterisks", got)
	}
	named(1, strings.Repeat("x", 65))
	named(1, "Last")
	if got := shown(); got != "Last" {
		t.Errorf("the room's next bindings name it %q, want Last: a name too long named it", got)
	}
}

// Start sends the room's spectators to its match as spectators (gamehost.SpectatorTeam), with the players.
func TestStartSendsTheSpectatorsToWatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.join(a, b)
	createRoom(a, "Room")
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{"+0x78": id16(b.account), "+0x88": uint8(2), "+0x89": uint8(2), "+0x8A": uint8(0)})
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	b.Expect(jamgroups.Handoff, 20600)
	snaps, _ := f.h.Game.Snapshot(context.Background())
	teams := map[string]int{}
	for _, s := range snaps {
		for _, p := range s.Players {
			teams[p.Name] = p.Team - 1
		}
	}
	if teams["Alpha"] != 0 || teams["Bravo"] != gamehost.SpectatorTeam {
		t.Fatalf("got teams %v, want Alpha on team 0 and Bravo a spectator", teams)
	}
}

// While the room's match plays, a member moved to the spectators watches it (the match takes the move) instead of
// leaving it, and an AI added in the room joins it.
func TestTheRoomChangesItsMatchWhileItPlays(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.MatchLobby, 53002)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	b.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	for _, p := range []*player{a, b} {
		f.h.Game.Connect(p.account.ID)
		f.h.Server.LockState()
		handlers.GameJoined(f.h.Server, joinedOf(f, p.account.ID, match))
		f.h.Server.UnlockState()
	}
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
		"+0x78": jamcodec.ID16(b.account.ID), "+0x88": uint8(2), "+0x89": uint8(3), "+0x8A": uint8(0xFF),
	})
	a.Flush()
	if got := matchOf(f, b); got != match {
		t.Fatalf("Bravo moved to the spectators is in match %v, want still the room's %v", got, match)
	}
	// the game server takes no move to the spectators: Bravo leaves to join again as one
	// (TestAPlayerMovedToTheSpectatorsInTheMatchJoinsItAgainAsOne)
	if home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match); !home {
		t.Fatal("Bravo moved to the spectators was not sent out of the match to join it again as one")
	}
	a.Send(jamgroups.GameRequest, 24003, jamcodec.Message{"+0x78": []any{
		jamcodec.Message{"+0x0": uint64(guidname.HeroSoldier76), "+0x8": uint64(1), "+0xC": uint64(1)},
	}})
	a.Flush()
	spec, _ := f.h.Game.MatchSpec(match)
	if len(spec.CustomAI) != 1 || spec.CustomAI[0].ID != f.room(a).AI[0].ID || spec.CustomAI[0].Team != 1 {
		t.Fatalf("got the match's AI %+v, want the room's new AI on team 2", spec.CustomAI)
	}
}

// openTo sets the room's Open Custom Game To flags (+0xD8 +0x49, +0x4A, +0x4D) as the client's choice does.
func (f *fixture) openTo(a *player, everyone, friends bool) {
	settings := f.room(a).Settings // the room's own map: room copies only its struct
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	flags := jamcodec.MessageAt(settings, "+0xD8")
	flags["+0x49"], flags["+0x4A"], flags["+0x4D"] = everyone, friends || everyone, everyone
}

// A search names its words and its fields that are set in the log; empty ones are left out.
func TestABrowserSearchLogsWhatItAsksFor(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	a.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{"+0x78": jamcodec.Message{
		"+0x0": []any{jamcodec.Message{"+0x78": "6v6", "+0x60": []any{int64(6), int64(6)}}}, "+0x6B": true, "+0x6C": uint64(0),
	}})
	a.Expect(jamgroups.GameBrowser, 40603)
	f.waitLines("Game browser search", 1)
	text := f.h.Log.Text()
	if !strings.Contains(text, `word "6v6" maps [] names [] modes [] sizes [6 6]; +0x6B true`) || strings.Contains(text, "+0x6C") {
		t.Fatalf("the search is not logged as it was sent:\n%s", text)
	}
}

// The browser's Game Modes and Maps filters (+0x18, +0x30) list a room only when its map and the map's mode are ticked;
// an empty list filters nothing.
func TestTheBrowsersModeAndMapFiltersChooseTheRooms(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	settings := f.room(a).Settings // the room's own map: room copies only its struct
	f.h.Server.LockState()
	entry := jamcodec.ListAt(settings, "+0x0")[0].(jamcodec.Message)
	mapGUID, mode := jamcodec.UintAt(entry, "+0x138"), jamcodec.UintAt(jamcodec.MessageAt(entry, "+0x0"), "+0xB0")
	f.h.Server.UnlockState()
	other := uint64(0x0230000000000001)
	for _, c := range []struct {
		name        string
		modes, maps []any
		party       jamcodec.Message // +0x68: the party's size, the filter on, its second choice
		want        int
	}{
		{"no filter", nil, nil, nil, 1},
		{"its mode ticked", []any{other, mode}, nil, nil, 1},
		{"its mode unticked", []any{other}, nil, nil, 0},
		{"its map ticked", nil, []any{mapGUID}, nil, 1},
		{"its map unticked", nil, []any{mapGUID + 1}, nil, 0},
		// 6 spectators' and 12 players' seats, Alpha in one: Room In Lobby counts them all, Room In Game the teams' alone
		{"room in lobby", nil, nil, jamcodec.Message{"+0x0": uint64(17), "+0x1": uint64(1), "+0x2": uint64(1)}, 1},
		{"no room in lobby", nil, nil, jamcodec.Message{"+0x0": uint64(18), "+0x1": uint64(1), "+0x2": uint64(1)}, 0},
		{"room in game", nil, nil, jamcodec.Message{"+0x0": uint64(11), "+0x1": uint64(1)}, 1},
		{"no room in game", nil, nil, jamcodec.Message{"+0x0": uint64(12), "+0x1": uint64(1)}, 0},
		{"party filter off", nil, nil, jamcodec.Message{"+0x0": uint64(18)}, 1},
	} {
		b.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{"+0x78": jamcodec.Message{"+0x18": c.modes, "+0x30": c.maps, "+0x68": c.party}})
		if got := len(jamcodec.ListAt(b.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88")); got != c.want {
			t.Errorf("%s: got %d rooms, want %d", c.name, got, c.want)
		}
	}
	// both teams' rosters: Genji alone
	const genji, hanzo = uint64(guidname.HeroGenji), uint64(guidname.HeroHanzo)
	_, modeEntry := chosenMode(f, a)
	for _, team := range jamcodec.ListAt(modeEntry, "+0xC0") {
		team.(jamcodec.Message)["+0x48"], team.(jamcodec.Message)["+0x62"] = []any{uint16(genji & 0xFFFF)}, true
	}
	a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": modeEntry, "+0x1B0": false})
	a.Expect(jamgroups.CustomGames, 23314)
	mapName, _ := f.h.Server.Matchmaker.(*matchmaker.Matchmaker).Names(mapGUID, mode)
	if mapName == "" {
		t.Fatalf("map %X has no name", mapGUID)
	}
	word := func(w string) jamcodec.Message { return jamcodec.Message{"+0x78": w} }
	for _, c := range []struct {
		name   string
		search jamcodec.Message
		want   int
	}{
		{"its name", jamcodec.Message{"+0x0": []any{word("ALPHA's")}}, 1},
		{"its name and its sizes", jamcodec.Message{"+0x0": []any{word("game"), word("6v6")}}, 1},
		{"its map's name", jamcodec.Message{"+0x0": []any{word(strings.Fields(mapName)[0])}}, 1},
		{"a word it has not", jamcodec.Message{"+0x0": []any{word("game"), word("zzz")}}, 0},
		{"a hero its rosters allow", jamcodec.Message{"+0x48": []any{hanzo, genji}}, 1},
		{"a hero its rosters leave out", jamcodec.Message{"+0x48": []any{hanzo}}, 0},
	} {
		b.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{"+0x78": c.search})
		if got := len(jamcodec.ListAt(b.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88")); got != c.want {
			t.Errorf("%s: got %d rooms, want %d", c.name, got, c.want)
		}
	}
}

// listed is how many rooms the player's game browser search lists.
func listed(p *player) int {
	p.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
	return len(jamcodec.ListAt(p.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88"))
}

// Open Custom Game To: an Invite Only room is listed for nobody else and takes no join; a Friends Only one is listed
// for the owner's friends; an invite lets its player join either.
// A player who searches a queue joins a room only while its Allow Players Who Are In Queue (+0x1EE) is on.
func TestAPlayerInAQueueJoinsARoomThatAllowsPlayersInQueue(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	b.Expect(jamgroups.Queue, 44201)
	testutil.WaitFor(t, "the search", func() bool { return f.mm.Searching() == 1 })
	allow := func(on bool) {
		settings := f.room(a).Settings
		f.h.Server.LockState()
		settings["+0x1EE"] = on // Allow Players Who Are In Queue
		f.h.Server.UnlockState()
	}
	join := func() {
		b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
		b.Flush()
	}
	allow(false)
	join()
	if guests := f.room(a).Guests; len(guests) != 0 {
		t.Fatalf("got guests %v, want Bravo, who is in a queue, refused", guests)
	}
	allow(true)
	join()
	if guests := f.room(a).Guests; len(guests) != 1 || guests[0] != b.account {
		t.Fatalf("got guests %v, want Bravo, the room allowing players in queue", guests)
	}
}

func TestOpenCustomGameToChoosesWhoFindsTheRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	join := func(p *player) {
		p.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
		p.Flush()
	}
	f.openTo(a, false, false)
	if n := listed(b); n != 0 {
		t.Fatalf("got %d rooms listed for Bravo, want the Invite Only room hidden", n)
	}
	join(b)
	if guests := f.room(a).Guests; len(guests) != 0 {
		t.Fatalf("got guests %v, want none in an Invite Only room", guests)
	}
	f.openTo(a, false, true)
	f.h.Server.LockState()
	a.account.Profile.Friends = append(a.account.Profile.Friends, "Bravo")
	f.h.Server.UnlockState()
	if listed(b) != 1 || listed(c) != 0 {
		t.Fatal("a Friends Only room is not listed for the owner's friend alone")
	}
	join(c)
	if guests := f.room(a).Guests; len(guests) != 0 {
		t.Fatalf("got guests %v, want Charlie, no friend, refused", guests)
	}
	a.Send(jamgroups.GameRequest, 24001, jamcodec.Message{"+0x78": id16(c.account)})
	c.Expect(jamgroups.CustomGames, 23302)
	join(c)
	if guests := f.room(a).Guests; len(guests) != 1 || guests[0] != c.account {
		t.Fatalf("got guests %v, want Charlie, whom Alpha invited", guests)
	}
}

// plainHost is a game server without custom game controls: embedding the interface hides the fake's CustomHost methods.
type plainHost struct{ gamehost.GameHost }

// A game server that is no gamehost.CustomHost still hosts a room's match: Start hands the game over, the game joins,
// and Start Game Mode is refused with the reason (logged) while the match stays on.
func TestARoomsMatchRunsOnAGameServerWithoutCustomControls(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	if _, err := gamehost.Custom(plainHost{f.h.Game}); err != gamehost.ErrNoCustom {
		t.Fatalf("got %v from Custom of a plain host, want ErrNoCustom", err)
	}
	f.h.Server.Game = plainHost{f.h.Game}
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, a.account.ID, match))
	f.h.Server.UnlockState()
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(5)})
	f.waitLines("runs no custom game controls", 1)
	if f.h.Game.GameModeStarted(match) {
		t.Fatal("the game mode started through a host without custom game controls")
	}
	if info, _ := f.h.Game.PlayerOf(context.Background(), a.account.ID); info == nil || info.Match != match {
		t.Fatalf("got %+v, want the player still in the room's match", info)
	}
}

// Leave as group in the room's match leaves the custom game, as the leader's own Leave does: the party does not stay in
// the room's screen with its match still on.
func TestLeaveAsGroupInTheMatchLeavesTheCustomGame(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.join(a, b)
	createRoom(a, "Room")
	b.Expect(jamgroups.CustomGames, 23310)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	b.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	for _, p := range []*player{a, b} {
		f.h.Game.Connect(p.account.ID)
		f.h.Server.LockState()
		handlers.GameJoined(f.h.Server, joinedOf(f, p.account.ID, match))
		f.h.Server.UnlockState()
	}
	a.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{uint64(match[0]), uint64(match[1])}}, "+0x88": true, "+0x89": false,
	})
	b.Expect(jamgroups.CustomGames, 23311)
	if f.room(a) != nil {
		t.Fatal("the room stays after its party left its match as a group")
	}
	if f.members(a.account) != 2 {
		t.Fatal("Leave as group broke up the party")
	}
}

// A guest who joins the room's party becomes one of its members, in the same place: it is in the room once, and its
// Leave leaves the room and the party, not only its guest place.
func TestAGuestWhoJoinsTheRoomsPartyIsInTheRoomOnce(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	place := f.room(a).Slots[b.account.ID]
	f.join(a, b)
	room := f.room(a)
	if len(room.Guests) != 0 || room.Slots[b.account.ID] != place {
		t.Fatalf("got guests %v and Bravo at %+v, want no guest and Bravo still at %+v", room.Guests, room.Slots[b.account.ID], place)
	}
	b.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}, "+0x88": false, "+0x89": false,
	})
	testutil.WaitFor(t, "Bravo out of the party", func() bool { return f.members(a.account) == 1 })
}

// With one map in two modes, Map Rotation moves the room to the map's entry in its other mode, and the next Start plays
// that mode: the room's map is an entry by map and mode (mapEntryKey), not the map alone.
func TestMapRotationPlaysTheSameMapInItsOtherMode(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := roomSettingsOf(f, a)
	var first jamcodec.Message // a map the client lists in Deathmatch and Team Deathmatch
	for _, raw := range jamcodec.ListAt(settings, "+0x0") {
		if e := raw.(jamcodec.Message); jamcodec.UintAt(e, "+0x138") == 0x080000000000005B {
			first = e
		}
	}
	inMode := func(mode uint64) jamcodec.Message {
		entry := jamcodec.Clone(first).(jamcodec.Message)
		jamcodec.MessageAt(entry, "+0x0")["+0xB0"] = mode
		return entry
	}
	clientMode := func(mode uint64) jamcodec.Message {
		return jamcodec.Message{"+0xA8": uint64(0), "+0xB0": mode, "+0x108": uint8(1), "+0xC0": []any{
			jamcodec.Message{"+0x60": uint8(0), "+0x61": uint8(6)}, jamcodec.Message{"+0x60": uint8(1), "+0x61": uint8(6)},
		}}
	}
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	a.Send(jamgroups.GameRequest, 24009, jamcodec.Message{"+0x78": inMode(guidname.ModeDeathmatch), "+0x1B8": true})
	a.Send(jamgroups.GameRequest, 24009, jamcodec.Message{"+0x78": inMode(guidname.ModeTeamDeathmatch), "+0x1B8": true})
	a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": clientMode(guidname.ModeDeathmatch), "+0x1B0": true})
	a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": clientMode(guidname.ModeTeamDeathmatch), "+0x1B0": false})
	a.Flush()
	setLobbyRules(f, a, 3, false, 1, 1, 1) // in order, next map every match, back to the room every match
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	finish(f, match)
	testutil.WaitFor(t, "the player sent back", func() bool {
		home, _ := f.h.Game.GoingHome(context.Background(), a.account.ID, match)
		return home
	})
	f.h.Game.Disconnect(a.account.ID)
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: a.account.ID, Match: match})
	f.h.Server.UnlockState()
	a.Flush()
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	want := fmt.Sprintf("in mode 0x%X,", uint64(guidname.ModeTeamDeathmatch))
	f.waitLines("[custom] Started map", 2)
	if !strings.Contains(f.h.Log.Text(), want) {
		t.Fatalf("the second Start did not play the map's other mode (%s); log:\n%s", want, f.h.Log.Text())
	}
}

// A member who leaves the room's party while playing in the room's match stays in the match and in the room, as a guest in its
// seat: the game goes on for it, and Back to Lobby takes it out with the room's other players.
func TestAMemberWhoLeavesThePartyInTheRoomsMatchStaysInIt(t *testing.T) {
	f, a, b, match := roomMatchOfTwo(t)
	seat := f.room(a).Slots[b.account.ID]
	b.Send(jamgroups.PartyOut, 22107, jamcodec.Message{})
	testutil.WaitFor(t, "Bravo out of the party", func() bool { return f.members(a.account) == 1 })
	stillIn(t, f, a, b, match, seat)
}

// A member who presses Leave in the room's match leaves the match, the party and the room: it keeps no guest place.
func TestAMemberWhoLeavesTheRoomsMatchLeavesTheRoom(t *testing.T) {
	f, a, b, match := roomMatchOfTwo(t)
	b.Flush()
	b.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": matchPairOf(match)}, "+0x88": false, "+0x89": false,
	})
	b.Expect(jamgroups.CustomGames, 23311)
	b.Expect(jamgroups.MatchLobby, 53003)
	testutil.WaitFor(t, "Bravo out of the party", func() bool { return f.members(a.account) == 1 })
	if home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match); !home {
		t.Fatal("Bravo was not taken out of the room's match")
	}
	room := f.room(a)
	if _, seated := room.Slots[b.account.ID]; seated || slices.Contains(room.Guests, b.account) {
		t.Fatalf("got guests %v and Bravo seated %v, want Bravo out of the room", room.Guests, seated)
	}
}

// A member removed from the game in the room's match leaves the match and the room: its client closes the room.
func TestAMemberRemovedInTheRoomsMatchLeavesTheRoom(t *testing.T) {
	f, a, b, match := roomMatchOfTwo(t)
	b.Flush()
	a.Send(jamgroups.GameRequest, 24002, jamcodec.Message{"+0x78": jamcodec.ID16(b.account.ID)})
	b.Expect(jamgroups.CustomGames, 23311)
	if home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match); !home {
		t.Fatal("Bravo was not taken out of the room's match")
	}
	room := f.room(a)
	if _, seated := room.Slots[b.account.ID]; seated || slices.Contains(room.Guests, b.account) {
		t.Fatalf("got guests %v and Bravo seated %v, want Bravo out of the room", room.Guests, seated)
	}
}

// A member whose Leave names the room while it plays its match leaves the match with the room.
func TestAMemberWhoLeavesTheRoomInItsMatchLeavesTheMatch(t *testing.T) {
	f, a, b, match := roomMatchOfTwo(t)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}, "+0x88": false, "+0x89": false,
	})
	b.Expect(jamgroups.CustomGames, 23311)
	testutil.WaitFor(t, "Bravo taken out of the room's match", func() bool {
		home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match)
		return home
	})
}

// A member who joins another group while playing in the room's match stays in the match, as a guest of the room in its seat,
// and Back to Lobby takes it out with the room's other players.
func TestAMemberWhoJoinsAnotherGroupInTheRoomsMatchGoesToIt(t *testing.T) {
	f, a, b, match := roomMatchOfTwo(t)
	c := f.login("Charlie")
	f.join(c, b)
	b.Expect(jamgroups.CustomGames, 23311) // the room closes on its client
	testutil.WaitFor(t, "Bravo taken out of the room's match", func() bool {
		home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match)
		return home
	})
	room := f.room(a)
	if _, seated := room.Slots[b.account.ID]; seated || slices.Contains(room.Guests, b.account) {
		t.Fatal("Bravo kept a place in the room it left for another group")
	}
}

// A player in another match who joins a group whose room plays its match leaves its match, and joins the room's once its
// game is out of the old one: a handoff at a game's leave goes unanswered (customRoomBack's restart wait).
func TestAPlayerWhoJoinsAGroupFromAnotherMatchFollowsItIntoTheRoomsMatch(t *testing.T) {
	f, a, _, match := roomMatchOfTwo(t)
	c, d := f.login("Charlie"), f.login("Delta")
	f.join(c, d)
	createRoom(c, "Other")
	d.Expect(jamgroups.CustomGames, 23310)
	c.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	d.Expect(jamgroups.Handoff, 20600)
	other := matchOf(f, d)
	f.h.Game.Connect(d.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, d.account.ID, other))
	f.h.Server.UnlockState()
	a.Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(d.account)})
	d.Expect(jamgroups.Party, 20704)
	d.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": id16(a.account)})
	testutil.WaitFor(t, "Delta in Alpha's party", func() bool { return f.members(a.account) == 3 })
	testutil.WaitFor(t, "Delta taken out of its match", func() bool {
		home, _ := f.h.Game.GoingHome(context.Background(), d.account.ID, other)
		return home
	})
	if n := handoffs(d.Collect(300 * time.Millisecond)); n != 0 {
		t.Fatal("Delta was handed the room's match while its game was still in its old one")
	}
	f.h.Game.Disconnect(d.account.ID)
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: d.account.ID, Match: other})
	f.h.Server.UnlockState()
	d.Expect(jamgroups.Handoff, 20600)
	if got := matchOf(f, d); got != match {
		t.Fatalf("got Delta in match %v, want the room's %v", got, match)
	}
}

// A player in a room's match who joins a group that is in the same room keeps its room and its game: its client is told of no room
// closing or opening (a room sent again starts the client's own leave for the room's lobby), and its Leave in the match takes
// it out of the match at once. Cases: a guest joins the host's group, the host joins a guest's group (the room goes to that
// group), a guest joins another guest's group.
func TestJoiningAGroupInTheSameRoomKeepsTheRoomAndTheGame(t *testing.T) {
	for _, c := range []struct {
		name            string
		inviter, joiner int // 0 the host, 1 and 2 the guests
	}{{"guest joins host", 0, 1}, {"host joins guest", 1, 0}, {"host joins second guest", 2, 0}, {"guest joins guest", 1, 2}} {
		t.Run(c.name, func(t *testing.T) {
			f, a, guests, match := roomMatchWithGuests(t, 2)
			players := append([]*player{a}, guests...)
			inviter, joiner := players[c.inviter], players[c.joiner]
			f.join(inviter, joiner)
			got := joiner.Flush()
			for _, id := range []uint32{23304, 23311} { // the room sent, the room closed
				if n := len(messagesOf(got, jamgroups.CustomGames, id)); n != 0 {
					t.Fatalf("the joiner's client got %d room messages %d", n, id)
				}
			}
			if n := len(messagesOf(got, jamgroups.MatchLobby, 53003)); n != 0 {
				t.Fatal("the joiner's client lost its match lobby")
			}
			if home, _ := f.h.Game.GoingHome(context.Background(), joiner.account.ID, match); home {
				t.Fatal("the joiner was taken out of the room's match")
			}
			f.h.Server.LockState()
			party := f.h.Server.Social.PartyOf(joiner.account)
			owner := party
			if owner.Custom == nil {
				owner = f.h.Server.Social.GuestRoom(joiner.account)
			}
			var in []string
			for _, m := range owner.RoomMembers() {
				in = append(in, m.Name)
			}
			hostsGroup := party.Custom != nil
			f.h.Server.UnlockState()
			if slices.Sort(in); len(slices.Compact(slices.Clone(in))) != len(players) || len(in) != len(players) {
				t.Fatalf("got the room's players %v, want each of the %d once", in, len(players))
			}
			if c.joiner == 0 && !hostsGroup {
				t.Fatal("the room did not go with the host to the group it joined")
			}
			joiner.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": matchPairOf(match)}, "+0x88": false, "+0x89": false})
			testutil.WaitFor(t, "the joiner taken out of the room's match", func() bool {
				home, _ := f.h.Game.GoingHome(context.Background(), joiner.account.ID, match)
				return home
			})
		})
	}
}

func TestCustomOwnerCanSearchAndKeepsThePartyOnPop(t *testing.T) {
	for _, running := range []bool{false, true} {
		f := newFixture(t, matchmaker.Settings{MinimumPlayers: 3})
		a, b, c, g := f.login("Alpha"), f.login("Bravo"), f.login("Charlie"), f.login("Guest")
		f.join(a, b)
		queue := func(p *player) {
			p.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
			p.Expect(jamgroups.Queue, 44201)
		}
		if !running {
			queue(a)
		}
		createRoom(a, "Test")
		a.Expect(jamgroups.CustomGames, 23310)
		room := f.room(a)
		if room.Settings["+0x1EE"] != true {
			t.Fatal("new room blocks players in queue")
		}
		g.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{room.ID[0], room.ID[1]}}})
		g.Expect(jamgroups.CustomGames, 23320)
		var old gamehost.MatchID
		if running {
			a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
			a.Expect(jamgroups.Handoff, 20600)
			old = matchOf(f, a)
			connectAll(f, old, a, b, g)
			queue(a)
		}
		testutil.WaitFor(t, "the owner and partner searching", func() bool { return f.mm.Waiting() == 2 })
		queue(c)
		a.Expect(jamgroups.CustomGames, 23311)
		b.Expect(jamgroups.CustomGames, 23311)
		if f.members(a.account) != 2 || f.room(a) != nil || f.room(b) != nil {
			t.Fatal("pop must leave the room as a group")
		}
		if running {
			testutil.WaitFor(t, "the party leaving its match", func() bool {
				for _, member := range []*player{a, b} {
					if home, _ := f.h.Game.GoingHome(context.Background(), member.account.ID, old); !home {
						return false
					}
				}
				return true
			})
			if home, _ := f.h.Game.GoingHome(context.Background(), g.account.ID, old); home {
				t.Fatal("the guest was taken out of the match")
			}
		}
		left := f.room(g)
		if left == nil || left.ID != room.ID || len(left.Slots) != 1 {
			t.Fatalf("guest did not keep the room and seat, running=%v", running)
		}
	}
}

func TestCustomQueueHonorsOptOutAndMemberChanges(t *testing.T) {
	for _, kick := range []bool{false, true} {
		f := newFixture(t, matchmaker.Settings{MinimumPlayers: 3})
		a, b := f.login("Alpha"), f.login("Bravo")
		f.join(a, b)
		createRoom(a, "Test")
		b.Expect(jamgroups.CustomGames, 23310)
		room := f.room(a)
		q := jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)}
		f.h.Server.LockState()
		room.Settings["+0x1EE"] = false
		f.h.Server.UnlockState()
		a.Send(jamgroups.Matchmake, 44100, q)
		a.Expect(jamgroups.Queue, 44202)
		if f.mm.Waiting() != 0 {
			t.Fatal("room blocked queuing but the group searched")
		}
		f.h.Server.LockState()
		room.Settings["+0x1EE"] = true
		f.h.Server.UnlockState()
		a.Send(jamgroups.Matchmake, 44100, q)
		a.Expect(jamgroups.Queue, 44201)
		testutil.WaitFor(t, "two players queued", func() bool { return f.mm.Waiting() == 2 })
		if kick {
			a.Send(jamgroups.GameRequest, 24002, jamcodec.Message{"+0x78": jamcodec.ID16(b.account.ID)})
		} else {
			b.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{room.ID[0], room.ID[1]}}})
		}
		b.Expect(jamgroups.CustomGames, 23311)
		if f.mm.Waiting() != 0 || f.room(a) == nil {
			t.Fatal("changing membership must end the search and keep the room")
		}
	}
}

func TestSoloOwnerLeavesCustomWhenQueuePops(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	q := jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)}
	a.Send(jamgroups.Matchmake, 44100, q)
	a.Expect(jamgroups.Queue, 44201)
	createRoom(a, "Room")
	a.Expect(jamgroups.CustomGames, 23310)
	if f.mm.Searching() != 1 {
		t.Fatal("creating a room canceled the search")
	}
	b.Send(jamgroups.Matchmake, 44100, q)
	a.Expect(jamgroups.CustomGames, 23311)
	a.Expect(jamgroups.Handoff, 20600)
	if f.room(a) != nil {
		t.Fatal("owner stayed in room after match found")
	}
}

// A room whose party is left with no member goes to a guest's group, and that group's members are its players: one who
// never joined the room is sent it, as a player who joins a group with a room is. Cases: the host joins the group of a
// guest whose partner is not in the room, the host leaves the room, and the host's connection closes.
func TestARoomHandedToAGuestsGroupIsSentToItsOtherMembers(t *testing.T) {
	for _, how := range []string{"joins", "leaves", "disconnects"} {
		f := newFixture(t, matchmaker.Settings{})
		a, b, x := f.login("Alpha"), f.login("Bravo"), f.login("Xray")
		createRoom(a, "Room")
		a.Expect(jamgroups.CustomGames, 23310)
		id := f.room(a).ID
		b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
		b.Expect(jamgroups.CustomGames, 23320)
		f.join(b, x) // Xray joins Bravo's group outside the room
		f.h.Server.LockState()
		guest := f.h.Server.Social.GuestRoom(x.account) != nil
		f.h.Server.UnlockState()
		if guest || f.room(x) != nil {
			t.Fatalf("host %s: Xray is in the room before the handover", how)
		}
		x.Flush()
		switch how {
		case "joins":
			b.Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(a.account)})
			a.Expect(jamgroups.Party, 20704)
			a.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": id16(b.account)})
			testutil.WaitFor(t, "the party of three", func() bool { return f.members(b.account) == 3 })
		case "leaves":
			a.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
				"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}, "+0x88": false, "+0x89": false,
			})
		case "disconnects":
			a.Close()
		}
		testutil.WaitFor(t, "the room handed to Bravo's group", func() bool { return f.room(b) != nil })
		if n := len(messagesOf(x.Collect(time.Second), jamgroups.CustomGames, 23304)); n != 1 {
			t.Fatalf("host %s: Xray was sent the room %d times, want once", how, n)
		}
	}
}

func TestARoomHandedToASearchingGroupKeepsItsSearch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	settings := f.room(a).Settings
	f.h.Server.LockState()
	settings["+0x1EE"] = true // Allow Players Who Are In Queue
	f.h.Server.UnlockState()
	b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	b.Expect(jamgroups.Queue, 44201)
	testutil.WaitFor(t, "the search", func() bool { return f.mm.Searching() == 1 })
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	a.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}, "+0x88": false, "+0x89": false,
	})
	testutil.WaitFor(t, "the room handed to Bravo's group", func() bool { return f.room(b) != nil })
	if n := f.mm.Searching(); n != 1 {
		t.Fatalf("the group handed the room lost its queue: %d searching", n)
	}
}

// A member of a guest's group who is a guest of another room leaves that room when the group is handed a room: it is
// sent the room once and is no guest of the other one.
func TestARoomHandedToAGroupTakesItsMembersOutOfOtherRooms(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	h, g, x, d := f.login("Alpha"), f.login("Bravo"), f.login("Xray"), f.login("Delta")
	f.join(g, x) // Xray in Bravo's group
	for _, host := range []*player{h, d} {
		createRoom(host, "Room")
		host.Expect(jamgroups.CustomGames, 23310)
	}
	for _, c := range []struct{ guest, host *player }{{g, h}, {x, d}} {
		id := f.room(c.host).ID
		c.guest.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
		c.guest.Expect(jamgroups.CustomGames, 23320)
	}
	x.Flush()
	id := f.room(h).ID
	h.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}, "+0x88": false, "+0x89": false,
	})
	testutil.WaitFor(t, "the room handed to Bravo's group", func() bool { return f.room(g) != nil })
	got := x.Collect(time.Second)
	if n := len(messagesOf(got, jamgroups.CustomGames, 23304)); n != 1 {
		t.Fatalf("Xray was sent the room %d times, want once", n)
	}
	if n := len(messagesOf(got, jamgroups.CustomGames, 23311)); n != 1 {
		t.Fatalf("Delta's room closed %d times on Xray's client, want once", n)
	}
	if guests := f.room(d).Guests; len(guests) != 0 {
		t.Fatalf("Delta's room has guests %v, want Xray gone", guests)
	}
}

// A room's member who joins the group of a guest of its room, in the room's lobby, stays in the room as a guest.
func TestAMemberWhoJoinsAGuestsGroupStaysInTheRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	f.join(a, b)
	createRoom(a, "Room")
	b.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	c.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	c.Expect(jamgroups.CustomGames, 23320)
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
		"+0x78": jamcodec.ID16(b.account.ID), "+0x88": uint64(2), "+0x89": uint64(3), "+0x8A": uint64(255),
	})
	seat := services.CustomSlot{Section: services.SectionSpectators, Team: 2, Slot: 0}
	testutil.WaitFor(t, "Bravo with the spectators", func() bool { return f.room(a).Slots[b.account.ID] == seat })
	b.Flush()
	f.join(c, b)
	got := b.Flush()
	if n := len(messagesOf(got, jamgroups.CustomGames, 23311)) + len(messagesOf(got, jamgroups.CustomGames, 23304)); n != 0 {
		t.Fatal("the room was closed or sent again on Bravo's client")
	}
	room := f.room(a)
	if !slices.Contains(room.Guests, b.account) {
		t.Fatalf("got guests %v, want Bravo a guest of the room", room.Guests)
	}
	if got := room.Slots[b.account.ID]; got != seat {
		t.Fatalf("got Bravo at %+v, want its place %+v kept", got, seat)
	}
}

// A player who joined a room while searching (Allow Players Who Are In Queue) leaves it when the queue's match is found,
// from the room's lobby or its match: its client closes the room and the room's roster loses it.
func TestAGuestInQueueLeavesTheRoomWhenItsMatchIsFound(t *testing.T) {
	for _, inMatch := range []bool{false, true} {
		f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
		a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
		createRoom(a, "Room")
		a.Expect(jamgroups.CustomGames, 23310)
		id := f.room(a).ID
		settings := f.room(a).Settings
		f.h.Server.LockState()
		settings["+0x1EE"] = true // Allow Players Who Are In Queue
		f.h.Server.UnlockState()
		b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
		b.Expect(jamgroups.Queue, 44201)
		testutil.WaitFor(t, "the search", func() bool { return f.mm.Searching() == 1 })
		b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
		b.Expect(jamgroups.CustomGames, 23320)
		var roomMatch gamehost.MatchID
		if inMatch {
			a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
			b.Expect(jamgroups.Handoff, 20600)
			roomMatch = matchOf(f, b)
			connectAll(f, roomMatch, a, b)
		}
		b.Flush()
		c.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
		testutil.WaitFor(t, "the queue's match", func() bool { return f.mm.Searching() == 0 })
		if len(messagesOf(b.Collect(time.Second), jamgroups.CustomGames, 23311)) != 1 {
			t.Fatalf("in match %v: the room did not close on Bravo's client", inMatch)
		}
		if guests := f.room(a).Guests; len(guests) != 0 {
			t.Fatalf("in match %v: got guests %v, want Bravo out of the room", inMatch, guests)
		}
		if inMatch {
			if home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, roomMatch); !home {
				t.Fatal("Bravo's game was not taken out of the room's match")
			}
		}
	}
}

// roomMatchWithGuests is Alpha's room with n guests, in the room's match with every game connected.
func roomMatchWithGuests(t *testing.T, n int) (*fixture, *player, []*player, gamehost.MatchID) {
	t.Helper()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	var guests []*player
	for _, name := range []string{"Bravo", "Charlie", "Delta"}[:n] {
		p := f.login(name)
		p.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
		p.Expect(jamgroups.CustomGames, 23320)
		guests = append(guests, p)
	}
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	connectAll(f, match, append([]*player{a}, guests...)...)
	for _, p := range append([]*player{a}, guests...) {
		p.Flush()
	}
	return f, a, guests, match
}

// A guest in queue whose friend plays in a room that turns queued players away leaves its room when the queue's match
// is found: its Join Game entries are refreshed then, and the lobby must not be stuck asking the matchmaker if it queues.
func TestAGuestInQueueWithAFriendInAClosedRoomLeavesWhenItsMatchIsFound(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b, c, d := f.login("Alpha"), f.login("Bravo"), f.login("Charlie"), f.login("Delta")
	f.h.Server.LockState()
	b.account.Profile.Friends = []string{d.account.Name}
	d.account.Profile.Friends = []string{b.account.Name}
	f.h.Server.UnlockState()
	createRoom(d, "Delta's Game")
	d.Expect(jamgroups.CustomGames, 23310)
	closedSettings := f.room(d).Settings
	f.h.Server.LockState()
	closedSettings["+0x1EE"] = false
	f.h.Server.UnlockState()
	d.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	d.Expect(jamgroups.Handoff, 20600)
	connectAll(f, matchOf(f, d), d)
	createRoom(a, "Room")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	settings := f.room(a).Settings
	f.h.Server.LockState()
	settings["+0x1EE"] = true // Allow Players Who Are In Queue
	f.h.Server.UnlockState()
	b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	b.Expect(jamgroups.Queue, 44201)
	testutil.WaitFor(t, "the search", func() bool { return f.mm.Searching() == 1 })
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	b.Flush()
	c.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	closed := make(chan int, 1)
	go func() { closed <- len(messagesOf(b.Collect(5*time.Second), jamgroups.CustomGames, 23311)) }()
	select {
	case n := <-closed:
		if n != 1 {
			t.Fatalf("the room closed %d times on Bravo's client, want once", n)
		}
	case <-time.After(10 * time.Second):
		panic("the lobby is stuck: the queue's match was found with the matchmaker locked")
	}
	if guests := f.room(a).Guests; len(guests) != 0 {
		t.Fatalf("got guests %v, want Bravo out of the room", guests)
	}
}

// connectAll connects the players' games to the match.
func connectAll(f *fixture, match gamehost.MatchID, players ...*player) {
	for _, p := range players {
		f.h.Game.Connect(p.account.ID)
		f.h.Server.LockState()
		handlers.GameJoined(f.h.Server, joinedOf(f, p.account.ID, match))
		f.h.Server.UnlockState()
	}
}

func matchPairOf(m gamehost.MatchID) []any { return []any{uint64(m[0]), uint64(m[1])} }

// roomMatchOfTwo is Alpha's room with Bravo in its party, in the room's match with both games connected.
func roomMatchOfTwo(t *testing.T) (*fixture, *player, *player, gamehost.MatchID) {
	t.Helper()
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.join(a, b)
	createRoom(a, "Room")
	b.Expect(jamgroups.CustomGames, 23310)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	b.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, b)
	for _, p := range []*player{a, b} {
		f.h.Game.Connect(p.account.ID)
		f.h.Server.LockState()
		handlers.GameJoined(f.h.Server, joinedOf(f, p.account.ID, match))
		f.h.Server.UnlockState()
	}
	return f, a, b, match
}

// stillIn checks that Bravo, out of the room's party, still plays in the room's match as a guest in its seat, and that
// Back to Lobby takes it out with Alpha.
func stillIn(t *testing.T, f *fixture, a, b *player, match gamehost.MatchID, seat services.CustomSlot) {
	t.Helper()
	if home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match); home {
		t.Fatal("Bravo was taken out of the room's match when it left the room's party")
	}
	room := f.room(a) // a copy, taken under the state lock
	guest, got := slices.Contains(room.Guests, b.account), room.Slots[b.account.ID]
	if !guest || got != seat {
		t.Fatalf("got Bravo a guest %v in seat %+v, want a guest in its seat %+v", guest, got, seat)
	}
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(4)})
	testutil.WaitFor(t, "Bravo sent back with the room", func() bool {
		home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match)
		return home
	})
}

// A team change the room's match makes itself (a mode's side, .team attack) moves the player's seat in the room to that
// team, so the next sync of the room does not move the player back. A change to no team leaves the seat.
func TestATeamChangeOfTheRoomsMatchMovesTheSeat(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, a.account.ID, match))
	handlers.GameTeamChanged(f.h.Server, gamehost.TeamChanged{Account: a.account.ID, Match: match, Team: gamehost.SpectatorTeam})
	f.h.Server.UnlockState()
	if got := f.room(a).Slots[a.account.ID]; got.Section != services.SectionTeams || got.Team != 0 {
		t.Fatalf("a change to no team moved the seat to %+v", got)
	}
	f.h.Server.LockState()
	handlers.GameTeamChanged(f.h.Server, gamehost.TeamChanged{Account: a.account.ID, Match: match, Team: 1})
	f.h.Server.UnlockState()
	if got := f.room(a).Slots[a.account.ID]; got.Section != services.SectionTeams || got.Team != 1 {
		t.Fatalf("the match put Alpha on team 2 and the room seats it at %+v", got)
	}
}

// A newly created room's 23304 message carries the initial privacy flags at +0x140 +0xD8; leaving them unset
// makes new rooms default to Invite Only.
func TestANewRoomIsMadeOpenToEveryone(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	created := a.Expect(jamgroups.CustomGames, 23304)
	flags := jamcodec.MessageAt(jamcodec.MessageAt(created.Value, "+0x140"), "+0xD8")
	if flags["+0x49"] != true || flags["+0x4A"] != true || flags["+0x4D"] != true {
		t.Fatalf("got the 23304's flags %v, want Everyone (+0x49, +0x4A, +0x4D set)", flags)
	}
}

// A member whose lobby connection ends while it plays in the room's match leaves the room's party, and with it the match,
// as a member who leaves the party does: the room's Back to Lobby and Restart would leave it there alone.
func TestAMemberWhoseLobbyConnectionEndsLeavesTheRoomsMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.join(a, b)
	createRoom(a, "Room")
	b.Expect(jamgroups.CustomGames, 23310)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	b.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, b)
	for _, p := range []*player{a, b} {
		f.h.Game.Connect(p.account.ID)
		f.h.Server.LockState()
		handlers.GameJoined(f.h.Server, joinedOf(f, p.account.ID, match))
		f.h.Server.UnlockState()
	}
	b.Close()
	testutil.WaitFor(t, "Bravo out of the party", func() bool { return f.members(a.account) == 1 })
	if home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match); !home {
		t.Fatal("Bravo's lobby connection ended and it still plays in the room's match")
	}
	if home, _ := f.h.Game.GoingHome(context.Background(), a.account.ID, match); home {
		t.Fatal("Alpha was taken out of the room's match when Bravo's connection ended")
	}
}

// A player the owner moves from a team to the spectators while the room's match runs leaves the match and joins it again
// as a spectator once its game left: the game server takes no move to the spectators (Server.ChangeTeam).
func TestAPlayerMovedToTheSpectatorsInTheMatchJoinsItAgainAsOne(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.join(a, b)
	createRoom(a, "Room")
	b.Expect(jamgroups.CustomGames, 23310)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	b.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, b)
	for _, p := range []*player{a, b} {
		f.h.Game.Connect(p.account.ID)
		f.h.Server.LockState()
		handlers.GameJoined(f.h.Server, joinedOf(f, p.account.ID, match))
		f.h.Server.UnlockState()
	}
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
		"+0x78": jamcodec.ID16(b.account.ID), "+0x88": uint64(2), "+0x89": uint64(3), "+0x8A": uint64(255),
	})
	testutil.WaitFor(t, "Bravo sent out of the match", func() bool {
		home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match)
		return home
	})
	f.h.Game.Disconnect(b.account.ID)
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: b.account.ID, Match: match})
	f.h.Server.UnlockState()
	b.Expect(jamgroups.Handoff, 20600)
	if got := matchOf(f, b); got != match {
		t.Fatalf("got Bravo in match %v, want the room's %v", got, match)
	}
	if ev := joinedOf(f, b.account.ID, match); ev.Team != gamehost.SpectatorTeam {
		t.Fatalf("got Bravo on team %d of the room's match, want a spectator", ev.Team)
	}
	if home, _ := f.h.Game.GoingHome(context.Background(), a.account.ID, match); home {
		t.Fatal("Alpha was taken out of the match when Bravo went to the spectators")
	}
}

// A new room plays a map of its list at random, not the list's first (the alphabetical first: user report 2026-11-22), and
// keeps it until a match moves it on or an edit takes it out of the list.
func TestANewRoomPlaysARandomMapOfItsList(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	f.h.Server.LockState()
	f.mm.Pick = func(n int) int { return n - 1 }
	f.h.Server.UnlockState()
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	room := f.room(a)
	maps := jamcodec.ListAt(room.Settings, "+0x0")
	if len(maps) < 2 {
		t.Fatalf("the room has %d maps, want a list to pick from", len(maps))
	}
	last, _ := maps[len(maps)-1].(jamcodec.Message)
	if want := jamcodec.UintAt(last, "+0x138"); room.MapGUID != want {
		t.Fatalf("got the room's next map %X, want the picked one %X (the list's last)", room.MapGUID, want)
	}
}

// A spectator the owner moves onto a team while the room's match runs leaves the match and joins it again on that team, as
// a late joiner does: a live move left its client with no hero to pick (game check 2026-11-22).
func TestASpectatorMovedToATeamInTheMatchJoinsItAgainOnIt(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.join(a, b)
	createRoom(a, "Room")
	b.Expect(jamgroups.CustomGames, 23310)
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
		"+0x78": jamcodec.ID16(b.account.ID), "+0x88": uint64(2), "+0x89": uint64(3), "+0x8A": uint64(255),
	})
	testutil.WaitFor(t, "Bravo with the spectators", func() bool { return f.room(a).Slots[b.account.ID].Section == services.SectionSpectators })
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	b.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, b)
	for _, p := range []*player{a, b} {
		f.h.Game.Connect(p.account.ID)
		f.h.Server.LockState()
		handlers.GameJoined(f.h.Server, joinedOf(f, p.account.ID, match))
		f.h.Server.UnlockState()
	}
	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
		"+0x78": jamcodec.ID16(b.account.ID), "+0x88": uint64(0), "+0x89": uint64(1), "+0x8A": uint64(255),
	})
	testutil.WaitFor(t, "Bravo sent out of the match", func() bool {
		home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match)
		return home
	})
	f.h.Game.Disconnect(b.account.ID)
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: b.account.ID, Match: match})
	f.h.Server.UnlockState()
	b.Expect(jamgroups.Handoff, 20600)
	if ev := joinedOf(f, b.account.ID, match); ev.Team != 1 {
		t.Fatalf("got Bravo on team %d of the room's match, want team 1 (its seat)", ev.Team)
	}
}
