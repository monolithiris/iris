// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"errors"
	"maps"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// The moderation commands run their account act on the player they name, with the time and the reason typed, and tell the
// admin how it ended. The act can take the state lock. Catches: an act run under the lock, an act on a player nobody has
// (which would make the account), hours read as another unit, and a name with a space cut to another player's.
func TestTheModerationCommandsRunTheirAccountActs(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.h.Server.ChatCommands = func(who *accounts.Account) bool { return who == a.account }
	two, nick := f.login("Bravo Two").account, f.login("Charlie").account
	f.h.Server.LockState()
	nick.Profile.PlayerName = "The Boss" // a BattleTag has the nickname, not the account's name
	f.h.Server.UnlockState()
	f.login("Offline").Close()
	testutil.WaitFor(t, "Offline gone", func() bool { return f.h.Server.SessionOf(accounts.ID("Offline")) == nil })
	type call struct {
		by, act string
		args    map[string]string
	}
	var got []call
	var refuse error
	f.h.Server.AdminAct = func(by *accounts.Account, act string, args map[string]string) error {
		f.h.Server.LockState()
		defer f.h.Server.UnlockState()
		got = append(got, call{by.Name, act, args})
		return refuse
	}
	for _, c := range []struct {
		text, reply, act string
		args             map[string]string
	}{
		{".kick bravo", "Bravo is kicked.", "account.kick", map[string]string{"name": "Bravo"}},
		{".kick " + b.account.BattleTag(), "Bravo is kicked.", "account.kick", map[string]string{"name": "Bravo"}},
		{".ban Bravo aim bot", "Bravo is banned until .unban.", "account.ban", map[string]string{"name": "Bravo", "reason": "aim bot"}},
		{".suspend Bravo 12 leaves  games", "Bravo is suspended for 12h.", "account.suspend", map[string]string{"name": "Bravo", "until": "12h", "reason": "leaves  games"}},
		{".suspend Bravo 7d", "Bravo is suspended for 7d.", "account.suspend", map[string]string{"name": "Bravo", "until": "7d", "reason": ""}},
		{".silence Bravo 1d spam", "Bravo is silenced for 1d.", "account.silence", map[string]string{"name": "Bravo", "until": "1d", "reason": "spam"}},
		{".SILENCE Bravo permanent", "Bravo is silenced permanently.", "account.silence", map[string]string{"name": "Bravo", "until": "permanent", "reason": ""}},
		{".testban", "Alpha is banned for one login, as a test.", "account.testban", map[string]string{"name": "Alpha"}},
		{".testban Bravo", "Bravo is banned for one login, as a test.", "account.testban", map[string]string{"name": "Bravo"}},
		{".unban Offline", "Offline is no longer banned.", "account.unban", map[string]string{"name": "Offline"}},
		{".unsuspend bravo two", "Bravo Two is no longer suspended.", "account.unsuspend", map[string]string{"name": "Bravo Two"}},
		{".UNSILENCE " + b.account.BattleTag(), "Bravo is no longer silenced.", "account.unsilence", map[string]string{"name": "Bravo"}},
		{".kick", "Use .kick <player>.", "", nil},
		{".unban", "Use .unban <player>.", "", nil},
		{".unsuspend", "Use .unsuspend <player>.", "", nil},
		{".unsilence", "Use .unsilence <player>.", "", nil},
		{".unban Nobody", "No account is called 'Nobody'.", "", nil},
		{".ban", "Use .ban <player> [reason]. It holds until .unban <player>.", "", nil},
		{".suspend Bravo", "Use .suspend <player> <hours> [reason].", "", nil},
		{".silence Bravo", "Use .silence <player> <time> [reason]. The time is like 90m, 12h or 7d, or permanent.", "", nil},
		{".ban Nobody", "No account is called 'Nobody'.", "", nil},
		{".ban Bot", "No account is called 'Bot'.", "", nil},
		{".kick Offline", "Offline is not online.", "", nil},
		{".ban Offline", "Offline is banned until .unban.", "account.ban", map[string]string{"name": "Offline", "reason": ""}},
		{".ban Bravo Two aim bot", "Bravo Two is banned until .unban.", "account.ban", map[string]string{"name": "Bravo Two", "reason": "aim bot"}},
		{".suspend bravo two 5", "Bravo Two is suspended for 5h.", "account.suspend", map[string]string{"name": "Bravo Two", "until": "5h", "reason": ""}},
		{".ban " + nick.BattleTag() + " spam #1", "Charlie is banned until .unban.", "account.ban", map[string]string{"name": "Charlie", "reason": "spam #1"}},
		{".silence " + two.BattleTag() + " 1d two words", "Bravo Two is silenced for 1d.", "account.silence", map[string]string{"name": "Bravo Two", "until": "1d", "reason": "two words"}},
	} {
		got = nil
		if reply := f.say(a, c.text); reply != c.reply {
			t.Errorf("%s: %q, want %q", c.text, reply, c.reply)
		}
		switch {
		case c.act == "" && len(got) != 0:
			t.Errorf("%s ran %+v", c.text, got)
		case c.act != "" && (len(got) != 1 || got[0].by != "Alpha" || got[0].act != c.act || !maps.Equal(got[0].args, c.args)):
			t.Errorf("%s ran %+v, want %s %v by Alpha", c.text, got, c.act, c.args)
		}
	}
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	got = nil
	for _, c := range []struct{ text, reply string }{
		{".kick Bravo", "Bravo is an admin."}, {".silence Bravo 1d", "Bravo is an admin."}, {".suspend Bravo 1", "Bravo is an admin."},
		{".ban Bravo", "Bravo is an admin."}, {".testban Bravo", "Bravo is an admin."}, {".ban Alpha", "Alpha is an admin."},
		{".kick Alpha", "Alpha is an admin."}, {".unsilence Alpha", "Alpha is an admin."}, {".testban Alpha", "Alpha is banned for one login, as a test."},
	} {
		if reply := f.say(a, c.text); reply != c.reply {
			t.Errorf("%s on an admin: %q, want %q", c.text, reply, c.reply)
		}
	}
	if len(got) != 1 || got[0].act != "account.testban" {
		t.Errorf("acts on admins: %+v, want the test ban of Alpha alone", got)
	}
	f.h.Server.ChatCommands = func(who *accounts.Account) bool { return who == a.account }
	refuse = errors.New("the audit log refused the act")
	if reply, want := f.say(a, ".kick Bravo"), "Nothing done to Bravo: the audit log refused the act."; reply != want {
		t.Errorf("a refused act: %q, want %q", reply, want)
	}
}

// From a player who is no admin a moderation command is a line of chat.
func TestAModerationCommandOfAPlayerIsChat(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a := f.login("Alpha")
	f.login("Bravo")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return false }
	f.h.Server.AdminAct = func(*accounts.Account, string, map[string]string) error {
		t.Error("an act ran for a player who is no admin")
		return nil
	}
	for _, text := range []string{".ban Bravo", ".kick Bravo", ".testban", ".suspend Bravo 1", ".silence Bravo 1d", ".unban Bravo", ".unsuspend Bravo", ".unsilence Bravo"} {
		if got := f.say(a, text); got != text {
			t.Errorf("%s: %q, want the line itself", text, got)
		}
	}
}
