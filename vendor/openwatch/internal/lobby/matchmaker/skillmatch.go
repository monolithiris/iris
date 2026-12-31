// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"fmt"
	"math"
	"slices"
	"time"

	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/skill"
)

// Matching by hidden rating (package skill), on cards where content.Ranked.SkillKey gives a key:
//
// - The window. The first party in line is the anchor. Only parties within skill.Window of it join the roster.
// - The balance. Whole parties move between teams until the team averages are close.
// - The fair floor. A match under skill.FairFloor for a team waits; the floor falls with the anchor's wait.
//
// Each seat keeps its team averages from match start (SeatRating): the result moves the rating as the match was made.

const (
	// skillRetry is how often a held card is tried again: the window widens with no new event.
	skillRetry = 5 * time.Second
	// skillLogEvery limits the log lines about a held card.
	skillLogEvery = 15 * time.Second
	// maxAnchors bounds a pop's work: each anchor tried is one roster search.
	maxAnchors = 3
	// balanceLimit is the step limit of the team balance search.
	balanceLimit = 20000
	// ratedKeep drops a seat snapshot whose match result never came.
	ratedKeep = 6 * time.Hour
)

// SeatRating is a seat's rating snapshot at match start; in a free for all, Theirs is the average of all others.
type SeatRating struct {
	Key    string
	Team   int
	Mine   float64
	Theirs float64
}

// seatRating adds the player's own rating, which a party that joins later averages with.
type seatRating struct {
	seat SeatRating
	mu   float64
}

// ratedEntry is a seat snapshot until the match result takes it.
type ratedEntry struct {
	match gamehost.MatchID
	seatRating
	at time.Time
}

// playerSkill is a player's skill key and rating per role (0 on a card without roles), their average and largest sigma.
type playerSkill struct {
	keys  map[int]string
	mu    map[int]float64
	avg   float64
	sigma float64
}

// skills are the rated players of a card, by account.
type skills map[uint64]playerSkill

// rating is the player's rating in the role, or their average when they have none for it.
func (s skills) rating(account uint64, role int) (float64, bool) {
	p, ok := s[account]
	if !ok {
		return 0, false
	}
	if mu, ok := p.mu[role]; ok {
		return mu, true
	}
	return p.avg, true
}

// party is the ticket's average rating and largest sigma; false when no member has one.
func (s skills) party(t *Ticket) (mu, sigma float64, ok bool) {
	n := 0
	for _, member := range t.Members {
		if p, rated := s[member.Account.ID]; rated {
			mu += p.avg
			sigma = max(sigma, p.sigma)
			n++
		}
	}
	if n == 0 {
		return 0, 0, false
	}
	return mu / float64(n), sigma, true
}

// skillsOf is nil when the card keeps no rating. The caller holds the lobby's state lock.
func (m *Matchmaker) skillsOf(card uint64, tickets []*Ticket) skills {
	c := m.env.Content()
	if c == nil || c.Ranked == nil {
		return nil
	}
	rules := m.RulesOf(card)
	var out skills
	for _, t := range tickets {
		for _, member := range t.Members {
			if p, ok := skillOf(c.Ranked, member, card, len(rules.Roles) > 0, rules.Competitive); ok {
				if out == nil {
					out = skills{}
				}
				out[member.Account.ID] = p
			}
		}
	}
	return out
}

// skillOf is false when the card keeps no rating for the member.
func skillOf(r *content.Ranked, member Member, card uint64, roleCard, competitive bool) (playerSkill, bool) {
	roles := []int{0}
	if roleCard {
		roles = member.picks()
	}
	p := playerSkill{keys: map[int]string{}, mu: map[int]float64{}}
	profile := member.Account.Profile
	for _, role := range roles {
		key := r.SkillKey(profile, card, role, competitive)
		if key == "" {
			continue
		}
		rating := skill.New()
		if profile != nil {
			rating = content.MMR(profile, key)
		}
		p.keys[role], p.mu[role] = key, rating.Mu
		p.avg += rating.Mu
		p.sigma = max(p.sigma, rating.Sigma)
	}
	if len(p.keys) == 0 {
		return playerSkill{}, false
	}
	p.avg /= float64(len(p.keys))
	return p, true
}

type skillPlan struct {
	roster  *Roster
	anchor  *Ticket // nil when the card keeps no rating
	wait    float64 // seconds
	window  float64
	inRange int
	waiting int
	avg     []float64 // NaN: no rated seat
	fair    bool      // true when there is nothing to judge
}

// pickBySkill tries up to maxAnchors anchors in line order. With no ratings it is BuildRoster's roster.
func pickBySkill(waiting []*Ticket, sk skills, now float64, ruleset Ruleset, roles map[int]int, minimum int, avoid Apart) skillPlan {
	total := playersOf(waiting)
	if len(sk) == 0 {
		return skillPlan{roster: BuildRoster(waiting, ruleset, roles, minimum, avoid), waiting: total, fair: true}
	}
	var first skillPlan
	for i := range min(len(waiting), maxAnchors) {
		anchor := waiting[i]
		kept, window, wait := inWindow(anchor, waiting, sk, now)
		plan := skillPlan{anchor: anchor, wait: wait, window: window, inRange: playersOf(kept), waiting: total}
		if i == 0 {
			first = plan
		}
		roster := BuildRoster(kept, ruleset, roles, minimum, avoid)
		// When the window kept someone out, the match must hold the anchor.
		if roster == nil || len(kept) < len(waiting) && !holds(roster, anchor) {
			continue
		}
		if !ruleset.FreeForAll {
			roster = balance(roster, sk, roles, avoid)
		}
		plan.roster = roster
		plan.avg = teamAverages(roster, sk)
		plan.fair = ruleset.FreeForAll || fairTeams(plan.avg, wait)
		return plan
	}
	return first
}

// inWindow keeps parties within the anchor's window; a party with no rating is in every window.
func inWindow(anchor *Ticket, waiting []*Ticket, sk skills, now float64) (kept []*Ticket, window, wait float64) {
	wait = max(0, now-anchor.Since)
	mu, sigma, ok := sk.party(anchor)
	if !ok {
		return waiting, math.Inf(1), wait
	}
	window = skill.Window(wait, sigma)
	for _, t := range waiting {
		other, otherSigma, rated := sk.party(t)
		if t == anchor || !rated || math.Abs(other-mu) <= skill.Window(max(wait, now-t.Since), max(sigma, otherSigma)) {
			kept = append(kept, t)
		}
	}
	return kept, window, wait
}

func playersOf(tickets []*Ticket) int {
	n := 0
	for _, t := range tickets {
		n += len(t.Members)
	}
	return n
}

func holds(r *Roster, t *Ticket) bool {
	for _, team := range r.Teams {
		if slices.ContainsFunc(team, func(s Seat) bool { return s.Ticket == t }) {
			return true
		}
	}
	return false
}

// balance keeps parties whole and each team's size, role slots and avoided pairs, within balanceLimit steps.
func balance(r *Roster, sk skills, slots map[int]int, avoid Apart) *Roster {
	type party struct {
		seats []chosenSeat
		home  int
	}
	var parties []party
	sizes := make([]int, len(r.Teams))
	for t, team := range r.Teams {
		sizes[t] = len(team)
		var seen []*Ticket
		for _, s := range team {
			if slices.Contains(seen, s.Ticket) {
				continue
			}
			seen = append(seen, s.Ticket)
			p := party{home: t}
			for _, member := range s.Ticket.Members {
				p.seats = append(p.seats, chosenSeat{s.Ticket, member})
			}
			parties = append(parties, p)
		}
	}
	best, bestSpread := r, spread(teamAverages(r, sk))
	if len(parties) < 2 || bestSpread == 0 {
		return r
	}
	f := &filler{capacity: sizes, roles: slots, avoid: avoid, chosen: make([][]chosenSeat, len(sizes))}
	steps := 0
	var search func(i int)
	search = func(i int) {
		if steps++; steps > balanceLimit || bestSpread == 0 {
			return
		}
		if i == len(parties) {
			candidate := f.roster()
			if s := spread(teamAverages(candidate, sk)); s < bestSpread-1e-9 {
				best, bestSpread = candidate, s
			}
			return
		}
		p := parties[i]
		order := []int{p.home} // the first assignment searched is the roster as it was
		for t := range sizes {
			if t != p.home {
				order = append(order, t)
			}
		}
		for _, t := range order {
			if !f.fits(t, p.seats) {
				continue
			}
			f.chosen[t] = append(f.chosen[t], p.seats...)
			search(i + 1)
			f.chosen[t] = f.chosen[t][:len(f.chosen[t])-len(p.seats)]
		}
	}
	search(0)
	return best
}

// teamAverages are NaN for a team with no rated seat.
func teamAverages(r *Roster, sk skills) []float64 {
	out := make([]float64, len(r.Teams))
	for t, team := range r.Teams {
		sum, n := 0.0, 0
		for _, s := range team {
			if mu, ok := sk.rating(s.Account.ID, s.Role); ok {
				sum += mu
				n++
			}
		}
		out[t] = math.NaN()
		if n > 0 {
			out[t] = sum / float64(n)
		}
	}
	return out
}

// spread leaves out teams with no rating.
func spread(avg []float64) float64 {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, a := range avg {
		if !math.IsNaN(a) {
			lo, hi = min(lo, a), max(hi, a)
		}
	}
	if hi < lo {
		return 0
	}
	return hi - lo
}

func ratedTeams(avg []float64) []float64 {
	return slices.DeleteFunc(slices.Clone(avg), math.IsNaN)
}

// fairTeams judges only a match of two rated teams.
func fairTeams(avg []float64, wait float64) bool {
	rated := ratedTeams(avg)
	if len(rated) != 2 {
		return true
	}
	return skill.Fair(rated[0], rated[1], wait)
}

// ratedSeats are the rated seats' snapshots by account; in a free for all, the others are every other player.
func ratedSeats(r *Roster, sk skills) map[uint64]seatRating {
	if len(sk) == 0 {
		return nil
	}
	avg := teamAverages(r, sk)
	out := map[uint64]seatRating{}
	for t, team := range r.Teams {
		for _, s := range team {
			p, ok := sk[s.Account.ID]
			key := p.keys[s.Role]
			if !ok || key == "" {
				continue
			}
			mu, _ := sk.rating(s.Account.ID, s.Role)
			sum, n := 0.0, 0
			for other, others := range r.Teams {
				if other == t {
					continue
				}
				for _, o := range others {
					if v, ok := sk.rating(o.Account.ID, o.Role); ok {
						sum += v
						n++
					}
				}
			}
			theirs := avg[t]
			if n > 0 {
				theirs = sum / float64(n)
			}
			out[s.Account.ID] = seatRating{SeatRating{key, t, avg[t], theirs}, mu}
		}
	}
	return out
}

// joinRatings are the snapshots of a party that joins a running match. A room with one team is a free for all. With
// no rated opponent a seat is an even match. The caller holds m.mu.
func (m *Matchmaker) joinRatings(match gamehost.MatchID, room Room, ticket *Ticket, team int, given map[int]int, sk skills) map[uint64]seatRating {
	if len(sk) == 0 {
		return nil
	}
	teams := make([][]float64, max(len(room.Accounts), team+1))
	for t, accounts := range room.Accounts {
		for _, account := range accounts {
			if e, ok := m.rated[account]; ok && e.match == match {
				teams[t] = append(teams[t], e.mu)
			}
		}
	}
	var inRoom []float64
	for _, mus := range teams {
		inRoom = append(inRoom, mus...)
	}
	type joiner struct {
		account uint64
		key     string
		mu      float64
	}
	var joiners []joiner
	for i, member := range ticket.Members {
		mu, ok := sk.rating(member.Account.ID, given[i])
		if !ok {
			continue
		}
		joiners = append(joiners, joiner{member.Account.ID, sk[member.Account.ID].keys[given[i]], mu})
		teams[team] = append(teams[team], mu)
	}
	freeForAll := len(room.Accounts) < 2
	out := map[uint64]seatRating{}
	for _, j := range joiners {
		if j.key == "" {
			continue
		}
		var mine, theirs []float64
		if freeForAll {
			mine = []float64{j.mu}
			theirs = slices.Clone(inRoom)
			for _, other := range joiners {
				if other.account != j.account {
					theirs = append(theirs, other.mu)
				}
			}
		} else {
			mine = teams[team]
			for t, mus := range teams {
				if t != team {
					theirs = append(theirs, mus...)
				}
			}
		}
		a := mean(mine)
		b := a
		if len(theirs) > 0 {
			b = mean(theirs)
		}
		out[j.account] = seatRating{SeatRating{j.key, team, a, b}, j.mu}
	}
	return out
}

func mean(v []float64) float64 {
	sum := 0.0
	for _, x := range v {
		sum += x
	}
	return sum / float64(len(v))
}

// noteRated keeps the account's snapshot for the new match and drops ones older than ratedKeep. The caller holds m.mu.
func (m *Matchmaker) noteRated(account uint64, match gamehost.MatchID, rated map[uint64]seatRating) {
	delete(m.rated, account)
	now := m.now()
	for id, e := range m.rated {
		if now.Sub(e.at) > ratedKeep {
			delete(m.rated, id)
		}
	}
	r, ok := rated[account]
	if !ok {
		return
	}
	if m.rated == nil {
		m.rated = map[uint64]ratedEntry{}
	}
	m.rated[account] = ratedEntry{match, r, now}
}

// Rated takes the account's snapshot for the match, once.
func (m *Matchmaker) Rated(account uint64, match gamehost.MatchID) (SeatRating, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.rated[account]
	if !ok || e.match != match {
		return SeatRating{}, false
	}
	delete(m.rated, account)
	return e.seat, true
}

func windowText(w float64) string {
	if math.IsInf(w, 1) {
		return "open"
	}
	return fmt.Sprintf("±%.0f", w)
}

// skillHeld logs why a match is held, at most every skillLogEvery, and retries in skillRetry. The caller holds m.mu.
func (m *Matchmaker) skillHeld(card uint64, name string, plan skillPlan) {
	m.tryAgainLater(card, skillRetry)
	now := m.now()
	if last, ok := m.skillLogged[card]; ok && now.Sub(last) < skillLogEvery {
		return
	}
	if m.skillLogged == nil {
		m.skillLogged = map[uint64]time.Time{}
	}
	m.skillLogged[card] = now
	if plan.roster != nil {
		a, b := plan.avg[0], plan.avg[1]
		if rated := ratedTeams(plan.avg); len(rated) == 2 {
			a, b = rated[0], rated[1]
		}
		e := skill.Expected(a, b)
		m.env.Infof("[MM] Card 0x%X (%s): teams avg %.0f vs %.0f (%.0f%% / %.0f%%) not fair yet after %.0fs, window %s",
			card, name, a, b, 100*e, 100*(1-e), plan.wait, windowText(plan.window))
		return
	}
	m.env.Infof("[MM] Card 0x%X (%s): skill window %s after %.0fs: %d of %d players in range",
		card, name, windowText(plan.window), plan.wait, plan.inRange, plan.waiting)
}

// skillStarted logs the teams of a skill match. The caller holds m.mu.
func (m *Matchmaker) skillStarted(card uint64, name string, plan skillPlan) {
	if rated := ratedTeams(plan.avg); len(rated) == 2 {
		e := skill.Expected(rated[0], rated[1])
		m.env.Infof("[MM] Card 0x%X (%s): teams avg %.0f vs %.0f (%.0f%% / %.0f%%), window %s after %.0fs",
			card, name, rated[0], rated[1], 100*e, 100*(1-e), windowText(plan.window), plan.wait)
		return
	}
	m.env.Infof("[MM] Card 0x%X (%s): window %s after %.0fs: %d of %d players in range",
		card, name, windowText(plan.window), plan.wait, plan.inRange, plan.waiting)
}
