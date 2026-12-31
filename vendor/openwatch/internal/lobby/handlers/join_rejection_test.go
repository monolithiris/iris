// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

func TestBrowserJoinRefusesAnotherRoomWithoutClosingTheCurrentRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	host, player := f.login("Alpha"), f.login("Bravo")
	createRoom(host, "Alpha's Game")
	host.Expect(jamgroups.CustomGames, 23310)
	createRoom(player, "Bravo's Game")
	player.Expect(jamgroups.CustomGames, 23310)
	ownRoom := f.room(player).ID
	player.Flush()

	id := f.room(host).ID
	player.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}, "+0x98": 1, "+0x99": 3, "+0x9C": 4,
	})
	replies := player.Flush()
	refusals := messagesOf(replies, jamgroups.Lobby, 20803)
	if len(refusals) != 1 || jamcodec.UintAt(refusals[0], "+0x78") != 47 {
		t.Fatalf("got %v, want error 47 for joining from another custom game", refusals)
	}
	if messages := messagesOf(replies, jamgroups.MatchLobby, 53003); len(messages) != 0 {
		t.Fatal("the client was told to leave its current match lobby")
	}
	if room := f.room(player); room == nil || room.ID != ownRoom || len(f.room(host).Guests) != 0 {
		t.Fatal("the failed join changed room membership")
	}
}

func TestBrowserJoinResultIdentifiesTheMissingRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	player := f.login("Alpha")
	id := []any{uint64(0xABC), uint64(0x123)}
	player.Send(jamgroups.GameRequest, 24020, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": id}})
	replies := player.Flush()
	results := messagesOf(replies, jamgroups.CustomGames, 23320)
	if len(results) != 1 || jamcodec.UintAt(results[0], "+0x78") == 0 {
		t.Fatalf("got %v, want one failed join result", results)
	}
	lobby := jamcodec.MessageAt(results[0], "+0x80")
	got := jamcodec.ListAt(jamcodec.MessageAt(lobby, "+0x30"), "+0x0")
	if len(got) != 2 || got[0] != id[0] || got[1] != id[1] {
		t.Fatalf("got rejected room %v, want %v", got, id)
	}
	refusals := messagesOf(replies, jamgroups.Lobby, 20803)
	if len(refusals) != 1 || jamcodec.UintAt(refusals[0], "+0x78") != 56 {
		t.Fatalf("got %v, want error 56 for a missing custom game", refusals)
	}
}

func TestJoinGroupExplainsPrivacyRefusalWithoutMovingThePlayer(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	leader, member, player := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	f.join(leader, member)
	leader.Send(jamgroups.SocialOut, 22202, jamcodec.Message{"+0x78": jamcodec.Message{"+0x7": 0, "+0x8": true}})
	settled(leader)

	player.Send(jamgroups.PartyOut, 22103, jamcodec.Message{"+0x78": id16(member.account)})
	refusals := messagesOf(player.Flush(), jamgroups.ChatIn, 20400)
	if len(refusals) != 1 || !isSystemLine(refusals[0], "Could not join the group.") {
		t.Fatalf("got %v, want a private notice for the failed group join", refusals)
	}
	if a, b := f.members(leader.account), f.members(player.account); a != 2 || b != 1 {
		t.Fatalf("got %d members in the target group and %d in the player's group, want 2 and 1", a, b)
	}
}
