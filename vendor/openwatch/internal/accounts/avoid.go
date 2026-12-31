// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"errors"
	"slices"
	"time"
)

// Avoid as Teammate: a player names up to MaxAvoids others it met in a match within AvoidTime (Met), and the matchmaker
// puts none of them on that player's team for AvoidTime. The avoided player keeps who avoided them (AvoidedBy) for the same time, so that the server can count
// them for the client's "avoided by many players" letter.

const (
	// MaxAvoids is the most players one player avoids at a time: the client's own number in its "list full" text (20803 114).
	MaxAvoids = 3
	// AvoidTime is how long an avoid holds: the client's "for 7 days" (20822).
	AvoidTime = 7 * 24 * time.Hour
	// AvoidLetterCount is how many players who avoided one player within AvoidTime give that player the avoid letter.
	AvoidLetterCount = 5
	// MaxMet is the most players a profile keeps as met (NoteMet); the oldest go first.
	MaxMet = 64
)

// ErrAvoidsFull is AddAvoid's answer when the player already avoids MaxAvoids players.
var ErrAvoidsFull = errors.New("accounts: the avoid list is full")

// An Avoid is one player's name and when the avoid ends (in Met and AvoidedBy: when the player stops counting).
type Avoid struct {
	Name  string `json:"name"`  // the login name
	Until int64  `json:"until"` // Unix time the avoid ends
}

// activeAvoids is the avoids that have not ended at now.
func activeAvoids(list []Avoid, now time.Time) []Avoid {
	return slices.DeleteFunc(slices.Clone(list), func(a Avoid) bool { return a.Until <= now.Unix() })
}

// ActiveAvoids are the players the player avoids at now, oldest first.
func (p *Profile) ActiveAvoids(now time.Time) []Avoid { return activeAvoids(p.Avoids, now) }

// Avoiding reports whether the player avoids the account at now.
func (p *Profile) Avoiding(accountLo uint64, now time.Time) bool {
	return slices.ContainsFunc(p.Avoids, func(a Avoid) bool { return a.Until > now.Unix() && ID(a.Name) == accountLo })
}

// AddAvoid avoids the named player from now for AvoidTime and reports whether the avoid is new. An avoid that holds
// already keeps its end. It refuses a new avoid when MaxAvoids hold (ErrAvoidsFull).
func (p *Profile) AddAvoid(name string, now time.Time) (bool, error) {
	p.Avoids = p.ActiveAvoids(now)
	if slices.ContainsFunc(p.Avoids, func(a Avoid) bool { return SameName(a.Name, name) }) {
		return false, nil
	}
	if len(p.Avoids) >= MaxAvoids {
		return false, ErrAvoidsFull
	}
	p.Avoids = append(p.Avoids, Avoid{Name: name, Until: now.Add(AvoidTime).Unix()})
	return true, nil
}

// DropEndedAvoids forgets the avoids that ended at now and reports whether there were any.
func (p *Profile) DropEndedAvoids(now time.Time) bool {
	n := len(p.Avoids)
	p.Avoids = p.ActiveAvoids(now)
	return len(p.Avoids) < n
}

// RemoveAvoid ends the avoid of the named player and reports whether there was one.
func (p *Profile) RemoveAvoid(name string) bool {
	n := len(p.Avoids)
	p.Avoids = slices.DeleteFunc(p.Avoids, func(a Avoid) bool { return SameName(a.Name, name) })
	return len(p.Avoids) < n
}

// Avoiders are the players who avoided this one within AvoidTime before now, each with when that stops
// counting.
func (p *Profile) Avoiders(now time.Time) []Avoid { return activeAvoids(p.AvoidedBy, now) }

// NoteAvoidedBy keeps that the named player avoided this one at now, for AvoidTime, and reports whether that gives this
// one the avoid letter: the avoider is new within AvoidTime, AvoidLetterCount different players avoided this one within
// it, and no avoid letter was given within it. An avoider counts once, however often it avoids again; an avoid taken back
// still counts.
func (p *Profile) NoteAvoidedBy(name string, now time.Time) (letter bool) {
	p.AvoidedBy = activeAvoids(p.AvoidedBy, now)
	until := now.Add(AvoidTime).Unix()
	if i := slices.IndexFunc(p.AvoidedBy, func(a Avoid) bool { return SameName(a.Name, name) }); i >= 0 {
		p.AvoidedBy[i].Until = until
		return false
	}
	p.AvoidedBy = append(p.AvoidedBy, Avoid{Name: name, Until: until})
	if len(p.AvoidedBy) < AvoidLetterCount || now.Unix() < p.AvoidLetterAt+int64(AvoidTime/time.Second) {
		return false
	}
	p.AvoidLetterAt = now.Unix()
	return true
}

// metRefresh is how stale a player met may be before a new meeting writes its time again: a join to a match notes each
// pair, and without it every join would write every profile of the match.
const metRefresh = time.Hour

// NoteMet keeps that the player met the named player in a match at now, for AvoidTime, and reports whether the profile
// changed: a player met again within metRefresh keeps its time.
func (p *Profile) NoteMet(name string, now time.Time) bool {
	until := now.Add(AvoidTime).Unix()
	i := slices.IndexFunc(p.Met, func(a Avoid) bool { return SameName(a.Name, name) })
	if i >= 0 && p.Met[i].Until > until-int64(metRefresh/time.Second) {
		return false
	}
	p.Met = slices.DeleteFunc(activeAvoids(p.Met, now), func(a Avoid) bool { return SameName(a.Name, name) })
	p.Met = append(p.Met, Avoid{Name: name, Until: until})
	if over := len(p.Met) - MaxMet; over > 0 {
		p.Met = slices.Delete(p.Met, 0, over)
	}
	return true
}

// dropAvoidsOf takes the name out of the avoids, the avoiders and the players met, and reports whether it was in any.
func (p *Profile) dropAvoidsOf(name string) bool {
	n := len(p.Avoids) + len(p.AvoidedBy) + len(p.Met)
	other := func(a Avoid) bool { return SameName(a.Name, name) }
	p.Avoids, p.AvoidedBy, p.Met = slices.DeleteFunc(p.Avoids, other), slices.DeleteFunc(p.AvoidedBy, other), slices.DeleteFunc(p.Met, other)
	return len(p.Avoids)+len(p.AvoidedBy)+len(p.Met) < n
}

// HasMet reports whether the player met the named player in a match within AvoidTime before now: only such a player can
// be avoided, as the client offers the avoid on its recent players.
func (p *Profile) HasMet(name string, now time.Time) bool {
	return slices.ContainsFunc(p.Met, func(a Avoid) bool { return a.Until > now.Unix() && SameName(a.Name, name) })
}
