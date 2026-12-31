// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// ask is say with every message the client got before the reply.
func (f *fixture) ask(a *player, text string) (reply string, before []lobbytest.Received) {
	f.t.Helper()
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": text, "+0xB8": 0})
	for {
		m, ok := a.Next(10 * time.Second)
		if !ok {
			f.t.Fatalf("%s: no reply", text)
		}
		if m.CRC == jamgroups.ChatIn && m.ID == 20400 {
			return serverChatText(f.t, m.Value), before
		}
		before = append(before, m)
	}
}

// group logs players in, makes them one party with the first as its leader, and lets everyone use the chat commands.
func (f *fixture) group(names ...string) []*player {
	f.t.Helper()
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	players := []*player{f.login(names[0])}
	for i, name := range names[1:] {
		p := f.login(name)
		players[0].Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(p.account)})
		p.Expect(jamgroups.Party, 20704)
		p.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": id16(players[0].account)})
		testutil.WaitFor(f.t, "the party", func() bool { return f.members(players[0].account) == i+2 })
		players = append(players, p)
	}
	for _, p := range players {
		p.Flush()
	}
	return players
}

// keysOf are the queue keys of a client's queue entries: the ones it was given (44201) or lost (44202).
func keysOf(got []lobbytest.Received, id uint32) []string {
	var out []string
	for _, v := range messagesOf(got, jamgroups.Queue, id) {
		key := jamcodec.MessageAt(v, "+0x78")
		if id == 44201 {
			key = jamcodec.MessageAt(key, "+0x0")
		}
		out = append(out, fmt.Sprint(key))
	}
	return out
}

// sentKey is a client's own key of a card as it comes back to it.
func sentKey(card uint64) string {
	key := lobbytest.QueueKey(card)
	for _, field := range []string{"+0x20", "+0x24", "+0x28"} {
		key[field] = uint64(key[field].(int))
	}
	return fmt.Sprint(key)
}

// .que puts the whole group in the queue of the card its words name, with the key a client's own click has, and ends the search
// it had. Catches: a card of another mode, difficulty or hero rule; a member whose client shows no search; an entry of the
// old search left in a client, whose menu then shows both; and a key the client's Cancel (44102) does not take out.
func TestQueSearchesTheCardItNames(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
	players := f.group("Alpha", "Bravo", "Charlie")
	a := players[0]
	last := uint64(0)
	for _, c := range []struct {
		text, name string
		card       uint64
	}{
		{".que uprising", "Uprising (Story): Normal", guidname.CardUprisingStoryNormal},
		{".que uprising hard", "Uprising (Story): Hard", guidname.CardUprisingStoryHard},
		{".que uprising all", "Uprising (All Heroes): Normal", guidname.CardUprisingAllHeroesNormal},
		{".que uprising all hard", "Uprising (All Heroes): Hard", guidname.CardUprisingAllHeroesHard},
		{".que uprising expert all", "Uprising (All Heroes): Expert", guidname.CardUprisingAllHeroesExpert},
		{".que uprising all legendary", "Uprising (All Heroes): Legendary", guidname.CardUprisingAllHeroesLegendary},
		{".que retribution all", "Retribution (All Heroes): Normal", guidname.CardRetributionAllHeroesNormal},
		{".que retribution all legendary", "Retribution (All Heroes): Legendary", guidname.CardRetributionAllHeroesLegendary},
		{".QUE Retribution Expert ALL", "Retribution (All Heroes): Expert", guidname.CardRetributionAllHeroesExpert},
		{".que ret expert", "Retribution (Story): Expert", guidname.CardRetributionStoryExpert},
		{".que stormrising", "Storm Rising (Story): Normal", guidname.CardStormRisingStoryNormal},
		{".que stormrising all", "Storm Rising (All Heroes): Normal", 0x063000000000008E},
		{".que storm rising hard all", "Storm Rising (All Heroes): Hard", 0x063000000000008F},
		{".que junkensteins legendary", "Junkenstein's Revenge: Legendary", 0x063000000000003E},
		{".que Junkenstein's Revenge", "Junkenstein's Revenge: Normal", 0x063000000000003C},
		{".que endless hard", "Junkenstein Endless: Hard", 0x0630000000000044},
		{".que junkensteins endless expert", "Junkenstein Endless: Expert", 0x0630000000000049},
		{".que junkenstein endless", "Junkenstein Endless: Normal", 0x0630000000000043},
	} {
		reply, got := f.ask(a, c.text)
		if reply != "Searching "+c.name+"." {
			t.Errorf("%s: %q, want the search of %s", c.text, reply, c.name)
		}
		for i, p := range players {
			if i > 0 {
				got = p.Flush()
			}
			if joined := keysOf(got, 44201); len(joined) != 1 || joined[0] != sentKey(c.card) {
				t.Errorf("%s: %s's queue entries are %v, want %s", c.text, p.account.Name, joined, sentKey(c.card))
			}
			if left := keysOf(got, 44202); last == 0 && len(left) != 0 || last != 0 && (len(left) != 1 || left[0] != sentKey(last)) {
				t.Errorf("%s: %s's client drops %v, want the search of card %X", c.text, p.account.Name, left, last)
			}
			if card := f.mm.Queued()[p.account.ID]; card != c.card {
				t.Errorf("%s: %s searches card %X, want %X", c.text, p.account.Name, card, c.card)
			}
		}
		last = c.card
	}
	b := players[1]
	b.Send(jamgroups.Matchmake, 44102, jamcodec.Message{"+0x78": lobbytest.QueueKey(last)})
	a.Expect(jamgroups.Queue, 44202)
	if n := f.mm.Waiting(); n != 0 {
		t.Errorf("%d players still search after a member's Cancel", n)
	}
}

// Catches: a .que that starts a search which can never end (a card the server cannot host, a group of more players than the
// card's team), one beside a match or in a custom game room, and one that ends the running search though it is refused.
func TestQueRefusesWhatCannotPlay(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
	const usage = "Use .que <uprising, retribution, stormrising, junkensteins or endless> [normal, hard, expert or legendary] [all]. all is All Heroes; without it: Story."
	refused := func(p *player, text, want string) {
		t.Helper()
		reply, got := f.ask(p, text)
		if reply != want {
			t.Errorf("%s: %q, want %q", text, reply, want)
		}
		if len(keysOf(got, 44201))+len(keysOf(got, 44202)) != 0 {
			t.Errorf("%s: refused, but the client's queue entries changed", text)
		}
	}
	five := f.group("Alpha", "Bravo", "Charlie", "Delta", "Echo")
	refused(five[0], ".que uprising", "Uprising (Story): Normal takes 4 players, and your group has 5.")
	alone := f.login("Foxtrot")
	if reply := f.say(alone, ".que retribution"); reply != "Searching Retribution (Story): Normal." {
		t.Fatalf("a player alone: %q", reply)
	}
	refused(alone, ".que", usage)
	refused(alone, ".que hard all", usage)
	refused(alone, ".que lucioball", usage)
	refused(alone, ".que uprising hard expert", usage)
	refused(alone, ".que junkensteins all", "Junkenstein's Revenge has no All Heroes mode: leave out all.")
	refused(alone, ".que endless legendary all", "Junkenstein Endless has no All Heroes mode: leave out all.")
	if err := f.mm.SetPair(guidname.CardStormRisingStoryNormal, guidname.MapHavanaStormRising, 0, false); err != nil { // its one map
		t.Fatal(err)
	}
	refused(alone, ".que stormrising", "This server cannot host Storm Rising (Story): Normal.")
	if card := f.mm.Queued()[alone.account.ID]; card != guidname.CardRetributionStoryNormal {
		t.Errorf("the search is of card %X after the refusals, want Retribution's", card)
	}
	playing := f.login("Golf")
	practice(f, playing)
	refused(playing, ".que uprising", "Leave your match first: .leave.")
	host := f.login("Hotel")
	createRoom(host, "Hotel's Game")
	host.Expect(jamgroups.CustomGames, 23310)
	refused(host, ".que uprising", "Leave the custom game first.")
	if n := f.mm.Waiting(); n != 1 {
		t.Errorf("%d players search, want Foxtrot alone", n)
	}
}

// Catches: a match of .que that is not the menu's: no card on it (the Story heroes, their skins and the difficulty come from it),
// another map or mode, or places for more players.
func TestTheMatchOfQueIsTheCards(t *testing.T) {
	t.Parallel()
	t.Run("Story", func(t *testing.T) {
		theMatchOfQueIsTheCards(t, ".que uprising legendary", guidname.CardUprisingStoryLegendary, guidname.ModeUprising)
	})
	t.Run("All Heroes", func(t *testing.T) {
		theMatchOfQueIsTheCards(t, ".que uprising all hard", guidname.CardUprisingAllHeroesHard, guidname.ModeUprisingAllHeroes)
	})
}

func theMatchOfQueIsTheCards(t *testing.T, text string, card, mode uint64) {
	t.Helper()
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	byChat := f.group("Alpha", "Bravo")
	byClick := f.group("Charlie", "Delta")
	specOf := func(players []*player) (gamehost.MatchID, gamehost.MapSpec) {
		t.Helper()
		for _, p := range players {
			p.Expect(jamgroups.Handoff, 20600)
		}
		match := matchOf(f, players[0])
		if matchOf(f, players[1]) != match || joinedOf(f, players[0].account.ID, match).Team != joinedOf(f, players[1].account.ID, match).Team {
			t.Error("the group is not on one team of one match")
		}
		spec, _ := f.h.Game.MatchSpec(match)
		return match, spec
	}
	byClick[0].Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(card)})
	clicked, want := specOf(byClick)
	for _, p := range byClick { // the match is over: the second group is not placed in it
		if _, err := f.h.Game.TakeOut(t.Context(), p.account.ID, clicked, "test"); err != nil {
			t.Fatal(err)
		}
	}
	byChat[0].Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": text, "+0xB8": 0})
	asked, got := specOf(byChat)
	if !reflect.DeepEqual(got, want) || got.ModeGUID != mode {
		t.Errorf(".que's match is %+v, want the click's %+v", got, want)
	}
	snapshot, err := f.h.Game.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	cards := []string{}
	for _, m := range snapshot {
		if m.Match == asked && m.Card != card || m.Match == clicked && m.Card != card {
			cards = append(cards, fmt.Sprintf("%X", m.Card))
		}
	}
	if len(cards) != 0 {
		t.Errorf("a match has card %s, want %X", strings.Join(cards, ", "), card)
	}
}

// Catches: a role check left open in the group's clients when .que takes the group to another queue.
func TestQueEndsTheRoleCheckOfTheGroup(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
	players := f.group("Alpha", "Bravo")
	a, b := players[0], players[1]
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
	b.Expect(jamgroups.QueueWaits, 56200)
	f.ask(a, ".que endless")
	for _, p := range players {
		p.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{uint64(2)}}) // Ready, sent before the client saw it
	}
	settled(a)
	got := b.Flush()
	if left := keysOf(got, 44202); len(left) != 1 || left[0] != sentKey(guidname.CardQuickPlay) {
		t.Errorf("Bravo's client drops %v, want Quick Play's role check", left)
	}
	states := messagesOf(got, jamgroups.Party, 20700)
	if len(states) == 0 || len(jamcodec.ListAt(jamcodec.MessageAt(states[len(states)-1], "+0x78"), "+0x18")) != 0 {
		t.Errorf("Bravo's party still shows a role check: %v", states)
	}
	for _, p := range players {
		if card := f.mm.Queued()[p.account.ID]; card != 0x0630000000000043 {
			t.Errorf("%s searches card %X, want Junkenstein Endless", p.account.Name, card)
		}
	}
}
