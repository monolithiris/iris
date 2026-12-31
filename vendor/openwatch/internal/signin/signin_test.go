// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signin

import (
	"fmt"
	"testing"
	"time"
)

// Clear makes room in a full store: it keeps the sign-ins in use and one a game has just been given, and forgets the rest.
// Catches: an operator's clearing that ends the sign-in of a player who is connected or still logging in.
func TestClearForgetsOnlyTheUnusedSignIns(t *testing.T) {
	now := time.Now()
	s := New(Config{Max: 3, Now: func() time.Time { return now }})
	issue := func(account string) Issued {
		t.Helper()
		issued, err := s.Issue(account)
		if err != nil {
			t.Fatal(err)
		}
		return issued
	}
	playing, gone := issue("playing"), issue("gone")
	now = now.Add(freshFor)
	fresh := issue("logging in")
	if _, err := s.Issue("shut out"); err != ErrFull {
		t.Fatalf("a full store answers %v, want ErrFull", err)
	}
	if cleared, left := s.Clear(func(cid uint64, _ string) bool { return cid == playing.CID }); cleared != 1 || left != 2 {
		t.Errorf("%d cleared and %d left, want 1 and 2", cleared, left)
	}
	for name, c := range map[string]struct {
		issued Issued
		live   bool
	}{"in use": {playing, true}, "just issued": {fresh, true}, "unused": {gone, false}} {
		if _, live := s.Account(c.issued.CID); live != c.live {
			t.Errorf("the sign-in %s is live: %v, want %v", name, live, c.live)
		}
	}
	issue("shut out")
}

// A thousand accounts that each hold all the sign-ins one may leave room for the next account's: a day of a large server.
// Catches: a store the accounts of one evening fill, which then shuts every other account out for a day.
func TestADayOfALargeServerLeavesRoomForTheNextAccount(t *testing.T) {
	s := New(Config{})
	for account := range 1000 {
		for range DefaultPerAccount + 1 { // one more than it may hold: its oldest goes
			if _, err := s.Issue(fmt.Sprint("account ", account)); err != nil {
				t.Fatalf("account %d refused with %d live sign-ins: %v", account, s.Len(), err)
			}
		}
	}
	if got, want := s.Len(), 1000*DefaultPerAccount; got != want {
		t.Errorf("%d live sign-ins, want %d", got, want)
	}
	last, err := s.Issue("the next")
	if err != nil {
		t.Fatal(err)
	}
	if name, ok := s.CheckSessionKey(last.SessionKey[:]); !ok || name != "the next" {
		t.Errorf("the next account's session key is of %q, %v", name, ok)
	}
}
