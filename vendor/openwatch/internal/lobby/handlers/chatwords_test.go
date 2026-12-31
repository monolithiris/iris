// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"strings"
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

// A line with a slur reaches nobody and its sender is told why; a curse word is starred for each player whose option for that chat is
// on. Catches: the option read for another chat or for the sender, and a whisper that passes the filter.
func TestSlursAreRefusedAndCurseWordsAreStarredByTheReadersOption(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	block := func(p *player, general, whisper int) {
		p.Send(jamgroups.SocialOut, 22202, jamcodec.Message{"+0x78": jamcodec.Message{"+0x5": 1, "+0x9": general, "+0xD": whisper}})
		p.Flush()
	}
	block(b, 2, 0) // General shows the words, whispers do not
	block(c, 1, 1) // hate speech only
	general := f.h.Server.Social.General
	chat := func(text string) {
		a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": general, "+0x90": text})
		settled(a)
	}
	line := func(p *player) string {
		t.Helper()
		got := messagesOf(p.Flush(), jamgroups.ChatIn, 20400)
		if len(got) != 1 {
			t.Fatalf("%s got %d lines, want 1: %v", p.account.Name, len(got), got)
		}
		return jamcodec.StringAt(got[0], "+0x100")
	}
	for _, p := range []*player{a, b, c} {
		p.Flush()
	}
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": general, "+0x90": "oh shit"})
	if own, off, hate := line(a), line(b), line(c); own != "oh ****" || off != "oh shit" || hate != "oh shit" {
		t.Errorf("the filter on: %q, off: %q, hate speech only: %q", own, off, hate)
	}
	a.account.Profile.BotChat = true
	chat("oh shit")
	if got := messagesOf(b.Flush(), jamgroups.ChatIn, 20400); len(got) != 2 || strings.Contains(jamcodec.StringAt(got[1], "+0x100"), "shit") {
		t.Errorf("the bot repeats the line as %v", got)
	}
	a.account.Profile.BotChat = false
	c.Flush()
	chat("you retard")
	if n := len(messagesOf(b.Flush(), jamgroups.ChatIn, 20400)) + len(messagesOf(c.Flush(), jamgroups.ChatIn, 20400)); n != 0 {
		t.Errorf("a slur reached %d players", n)
	}

	whisper := func(text string) []jamcodec.Message {
		a.Flush()
		a.Send(jamgroups.FriendsOut, 27004, jamcodec.Message{"+0x78": uint64(1), "+0x80": id16(b.account), "+0xA0": text})
		a.Flush()
		return messagesOf(b.Flush(), jamgroups.Friends, 27117)
	}
	if got := whisper("oh shit"); len(got) != 1 || jamcodec.StringAt(got[0], "+0x88") != "oh ****" {
		t.Errorf("the whisper arrived as %v", got)
	}
	if got := whisper("you retard"); len(got) != 0 {
		t.Errorf("a slur was whispered: %v", got)
	}
}
