// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"slices"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/services"
)

// gmAlpha is Alpha's name in GM mode, as the client's own tags write it.
func gmAlpha(a *player) string {
	return "<fgff0000FF><tx c00000000005f6f>Alpha</fg>" + a.account.BattleTag()[len("Alpha"):]
}

const (
	gmOn  = "GM mode is on: your name in chat is red with the Overwatch logo, for the others and for you."
	gmOff = "GM mode is off: your name in chat is plain again."
)

// cards are the names of a player's cards (20816) among the messages, and removed the Nearby Players entries taken away.
func cards(got []lobbytest.Received, id uint64) (names []string, removed int) {
	for _, m := range got {
		switch {
		case m.CRC == jamgroups.Lobby && m.ID == 20816:
			names = append(names, jamcodec.StringAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0x40"))
		case m.CRC == jamgroups.Lobby && m.ID == 20817 && jamcodec.UintAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0x0") == id:
			removed++
		}
	}
	return names, removed
}

// .gmmode turns the marked name on and off, says which, and keeps it in the saved profile, so that it holds after a new
// login. It shows only while the account is an admin.
func TestGMModeIsAToggleKeptInTheProfile(t *testing.T) {
	t.Parallel()
	f := staffed(t, "Alpha")
	a, b := f.login("Alpha"), f.login("Bravo")
	general := f.h.Server.Social.General
	shown := func(a *player, want, when string) {
		t.Helper()
		b.Flush()
		a.write(general, "hello")
		got := messagesOf(b.Flush(), jamgroups.ChatIn, 20400)
		if len(got) != 1 || senderName(got[0]) != want || jamcodec.StringAt(got[0], "+0x100") != "hello" {
			t.Errorf("%s: Bravo got %v, want the name %q", when, got, want)
		}
	}
	saved := func() bool {
		f.h.Server.LockState()
		defer f.h.Server.UnlockState()
		p, err := accounts.LoadOrCreate(a.account.Path, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p.GMMode
	}
	if got := f.say(a, ".gmmode please"); got != "Use .gmmode alone: it turns GM mode on or off." || saved() {
		t.Errorf("with a word after it: %q, on %v", got, saved())
	}
	shown(a, a.account.BattleTag(), "before")
	if got := f.say(a, ".GMMODE"); got != gmOn || !saved() {
		t.Errorf("on: %q, saved %v", got, saved())
	}
	shown(a, gmAlpha(a), "on")
	a = f.login("Alpha")
	shown(a, gmAlpha(a), "after a new login")
	f.setAdmins()
	shown(a, a.account.BattleTag(), "no admin any more")
	f.setAdmins("Alpha")
	shown(a, gmAlpha(a), "an admin again")
	a.Flush()
	if got := f.say(a, ".gmmode"); got != gmOff || saved() {
		t.Errorf("off: %q, saved %v", got, saved())
	}
	shown(a, a.account.BattleTag(), "off")
}

// In GM mode the name is marked in every kind of channel and the text stays as typed. The reader's client then gets the
// player's own card, as it keeps the name of a line in its player cache; the writer's client, which draws the line itself with the name in that
// cache, gets the marked one.
func TestGMModeMarksTheNameInEveryChannel(t *testing.T) {
	t.Parallel()
	f := staffed(t, "Alpha", "Charlie")
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	f.say(a, ".gmmode")
	social := f.h.Server.Social
	check := func(reader *player, channel jamcodec.Message, what string) {
		t.Helper()
		reader.Flush()
		own := a.write(channel, "<3 "+what)
		got := reader.Flush()
		if line := messagesOf(got, jamgroups.ChatIn, 20400); len(line) != 1 || senderName(line[0]) != gmAlpha(a) ||
			jamcodec.StringAt(line[0], "+0x100") != "<3 "+what {
			t.Errorf("%s: %s got %v", what, reader.account.Name, line)
		}
		if names, removed := cards(got, a.account.ID); len(names) != 1 || names[0] != a.account.BattleTag() || removed != 1 ||
			got[len(got)-1].ID != 20817 {
			t.Errorf("%s: after the line %s got the cards %q and %d removals", what, reader.account.Name, names, removed)
		}
		if names, removed := cards(own, a.account.ID); len(names) == 0 || removed != len(names) || slices.ContainsFunc(names, func(n string) bool { return n != gmAlpha(a) }) {
			t.Errorf("%s: Alpha's own client got the cards %q and %d removals, want the marked one", what, names, removed)
		}
	}
	check(b, social.General, "General")
	check(c, social.Staff, "Staff")
	f.join(a, b)
	f.h.Server.LockState()
	group := social.PartyOf(a.account).ChatChannel()
	f.h.Server.UnlockState()
	check(b, group, "Group")
	practice(f, a, b)
	chatsUntilHandoff(t, a)
	chatsUntilHandoff(t, b)
	match := matchKey(matchOf(f, a))
	check(b, jamcodec.Message{"+0x0": jamcodec.ID16Hi(match[0], match[1]), "+0x10": services.ChannelMatch, "+0x14": 0}, "Match")
	check(b, services.TeamChannel(match, 0), "Team")
}

// Catches: an admin in GM mode whose own client has the plain name last, so that its own lines are not marked: at the command, after a login,
// a change of its group and the member list of a channel, whose records have the plain one; and a mark that stays when it is off.
func TestGMModeShowsOnTheAdminsOwnScreen(t *testing.T) {
	t.Parallel()
	f := staffed(t, "Alpha")
	a, b := f.login("Alpha"), f.login("Bravo")
	last := func(when, want string, got []lobbytest.Received) {
		t.Helper()
		if names, removed := cards(got, a.account.ID); len(names) == 0 || names[len(names)-1] != want || removed != len(names) {
			t.Errorf("%s: Alpha's client got its card as %q with %d removals, want %q last", when, names, removed, want)
		}
	}
	a.Flush()
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": f.h.Server.Social.General, "+0x90": ".gmmode"})
	last("on", gmAlpha(a), a.Flush())
	f.join(a, b)
	last("in a group", gmAlpha(a), a.Flush())
	a.Send(jamgroups.ChatOut, 21701, jamcodec.Message{"+0x78": f.h.Server.Social.General})
	last("after a member list", gmAlpha(a), a.Flush())
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": f.h.Server.Social.General, "+0x90": ".gmmode"})
	last("off", a.account.BattleTag(), a.Flush())
	b.Flush()
}

// Only the chat line's sender record is marked: a friend request by BattleTag, a party invite, a whisper and a channel's
// member list carry the player's own name or id.
func TestGMModeLeavesTheNamesThatIdentifyAPlayer(t *testing.T) {
	t.Parallel()
	f := staffed(t, "Alpha")
	a, b := f.login("Alpha"), f.login("Bravo")
	f.say(a, ".gmmode")
	general := f.h.Server.Social.General
	a.write(general, "hello")
	b.Flush()

	b.Send(jamgroups.ChatOut, 21701, jamcodec.Message{"+0x78": general})
	found := false
	for _, member := range jamcodec.ListAt(b.Expect(jamgroups.ChatIn, 20401).Value, "+0x90") {
		found = found || jamcodec.StringAt(jamcodec.MessageAt(member.(jamcodec.Message), "+0x0"), "+0x40") == a.account.BattleTag()
	}
	if !found {
		t.Error("the member list does not hold Alpha's own name")
	}
	a.Send(jamgroups.FriendsOut, 27004, jamcodec.Message{"+0x78": 1, "+0x80": id16(b.account), "+0xA0": "psst"})
	whisper := b.Expect(jamgroups.Friends, 27117).Value
	if jamcodec.UintAt(jamcodec.MessageAt(whisper, "+0x78"), "+0x0") != a.account.ID || jamcodec.StringAt(whisper, "+0x88") != "psst" {
		t.Errorf("Bravo got the whisper %v", whisper)
	}
	a.Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(b.account)})
	if got := jamcodec.StringAt(jamcodec.MessageAt(b.Expect(jamgroups.Party, 20704).Value, "+0x88"), "+0x40"); got != a.account.BattleTag() {
		t.Errorf("the party invite is from %q", got)
	}
	a.Send(jamgroups.FriendsOut, 27000, jamcodec.Message{"+0x78": 2, "+0x80": 1, "+0x88": b.account.BattleTag()})
	request := jamcodec.MessageAt(b.Expect(jamgroups.Friends, 27107).Value, "+0x78")
	if got := jamcodec.StringAt(request, "+0x30"); got != a.account.BattleTag() {
		t.Errorf("the friend request is from %q", got)
	}
}
