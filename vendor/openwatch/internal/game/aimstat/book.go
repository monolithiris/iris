// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package aimstat

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"openwatch/internal/fileutil"
)

// Book sums each player's aim statistics over their matches. One match says little (its review flags miss a cheat that is on for half
// of it, and catch a lucky player); the sums separate the two. It judges nobody: a suspect is a player to watch, not a ban.
//
// The limits below are measured on one server's 10,705 matches (December 2026, 2,194 accounts). Of the 11 accounts banned there for
// cheating that had fired a shot, 9 had two signs or more, and so had 9 of the others. The mouse check was then run on recordings of
// those 18: the 9 banned had 19 to 56 % of their turns in whole steps, two of the others 94 % or more (with the turns through a scope, which are not counted since). That leaves 16 strong suspects,
// the 9 banned among them. The limits were chosen on the same players, so how they do on new ones is not known.
type Book struct {
	mu      sync.Mutex
	path    string
	players map[string]*Totals
}

const (
	// prior is how many ordinary flicks, reactions or presses every sum starts with, so that a few lucky ones are no sign.
	prior = 40
	// The ordinary player's shares, and the shares that are a sign: past that of about 99 % of the accounts for snaps and first-frame
	// presses, 96 % for reactions.
	usualSnap, signSnap   = 0.004, 0.04
	usualFast, signFast   = 0.089, 0.145
	usualFirst, signFirst = 0.24, 0.42
	// signOffWay and minOffWay: clicks off the crosshair's way (Collector.Click), as in Thresholds.
	signOffWay, minOffWay = 0.01, 5
	// looseMouse is the share of turns in whole mouse steps under which two signs are enough, over minTurns turns.
	looseMouse, minTurns = 0.65, 2000
	// halveAt is the presses at which a player's sums are halved: a cheat bought today must not hide behind months of honest play.
	halveAt = 2000
	// keepFor is how long a player who stays away is kept.
	keepFor = 60 * 24 * time.Hour
)

// Totals are one player's sums.
type Totals struct {
	Matches      int       `json:"matches"`
	Range        int       `json:"range,omitempty"` // of the matches, those in the Practice Range
	Flicks       int       `json:"flicks"`
	Snaps        int       `json:"snaps"`
	Reactions    int       `json:"reactions"`
	Fast         int       `json:"fast"`
	Presses      int       `json:"presses"`
	PressesOn    int       `json:"presses_on"`
	PressesFirst int       `json:"presses_first"`
	Clicks       int       `json:"clicks"`
	OffWay       int       `json:"off_way"`
	Turns        int       `json:"turns"`
	Stepped      int       `json:"stepped"` // the turns in whole mouse steps
	LastMatch    string    `json:"last_match"`
	Seen         time.Time `json:"seen"`
	Told         bool      `json:"told,omitempty"` // named to the admins once
}

func (t *Totals) add(s *Summary) {
	t.Matches++
	if s.Range {
		t.Range++
	}
	t.Flicks += s.Flicks
	t.Snaps += s.Snaps
	t.Reactions += s.Reactions
	t.Fast += s.FastReaction
	t.Presses += s.Presses
	t.PressesOn += s.PressesOn
	t.PressesFirst += s.PressesFirst
	t.Clicks += s.Clicks
	t.OffWay += s.OffWay
	t.Turns += s.Turns
	t.Stepped += int(s.MouseShare*float64(s.Turns) + 0.5)
	if t.Presses >= halveAt {
		for _, n := range []*int{&t.Flicks, &t.Snaps, &t.Reactions, &t.Fast, &t.Presses, &t.PressesOn, &t.PressesFirst, &t.Clicks, &t.OffWay, &t.Turns, &t.Stepped} {
			*n /= 2
		}
	}
}

// Suspect is a player whose sums show two signs or more.
type Suspect struct {
	Name string `json:"name"`
	// Strong: three signs, or two from a view that a mouse does not turn. The admins are told of these.
	Strong bool     `json:"strong"`
	Signs  []string `json:"signs"`
	// Mouse is the percentage of turns in whole mouse steps, -1 with too few to say.
	Mouse     int       `json:"mouse"`
	Matches   int       `json:"matches"`
	Range     int       `json:"range"` // of the matches, those in the Practice Range, where most targets are bots
	Presses   int       `json:"presses"`
	LastMatch string    `json:"last_match"`
	Seen      time.Time `json:"seen"`
}

// String is the suspect in a line for an admin.
func (s Suspect) String() string {
	mouse := ""
	if s.Mouse >= 0 {
		mouse = fmt.Sprintf("; %d%% of turns fit a mouse", s.Mouse)
	}
	where := ""
	switch {
	case s.Range == 0:
	case s.Range == s.Matches:
		where = ", all in the Practice Range"
	default:
		where = fmt.Sprintf(", %d in the Practice Range", s.Range)
	}
	return fmt.Sprintf("%s aims like a cheat (matches: %d%s): %s%s", s.Name, s.Matches, where, strings.Join(s.Signs, "; "), mouse)
}

func (t *Totals) judge(name string) (Suspect, bool) {
	s := Suspect{Name: name, Mouse: -1, Matches: t.Matches, Range: t.Range, Presses: t.Presses, LastMatch: t.LastMatch, Seen: t.Seen}
	sign := func(part, of int, usual, limit float64, text string) {
		if (float64(part)+usual*prior)/float64(of+prior) >= limit {
			s.Signs = append(s.Signs, fmt.Sprintf(text, 100*part/of))
		}
	}
	sign(t.Snaps, t.Flicks, usualSnap, signSnap, "%d%% of flicks stop dead on an enemy")
	sign(t.Fast, t.Reactions, usualFast, signFast, "%d%% of reactions under 0.1 s")
	sign(t.PressesFirst, t.PressesOn, usualFirst, signFirst, "%d%% of hits fired the moment the aim touched")
	if t.OffWay >= minOffWay && float64(t.OffWay) >= signOffWay*float64(t.Clicks) {
		s.Signs = append(s.Signs, fmt.Sprintf("%d shots away from the crosshair", t.OffWay))
	}
	loose := false
	if t.Turns >= minTurns {
		s.Mouse = 100 * t.Stepped / t.Turns
		loose = float64(t.Stepped) < looseMouse*float64(t.Turns)
	}
	s.Strong = len(s.Signs) >= 3 || len(s.Signs) == 2 && loose
	return s, len(s.Signs) >= 2
}

// OpenBook reads the book kept at path; a file that is not there is an empty book. With an error the book is empty and still usable.
func OpenBook(path string, now time.Time) (*Book, error) {
	b := &Book{path: path, players: map[string]*Totals{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	read := map[string]*Totals{}
	if err := json.Unmarshal(raw, &read); err != nil {
		return b, fmt.Errorf("%s: %w", path, err)
	}
	for name, t := range read {
		if t != nil && now.Sub(t.Seen) < keepFor {
			b.players[name] = t
		}
	}
	return b, nil
}

// Add takes a match's summaries, keeps the sums and returns the players who became strong suspects with it, each once.
func (b *Book) Add(match string, all []Summary, now time.Time) ([]Suspect, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var found []Suspect
	for i := range all {
		name, _, _ := strings.Cut(all[i].Player, "#") // the BattleTag's number
		if name == "" {
			continue
		}
		t := b.players[name]
		if t == nil {
			t = &Totals{}
			b.players[name] = t
		}
		t.add(&all[i])
		t.LastMatch, t.Seen = match, now
		if s, _ := t.judge(name); s.Strong && !t.Told {
			t.Told = true
			found = append(found, s)
		}
	}
	for name, t := range b.players {
		if now.Sub(t.Seen) >= keepFor {
			delete(b.players, name)
		}
	}
	return found, b.write()
}

// Forget drops a player's sums: the account is deleted, and its name is free for another player.
func (b *Book) Forget(name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.players[name] == nil {
		return nil
	}
	delete(b.players, name)
	return b.write()
}

// write saves the book. The caller holds the lock.
func (b *Book) write() error {
	raw, err := json.Marshal(b.players)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(b.path, raw, 0o600)
}

// Suspects are the players with two signs or more, the strong ones first, then by the number of signs and the last seen.
func (b *Book) Suspects() []Suspect {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []Suspect{}
	for name, t := range b.players {
		if s, ok := t.judge(name); ok {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, c := out[i], out[j]
		if a.Strong != c.Strong {
			return a.Strong
		}
		if len(a.Signs) != len(c.Signs) {
			return len(a.Signs) > len(c.Signs)
		}
		if !a.Seen.Equal(c.Seen) {
			return a.Seen.After(c.Seen)
		}
		return a.Name < c.Name
	})
	return out
}
