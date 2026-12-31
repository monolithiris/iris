// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package aimstat

import (
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// turned is what the collector says of n small turns: each is counts of a mouse at the step (units), or, for the share written, a
// turn of any width. The client's view is a float that the frame rounds.
func turned(n int, step, written float64) Summary {
	rng := rand.New(rand.NewSource(1))
	c := New(Config{})
	view := 0.0
	for i := range n {
		if rng.Float64() < written {
			view += (rng.Float64() - 0.5) * 60
		} else {
			view += float64(rng.Intn(25)-12) * step
		}
		c.Add(&Frame{Number: uint32(i + 1), Yaw: int(math.Round(view)) & 0xFFFF})
	}
	return c.Summary("x", "")
}

// Catches: a real mouse read as a written view at a usual sensitivity, a written view read as a mouse, or the wrong step found.
func TestAMouseTurnsInWholeSteps(t *testing.T) {
	for _, step := range []float64{2.88, 3.3, 4.81, 6.46, 9.02} {
		s := turned(6000, step, 0)
		if s.MouseShare < 0.9 || math.Abs(s.MouseStep-step) > 0.03 {
			t.Errorf("a mouse of step %v reads as step %v with %v of its turns", step, s.MouseStep, s.MouseShare)
		}
		if s := turned(6000, step, 0.5); s.MouseShare < 0.35 || s.MouseShare > looseMouse {
			t.Errorf("step %v with half the turns written: %v in whole steps", step, s.MouseShare)
		}
		if s := turned(6000, step, 1); s.MouseShare > 0.3 {
			t.Errorf("a written view reads as a mouse: %v", s.MouseShare)
		}
	}
	if s := turned(0, 3, 0); s.Turns != 0 || s.MouseShare != 0 {
		t.Errorf("no turns: %+v", s)
	}
}

// Catches: the smaller step of a scope read as a view no mouse turns (Ana, Ashe, Widowmaker).
func TestAScopesTurnsAreNotCounted(t *testing.T) {
	const step, zoom = 4.81, 0.3
	rng := rand.New(rand.NewSource(1))
	c := New(Config{})
	view, scoped := 0.0, false
	for i := range 12000 {
		if i%40 == 0 {
			scoped = !scoped
		}
		by := step
		if scoped {
			by *= zoom
		}
		view += float64(rng.Intn(25)-12) * by
		c.Add(&Frame{Number: uint32(i + 1), Yaw: int(math.Round(view)) & 0xFFFF, Scoped: scoped})
	}
	if s := c.Summary("x", ""); s.MouseShare < 0.9 || s.Turns < 4000 || s.Turns > 6000 {
		t.Errorf("%v of %d turns in whole steps, want nearly all of the unscoped half", s.MouseShare, s.Turns)
	}
}

// Catches: frames that the client never ran, or a respawn, counted as a turn of the mouse.
func TestAGapIsNoTurn(t *testing.T) {
	c := New(Config{})
	c.Add(&Frame{Number: 1, Yaw: 0})
	c.Add(&Frame{Number: 3, Yaw: 20})
	c.Break()
	c.Add(&Frame{Number: 4, Yaw: 40})
	if s := c.Summary("x", ""); s.Turns != 0 {
		t.Errorf("%d turns counted", s.Turns)
	}
}

func honest(name string) Summary {
	return Summary{Player: name, Flicks: 60, Reactions: 60, FastReaction: 5, Presses: 200, PressesOn: 60, PressesFirst: 15, Turns: 3000, MouseShare: 0.94}
}

func cheat(name string) Summary {
	return Summary{Player: name, Flicks: 60, Snaps: 24, Reactions: 20, FastReaction: 2, Presses: 200, PressesOn: 60, PressesFirst: 50, Turns: 3000, MouseShare: 0.4}
}

func book(t *testing.T) *Book {
	b, err := OpenBook(filepath.Join(t.TempDir(), "aim.json"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func add(t *testing.T, b *Book, all ...Summary) []Suspect {
	t.Helper()
	found, err := b.Add("m", all, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// Catches: a cheat not named, named after every match, or an honest player named with it; the tag's number making two players of one.
func TestTheBookNamesACheatOnce(t *testing.T) {
	b := book(t)
	if found := add(t, b, honest("Alpha#1"), cheat("Bravo#2")); len(found) != 1 || found[0].Name != "Bravo" || len(found[0].Signs) != 2 || found[0].Mouse != 40 {
		t.Fatalf("found %+v", found)
	}
	if found := add(t, b, honest("Alpha"), cheat("Bravo")); len(found) != 0 {
		t.Errorf("named again: %+v", found)
	}
	if all := b.Suspects(); len(all) != 1 || all[0].Matches != 2 || !all[0].Strong {
		t.Errorf("the list: %+v", all)
	}
}

// Catches: an admin who takes numbers from the Practice Range for those of real matches.
func TestASuspectSaysHowMuchIsFromThePracticeRange(t *testing.T) {
	b, s := book(t), cheat("Alpha")
	add(t, b, s)
	if text := b.Suspects()[0].String(); !strings.Contains(text, "(matches: 1)") {
		t.Errorf("no match in the range: %q", text)
	}
	s.Range = true
	add(t, b, s)
	if all := b.Suspects(); all[0].Range != 1 || !strings.Contains(all[0].String(), "(matches: 2, 1 in the Practice Range)") {
		t.Errorf("one of two in the range: %+v, %q", all[0], all[0])
	}
	s.Player = "Bravo"
	if found := add(t, b, s); len(found) != 1 || !strings.Contains(found[0].String(), "(matches: 1, all in the Practice Range)") {
		t.Errorf("all in the range: %+v", found)
	}
}

// Catches: two signs of a player whose mouse is a mouse told to the admins, or hidden from the list; three signs not told.
func TestARealMouseNeedsAThirdSign(t *testing.T) {
	b, s := book(t), cheat("Alpha")
	s.MouseShare = 0.97
	if found := add(t, b, s); len(found) != 0 {
		t.Errorf("two signs from a real mouse were told: %+v", found)
	}
	if all := b.Suspects(); len(all) != 1 || all[0].Strong {
		t.Errorf("the list: %+v", all)
	}
	s.FastReaction = 15
	if found := add(t, b, s); len(found) != 1 || len(found[0].Signs) != 3 {
		t.Errorf("three signs: %+v", found)
	}
}

// Catches: a few lucky shots called a sign, no shots at all dividing by zero, shots off the crosshair not a sign.
func TestAFewShotsAreNoSign(t *testing.T) {
	b := book(t)
	lucky := Summary{Player: "Alpha", Flicks: 2, Snaps: 1, Reactions: 3, FastReaction: 1, Presses: 6, PressesOn: 5, PressesFirst: 4, Turns: 2500, MouseShare: 0.2}
	if found := add(t, b, lucky, Summary{Player: "Bravo"}); len(found) != 0 || len(b.Suspects()) != 0 {
		t.Errorf("found %+v, listed %+v", found, b.Suspects())
	}
	silent := honest("Echo")
	silent.PressesFirst, silent.Clicks, silent.OffWay, silent.MouseShare = 50, 200, 40, 0.2
	if found := add(t, b, silent); len(found) != 1 {
		t.Errorf("shots off the crosshair: %+v", found)
	}
}

// Catches: a cheat hidden for good behind an honest past.
func TestAnHonestPastFades(t *testing.T) {
	b := book(t)
	for range 100 {
		if found := add(t, b, honest("Alpha")); len(found) != 0 {
			t.Fatalf("an honest player was named: %+v", found)
		}
	}
	for n := 1; ; n++ {
		if found := add(t, b, cheat("Alpha")); len(found) == 1 {
			break
		}
		if n == 8 {
			t.Fatal("not named after 8 matches with a cheat")
		}
	}
}

// Catches: a restart that forgets the sums or names a player again, one that keeps a player for ever, a damaged file overwritten unseen.
func TestTheBookOutlivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aim.json")
	now := time.Now()
	b, _ := OpenBook(path, now)
	if _, err := b.Add("first", []Summary{cheat("Bravo")}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Add("old", []Summary{honest("Alpha")}, now.Add(-keepFor)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Add("new", []Summary{honest("Echo")}, now); err != nil || b.players["Alpha"] != nil {
		t.Errorf("a player away for %v stays in the open book (%v)", keepFor, err)
	}
	if err := b.Forget("Echo"); err != nil {
		t.Fatal(err)
	}
	b, err := OpenBook(path, now)
	if err != nil || len(b.players) != 1 {
		t.Fatalf("%d players, %v", len(b.players), err)
	}
	if found, _ := b.Add("second", []Summary{cheat("Bravo")}, now); len(found) != 0 {
		t.Errorf("named again after a restart: %+v", found)
	}
	if all := b.Suspects(); len(all) != 1 || all[0].Matches != 2 || all[0].LastMatch != "second" {
		t.Errorf("the list: %+v", all)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBook(path, now); err == nil {
		t.Error("a damaged file opened without an error")
	}
}
