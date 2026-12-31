// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package onfire

import "math"

// Config is how a player's fire score behaves, set in rules.json: numbers the data does not hold (KNOWN-GAPS,
// gap-on-fire).
type Config struct {
	// Threshold is the score at or above which a player burns.
	Threshold float32 `json:"threshold"`
	// Decay is how much the score falls per second.
	Decay float32 `json:"decay"`
	// MinBurn is the seconds a player who catches fire burns at least: until they pass, the score does not fall below
	// the threshold.
	MinBurn float32 `json:"min_burn"`
}

// Tracker is one player's fire: the score the meter shows and whether they burn. It knows no game events; whatever happens
// in the match reaches it through Add (see Rules.Award).
type Tracker struct {
	cfg      Config
	hero     uint64
	score    float32
	onFire   bool
	burnLeft float32 // seconds of the minimum burn still to come
	toasts   []pendingToast
}

// NewTracker starts a player with no fire.
func NewTracker(cfg Config) *Tracker { return &Tracker{cfg: cfg} }

// SetHero is the hero the player plays, whose own weights the table gives (Table.Weight).
func (t *Tracker) SetHero(hero uint64) { t.hero = hero }

// Hero is the hero the player plays.
func (t *Tracker) Hero() uint64 { return t.hero }

// Score is the fire score. It has no top: the meter shows at most Full times the threshold.
func (t *Tracker) Score() float32 { return t.score }

// Threshold is the score at or above which the player burns.
func (t *Tracker) Threshold() float32 { return t.cfg.Threshold }

// OnFire reports whether the player burns.
func (t *Tracker) OnFire() bool { return t.onFire }

// Add puts points on the score and returns them. A player who reaches the threshold catches fire and burns at least
// MinBurn seconds.
func (t *Tracker) Add(points float32) float32 {
	if !(points > 0) || math.IsInf(float64(points), 1) {
		return 0
	}
	t.score += points
	if !t.onFire && t.score >= t.cfg.Threshold {
		t.onFire, t.burnLeft = true, t.cfg.MinBurn
	}
	return points
}

// Update lets dt seconds pass: the score falls, though not below the threshold during the minimum burn, and a player
// below the threshold is put out. A dt that is not positive does nothing.
func (t *Tracker) Update(dt float64) {
	if !(dt > 0) {
		return
	}
	d := float32(dt)
	if t.burnLeft > 0 {
		in := min(d, t.burnLeft)
		t.burnLeft -= in
		t.score = max(t.score-t.cfg.Decay*in, t.cfg.Threshold)
		d -= in
	}
	t.score = max(t.score-t.cfg.Decay*d, 0)
	t.onFire = t.score >= t.cfg.Threshold
}

// Reset takes all the fire away (a death, a new match).
func (t *Tracker) Reset() {
	t.score, t.onFire, t.burnLeft = 0, false, 0
	t.toasts = t.toasts[:0]
}
