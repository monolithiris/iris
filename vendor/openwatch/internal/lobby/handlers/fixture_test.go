// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"strings"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// The custom game tests' fixture helpers, from main's handlers_test.go (the rest of it is in logout_test.go).

const (
	// unknownCard is a queue card without role slots, which plays like Quick Play.
	unknownCard = uint64(0x0630000000000010)
)

// newFixture is the custom game tests' fixture: main's hosted every listed map from the data alone, this branch's
// catalog hosts a map only through an install, so it hosts them through listInstall.
func newFixture(t *testing.T, settings matchmaker.Settings) *fixture {
	t.Helper()
	return newFixtureOver(t, settings, lobby.Settings{}, listInstall{})
}

// listInstall is a test install that holds every map of the client's list, with one spawn point per team and two
// free-for-all ones in each of its modes; its loading waits for no placeable; the event variants have their names. No game
// file is read.
type listInstall struct{}

// variantNames are the 1.74 headers' own names (m_overrideName) of the event variants that have one: every one but Numbani 0x751.
var variantNames = map[uint64]string{
	0x08000000000006AB: "Hollywood (Halloween)", 0x08000000000006B1: "King's Row (Winter)", 0x08000000000006B5: "Hanamura (Winter)",
	0x08000000000006B7: "Lijiang Tower (Lunar New Year)", 0x080000000000070D: "Ecopoint: Antarctica (Winter)",
	0x0800000000000711: "Lijiang Garden (Lunar New Year)", 0x0800000000000712: "Lijiang Night Market (Lunar New Year)",
	0x080000000000071A: "Lijiang Control Center (Lunar New Year)", 0x08000000000007F4: "Eichenwalde (Halloween)",
	0x08000000000007F7: "Black Forest (Winter)", 0x0800000000000836: "Château Guillard (Halloween)",
	0x0800000000000A5B: "Blizzard World (Winter)",
}

func (listInstall) Has(uint64) bool              { return true }
func (listInstall) Entered(uint64, uint64) []int { return nil }
func (listInstall) EventName(g uint64) string    { return variantNames[g] }
func (listInstall) FileName(uint64) string       { return "" }
func (listInstall) TeamSpawns(uint64, uint64) []catalog.Spawn {
	return []catalog.Spawn{{Team: 0}, {Team: 1, Position: [3]float64{10, 0, 0}}}
}
func (listInstall) FreeSpawns(uint64, uint64) []catalog.Spawn {
	return []catalog.Spawn{{Team: -1}, {Team: -1, Position: [3]float64{10, 0, 0}}}
}

// join makes b a member of a's party through the real messages.
func (f *fixture) join(a, b *player) {
	f.t.Helper()
	a.Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(b.account)})
	b.Expect(jamgroups.Party, 20704)
	b.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": id16(a.account)})
	testutil.WaitFor(f.t, "the party of two", func() bool { return f.members(a.account) == 2 })
}

func matchOf(f *fixture, a *player) gamehost.MatchID {
	info, _ := f.h.Game.PlayerOf(context.Background(), a.account.ID)
	if info == nil {
		f.t.Fatal("not in a match")
	}
	return info.Match
}

// messagesOf are the values of the messages of one kind among those received.
func messagesOf(got []lobbytest.Received, crc, id uint32) []jamcodec.Message {
	var out []jamcodec.Message
	for _, m := range got {
		if m.CRC == crc && m.ID == id {
			out = append(out, m.Value)
		}
	}
	return out
}

// waitLines waits until the server has logged n lines with the text.
func (f *fixture) waitLines(text string, n int) {
	f.t.Helper()
	testutil.WaitFor(f.t, text+" logged", func() bool { return strings.Count(f.h.Log.Text(), text) >= n })
}

// joinedOf is the gamehost.Joined the game server sends as the account's game connects to the match: with the team the
// match has it on (the fake's lineup), as the real one does.
func joinedOf(f *fixture, account uint64, match gamehost.MatchID) gamehost.Joined {
	f.t.Helper()
	ev := gamehost.Joined{Account: account, Match: match, Team: gamehost.SpectatorTeam}
	lineup, err := f.h.Game.Lineup(context.Background(), match)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, e := range lineup {
		if e.Account == account {
			ev.Team = e.Team
		}
	}
	return ev
}
