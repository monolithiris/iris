// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"testing"

	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

func TestFriendGameActionSeatsAPlayerOrSpectator(t *testing.T) {
	tests := []struct {
		name    string
		action  int
		section services.Section
	}{
		{"Join Game", 0, services.SectionTeams},
		{"Spectate", 2, services.SectionSpectators},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, host, viewer, match := friendCustomMatch(t)
			viewer.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
			games := jamcodec.ListAt(viewer.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88")
			if len(games) != 1 {
				t.Fatalf("got %d listed games, want the friend's room", len(games))
			}
			game := jamcodec.MessageAt(games[0].(jamcodec.Message), "+0x0")
			sendFriendGameAction(viewer, f.room(host).ID, jamcodec.MessageAt(game, "+0xA8"), tt.action)
			viewer.Expect(jamgroups.Handoff, 20600)

			place := f.room(host).Slots[viewer.account.ID]
			if place.Section != tt.section {
				t.Fatalf("got room seat %+v, want section %v", place, tt.section)
			}
			if got := matchOf(f, viewer); got != match {
				t.Fatalf("got match %v, want %v", got, match)
			}
			entries, err := f.h.Game.Lineup(context.Background(), match)
			if err != nil {
				t.Fatal(err)
			}
			onTeam := false
			for _, entry := range entries {
				onTeam = onTeam || entry.Account == viewer.account.ID
			}
			if onTeam != (tt.section == services.SectionTeams) {
				t.Fatalf("got player team seat %v for %s", onTeam, tt.name)
			}
		})
	}
}

func TestFriendGameActionRefusesUnavailableTarget(t *testing.T) {
	tests := []struct {
		name   string
		action int
		change func(*fixture, *player, *player) jamcodec.Message
	}{
		{"unexpected request pair", 0, func(_ *fixture, host, _ *player) jamcodec.Message {
			return id16(host.account)
		}},
		{"appear offline", 2, func(f *fixture, host, _ *player) jamcodec.Message {
			host.Send(jamgroups.FriendsOut, 27011, jamcodec.Message{"+0x78": uint64(4)})
			settled(host)
			return nil
		}},
		{"invite only", 2, func(f *fixture, host, _ *player) jamcodec.Message {
			f.openTo(host, false, false)
			return nil
		}},
		{"friendship removed", 0, func(f *fixture, host, viewer *player) jamcodec.Message {
			f.h.Server.LockState()
			viewer.account.Profile.Friends = nil
			f.h.Server.UnlockState()
			return nil
		}},
		{"friend left the match", 0, func(f *fixture, host, _ *player) jamcodec.Message {
			f.h.Game.Disconnect(host.account.ID)
			return nil
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, host, viewer, _ := friendCustomMatch(t)
			id := f.room(host).ID
			target := tt.change(f, host, viewer)
			sendFriendGameAction(viewer, id, target, tt.action)
			packets := viewer.Flush()
			if got := messagesOf(packets, jamgroups.Lobby, 20803); len(got) != 1 || jamcodec.UintAt(got[0], "+0x78") != 56 {
				t.Fatalf("got errors %v, want error 56 for an unavailable match", got)
			}
			if got := f.room(host).Guests; len(got) != 0 {
				t.Fatalf("got guests %v, want no guests", got)
			}
		})
	}
}

func TestFriendGameActionNeedsASeatOfTheRequestedType(t *testing.T) {
	tests := []struct {
		name   string
		action int
		change func(*services.CustomRoom)
	}{
		{"no player seat", 0, func(room *services.CustomRoom) {
			room.SetLayout([2]int{1, 0}, 0)
		}},
		{"no spectator seat", 2, func(room *services.CustomRoom) {
			room.Settings["+0x1D0"] = jamcodec.Message{"+0x8": int64(0)}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, host, viewer, _ := friendCustomMatch(t)
			f.h.Server.LockState()
			room := f.h.Server.Social.PartyOf(host.account).Custom
			tt.change(room)
			id := room.ID
			f.h.Server.UnlockState()
			sendFriendGameAction(viewer, id, nil, tt.action)

			packets := viewer.Flush()
			if got := messagesOf(packets, jamgroups.Lobby, 20803); len(got) != 1 || jamcodec.UintAt(got[0], "+0x78") != 52 {
				t.Fatalf("got errors %v, want error 52 for a full seat section", got)
			}
			if got := f.room(host).Guests; len(got) != 0 {
				t.Fatalf("got guests %v, want no guests", got)
			}
		})
	}
}

func TestBrowserActionJoinsOrSpectatesPublicCustomRoom(t *testing.T) {
	tests := []struct {
		name    string
		action  int
		section services.Section
	}{
		{"join", 3, services.SectionTeams},
		{"spectate", 2, services.SectionSpectators},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, host, viewer, _ := friendCustomMatch(t)
			f.h.Server.LockState()
			viewer.account.Profile.Friends = nil
			f.h.Server.UnlockState()
			room := f.room(host)
			viewer.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{
				"+0x78": jamcodec.Message{"+0x0": []any{room.ID[0], room.ID[1]}},
				"+0x98": int64(1), "+0x99": int64(tt.action), "+0x9C": uint64(4), "+0xA0": int64(-1),
			})
			packets := viewer.Flush()
			if got := messagesOf(packets, jamgroups.Handoff, 20600); len(got) != 1 {
				t.Fatalf("got %d handoffs, want one from the browser", len(got))
			}
			place := f.room(host).Slots[viewer.account.ID]
			if place.Section != tt.section {
				t.Fatalf("got room seat %+v, want section %v", place, tt.section)
			}
		})
	}
}

func friendCustomMatch(t *testing.T) (*fixture, *player, *player, gamehost.MatchID) {
	t.Helper()
	f := newFixture(t, matchmaker.Settings{})
	host, viewer := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	host.account.Profile.Friends = []string{viewer.account.Name}
	viewer.account.Profile.Friends = []string{host.account.Name}
	f.h.Server.UnlockState()
	createRoom(host, "Alpha's Game")
	host.Expect(jamgroups.MatchLobby, 53002)
	host.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	host.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, host)
	f.h.Game.Connect(host.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, host.account.ID, match))
	f.h.Server.UnlockState()
	viewer.Flush()
	return f, host, viewer, match
}

func sendFriendGameAction(viewer *player, room [2]uint64, target jamcodec.Message, action int) {
	viewer.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{room[0], room[1]}}, "+0x88": target,
		"+0x98": int64(1), "+0x99": int64(action), "+0xA0": int64(-1),
	})
}
