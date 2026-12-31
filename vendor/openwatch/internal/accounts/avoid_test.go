// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// A player avoids up to three others; a fourth is refused until one avoid is taken back or ends, and an avoid ends by
// itself after seven days.
func TestAnAvoidListHoldsThreePlayersForSevenDays(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	p := &Profile{}
	for _, name := range []string{"Alpha", "Bravo", "Charlie"} {
		if added, err := p.AddAvoid(name, now); !added || err != nil {
			t.Fatalf("avoid %s: added %v, %v", name, added, err)
		}
	}
	if added, err := p.AddAvoid("delta", now); added || !errors.Is(err, ErrAvoidsFull) {
		t.Fatalf("a fourth avoid: added %v, %v, want ErrAvoidsFull", added, err)
	}
	if added, err := p.AddAvoid("ALPHA", now.Add(time.Hour)); added || err != nil || p.Avoids[0].Until != now.Add(AvoidTime).Unix() {
		t.Fatalf("an avoid again: added %v, %v, until %d, want the first end kept", added, err, p.Avoids[0].Until)
	}
	if !p.Avoiding(ID("Bravo"), now) || p.Avoiding(ID("Delta"), now) {
		t.Fatal("Avoiding does not follow the list")
	}
	if !p.RemoveAvoid("bravo") || p.RemoveAvoid("bravo") || p.Avoiding(ID("Bravo"), now) {
		t.Fatal("RemoveAvoid did not end the avoid once")
	}
	if added, err := p.AddAvoid("Delta", now); !added || err != nil {
		t.Fatalf("an avoid after one was taken back: added %v, %v", added, err)
	}
	end := now.Add(AvoidTime)
	if !p.Avoiding(ID("Alpha"), end.Add(-time.Second)) || p.Avoiding(ID("Alpha"), end) {
		t.Fatal("the avoid does not end after seven days")
	}
	if got := p.ActiveAvoids(end); len(got) != 0 {
		t.Fatalf("active avoids after seven days: %v", got)
	}
	if added, err := p.AddAvoid("Echo", end); !added || err != nil || len(p.Avoids) != 1 {
		t.Fatalf("an avoid after the others ended: added %v, %v, list %v", added, err, p.Avoids)
	}
}

// NoteAvoidedBy counts each avoider once within seven days, also one that took its avoid back, and forgets an avoider
// seven days after its last avoid.
func TestAvoidersAreCountedOnceWithinSevenDays(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	p := &Profile{}
	for i, name := range []string{"A", "B", "a", "C", "B"} {
		p.NoteAvoidedBy(name, now.Add(time.Duration(i)*time.Hour))
	}
	if got := len(p.AvoidedBy); got != 3 {
		t.Fatalf("avoiders: %v, want A, B and C once each", p.AvoidedBy)
	}
	p.NoteAvoidedBy("D", now.Add(AvoidTime+150*time.Minute))
	if got := len(p.AvoidedBy); got != 3 {
		t.Fatalf("avoiders after A's seven days: %v, want B, C and D", p.AvoidedBy)
	}
}

// The avoids and the avoiders are kept in the profile file, so that they hold over a restart.
func TestAvoidsAreSavedWithTheProfile(t *testing.T) {
	now := time.Now()
	path := filepath.Join(t.TempDir(), "p.json")
	p := Default()
	if _, err := p.AddAvoid("Alpha", now); err != nil {
		t.Fatal(err)
	}
	p.NoteAvoidedBy("Bravo", now)
	if err := p.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadOrCreate(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Avoiding(ID("Alpha"), now) || len(loaded.AvoidedBy) != 1 || loaded.AvoidedBy[0].Name != "Bravo" {
		t.Fatalf("loaded: avoids %v, avoided by %v", loaded.Avoids, loaded.AvoidedBy)
	}
}

// A player met in a match counts as met for seven days, and a profile keeps at most MaxMet of them, the newest.
func TestPlayersMetInAMatchAreKeptForSevenDays(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	p := &Profile{}
	p.NoteMet("Alpha", now)
	if !p.HasMet("alpha", now.Add(AvoidTime-time.Second)) || p.HasMet("Alpha", now.Add(AvoidTime)) || p.HasMet("Bravo", now) {
		t.Fatal("HasMet does not follow the seven days")
	}
	for i := range MaxMet + 5 {
		p.NoteMet(fmt.Sprintf("P%d", i), now)
	}
	if len(p.Met) != MaxMet || p.HasMet("P0", now) || !p.HasMet(fmt.Sprintf("P%d", MaxMet+4), now) {
		t.Fatalf("%d met kept, want the newest %d", len(p.Met), MaxMet)
	}
}

// Catches: the avoid letter given again by one avoider who takes its avoid back and avoids again, or by new avoiders after
// old ones ended. The fifth different avoider gives it; nothing more within seven days of it; the next fifth after that
// does.
func TestTheAvoidLetterComesAtMostOnceInSevenDays(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	p := &Profile{}
	for i, name := range []string{"A", "B", "C", "D"} {
		if p.NoteAvoidedBy(name, now.Add(time.Duration(i)*time.Minute)) {
			t.Fatalf("a letter at avoider %d", i+1)
		}
	}
	if !p.NoteAvoidedBy("E", now.Add(time.Hour)) {
		t.Fatal("no letter at the fifth avoider")
	}
	if p.NoteAvoidedBy("E", now.Add(2*time.Hour)) || p.NoteAvoidedBy("F", now.Add(2*time.Hour)) {
		t.Fatal("a second letter from the same avoider again or a sixth")
	}
	later := now.Add(AvoidTime + 30*time.Minute) // A to D ended; E and F count
	for _, name := range []string{"G", "H", "I"} {
		if p.NoteAvoidedBy(name, later) {
			t.Fatalf("a letter at %s, within seven days of the first", name)
		}
	}
	if !p.NoteAvoidedBy("J", now.Add(AvoidTime+time.Hour)) {
		t.Fatal("no letter seven days after the first, with five avoiders")
	}
}
