// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"testing"
	"time"
)

// The leaves of a season climb the ladder: each a longer suspension from now, and the one past its end a ban for the
// season; a new season starts the count again, and its ban ends with the season before.
func TestCompetitiveLeavesClimbTheLadderOfTheSeason(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	p := &Profile{}
	for i, want := range []time.Duration{15 * time.Minute, time.Hour, 8 * time.Hour, 20 * time.Hour} {
		if got := p.CompetitiveLeave(DefaultLeaveRules, 32, now); got != want || p.CompSuspended != now.Add(want).Unix() {
			t.Fatalf("leave %d: suspended %v until %d, want %v", i+1, got, p.CompSuspended, want)
		}
		if !p.CompetitiveBlocked(32, now) || p.CompetitiveBlocked(32, now.Add(want)) {
			t.Fatalf("leave %d: not blocked while suspended, or blocked after it", i+1)
		}
	}
	if got := p.CompetitiveLeave(DefaultLeaveRules, 32, now); got != 0 || p.CompBanSeason != 32 {
		t.Fatalf("leave 5: suspended %v, ban season %d, want the season's ban", got, p.CompBanSeason)
	}
	if !p.CompetitiveBlocked(32, now.Add(365*24*time.Hour)) {
		t.Fatal("the season's ban ends before the season")
	}
	if p.CompetitiveBlocked(33, now.Add(21*time.Hour)) {
		t.Fatal("the ban of season 32 holds in season 33")
	}
	if got := p.CompetitiveLeave(DefaultLeaveRules, 33, now); got != 15*time.Minute || p.CompLeaves != 1 {
		t.Fatalf("the first leave of season 33: %v, leave %d, want the first step", got, p.CompLeaves)
	}
}

// Every Forgiven matches played to their result take one leave back, and a leave starts the count again; with no leave
// there is nothing to forgive.
func TestCompletedCompetitiveMatchesForgiveALeave(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	rules := DefaultLeaveRules
	p := &Profile{}
	if p.CompetitiveCompleted(rules, 32) || p.CompCompleted != 0 {
		t.Fatal("a match counted towards forgiving with no leave")
	}
	p.CompetitiveLeave(rules, 32, now)
	p.CompetitiveLeave(rules, 32, now)
	for i := 1; i < rules.Forgiven; i++ {
		p.CompetitiveCompleted(rules, 32)
	}
	p.CompetitiveLeave(rules, 32, now) // the count of 9 starts again
	if p.CompLeaves != 3 || p.CompCompleted != 0 {
		t.Fatalf("leaves %d, completed %d after a third leave", p.CompLeaves, p.CompCompleted)
	}
	for i := 1; i <= rules.Forgiven; i++ {
		if forgiven := p.CompetitiveCompleted(rules, 32); forgiven != (i == rules.Forgiven) {
			t.Fatalf("match %d: forgiven %v", i, forgiven)
		}
	}
	if p.CompLeaves != 2 || p.CompetitiveLeave(rules, 32, now) != 8*time.Hour {
		t.Fatalf("after a forgiven leave the next is leave %d, want the third step", p.CompLeaves)
	}
}

// A letter gets an id that a letter given later never repeats, even after the first was read; a second unread letter of
// a type and one past MaxLetters are refused; the client's OK removes only the letter of its id and type.
func TestLettersWaitUntilRead(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	p := &Profile{}
	first, err := p.AddLetter(2, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AddLetter(2, now); err == nil {
		t.Fatal("a second unread letter of a type was given")
	}
	if p.ReadLetter(first, 4) || !p.ReadLetter(first, 2) || len(p.Letters) != 0 {
		t.Fatalf("read: letters %v, want the letter of its id and type removed", p.Letters)
	}
	second, err := p.AddLetter(2, now.Add(time.Second))
	if err != nil || second <= first {
		t.Fatalf("the letter after a read one: id %d (%v), want above %d", second, err, first)
	}
	for typ := uint64(100); len(p.Letters) < MaxLetters; typ++ {
		if _, err := p.AddLetter(typ, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.AddLetter(3, now); err == nil {
		t.Fatalf("letter %d given", MaxLetters+1)
	}
}
