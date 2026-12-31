// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

func TestCareerProfileVisibility(t *testing.T) {
	for _, tt := range []struct {
		name                string
		visibility          int
		friend, group, self bool
		visible             bool
	}{
		{name: "default stranger", visibility: -1},
		{name: "default friend", visibility: -1, friend: true, visible: true},
		{name: "private friend", visibility: 1, friend: true},
		{name: "private self", visibility: 1, self: true, visible: true},
		{name: "public stranger", visibility: 2, visible: true},
		{name: "groups only friend outside the group", visibility: 3, friend: true},
		{name: "groups only group member", visibility: 3, group: true, visible: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			owner := f.login("Bravo")
			const level = 542
			f.h.Server.LockState()
			owner.account.Profile.Level = level
			owner.account.Profile.Experience = 375
			owner.account.Profile.FrameGUID = guidname.UnlockBorderFirst
			f.h.Server.UnlockState()
			viewer := owner
			if !tt.self {
				viewer = f.login("Alpha")
			}
			if tt.friend {
				f.h.Server.LockState()
				owner.account.Profile.Friends = append(owner.account.Profile.Friends, viewer.account.Name)
				f.h.Server.UnlockState()
			}
			if tt.group {
				f.join(owner, viewer)
			}
			if tt.visibility >= 0 {
				owner.Send(jamgroups.SocialOut, 22204, jamcodec.Message{"+0x78": []any{
					jamcodec.Message{"+0x0": tt.visibility, "+0x8": 0xE065EF},
				}})
				settled(owner)
			}
			viewer.Flush()
			requestID := jamcodec.ID16Hi(12345, 67890)
			viewer.Send(jamgroups.SocialOut, 22206, jamcodec.Message{"+0x78": requestID, "+0x88": id16(owner.account)})
			full := viewer.Expect(jamgroups.Lobby, 20807).Value
			request := jamcodec.MessageAt(full, "+0x78")
			if jamcodec.UintAt(request, "+0x0") != 12345 || jamcodec.UintAt(request, "+0x8") != 67890 {
				t.Fatalf("profile request ID = %v, want %v", request, requestID)
			}
			body := jamcodec.MessageAt(full, "+0x90")
			if account := jamcodec.UintAt(jamcodec.MessageAt(body, "+0x100"), "+0x0"); account != owner.account.ID {
				t.Fatalf("profile account = %d, want %d", account, owner.account.ID)
			}
			if private := body["+0x130"]; private != !tt.visible {
				t.Fatalf("private marker = %v, want %t", private, !tt.visible)
			}
			header := jamcodec.MessageAt(body, "+0x0")
			if frame, shown := jamcodec.UintAt(header, "+0x58"), jamcodec.UintAt(header, "+0x68"); frame != guidname.UnlockBorderFirst || shown != level {
				t.Errorf("profile header frame %#x and level %d, want %#x and %d", frame, shown, guidname.UnlockBorderFirst, level)
			}
			wantXP := uint64(0)
			if tt.visible {
				wantXP = 375
			}
			if xp, target := jamcodec.UintAt(header, "+0x48"), jamcodec.UintAt(header, "+0x50"); xp != wantXP || target != uint64(accounts.LevelCost(level)) {
				t.Errorf("profile XP = %d / %d, want %d / %d", xp, target, wantXP, accounts.LevelCost(level))
			}
			if !tt.visible && (jamcodec.UintAt(header, "+0x6C") != 0 || len(jamcodec.ListAt(header, "+0x30")) != 0) {
				t.Error("private profile included currency or owned items")
			}
			if stats := len(jamcodec.ListAt(body, "+0xB0")); (stats > 0) != tt.visible {
				t.Fatalf("profile has %d stats categories, visible = %t", stats, tt.visible)
			}
			if stats := len(jamcodec.ListAt(body, "+0xC8")); (stats > 0) != tt.visible {
				t.Fatalf("profile has %d alternate stats categories, visible = %t", stats, tt.visible)
			}
			if summaries := messagesOf(viewer.Flush(), jamgroups.Profiles, 39002); (len(summaries) > 0) != tt.visible {
				t.Fatalf("profile summaries = %d, visible = %t", len(summaries), tt.visible)
			}
		})
	}
}

func TestTheBotsCareerProfileHasALevelTarget(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	viewer := f.login("Alpha")
	bot := f.h.Registry.Bot
	viewer.Send(jamgroups.SocialOut, 22206, jamcodec.Message{"+0x78": jamcodec.ID16(12345), "+0x88": id16(bot)})
	body := jamcodec.MessageAt(viewer.Expect(jamgroups.Lobby, 20807).Value, "+0x90")
	if body["+0x130"] != true {
		t.Fatal("the bot's career profile should be private")
	}
	header := jamcodec.MessageAt(body, "+0x0")
	if xp, target := jamcodec.UintAt(header, "+0x48"), jamcodec.UintAt(header, "+0x50"); xp != 0 || target != uint64(accounts.LevelCost(bot.Profile.Level)) {
		t.Fatalf("bot XP = %d / %d, want 0 / %d", xp, target, accounts.LevelCost(bot.Profile.Level))
	}
}

func TestUnknownCareerProfileReturnsStatus(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	viewer := f.login("Alpha")
	viewer.Flush()
	target := jamcodec.ID16(0x1234)
	viewer.Send(jamgroups.SocialOut, 22206, jamcodec.Message{"+0x78": jamcodec.ID16(12345), "+0x88": target})
	status := viewer.Expect(jamgroups.Profiles, 39001).Value
	if account := jamcodec.UintAt(jamcodec.MessageAt(status, "+0x78"), "+0x0"); account != 0x1234 || jamcodec.UintAt(status, "+0x88") != 1 {
		t.Fatalf("unknown profile status = %v", status)
	}
}

func TestPartyInvitesFromFriendsOnly(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	inviter, target := f.login("Alpha"), f.login("Bravo")
	target.Send(jamgroups.SocialOut, 22202, jamcodec.Message{"+0x78": jamcodec.Message{"+0x6": 1}})
	settled(target)
	inviter.Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(target.account)})
	messages := messagesOf(inviter.Flush(), jamgroups.Lobby, 20803)
	if len(messagesOf(target.Flush(), jamgroups.Party, 20704)) != 0 {
		t.Fatal("received a group invite from a stranger")
	}
	if len(messages) != 1 || jamcodec.UintAt(messages[0], "+0x78") != 10 {
		t.Fatalf("invite privacy errors = %v, want code 10", messages)
	}
	f.h.Server.LockState()
	party := f.h.Server.Social.PartyIfAny(inviter.account)
	pending := party != nil && party.InviteFor(target.account) != nil
	target.account.Profile.Friends = append(target.account.Profile.Friends, inviter.account.Name)
	f.h.Server.UnlockState()
	if pending {
		t.Fatal("a denied group invite became pending")
	}
	f.join(inviter, target)
}

func TestListedJoinUsesGroupID(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	leader, viewer := f.login("Alpha"), f.login("Bravo")
	leader.Send(jamgroups.GroupFinder, 52201, jamcodec.Message{"+0x78": jamcodec.Message{"+0x80": []any{services.AnySlot, services.AnySlot}}})
	leader.Send(jamgroups.GroupFinder, 52203, jamcodec.Message{"+0x78": []any{services.AnySlot}})
	settled(leader)
	f.h.Server.LockState()
	id := f.h.Server.Social.PartyOf(leader.account).PartyID
	f.h.Server.UnlockState()
	viewer.Send(jamgroups.PartyOut, 22103, jamcodec.Message{"+0x88": jamcodec.ID16Hi(id[0], id[1]), "+0x98": true})
	settled(viewer)
	if got := f.members(leader.account); got != 2 {
		t.Fatalf("listed group has %d members after Join, want 2", got)
	}
}

func TestPlayerTargetedJoinUsesTheGroupLeadersPrivacy(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	leader, member, viewer := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	f.join(leader, member)
	join := func() int {
		viewer.Send(jamgroups.PartyOut, 22103, jamcodec.Message{"+0x78": id16(member.account), "+0x98": false})
		settled(viewer)
		return f.members(leader.account)
	}
	setOpenTo := func(status int) {
		leader.Send(jamgroups.SocialOut, 22202, jamcodec.Message{"+0x78": jamcodec.Message{"+0x7": status, "+0x8": true}})
		settled(leader)
	}
	setOpenTo(0)
	if got := join(); got != 2 {
		t.Fatalf("private group has %d members, want 2", got)
	}
	setOpenTo(1)
	if got := join(); got != 2 {
		t.Fatalf("friends-only group has %d members before friendship, want 2", got)
	}
	f.h.Server.LockState()
	leader.account.Profile.Friends = append(leader.account.Profile.Friends, viewer.account.Name)
	f.h.Server.UnlockState()
	if got := join(); got != 3 {
		t.Fatalf("friends-only group has %d members after joining a friend, want 3", got)
	}
	viewer.Send(jamgroups.PartyOut, 22107, jamcodec.Message{})
	settled(viewer)
	f.h.Server.LockState()
	leader.account.Profile.Friends = nil
	f.h.Server.UnlockState()
	setOpenTo(2)
	if got := join(); got != 3 {
		t.Fatalf("open group has %d members after join, want 3", got)
	}
}

func TestPlayerTargetedJoinFollowsTheGroupIntoItsRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	leader, viewer := f.login("Alpha"), f.login("Bravo")
	leader.Send(jamgroups.SocialOut, 22202, jamcodec.Message{"+0x78": jamcodec.Message{"+0x7": 2}})
	createRoom(leader, "Room")
	leader.Expect(jamgroups.CustomGames, 23310)
	viewer.Send(jamgroups.PartyOut, 22103, jamcodec.Message{"+0x78": id16(leader.account)})
	viewer.Expect(jamgroups.MatchLobby, 53000)
	viewer.Expect(jamgroups.CustomGames, 23310)
	f.h.Server.LockState()
	_, seated := f.h.Server.Social.PartyOf(leader.account).Custom.Slots[viewer.account.ID]
	f.h.Server.UnlockState()
	if !seated {
		t.Fatal("group member has no place in the group's room")
	}
}
