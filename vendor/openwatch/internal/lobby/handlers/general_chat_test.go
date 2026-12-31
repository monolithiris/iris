// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"slices"
	"testing"

	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

func TestGeneralChatLeaveAndRejoin(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	general := f.h.Server.Social.General
	initial := a.Expect(jamgroups.ChatIn, 20402)
	b.Expect(jamgroups.ChatIn, 20402)

	a.Send(jamgroups.ChatOut, 21703, jamcodec.Message{"+0x78": general})
	want := channelOf(initial)
	if got := channelOf(a.Expect(jamgroups.ChatIn, 20404)); got != want {
		t.Fatalf("left channel %v, want %v", got, want)
	}
	if members := f.h.Server.Social.ChannelMembers(general); slices.Contains(members, a.account) {
		t.Fatal("Alpha is still in General after leaving")
	}

	a.Send(jamgroups.ChatOut, 21701, jamcodec.Message{"+0x78": general})
	if members := jamcodec.ListAt(a.Expect(jamgroups.ChatIn, 20401).Value, "+0x90"); len(members) != 0 {
		t.Fatalf("Alpha got a member list after leaving: %v", members)
	}

	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": general, "+0x90": "Alpha outside General"})
	a.Flush()
	if lines := messagesOf(b.Flush(), jamgroups.ChatIn, 20400); len(lines) != 0 {
		t.Fatalf("Bravo got a line from Alpha outside General: %v", lines)
	}
	b.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": general, "+0x90": "Bravo before Alpha rejoins"})
	b.Expect(jamgroups.ChatIn, 20400)
	if lines := messagesOf(a.Flush(), jamgroups.ChatIn, 20400); len(lines) != 0 {
		t.Fatalf("Alpha got lines outside General: %v", lines)
	}

	a.Send(jamgroups.ChatOut, 21702, jamcodec.Message{"+0x78": services.ChannelGeneral})
	if got := channelOf(a.Expect(jamgroups.ChatIn, 20402)); got != want {
		t.Fatalf("rejoined channel %v, want %v", got, want)
	}
	b.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": general, "+0x90": "Bravo after Alpha rejoins"})
	if line := jamcodec.StringAt(a.Expect(jamgroups.ChatIn, 20400).Value, "+0x100"); line != "Bravo after Alpha rejoins" {
		t.Fatalf("Alpha got %q", line)
	}
}

func TestGeneralChatRespectsExplicitLeaveThroughAMatch(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	a.Expect(jamgroups.ChatIn, 20402)
	a.Send(jamgroups.ChatOut, 21703, jamcodec.Message{"+0x78": f.h.Server.Social.General})
	a.Expect(jamgroups.ChatIn, 20404)
	practice(f, a)
	match := matchOf(f, a)
	for _, m := range chatsUntilHandoff(t, a) {
		if kind := channelOf(m)[2]; kind == services.ChannelGeneral {
			t.Fatalf("transition changed a channel the player already left: %+v", m)
		}
	}

	s := f.h.Server
	s.LockState()
	handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Match: match})
	s.UnlockState()
	for _, v := range messagesOf(a.Flush(), jamgroups.ChatIn, 20402) {
		if kind := jamcodec.UintAt(jamcodec.MessageAt(v, "+0x78"), "+0x10"); kind == services.ChannelGeneral {
			t.Fatal("the menu rejoined General after the player left it")
		}
	}
	a.Send(jamgroups.ChatOut, 21702, jamcodec.Message{"+0x78": services.ChannelGeneral})
	a.Expect(jamgroups.ChatIn, 20402)
}
