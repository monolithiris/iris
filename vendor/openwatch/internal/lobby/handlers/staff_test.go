// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

// staffed is a fixture where the accounts named are the admins.
func staffed(t *testing.T, admins ...string) *fixture {
	t.Helper()
	f := newFixture(t, matchmaker.Settings{})
	f.setAdmins(admins...)
	return f
}

func (f *fixture) setAdmins(names ...string) {
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	f.h.Server.ChatCommands = func(a *accounts.Account) bool {
		for _, name := range names {
			if a.Name == name {
				return true
			}
		}
		return false
	}
}

// write sends a line in the channel and waits until the server is done with it.
func (p *player) write(channel jamcodec.Message, text string) []lobbytest.Received {
	p.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": channel, "+0x90": text, "+0xB8": 0})
	return p.Flush()
}

// lines are the texts of the chat lines among the messages, each with the kind of its channel.
func lines(got []lobbytest.Received) []string {
	var out []string
	for _, line := range messagesOf(got, jamgroups.ChatIn, 20400) {
		kind := jamcodec.UintAt(jamcodec.MessageAt(line, "+0x78"), "+0x10")
		out = append(out, string(rune('0'+kind))+" "+jamcodec.StringAt(line, "+0x100"))
	}
	return out
}

// chatMoves are the channels joined (+) and left (-) among the messages, by kind.
func chatMoves(got []lobbytest.Received) string {
	var out []string
	for _, m := range got {
		if m.CRC == jamgroups.ChatIn && (m.ID == 20402 || m.ID == 20404) {
			sign := "+"
			if m.ID == 20404 {
				sign = "-"
			}
			out = append(out, sign+string(rune('0'+channelOf(m)[2])))
		}
	}
	return strings.Join(out, " ")
}

// An admin's client joins the Staff room at its login, after General; another player's joins General alone.
func TestAnAdminJoinsTheStaffRoomAtItsLogin(t *testing.T) {
	t.Parallel()
	f := staffed(t, "Alpha", "Bravo")
	for name, want := range map[string]string{"Alpha": "+7 +2", "Bravo": "+7 +2", "Charlie": "+7"} {
		got := f.login(name).Flush()
		if moves := chatMoves(got); moves != want {
			t.Errorf("%s's login joined %q, want %q", name, moves, want)
		}
		if joined := messagesOf(got, jamgroups.ChatIn, 20402); len(joined) == 2 &&
			!f.h.Server.Social.IsStaffChannel(jamcodec.MessageAt(joined[1], "+0x78")) {
			t.Errorf("%s joined %v, want the Staff room", name, joined[1])
		}
	}
}

// A line in the Staff room reaches the admins, with its sender, and nobody else. A player who is no admin writes nothing to
// it and reads no member of it, with the room's own record or with one it made up; no request joins it.
func TestTheStaffRoomIsForTheAdminsAlone(t *testing.T) {
	t.Parallel()
	f := staffed(t, "Alpha", "Bravo")
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	staff := f.h.Server.Social.Staff
	b.Flush()
	c.Flush()

	a.write(staff, "restart at nine")
	got := messagesOf(b.Flush(), jamgroups.ChatIn, 20400)
	if len(got) != 1 || jamcodec.StringAt(got[0], "+0x100") != "restart at nine" ||
		!f.h.Server.Social.IsStaffChannel(jamcodec.MessageAt(got[0], "+0x78")) || senderName(got[0]) != a.account.BattleTag() {
		t.Errorf("Bravo got %v, want Alpha's line in the Staff room", got)
	}
	if got := lines(c.Flush()); len(got) != 0 {
		t.Errorf("Charlie, who is no admin, got %q", got)
	}

	general := f.h.Server.Social.General
	for what, forged := range map[string]jamcodec.Message{
		"the room's record":         staff,
		"the server lines' channel": {"+0x0": jamcodec.ID16Hi(1, 1), "+0x10": 2, "+0x14": 0},
		"General's id":              {"+0x0": general["+0x0"], "+0x10": 2, "+0x14": 0},
		"another index":             {"+0x0": staff["+0x0"], "+0x10": 2, "+0x14": 1},
		"the room as General":       {"+0x0": staff["+0x0"], "+0x10": 7, "+0x14": 0},
	} {
		own := lines(c.write(forged, "let me in"))
		own = append(own, lines(c.write(forged, ".ban Alpha"))...)
		if in := append(append(own, lines(a.Flush())...), lines(b.Flush())...); len(in) != 0 {
			t.Errorf("a line of Charlie's in %s gave %q", what, in)
		}
		c.Send(jamgroups.ChatOut, 21701, jamcodec.Message{"+0x78": forged})
		if members := jamcodec.ListAt(c.Expect(jamgroups.ChatIn, 20401).Value, "+0x90"); len(members) != 0 {
			t.Errorf("Charlie read the members of %s: %v", what, members)
		}
	}
	c.Send(jamgroups.ChatOut, 21702, jamcodec.Message{"+0x78": services.ChannelSystemMessage})
	if moves := chatMoves(c.Flush()); moves != "" {
		t.Errorf("Charlie's join of type 2 gave %q", moves)
	}
	a.Send(jamgroups.ChatOut, 21701, jamcodec.Message{"+0x78": staff})
	if members := jamcodec.ListAt(a.Expect(jamgroups.ChatIn, 20401).Value, "+0x90"); len(members) != 2 {
		t.Errorf("Alpha read %d members, want the two admins", len(members))
	}
}

// senderName is the name in a chat line's sender record.
func senderName(line jamcodec.Message) string {
	return jamcodec.StringAt(jamcodec.MessageAt(jamcodec.MessageAt(line, "+0x90"), "+0x0"), "+0x40")
}

// In the Staff room a command runs for its admin, and a line that starts with "." and is no command is answered; neither
// reaches the other admins, and the log holds no word of the line. Elsewhere such a line is still chat.
func TestACommandInTheStaffRoomIsSeenByNobodyElse(t *testing.T) {
	t.Parallel()
	f := staffed(t, "Alpha", "Bravo")
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	social := f.h.Server.Social
	for _, p := range []*player{a, b, c} {
		p.Flush()
	}
	for text, reply := range map[string]string{
		".forcemap":          "2 Server: " + matchmaker.NoForcedMapText + ". Type .forcemap <map> to force one.",
		".leave":             "2 Server: You are not in a match.",
		".bann Bravo hacker": "2 Server: There is no command '.bann'. Nobody else sees this line.",
		".":                  "2 Server: There is no command '.'. Nobody else sees this line.",
	} {
		if got := lines(a.write(social.Staff, text)); len(got) != 1 || got[0] != reply {
			t.Errorf("%s: Alpha read %q, want %q", text, got, reply)
		}
		if got := append(lines(b.Flush()), lines(c.Flush())...); len(got) != 0 {
			t.Errorf("%s: others read %q", text, got)
		}
	}
	if log := f.h.Log.Text(); strings.Contains(log, "bann") || strings.Contains(log, "hacker") {
		t.Errorf("the log holds what was typed:\n%s", log)
	}
	a.write(social.General, ".bann Bravo")
	if got := lines(c.Flush()); len(got) != 1 || got[0] != "7 .bann Bravo" {
		t.Errorf("Charlie read %q in General, want the line", got)
	}
}

// An account that becomes an admin while connected joins the Staff room at once and reads it; one that is no admin any
// more leaves it at once and reads it no longer.
func TestTheStaffRoomFollowsTheAdminRight(t *testing.T) {
	t.Parallel()
	f := staffed(t, "Alpha")
	a, b := f.login("Alpha"), f.login("Bravo")
	staff := f.h.Server.Social.Staff
	b.Flush()
	change := func(admins ...string) string {
		f.setAdmins(admins...)
		f.h.Server.LockState()
		handlers.StaffChanged(f.h.Server, b.account.ID)
		handlers.StaffChanged(f.h.Server, accounts.ID("Nobody"))
		f.h.Server.UnlockState()
		return chatMoves(b.Flush())
	}
	if moves := change("Alpha", "Bravo"); moves != "+2" {
		t.Fatalf("Bravo, an admin now, got %q", moves)
	}
	a.write(staff, "welcome")
	if got := lines(b.Flush()); len(got) != 1 || got[0] != "2 welcome" {
		t.Errorf("Bravo read %q", got)
	}
	if moves := change("Alpha"); moves != "-2" {
		t.Fatalf("Bravo, no admin any more, got %q", moves)
	}
	a.write(staff, "gone")
	b.write(staff, "still here")
	if got := append(lines(b.Flush()), lines(a.Flush())...); len(got) != 0 {
		t.Errorf("after Bravo lost the right: %q", got)
	}
}

// The Staff room stays joined through a group and a match, and works from both; the match's commands work from it. A line
// in every other channel goes to that channel's players alone, admins or not.
func TestTheStaffRoomStaysInAGroupAndAMatch(t *testing.T) {
	t.Parallel()
	f := staffed(t, "Alpha", "Charlie")
	a, b, c, d := f.login("Alpha"), f.login("Bravo"), f.login("Charlie"), f.login("Delta")
	social := f.h.Server.Social
	a.Flush()
	f.join(a, b)
	if moves := chatMoves(a.Flush()); moves != "+4" {
		t.Fatalf("the group's chat: %q", moves)
	}
	practice(f, a, b)
	if chats := chatMoves(chatsUntilHandoff(t, a)); chats != "-7 +6 +5" {
		t.Fatalf("the way into the match: %q", chats)
	}
	chatsUntilHandoff(t, b)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)

	f.h.Server.LockState()
	group := social.PartyOf(a.account).ChatChannel()
	f.h.Server.UnlockState()
	id := jamcodec.ID16Hi(matchKey(match)[0], matchKey(match)[1])
	for _, line := range []struct {
		from    *player
		channel jamcodec.Message
		text    string
		b, c, d bool
	}{
		{from: a, channel: social.Staff, text: "2 staff", c: true},
		{from: a, channel: group, text: "4 group", b: true},
		{from: a, channel: services.TeamChannel(matchKey(match), 0), text: "5 team", b: true},
		{from: a, channel: jamcodec.Message{"+0x0": id, "+0x10": services.ChannelMatch, "+0x14": 0}, text: "6 match", b: true},
		{from: d, channel: social.General, text: "7 general", c: true, d: true},
		{from: c, channel: social.Staff, text: "2 menu", c: true},
	} {
		for _, p := range []*player{a, b, c, d} {
			p.Flush()
		}
		own := line.from.write(line.channel, line.text[2:])
		for p, want := range map[*player]bool{b: line.b, c: line.c, d: line.d} {
			got := lines(p.Flush())
			if p == line.from {
				got = lines(own)
			}
			if want && (len(got) != 1 || got[0] != line.text) || !want && len(got) != 0 {
				t.Errorf("%s: %s read %q, reads it %v", line.text, p.account.Name, got, want)
			}
		}
	}

	a.Flush()
	if got := lines(a.write(social.Staff, ".team2")); len(got) != 1 || got[0] != "2 Server: You play on team 2 now." {
		t.Errorf(".team2 in the Staff room: %q", got)
	}
	f.h.Game.Disconnect(a.account.ID)
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: a.account.ID, Match: match})
	f.h.Server.UnlockState()
	if moves := chatMoves(a.Flush()); moves != "-5 -6 +7" {
		t.Errorf("the way back to the menu: %q", moves)
	}
	c.write(social.Staff, "back?")
	if got := lines(a.Flush()); len(got) != 1 || got[0] != "2 back?" {
		t.Errorf("Alpha read %q in the menu", got)
	}
}

// An admin who signs in while its match goes on joins the Staff room, with no General.
func TestAnAdminJoinsTheStaffRoomWhileInAMatch(t *testing.T) {
	t.Parallel()
	f := staffed(t, "Alpha")
	a := f.login("Alpha")
	practice(f, a)
	chatsUntilHandoff(t, a)
	if moves := chatMoves(f.login("Alpha").Flush()); moves != "+2" {
		t.Errorf("the login joined %q, want the Staff room", moves)
	}
}

// A silenced admin writes nothing in the Staff room, as in every channel but the group's.
func TestASilencedAdminWritesNothingInTheStaffRoom(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	f.setAdmins("Alpha", "Bravo")
	a, b := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	a.account.Profile.SilencedUntil = accounts.Forever
	f.h.Server.UnlockState()
	b.Flush()
	a.write(f.h.Server.Social.Staff, "hello")
	if got := lines(b.Flush()); len(got) != 0 {
		t.Errorf("Bravo read %q from a silenced admin", got)
	}
}
