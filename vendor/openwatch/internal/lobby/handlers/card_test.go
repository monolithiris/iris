// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"maps"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
)

// The card commands run their account act on the player they name and say what became of the names. Another admin's card and an
// admin's name are left alone, but an admin changes its own. A renamed player is found by the name it shows, before an account of
// that name. Catches: a ban of the account whose name another player shows.
func TestTheCardCommandsRunTheirAccountActs(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	f.h.Server.ChatCommands = func(who *accounts.Account) bool { return who == a.account || who == c.account }
	type call struct {
		act  string
		args map[string]string
	}
	var got []call
	f.h.Server.AdminAct = func(_ *accounts.Account, act string, args map[string]string) error {
		f.h.Server.LockState()
		defer f.h.Server.UnlockState()
		got = append(got, call{act, args})
		if act == "account.rename" { // as the app's act does for a name another player shows
			for _, p := range []*player{a, b, c} {
				if accounts.SameName(p.account.Profile.PlayerName, args["to"]) {
					p.account.Profile.PlayerName = args["to"] + "2"
				}
				if p.account.Name == args["name"] {
					p.account.Profile.PlayerName = args["to"]
				}
			}
		}
		return nil
	}
	tag := func(name string, p *player) string { return accounts.BattleTag(name, p.account.ID) }
	for _, c := range []struct {
		text, reply, act string
		args             map[string]string
	}{
		{`.rename Alpha "Whatever"`, "Alpha is now " + tag("Whatever", a) + ".", "account.rename", map[string]string{"name": "Alpha", "to": "Whatever"}},
		{".rename whatever Alpha", "Alpha is now " + tag("Alpha", a) + ".", "account.rename", map[string]string{"name": "Alpha", "to": "Alpha"}},
		{".rename Bravo Charlie", "Charlie is the name of an admin.", "", nil},
		{".rename Charlie Delta", "Charlie is an admin.", "", nil},
		{".rename Bravo", "Use .rename <player> <new name>. A name has 3 to 12 letters and digits and starts with a letter.", "", nil},
		{".rename Bravo <b>", "Use .rename <player> <new name>. A name has 3 to 12 letters and digits and starts with a letter.", "", nil},
		{".rename Bravo FagKiller99", "Nothing done to Bravo: the new name holds a word this server does not allow in one.", "", nil},
		{".rename Nobody Delta", "No account is called 'Nobody'.", "", nil},
		{".rename Alpha Bravo", "Alpha is now " + tag("Bravo", a) + ". Bravo had that name and is now " + tag("Bravo2", b) + ".", "account.rename",
			map[string]string{"name": "Alpha", "to": "Bravo"}},
		{".ban Bravo", "Alpha is an admin.", "", nil}, // Alpha shows the name now
		{".ban Bravo2", "Bravo is banned until .unban.", "account.ban", map[string]string{"name": "Bravo", "reason": ""}},
		{".border Bravo2 2991", "Bravo has the border of level 2991 now.", "account.border", map[string]string{"name": "Bravo", "level": "2991"}},
		{".border Bravo2 OFF", "Bravo has the border of its own level again.", "account.border", map[string]string{"name": "Bravo", "level": "off"}},
		{".border Bravo2 0", "Use .border <player> <level> or .border <player> off. The player gets the border of that level and keeps its own level.", "", nil},
		{".border Charlie 5", "Charlie is an admin.", "", nil},
		{".resetlevels", "This puts every account, new ones too, at level 25, where Competitive Play opens. Their experience and the borders set by .border go. " +
			"It cannot be undone. Type .resetlevels confirm to do it.", "", nil},
		{".resetlevels confirm", "Every account goes to level 25 now, one after the other. You read here when it is done.", "level.all", map[string]string{"level": "25"}},
	} {
		got = nil
		if reply := f.say(a, c.text); reply != c.reply {
			t.Errorf("%s: %q, want %q", c.text, reply, c.reply)
		}
		switch {
		case c.act == "" && len(got) != 0:
			t.Errorf("%s ran %+v", c.text, got)
		case c.act != "" && (len(got) != 1 || got[0].act != c.act || !maps.Equal(got[0].args, c.args)):
			t.Errorf("%s ran %+v, want %s %v", c.text, got, c.act, c.args)
		}
	}
}

// A match that fills a level shows the player's card (20502) with the border of the new level at once, after the match's 24304; one
// that fills none sends no card. Catches: a border that stays the old one until the next login.
func TestALevelUpShowsItsBorder(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	p, borders := a.account.Profile, f.h.Server.Content.Collection
	f.h.Server.LockState()
	p.Level, p.Experience, p.FrameGUID = 110, accounts.LevelCost(110)-1, 0
	f.h.Server.UnlockState()
	if borders.Border(110) == borders.Border(111) {
		t.Fatal("level 111 has no border of its own")
	}
	play := func(match int64) (cards []uint64) {
		t.Helper()
		a.Collect(200 * time.Millisecond)
		f.h.Server.LockState()
		handlers.GameResult(f.h.Server, gamehost.Result{Account: a.account.ID, Match: gamehost.MatchID{match, 1}, Outcome: 1, Played: 300,
			Card: guidname.CardQuickPlay, Map: guidname.MapHanamura}, time.Unix(1e9, 0))
		f.h.Server.UnlockState()
		paid := false
		for _, m := range a.Collect(500 * time.Millisecond) {
			paid = paid || m.CRC == jamgroups.ProgressionIn && m.ID == 24304
			if m.CRC == jamgroups.InConnect && m.ID == 20502 {
				if !paid {
					t.Error("the card came before the match's 24304")
				}
				cards = append(cards, jamcodec.UintAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0x28"))
			}
		}
		return cards
	}
	if cards := play(1); p.Level != 111 || len(cards) != 1 || cards[0] != borders.Border(111) {
		t.Errorf("at level %d the cards have the borders %X, want one with %X", p.Level, cards, borders.Border(111))
	}
	if cards := play(2); p.Level != 111 || len(cards) != 0 {
		t.Errorf("still at level %d: cards with the borders %X, want none", p.Level, cards)
	}
}
