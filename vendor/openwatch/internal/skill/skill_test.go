// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package skill

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

func settled(mu float64) Rating { return Rating{Mu: mu, Sigma: SettledSigma, Games: 200} }

// An even match moves a settled rating about 19 and SR 24 either way (Kaawumba S11, S24); a draw moves no SR.
func TestAnEvenMatch(t *testing.T) {
	r := settled(2500)
	if got := r.Update(2500, 2500, 1).Mu - 2500; got != 19 {
		t.Fatalf("an even win moves the hidden rating %v, want 19", got)
	}
	if got := r.Update(2500, 2500, 0).Mu - 2500; got != -19 {
		t.Fatalf("an even loss moves the hidden rating %v, want -19", got)
	}
	if w, l, d := SRChange(2500, r, 2500, 2500, 1), SRChange(2500, r, 2500, 2500, 0), SRChange(2500, r, 2500, 2500, 2); w != 24 || l != -24 || d != 0 {
		t.Fatalf("SR win %d, loss %d, draw %d; want 24, -24, 0", w, l, d)
	}
}

// Beating a stronger team gains more than an even win, losing to it costs less (the client's own S1 texts 07C/4775, 4776).
func TestTheUnderdog(t *testing.T) {
	r := settled(2500)
	if win := SRChange(2500, r, 2500, 2650, 1); win <= 24 {
		t.Fatalf("a win against a team 150 stronger gives %d", win)
	}
	if loss := SRChange(2500, r, 2500, 2650, 0); loss <= -24 {
		t.Fatalf("a loss to a team 150 stronger costs %d", loss)
	}
}

// SR 50 or more under the hidden rating wins a little more and loses a little less (Kaawumba S24: 29 and 23).
func TestSRChasesTheHiddenRating(t *testing.T) {
	r := settled(2600)
	win, loss := SRChange(2500, r, 2600, 2600, 1), SRChange(2500, r, 2600, 2600, 0)
	if win < 27 || win > 30 || loss < -22 || loss > -18 {
		t.Fatalf("100 under the hidden rating: win %d, loss %d", win, loss)
	}
}

// Placements on even matches land from low Bronze (none won) to low Diamond (all won), never Master, as on retail.
func TestNewPlayerPlacements(t *testing.T) {
	for _, n := range []int{5, 10} {
		var line []string
		for wins := 0; wins <= n; wins++ {
			r := New()
			for i := range n {
				outcome := 0
				if i < wins {
					outcome = 1
				}
				r = r.Update(r.Mu, r.Mu, outcome) // the matchmaker gives an even match each time
			}
			sr := Placed(r)
			line = append(line, fmt.Sprintf("%d-%d: %d", wins, n-wins, sr))
			if sr >= 3500 || sr < 1300 {
				t.Errorf("%d of %d placements won placed at %d", wins, n, sr)
			}
		}
		t.Logf("%d placements, even matches: %v", n, line)
	}
}

// The search window widens with the wait, is wider for an unsure rating, and stops keeping anyone apart at the end.
func TestTheWindowWidens(t *testing.T) {
	if Window(0, SettledSigma) != WindowBase || Window(60, SettledSigma) <= Window(0, SettledSigma) {
		t.Fatalf("window %v at 0 s, %v at 60 s", Window(0, SettledSigma), Window(60, SettledSigma))
	}
	if Window(0, NewSigma) <= Window(0, SettledSigma) {
		t.Fatal("a new player's window is no wider than a settled one's")
	}
	if !math.IsInf(Window(WindowMaxWait, SettledSigma), 1) {
		t.Fatal("the window never opens")
	}
	if Fair(2000, 2400, 0) || !Fair(2000, 2400, WindowMaxWait) || !Fair(2450, 2500, 0) {
		t.Fatal("the fair floor does not loosen as it should")
	}
}

// retail is Blizzard's Season 8 tier spread (Jeff Kaplan, 2018), bronze to grandmaster, in percent.
var retail = []float64{8, 21, 32, 25, 10, 3, 1}

var tierFloors = []float64{1500, 2000, 2500, 3000, 3500, 4000}

func tierOf(sr float64) int {
	n := 0
	for _, f := range tierFloors {
		if sr >= f {
			n++
		}
	}
	return n
}

// A population with retail's spread (normal, mean 2335, sd 594 fits Season 8) must spread out from Start to retail's
// tiers, each player near their real skill.
func TestAPopulationFindsItsTiers(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	const players = 120
	truth := make([]float64, players)
	for i := range truth {
		truth[i] = 2335 + 594*rng.NormFloat64()
	}
	ratings := make([]Rating, players)
	for i := range ratings {
		ratings[i] = New()
	}
	order := make([]int, players)
	for i := range order {
		order[i] = i
	}
	for round := 1; round <= 200; round++ {
		// the matchmaker: sort by rating with noise, cut into twelves, snake the teams
		slices.SortFunc(order, func(a, b int) int {
			x, y := ratings[a].Mu+rng.NormFloat64()*150, ratings[b].Mu+rng.NormFloat64()*150
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		})
		for g := 0; g+12 <= players; g += 12 {
			var teams [2][]int
			for k, i := range order[g : g+12] {
				teams[[]int{0, 1, 1, 0}[k%4]] = append(teams[[]int{0, 1, 1, 0}[k%4]], i)
			}
			avg := func(team []int, f func(int) float64) float64 {
				s := 0.0
				for _, i := range team {
					s += f(i)
				}
				return s / float64(len(team))
			}
			real := func(i int) float64 { return truth[i] }
			hidden := func(i int) float64 { return ratings[i].Mu }
			p0 := Expected(avg(teams[0], real), avg(teams[1], real))
			won := 0
			if rng.Float64() >= p0 {
				won = 1
			}
			m0, m1 := avg(teams[0], hidden), avg(teams[1], hidden)
			for side, team := range teams {
				mine, theirs := m0, m1
				if side == 1 {
					mine, theirs = m1, m0
				}
				for _, i := range team {
					outcome := 0
					if side == won {
						outcome = 1
					}
					ratings[i] = ratings[i].Update(mine, theirs, outcome)
				}
			}
		}
		if round == 10 || round == 50 || round == 200 {
			counts := make([]float64, 7)
			errSum := 0.0
			for i, r := range ratings {
				counts[tierOf(r.Mu)]++
				errSum += math.Abs(r.Mu - truth[i])
			}
			var line []string
			for k := range counts {
				line = append(line, fmt.Sprintf("%.0f%% (retail %.0f%%)", 100*counts[k]/players, retail[k]))
			}
			t.Logf("after %3d matches each: off from real skill by %3.0f on average; bronze to GM: %v", round, errSum/players, line)
			if round == 200 && errSum/players > 220 {
				t.Errorf("after 200 matches the hidden ratings are %.0f off the real skill on average", errSum/players)
			}
		}
	}
}
