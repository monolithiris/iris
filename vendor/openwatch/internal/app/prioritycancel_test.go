// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

// An admin's .map, whose match is made with the state lock and the matchmaker's held, gets the room of Bob's match on a full
// server: the call needs neither lock, and Bob hears of the end after it, the line first and once, and then the end of his match lobby.
// No leave is counted. Then the server is full of an admin's match: Bob is refused as before, and stays so as an admin.
//
// Catches: a cancel that waits for a lock its own caller holds, and one that tells the players of a cheater.
func TestAnAdminsMatchIsMadeUnderTheLobbysLocks(t *testing.T) {
	srv, ana, bob := actServer(t, server.Capacity{Cores: 100, MaxMatches: 1})
	passwords := srv.security.passwords
	if err := passwords.SetAdmin("Ana", true); err != nil {
		t.Fatal(err)
	}
	play := func(name string) error {
		srv.lobby.LockState()
		defer srv.lobby.UnlockState()
		srv.lobby.ChatCommands = func(a *accounts.Account) bool { return passwords.Admin(a.Name) }
		began := time.Now()
		_, err := srv.mm.StartFor(accounts.ID(name), "hanamura", matchmaker.MapRequest{})
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("the match of %s took %v", name, took)
		}
		return err
	}
	const card = 7
	handoffs, err := srv.game.CreateMatch(context.Background(), gamehost.MapSpec{TeamSizes: [2]int{1, 1}},
		[]gamehost.PlayerSpec{{Account: accounts.ID("Bob"), Name: "Bob"}}, card)
	if err != nil {
		t.Fatal(err)
	}
	srv.lobby.LockState()
	srv.lobby.MatchLobbies[accounts.ID("Bob")] = handoffs[0].Match
	srv.lobby.UnlockState()
	bob.Flush()
	if err := play("Ana"); err != nil {
		t.Fatalf("the admin's match: %v", err)
	}
	ana.Expect(jamgroups.Handoff, 20600)
	var told []string
	left := 0
	for _, m := range bob.Collect(500 * time.Millisecond) {
		switch {
		case m.CRC == 0x5F8C3ADD && m.ID == lobby.NoticeMessage:
			if left != 0 {
				t.Error("Bob reads why after his match lobby is gone")
			}
			told = append(told, jamcodec.StringAt(m.Value, "+0x78"))
		case m.CRC == jamgroups.MatchLobby && m.ID == 53003:
			left++
		case m.CRC == jamgroups.Ranked && m.ID == 36313:
			t.Error("Bob is told of a cheater")
		}
	}
	if !slices.Equal(told, []string{"This game has been aborted to leave room for an admin session, Sorry!"}) || left != 1 {
		t.Errorf("Bob reads %q, and his match lobby ends %d times", told, left)
	}
	srv.lobby.LockState()
	if a, _ := srv.lobby.Accounts.ByID(accounts.ID("Bob")); a.Profile.LeaveRate() != 0 {
		t.Errorf("Bob's leave rate is %v", a.Profile.LeaveRate())
	}
	srv.lobby.UnlockState()

	reads := func(c *lobbytest.Client) string {
		return jamcodec.StringAt(c.Expect(jamgroups.ChatIn, 20400).Value, "+0x100")
	}
	const why, again = "Server: This server is full: it runs as many matches as its host allows.", " Please try again when a match has ended."
	if err := play("Bob"); !errors.Is(err, gamehost.ErrMatchLimit) {
		t.Fatalf("Bob's match beside the admin's: %v, want it refused", err)
	}
	if got := reads(bob); got != why+again {
		t.Errorf("Bob reads %q", got)
	}
	if err := passwords.SetAdmin("Bob", true); err != nil {
		t.Fatal(err)
	}
	if err := play("Bob"); !errors.Is(err, gamehost.ErrMatchLimit) {
		t.Fatalf("another admin's match: %v, want it refused", err)
	}
	if got := reads(bob); got != why+" There is no room even with admin priority: no other match can be cancelled for yours."+again {
		t.Errorf("the other admin reads %q", got)
	}
	if in, err := srv.game.PlayerOf(context.Background(), accounts.ID("Ana")); err != nil || in == nil {
		t.Errorf("Ana's match is gone: %+v %v", in, err)
	}
}
