// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

// Catches: role-queue 56200 stays at stub values, or A's wait does not rise when B starts searching the same role.
func TestRoleQueueWaitsRiseWhenAnotherPlayerQueues(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 0})
	card := uint64(guidname.CardQuickPlay)
	if !f.h.Server.Content.Arcade.HasRoles(card) {
		t.Skip("Quick Play has no roles in this data")
	}

	a := f.login("Alpha")
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(card)})
	a.Expect(jamgroups.Queue, 44201)
	first := a.Expect(jamgroups.QueueWaits, 56200)
	if got := roleSeconds(first.Value, guidname.IdentifierTank); got != 0 {
		t.Fatalf("empty queue: tank wait %d, want 0", got)
	}

	b := f.login("Bravo")
	b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(card)})
	b.Expect(jamgroups.Queue, 44201)
	b.Expect(jamgroups.QueueWaits, 56200)
	b.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{uint64(2)}}) // tank

	updated := a.Expect(jamgroups.QueueWaits, 56200)
	want := content.RoleWaitSeconds(1)
	if got := roleSeconds(updated.Value, guidname.IdentifierTank); got != want {
		t.Fatalf("after Bravo tanks: tank wait %d, want %d", got, want)
	}
	if got := roleSeconds(updated.Value, guidname.IdentifierDamage); got != 0 {
		t.Fatalf("after Bravo tanks: damage wait %d, want 0", got)
	}
}

func roleSeconds(v jamcodec.Message, role uint64) int {
	list := jamcodec.ListAt(jamcodec.MessageAt(jamcodec.MessageAt(v, "+0x78"), "+0x0"), "+0x0")
	for _, item := range list {
		rec, ok := item.(jamcodec.Message)
		if !ok {
			continue
		}
		if jamcodec.UintAt(rec, "+0x0") == role {
			return int(jamcodec.UintAt(rec, "+0x18"))
		}
	}
	return -1
}

func TestRoleQueueWaitsHiddenForNonRoleCard(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	a.Expect(jamgroups.Queue, 44201)
	for _, m := range a.Collect(300 * time.Millisecond) {
		if m.CRC == jamgroups.QueueWaits && m.ID == 56200 {
			t.Fatal("56200 sent for a card without roles")
		}
	}
}

// cardWaits are the waits a 56200 gives each role card, by role GUID (0: the flex card).
func cardWaits(v jamcodec.Message) map[uint64]uint64 {
	out := map[uint64]uint64{}
	for _, item := range jamcodec.ListAt(jamcodec.MessageAt(jamcodec.MessageAt(v, "+0x78"), "+0x0"), "+0x0") {
		if r, ok := item.(jamcodec.Message); ok {
			out[jamcodec.UintAt(r, "+0x0")] = jamcodec.UintAt(r, "+0x18")
		}
	}
	return out
}

// searchAs has the player enter Quick Play and press Ready with this role number, so their party searches.
func searchAs(p *player, role uint64) {
	p.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
	p.Expect(jamgroups.QueueWaits, 56200)
	p.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{role}})
}

func TestRemovingReadyStopsTheWaitingTicketAndKeepsTheRoleCheck(t *testing.T) {
	for _, w := range []struct {
		name  string
		id    uint32
		value jamcodec.Message
	}{
		{"change role", 44107, jamcodec.Message{}},
		{"clear roles", 44103, jamcodec.Message{"+0x78": []any{}}},
	} {
		t.Run(w.name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
			a := f.login("Alpha")
			searchAs(a, 1)
			settled(a)
			if got := f.mm.Waiting(); got != 1 {
				t.Fatalf("waiting before Change Role = %d, want 1", got)
			}
			a.Flush()
			a.Send(jamgroups.Matchmake, w.id, w.value)
			state := jamcodec.MessageAt(a.Expect(jamgroups.Party, 20700).Value, "+0x78")
			queues := jamcodec.ListAt(state, "+0x18")
			if len(queues) != 1 || jamcodec.UintAt(queues[0].(jamcodec.Message), "+0x54") != content.QueuePicking {
				t.Errorf("role check = %v, want one queue picking roles", queues)
			}
			if got := f.mm.Waiting(); got != 0 {
				t.Errorf("%d players still have a matchmaking ticket while choosing roles, want 0", got)
			}
			a.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{uint64(2)}})
			settled(a)
			if got := f.mm.Waiting(); got != 1 {
				t.Errorf("waiting after the new Ready = %d, want 1", got)
			}
		})
	}
}

// awaitWaits reads the player's 56200s until one passes the check, and returns its waits and the message.
func awaitWaits(t *testing.T, p *player, what string, ok func(map[uint64]uint64) bool) (map[uint64]uint64, jamcodec.Message) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var last map[uint64]uint64
	for time.Now().Before(deadline) {
		for _, v := range messagesOf(p.Collect(300*time.Millisecond), jamgroups.QueueWaits, 56200) {
			last = cardWaits(v)
			if ok(last) {
				return last, v
			}
		}
	}
	t.Fatalf("no 56200 with %s; the last one read %v", what, last)
	return nil, nil
}

// Catches: a card that reads a long wait when one more player would start a match. With two players to start: a player
// on the role screen of an empty queue reads no wait, and once a second player searches as damage, every card of the
// first reads "< 1 min" without the screen being opened again.
func TestTheRoleCardsReadSoonWhenOneMorePlayerStartsTheMatch(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
	empty := a.Expect(jamgroups.QueueWaits, 56200).Value
	if first := cardWaits(empty); first[guidname.IdentifierDamage] != 0 {
		t.Fatalf("an empty queue's damage card reads %d s, want none: %v", first[guidname.IdentifierDamage], first)
	}
	if pass := passWaits(empty)[guidname.IdentifierDamage]; pass != 30 { // the client draws "> 0 MINS" for 0
		t.Fatalf("an empty queue's damage pass reads %d s, want 30", pass)
	}
	searchAs(b, 1)
	awaitWaits(t, a, "every card at 30 s", func(w map[uint64]uint64) bool {
		return w[guidname.IdentifierDamage] == 30 && w[guidname.IdentifierTank] == 30 && w[guidname.IdentifierSupport] == 30
	})
}

// Catches: the real waits of matches that popped being forgotten, so a card goes on counting its searching players
// after players were matched in seconds. Two players to start: two search as damage and are matched; a third who opens
// the role screen reads the short real waits, where counting the empty queue reads none.
func TestTheRoleCardsReadTheRealWaitsOfRecentMatches(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	searchAs(a, 1)
	searchAs(b, 1)
	a.Expect(jamgroups.Queue, 44202) // the queue popped
	c := f.login("Charlie")
	var first map[uint64]uint64
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) { // the card's waits are worked out again within waitsDelay of the pop
		c.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
		if first = cardWaits(c.Expect(jamgroups.QueueWaits, 56200).Value); first[guidname.IdentifierDamage] == 30 {
			break
		}
		c.Send(jamgroups.Matchmake, 44102, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
		time.Sleep(100 * time.Millisecond)
	}
	if first[guidname.IdentifierDamage] != 30 || first[guidname.IdentifierTank] != 30 {
		t.Fatalf("after the pop the cards read %v, want damage and tank at the real 30 s", first)
	}
}

// passWaits are the waits with a priority pass a 56200 gives each role card that offers passes.
func passWaits(v jamcodec.Message) map[uint64]uint64 {
	out := map[uint64]uint64{}
	for _, item := range jamcodec.ListAt(jamcodec.MessageAt(jamcodec.MessageAt(v, "+0x78"), "+0x0"), "+0x0") {
		if r, ok := item.(jamcodec.Message); ok && jamcodec.BoolAt(r, "+0x39") {
			out[jamcodec.UintAt(r, "+0x0")] = jamcodec.UintAt(r, "+0x20")
		}
	}
	return out
}

// Catches: a damage card that offers no pass while damage has a wait, or a pass that does not shorten it. With full
// teams to start and three players searching as damage, a player on the role screen reads damage with a pass shorter
// than without, and tank offers none.
func TestACrowdedDamageCardOffersAShorterWaitWithAPass(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
	a.Expect(jamgroups.QueueWaits, 56200)
	for _, name := range []string{"Bravo", "Charlie", "Delta"} {
		searchAs(f.login(name), 1)
	}
	w, msg := awaitWaits(t, a, "three damage searchers counted", func(w map[uint64]uint64) bool {
		return w[guidname.IdentifierDamage] == uint64(content.RoleWaitSeconds(3))
	})
	passes := passWaits(msg)
	if pass := passes[guidname.IdentifierDamage]; pass == 0 || pass >= w[guidname.IdentifierDamage] {
		t.Errorf("damage with a pass reads %d s, want shorter than its %d s", pass, w[guidname.IdentifierDamage])
	}
	if _, ok := passes[guidname.IdentifierTank]; ok {
		t.Errorf("the tank card offers a pass: %v", passes)
	}
}

// Catches: All Roles paying no passes, or paying them for a match the player did not play as All Roles. Two players to
// start: Alpha searches as All Roles and Bravo as damage; their match's win pays Alpha 6 passes (PassesForWin) in Quick Play's
// pool, with 58501, and Bravo none.
func TestAWinAsAllRolesEarnsPriorityPasses(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
	a.Expect(jamgroups.QueueWaits, 56200)
	a.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{uint64(1), uint64(2), uint64(3)}})
	searchAs(b, 1)
	a.Expect(jamgroups.Queue, 44202) // the queue popped
	match := matchOf(f, a)
	s := f.h.Server
	pool := content.Pools[0].Key // Quick Play's
	s.LockState()
	handlers.GameResult(s, gamehost.Result{Account: a.account.ID, Match: match, Outcome: int(accounts.Win), Played: 600}, time.Now())
	handlers.GameResult(s, gamehost.Result{Account: b.account.ID, Match: match, Outcome: int(accounts.Win), Played: 600}, time.Now())
	handlers.GameResult(s, gamehost.Result{Account: a.account.ID, Match: match, Outcome: int(accounts.Win), Played: 600}, time.Now())
	s.UnlockState()
	a.Expect(jamgroups.Passes, 58501)
	if p := f.profile(a); content.PassCount(&p, pool) != content.PassesForWin {
		t.Fatalf("Alpha holds %d passes, want %d (once, for one result)", content.PassCount(&p, pool), content.PassesForWin)
	}
	if p := f.profile(b); content.PassCount(&p, pool) != 0 {
		t.Fatalf("Bravo, who searched as damage, holds %d passes", content.PassCount(&p, pool))
	}
}

// Catches: a pass taken back during a search kept spent, with its party still seated first. Alpha holds one pass,
// searches as damage and spends it, then takes it back: Alpha holds the pass again and the party holds none.
func TestAPassTakenBackDuringASearchIsGivenBack(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	s := f.h.Server
	pool := content.Pools[0].Key // Quick Play's
	s.LockState()
	content.ChangePasses(a.account.Profile, pool, 1)
	s.UnlockState()
	searchAs(a, 1)
	a.Send(jamgroups.Matchmake, 44106, jamcodec.Message{"+0x78": []any{uint64(1)}})
	a.Expect(jamgroups.Passes, 58501)
	if p := f.profile(a); content.PassCount(&p, pool) != 0 {
		t.Fatalf("after spending: Alpha holds %d passes, want 0", content.PassCount(&p, pool))
	}
	a.Send(jamgroups.Matchmake, 44106, jamcodec.Message{"+0x78": []any{}})
	a.Expect(jamgroups.Passes, 58501)
	if p := f.profile(a); content.PassCount(&p, pool) != 1 {
		t.Fatalf("after taking it back: Alpha holds %d passes, want 1", content.PassCount(&p, pool))
	}
	s.LockState()
	taken := len(s.Social.PartyOf(a.account).PassesTaken)
	s.UnlockState()
	if taken != 0 {
		t.Fatalf("the party still holds %d spent passes", taken)
	}
}

// Catches: a pass given back while the pop that uses it is seating its party, so the player keeps the pass and the
// place it bought. Alpha spends a pass on damage; the match with Bravo is being made when Alpha unticks it: the pass
// stays spent and Alpha still gets the match.
func TestAPassTakenBackWhileTheMatchIsMadeStaysSpent(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	h := hold(f, "create")
	a, b := f.login("Alpha"), f.login("Bravo")
	s := f.h.Server
	pool := content.Pools[0].Key // Quick Play's
	s.LockState()
	content.ChangePasses(a.account.Profile, pool, 1)
	s.UnlockState()
	searchAs(a, 1)
	a.Send(jamgroups.Matchmake, 44106, jamcodec.Message{"+0x78": []any{uint64(1)}})
	a.Expect(jamgroups.Passes, 58501)
	searchAs(b, 1)
	h.reached(t, "create")
	a.Send(jamgroups.Matchmake, 44106, jamcodec.Message{"+0x78": []any{}})
	for _, m := range a.Collect(300 * time.Millisecond) {
		if m.CRC == jamgroups.Passes && m.ID == 58501 {
			t.Fatal("the pass was given back while the match was made")
		}
	}
	close(h.gates["create"])
	a.Expect(jamgroups.Handoff, 20600)
	if p := f.profile(a); content.PassCount(&p, pool) != 0 {
		t.Fatalf("Alpha holds %d passes after the match, want 0", content.PassCount(&p, pool))
	}
}

// Catches: Change Role (44107) gave the pass back while the pop that uses it was seating its party, with no check of the
// pop (44106 had one), so the player got the match the pass bought and kept the pass for the next search. Alpha spends a
// pass on damage; the match with Bravo is being made when Alpha presses Change Role: Alpha still gets the match, and the
// pass stays spent.
func TestChangeRoleWhileTheMatchIsMadeKeepsThePassSpent(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	h := hold(f, "create")
	a, b := f.login("Alpha"), f.login("Bravo")
	s := f.h.Server
	pool := content.Pools[0].Key // Quick Play's
	s.LockState()
	content.ChangePasses(a.account.Profile, pool, 1)
	s.UnlockState()
	searchAs(a, 1)
	a.Send(jamgroups.Matchmake, 44106, jamcodec.Message{"+0x78": []any{uint64(1)}})
	a.Expect(jamgroups.Passes, 58501)
	searchAs(b, 1)
	h.reached(t, "create")
	a.Send(jamgroups.Matchmake, 44107, jamcodec.Message{})
	a.Flush()
	close(h.gates["create"])
	a.Expect(jamgroups.Handoff, 20600)
	if p := f.profile(a); content.PassCount(&p, pool) != 0 {
		t.Fatalf("Alpha played the match the pass bought and holds %d passes after it, want 0", content.PassCount(&p, pool))
	}
}

// Catches: a pop that keeps no record of the wait its players were shown, so queue.accuracy has nothing to judge.
// Two players to start, both search as damage: the pop records each against the damage card's wait.
func TestAPopRecordsTheShownWaitAgainstTheRealOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	searchAs(a, 1)
	searchAs(b, 1)
	a.Expect(jamgroups.Queue, 44202) // the queue popped
	rows := f.mm.QueueAccuracy()
	if len(rows) != 1 || rows[0].Card != guidname.CardQuickPlay || rows[0].Pick != "damage" || rows[0].Pass {
		t.Fatalf("accuracy rows %+v, want one for Quick Play's damage card", rows)
	}
	if n := rows[0].Players + rows[0].NoEstimate; n != 2 {
		t.Errorf("%d players recorded, want the 2 the pop took", n)
	}
}
