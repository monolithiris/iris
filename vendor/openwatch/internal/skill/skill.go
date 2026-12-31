// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package skill is the hidden matchmaking rating (MMR) per queue and the visible skill rating (SR) of competitive.
//
// Retail never published its formulas. This package follows what retail said:
//
// - The hidden rating is per role queue and separate from Quick Play; SR chases it (Kaplan 2017-08-23, Mercer
// 2017-03-03).
// - SR changes by the predicted chance to win (Mercer 2016-10-19; client S1 texts 07C/4775, 4776).
// - Placements start from the hidden rating and move more than a normal match (Mercer 2017-03-03).
// - A season resets SR, never the hidden rating (Kaawumba S18, S24).
// - A draw changes no SR.
//
// The model is Elo with an uncertainty (sigma) per rating: an unsure rating moves faster and has a wider window.
package skill

import "math"

const (
	// Start is the hidden rating of a new player: mid Gold, as on retail (about 2350, Kaawumba S10).
	Start = 2350.0
	// NewSigma is a new player's uncertainty, SettledSigma its floor, SeasonSigma its minimum at a season start.
	NewSigma     = 400.0
	SettledSigma = 80.0
	SeasonSigma  = 160.0
	// Shrink is the share of sigma a match keeps: 400 x 0.97^10 = 295 after 10 matches.
	Shrink = 0.97
	// Spread is the rating gap at which the stronger team wins 10 of 11 (Elo 400).
	Spread = 400.0
	// SettledStep moves a settled rating 19 points on an even match (Kaawumba S11).
	SettledStep = 38.0
	// MaxStep caps the step of an unsure rating: at most 95 points on an even match.
	MaxStep = 190.0
	// SRStep gives 24 SR on an even match (Kaawumba S24).
	SRStep = 24.0
	// PullPer and MaxPull move SR towards the hidden rating (Kaawumba S24: 50 under it, a win gives 29, a loss costs 23).
	PullPer = 16.0
	MaxPull = 6.0
	// MinSR and MaxSR bound SR (1 to 5000 since Season 2).
	MinSR = 1
	MaxSR = 5000
	// PlacementCap is the highest SR placements give (3900 from Season 23).
	PlacementCap = 3900
)

// Rating is one hidden rating: its value, how unsure the server is of it, and how many matches made it.
type Rating struct {
	Mu    float64 `json:"mu"`
	Sigma float64 `json:"sigma"`
	Games int     `json:"games"`
}

// New is the rating of a player with no matches in a queue.
func New() Rating { return Rating{Mu: Start, Sigma: NewSigma} }

// From seeds a rating from another queue's: the same value, almost as unsure as a new player's.
func From(r Rating) Rating { return Rating{Mu: r.Mu, Sigma: max(r.Sigma, NewSigma*0.8)} }

// Valid reports whether the rating was ever set (a zero Rating is none).
func (r Rating) Valid() bool { return r.Sigma > 0 }

// NewSeason raises the uncertainty so the season's placements move the rating again.
func (r Rating) NewSeason() Rating {
	r.Sigma = max(r.Sigma, SeasonSigma)
	return r
}

// Expected is the chance that a team of average rating mine beats a team of average rating theirs.
func Expected(mine, theirs float64) float64 {
	return 1 / (1 + math.Pow(10, (theirs-mine)/Spread))
}

// Score is a result as Elo counts it: 1 a win, 0 a loss, 0.5 a draw.
func Score(outcome int) float64 {
	switch outcome {
	case 1:
		return 1
	case 2:
		return 0.5
	}
	return 0
}

// step is the move for a fully unexpected result; an unsure rating moves further.
func (r Rating) step() float64 {
	return min(MaxStep, max(SettledStep, SettledStep*r.Sigma/SettledSigma))
}

// Update is the rating after a match (outcome 0 loss, 1 win, 2 draw) between team averages mine and theirs.
func (r Rating) Update(mine, theirs float64, outcome int) Rating {
	if !r.Valid() {
		r = New()
	}
	r.Mu += r.step() * (Score(outcome) - Expected(mine, theirs))
	r.Sigma = max(SettledSigma, r.Sigma*Shrink)
	r.Games++
	return r
}

// SRChange is how far a placed player's SR moves for a match. A draw changes nothing, as on retail.
func SRChange(sr int, r Rating, mine, theirs float64, outcome int) int {
	if outcome == 2 {
		return 0
	}
	surprise := Score(outcome) - Expected(mine, theirs)
	pull := max(-MaxPull, min(MaxPull, (r.Mu-float64(sr))/PullPer))
	change := math.Round(2*SRStep*surprise + pull)
	if outcome == 1 {
		change = max(change, 1)
	} else {
		change = min(change, -1)
	}
	return int(change)
}

// Placed is the first SR after placements: the hidden rating less half its uncertainty (Mercer 2017-03-03).
func Placed(r Rating) int {
	return ClampSR(int(math.Round(min(PlacementCap, r.Mu-0.5*r.Sigma))))
}

// ClampSR keeps an SR between MinSR and MaxSR.
func ClampSR(sr int) int { return max(MinSR, min(MaxSR, sr)) }

// Window is the hidden-rating distance the matchmaker allows after waiting seconds; an unsure rating gets more.
func Window(waited, sigma float64) float64 {
	if waited >= WindowMaxWait {
		return math.Inf(1)
	}
	return WindowBase + WindowGrowth*waited + max(0, sigma-SettledSigma)
}

const (
	// WindowBase is half a tier either way.
	WindowBase = 250.0
	// WindowGrowth widens the window per second of wait.
	WindowGrowth = 10.0
	// WindowMaxWait is the wait after which ratings no longer keep players apart, so a small population still plays.
	WindowMaxWait = 120.0
	// FairFloor is the lowest predicted win chance a team may get (Mercer 2018-06-20: no game under 40%).
	FairFloor = 0.40
)

// Fair reports whether neither team is under the fair floor, which falls to 0 at WindowMaxWait.
func Fair(a, b, waited float64) bool {
	floor := FairFloor * max(0, 1-waited/WindowMaxWait)
	e := Expected(a, b)
	return e >= floor && 1-e >= floor
}
