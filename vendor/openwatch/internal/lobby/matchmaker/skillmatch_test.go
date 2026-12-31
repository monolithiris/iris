// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/skill"
)

// rated is a settled player's rating mu in each of the roles (role 0 for a card without roles).
func rated(mu float64, roles ...int) playerSkill {
	if len(roles) == 0 {
		roles = []int{0}
	}
	p := playerSkill{keys: map[int]string{}, mu: map[int]float64{}, avg: mu, sigma: skill.SettledSigma}
	for _, r := range roles {
		p.keys[r], p.mu[r] = fmt.Sprintf("key%d", r), mu
	}
	return p
}

// solo is a party of one, searching since since, with the picked roles.
func solo(id uint64, since float64, roles ...int) *Ticket {
	return &Ticket{Since: since, Members: []Member{{&accounts.Account{ID: id}, roles}}}
}

// Catches: a skill window that matches any ratings at once, or one that never widens. Two players near 2000 and two
// near 2700 in a 2v2 match only after 45 s, with even teams.
func TestTheSkillWindowKeepsFarRatingsApartUntilTheyHaveWaited(t *testing.T) {
	t.Parallel()
	ruleset := Ruleset{TeamSizes: []int{2, 2}}
	waiting := []*Ticket{solo(1, 0), solo(2, 0), solo(3, 0), solo(4, 0)}
	sk := skills{1: rated(2000), 2: rated(2050), 3: rated(2650), 4: rated(2700)}
	if BuildRoster(waiting, ruleset, nil, 0, nil) == nil {
		t.Fatal("no roster without ratings: the test checks nothing")
	}
	plan := pickBySkill(waiting, sk, 0, ruleset, nil, 0, nil)
	if plan.roster != nil || plan.inRange != 2 || plan.waiting != 4 || plan.window != skill.WindowBase {
		t.Fatalf("at once: roster %v, %d of %d in range, window %.0f; want no roster, 2 of 4, %.0f", plan.roster != nil, plan.inRange, plan.waiting, plan.window, skill.WindowBase)
	}
	if plan = pickBySkill(waiting, sk, 30, ruleset, nil, 0, nil); plan.roster != nil {
		t.Fatalf("after 30 s (window %.0f) a match of players 650 apart started", plan.window)
	}
	plan = pickBySkill(waiting, sk, 45, ruleset, nil, 0, nil)
	if plan.roster == nil || !plan.fair || !holds(plan.roster, waiting[0]) || plan.inRange != 4 || spread(plan.avg) != 0 {
		t.Fatalf("after 45 s: roster %v, fair %v, %d in range, avg %v; want an even match of all 4 with the anchor", plan.roster != nil, plan.fair, plan.inRange, plan.avg)
	}
}

// Catches: a fair floor that never loosens, or none. A 2v2 of 2200 against 2000 waits until the window is open.
func TestTheFairFloorHoldsAnUnevenMatchUntilItLoosens(t *testing.T) {
	t.Parallel()
	ruleset := Ruleset{TeamSizes: []int{2, 2}}
	waiting := []*Ticket{solo(1, 0), solo(2, 0), solo(3, 0), solo(4, 0)}
	sk := skills{1: rated(2000), 2: rated(2000), 3: rated(2000), 4: rated(2400)}
	if plan := pickBySkill(waiting, sk, 20, ruleset, nil, 0, nil); plan.roster == nil || plan.fair {
		t.Fatalf("after 20 s: roster %v, fair %v; want teams of 2200 and 2000 held back", plan.roster != nil, plan.fair)
	}
	for wait := 15.0; wait <= skill.WindowMaxWait; wait += 5 {
		plan := pickBySkill(waiting, sk, wait, ruleset, nil, 0, nil)
		if plan.roster == nil {
			t.Fatalf("after %.0f s: no roster", wait)
		}
		r := ratedTeams(plan.avg)
		if math.Abs(spread(r)-200) > 1e-9 || plan.fair != skill.Fair(r[0], r[1], wait) {
			t.Fatalf("after %.0f s: avg %v, fair %v", wait, r, plan.fair)
		}
		if wait == skill.WindowMaxWait && !plan.fair {
			t.Fatal("the floor still holds the match once the window is open")
		}
	}
}

// Catches: a window that holds back players of one rating. Twelve new players in a 6v6 role queue start at once.
func TestEqualRatingsMatchAtOnce(t *testing.T) {
	t.Parallel()
	ruleset := Ruleset{TeamSizes: []int{6, 6}}
	roles := map[int]int{1: 2, 2: 2, 3: 2}
	var waiting []*Ticket
	sk := skills{}
	for i := range 12 {
		role := anyRole[i%3]
		waiting = append(waiting, solo(uint64(i+1), 0, role))
		p := rated(skill.Start, role)
		p.sigma = skill.NewSigma
		sk[uint64(i+1)] = p
	}
	plan := pickBySkill(waiting, sk, 0, ruleset, roles, 0, nil)
	if plan.roster == nil || !plan.fair || spread(plan.avg) != 0 {
		t.Fatalf("equal ratings: roster %v, fair %v, avg %v; want a match at once", plan.roster != nil, plan.fair, plan.avg)
	}
}

// balanceCase is four parties in a 3v3 with one of each role a team. As filled the teams are 2833 against 1833; even
// they are 2500 against 2167.
func balanceCase() (waiting []*Ticket, sk skills, ruleset Ruleset, roles map[int]int) {
	pair := func(id uint64) *Ticket {
		return &Ticket{Members: []Member{{&accounts.Account{ID: id}, []int{2}}, {&accounts.Account{ID: id + 1}, []int{1}}}}
	}
	waiting = []*Ticket{pair(1), solo(3, 0, 3), pair(4), solo(6, 0, 3)}
	sk = skills{1: rated(3000, 2), 2: rated(3000, 1), 3: rated(1500, 3), 4: rated(2000, 2), 5: rated(2000, 1), 6: rated(2500, 3)}
	return waiting, sk, Ruleset{TeamSizes: []int{3, 3}}, map[int]int{1: 1, 2: 1, 3: 1}
}

// seatTeam is the team the roster seats the account on, or -1.
func seatTeam(r *Roster, account uint64) int {
	for t, team := range r.Teams {
		if slices.ContainsFunc(team, func(s Seat) bool { return s.Account.ID == account }) {
			return t
		}
	}
	return -1
}

// Catches: teams left as filled, or evened by splitting a party, breaking a role slot or seating an avoided pair
// together.
func TestBalanceEvensTheTeamsWithinTheRules(t *testing.T) {
	t.Parallel()
	waiting, sk, ruleset, roles := balanceCase()
	r := BuildRoster(waiting, ruleset, roles, 0, nil)
	if r == nil {
		t.Fatal("no roster")
	}
	before := spread(teamAverages(r, sk))
	balanced := balance(r, sk, roles, nil)
	after := spread(teamAverages(balanced, sk))
	if math.Abs(after-1000.0/3) > 1 || before <= after {
		t.Fatalf("spread %.0f before, %.0f after; want %.0f after", before, after, 1000.0/3)
	}
	checkTeams := func(r *Roster, avoid Apart) {
		t.Helper()
		for ti, team := range r.Teams {
			counts := map[int]int{}
			for _, s := range team {
				counts[s.Role]++
				if seatTeam(r, s.Ticket.Members[0].Account.ID) != ti {
					t.Errorf("a party is split over the teams")
				}
				for _, o := range team {
					if avoid.Has(s.Account.ID, o.Account.ID) {
						t.Errorf("avoided %d and %d on one team", s.Account.ID, o.Account.ID)
					}
				}
			}
			if counts[1] != 1 || counts[2] != 1 || counts[3] != 1 {
				t.Errorf("team %d roles %v, want one of each", ti, counts)
			}
		}
	}
	checkTeams(balanced, nil)
	if seatTeam(balanced, 1) != seatTeam(balanced, 3) || seatTeam(balanced, 4) != seatTeam(balanced, 6) {
		t.Errorf("teams %v: want the strong pair with the weak support", balanced.Teams)
	}

	avoid := Apart{pairOf(2, 3): true} // the strong pair's damage player avoids the weak support
	r = BuildRoster(waiting, ruleset, roles, 0, avoid)
	kept := balance(r, sk, roles, avoid)
	checkTeams(kept, avoid)
	if seatTeam(kept, 1) == seatTeam(kept, 3) {
		t.Error("the avoided pair plays on one team")
	}

	// once the window is open (the ratings are 1500 apart): even teams, fair, and their seat snapshots
	plan := pickBySkill(waiting, sk, skill.WindowMaxWait, ruleset, roles, 0, nil)
	if plan.roster == nil || !plan.fair || math.Abs(spread(plan.avg)-1000.0/3) > 1 {
		t.Fatalf("pickBySkill: roster %v, fair %v, avg %v", plan.roster != nil, plan.fair, plan.avg)
	}
	seats := ratedSeats(plan.roster, sk)
	if len(seats) != 6 {
		t.Fatalf("%d rated seats, want 6", len(seats))
	}
	for id, s := range seats {
		if s.seat.Mine != plan.avg[s.seat.Team] || s.seat.Theirs != plan.avg[1-s.seat.Team] || s.seat.Key == "" {
			t.Errorf("seat %d: %+v, want its team's %.0f against %.0f", id, s.seat, plan.avg[s.seat.Team], plan.avg[1-s.seat.Team])
		}
	}
}

// Catches: a result that reads the snapshot of another match, or reads it twice; stale snapshots go.
func TestRatedIsTakenOnce(t *testing.T) {
	t.Parallel()
	now := time.Unix(1e9, 0)
	m := &Matchmaker{Now: func() time.Time { return now }}
	match, other := gamehost.MatchID{1}, gamehost.MatchID{2}
	seats := map[uint64]seatRating{7: {SeatRating{"qp:tank", 1, 2400, 2300}, 2450}}
	m.noteRated(7, match, seats)
	if _, ok := m.Rated(7, other); ok {
		t.Fatal("taken for another match")
	}
	got, ok := m.Rated(7, match)
	if !ok || got != (SeatRating{"qp:tank", 1, 2400, 2300}) {
		t.Fatalf("Rated = %+v, %v", got, ok)
	}
	if _, ok := m.Rated(7, match); ok {
		t.Fatal("taken twice")
	}
	m.noteRated(7, match, seats)
	m.noteRated(7, other, nil) // his next match keeps no rating
	if _, ok := m.Rated(7, match); ok {
		t.Fatal("an older match's snapshot outlived a newer match")
	}
	m.noteRated(7, match, seats)
	now = now.Add(ratedKeep + time.Minute)
	m.noteRated(8, other, nil)
	if len(m.rated) != 0 {
		t.Fatalf("%d snapshots older than %v kept", len(m.rated), ratedKeep)
	}
}

// Catches: a party that joins a running match rated against nobody, or against its own team. 2400 joins 2000 against
// 2600: 2200 against 2600.
func TestAJoinerIsRatedAgainstTheMatchAsItIs(t *testing.T) {
	t.Parallel()
	m := &Matchmaker{Now: func() time.Time { return time.Unix(1e9, 0) }}
	match := gamehost.MatchID{3}
	m.noteRated(10, match, map[uint64]seatRating{10: {SeatRating{"k", 0, 2300, 2300}, 2000}})
	m.noteRated(11, match, map[uint64]seatRating{11: {SeatRating{"k", 1, 2300, 2300}, 2600}})
	room := Room{Free: []int{1, 1}, Accounts: [][]uint64{{10}, {11}}}
	got := m.joinRatings(match, room, solo(12, 0), 0, map[int]int{0: 0}, skills{12: rated(2400)})
	if s := got[12].seat; s.Mine != 2200 || s.Theirs != 2600 || s.Team != 0 || s.Key != "key0" {
		t.Fatalf("joiner %+v, want 2200 against 2600 on team 0", s)
	}
}

// Catches: a member's rating read from one role only, or from no profile.
func TestAMembersRatingAveragesHisRoles(t *testing.T) {
	t.Parallel()
	p := &accounts.Profile{}
	content.SetMMR(p, "qp:tank", skill.Rating{Mu: 2000, Sigma: 100, Games: 20})
	content.SetMMR(p, "qp:support", skill.Rating{Mu: 3000, Sigma: 90, Games: 20})
	member := Member{&accounts.Account{ID: 1, Profile: p}, []int{2, 3}}
	got, ok := skillOf(&content.Ranked{}, member, guidname.CardQuickPlay, true, false)
	if !ok || got.avg != 2500 || got.sigma != 100 || got.keys[2] != "qp:tank" || got.keys[3] != "qp:support" {
		t.Fatalf("skillOf = %+v, %v", got, ok)
	}
	bare, ok := skillOf(&content.Ranked{}, Member{Account: &accounts.Account{ID: 2}}, guidname.CardQuickPlay, false, false)
	if !ok || bare.avg != skill.Start || bare.keys[0] != "qp" {
		t.Fatalf("no profile: %+v, %v", bare, ok)
	}
	if _, ok := skillOf(&content.Ranked{}, member, guidname.CardPlayVsAIAILevel1, false, false); ok {
		t.Fatal("a card that keeps no rating rated a member")
	}
}

// Shows: how the window and the fair floor treat a small population (normal, mean 2335, sd 594, fixed seed) in a 6v6
// role queue. Run with -run SmallPopulation -v for the table.
func TestSkillWindowSmallPopulation(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		players int
		minimum int
	}{
		{"10 players, full teams", 10, 0},
		{"20 players, full teams", 20, 0},
		{"10 players, players to start 6", 10, 6},
	} {
		rng := rand.New(rand.NewPCG(2335, 594))
		var waiting []*Ticket
		sk := skills{}
		var ratings []string
		for i := range c.players {
			role := anyRole[i%3]
			mu := math.Round(2335 + 594*rng.NormFloat64())
			waiting = append(waiting, solo(uint64(i+1), 0, role))
			sk[uint64(i+1)] = rated(mu, role)
			ratings = append(ratings, fmt.Sprintf("%.0f", mu))
		}
		ruleset := Ruleset{TeamSizes: []int{6, 6}}
		roles := map[int]int{1: 2, 2: 2, 3: 2}
		var b strings.Builder
		fmt.Fprintf(&b, "%s; ratings %s\n", c.name, strings.Join(ratings, " "))
		fmt.Fprintf(&b, "%6s %8s %9s %-7s %-17s %s\n", "waited", "window", "in range", "match", "teams avg", "predicted win")
		matches := 0
		for now := 0.0; now <= 150 && len(waiting) > 0; now += 5 {
			plan := pickBySkill(waiting, sk, now, ruleset, roles, c.minimum, nil)
			started := plan.roster != nil && plan.fair
			status, teams, win := "no", "", ""
			switch {
			case plan.roster != nil && !plan.fair:
				status = "unfair"
			case started:
				status = "yes"
			}
			if plan.roster != nil {
				if r := ratedTeams(plan.avg); len(r) == 2 {
					e := skill.Expected(r[0], r[1])
					teams, win = fmt.Sprintf("%.0f vs %.0f", r[0], r[1]), fmt.Sprintf("%.0f%% / %.0f%%", 100*e, 100*(1-e))
				}
			}
			fmt.Fprintf(&b, "%5.0fs %8s %4d of %2d %-7s %-17s %s\n", now, windowText(plan.window), plan.inRange, plan.waiting, status, teams, win)
			if started {
				matches++
				if r := ratedTeams(plan.avg); len(r) == 2 && !skill.Fair(r[0], r[1], now) {
					t.Errorf("%s: an unfair match started at %.0f s: %v", c.name, now, r)
				}
				waiting = slices.DeleteFunc(waiting, func(tk *Ticket) bool { return holds(plan.roster, tk) })
				now -= 5 // the same pop places the rest at once
			}
		}
		t.Log("\n" + b.String())
		switch {
		case c.players < 12 && c.minimum == 0 && matches != 0:
			t.Errorf("%s: %d matches of 12 started", c.name, matches)
		case (c.players >= 12 || c.minimum != 0) && matches == 0:
			t.Errorf("%s: no match by 150 s", c.name)
		}
	}
}
