// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"encoding/json"
	"maps"
	"slices"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/services"
)

// searchLimit is the roster search steps per attempt.
const searchLimit = 20000

// anyRole is what "All roles" picks: tank, damage, support.
var anyRole = []int{2, 1, 3}

// Member is a player of a ticket and the roles they picked, best first.
type Member struct {
	Account *accounts.Account
	Roles   []int
}

// picks are the roles a member can play: all of them when none were picked.
func (m Member) picks() []int {
	if len(m.Roles) == 0 {
		return anyRole
	}
	return m.Roles
}

// Ticket is a party's place in a queue.
type Ticket struct {
	Party   *services.Party
	Key     content.Message // the queue key of the party's 44100
	Card    uint64
	Since   float64
	Members []Member
	told    bool               // its members have read that the server does not start their match
	shown   []content.RoleWait // the card's waits its party was shown when the search started (accuracy.go)
}

// Seat is a player's place in a roster.
type Seat struct {
	Ticket  *Ticket
	Account *accounts.Account
	Role    int
}

// Roster is who plays, per team.
type Roster struct {
	Teams [][]Seat
	// Custom is set for a custom game room's match: its countdown waits for both teams or Start Game Mode.
	Custom bool
	// Owner is the custom game room's owner, who may pause its match.
	Owner uint64
	// PauseOnDisconnect is the room's Pause Game on Player Disconnect.
	PauseOnDisconnect bool
	// MinimumLatencyNS is the room's Minimum Latency, in nanoseconds.
	MinimumLatencyNS int64
	// HeroSettings are a custom game room's hero settings, per team.
	HeroSettings [2]gamehost.TeamSettings
	// ModeRules are a custom game room's mode settings.
	ModeRules      []gamehost.HeroSetting
	WorkshopNative json.RawMessage
	// AI are a custom game room's AI players seated on a team: the game server plays them.
	AI []gamehost.AISpec
	// Spectators are a custom game room's members in its spectators' section: they watch the match
	// (gamehost.SpectatorTeam).
	Spectators []Seat
	// Priority has a full server cancel other matches to make room for this one: an admin asked for the map (PlayMap).
	Priority bool
}

// matchRoles gives each player one of their roles within the slots: player index to role, or false.
func matchRoles(players [][]int, slots map[int]int) (map[int]int, bool) {
	taken := map[int][]int{}
	for role := range slots {
		taken[role] = nil
	}
	var place func(index int, seen map[int]bool) bool
	place = func(index int, seen map[int]bool) bool {
		for _, role := range players[index] {
			if _, ok := slots[role]; !ok || seen[role] {
				continue
			}
			seen[role] = true
			if len(taken[role]) < slots[role] {
				taken[role] = append(taken[role], index)
				return true
			}
			for _, other := range slices.Clone(taken[role]) {
				taken[role] = slices.DeleteFunc(taken[role], func(i int) bool { return i == other })
				if place(other, seen) {
					taken[role] = append(taken[role], index)
					return true
				}
				taken[role] = append(taken[role], other)
			}
		}
		return false
	}
	for index := range players {
		if !place(index, map[int]bool{}) {
			return nil, false
		}
	}
	given := map[int]int{}
	for role, indexes := range taken {
		for _, index := range indexes {
			given[index] = role
		}
	}
	return given, true
}

// spreadRoles moves players to another role they picked while that role has at least two fewer players on the team
// and a free slot, so a team short of players gets every role before a second of one. have are the team's players
// already in the match, per role.
func spreadRoles(given map[int]int, players [][]int, slots, have map[int]int) {
	count := maps.Clone(have)
	if count == nil {
		count = map[int]int{}
	}
	added := map[int]int{}
	for _, role := range given {
		count[role]++
		added[role]++
	}
	for moved := true; moved; {
		moved = false
		for index, picks := range players {
			from := given[index]
			for _, to := range picks {
				if count[from]-count[to] >= 2 && added[to] < slots[to] {
					given[index] = to
					count[from]--
					added[from]--
					count[to]++
					added[to]++
					moved = true
					break
				}
			}
		}
	}
}

// BuildRoster picks waiting parties that fill the teams (oldest first), or nil when they can't yet. minimum > 0
// starts a match with fewer players once that many wait (never more than the mode holds): as many of the waiting
// players as fit go in, and a role queue's slots still cap each role. No team holds two players of different parties
// that avoid is between.
func BuildRoster(tickets []*Ticket, ruleset Ruleset, roles map[int]int, minimum int, avoid Apart) *Roster {
	var capacity []int
	if ruleset.FreeForAll {
		capacity = slices.Repeat([]int{1}, ruleset.TeamSizes[0])
	} else {
		capacity = slices.Clone(ruleset.TeamSizes)
	}
	full := 0
	for _, c := range capacity {
		full += c
	}
	if minimum == 0 || minimum >= full {
		return fill(tickets, ruleset, capacity, roles, full, avoid)
	}
	waiting := 0
	for _, t := range tickets {
		waiting += len(t.Members)
	}
	for goal := min(waiting, full); goal >= minimum; goal-- {
		if r := fill(tickets, ruleset, capacity, roles, goal, avoid); r != nil {
			return r
		}
	}
	return nil
}

type chosenSeat struct {
	ticket *Ticket
	member Member
}

// filler is one search for a roster: the teams chosen so far and how many steps the search has taken.
type filler struct {
	tickets  []*Ticket
	ruleset  Ruleset
	capacity []int
	roles    map[int]int
	goal     int
	avoid    Apart
	chosen   [][]chosenSeat
	steps    int
}

// fill takes at least goal players from the waiting parties, oldest first: a party always on one team, the
// emptiest team first, and each player in a role they picked while roles gives the slots.
func fill(tickets []*Ticket, ruleset Ruleset, capacity []int, roles map[int]int, goal int, avoid Apart) *Roster {
	f := &filler{tickets: tickets, ruleset: ruleset, capacity: capacity, roles: roles, goal: goal, avoid: avoid,
		chosen: make([][]chosenSeat, len(capacity))}
	if !f.search(0, 0) {
		return nil
	}
	return f.roster()
}

func picksOf(seats []chosenSeat) [][]int {
	out := make([][]int, len(seats))
	for i, s := range seats {
		out[i] = s.member.picks()
	}
	return out
}

// fits says whether the extra seats fit the team: its capacity, no avoid with a player already on it, and its roles
// when the slots give them.
func (f *filler) fits(team int, extra []chosenSeat) bool {
	if len(f.chosen[team])+len(extra) > f.capacity[team] {
		return false
	}
	for _, e := range extra {
		for _, c := range f.chosen[team] {
			if f.avoid.Has(e.member.Account.ID, c.member.Account.ID) {
				return false
			}
		}
	}
	if len(f.roles) == 0 {
		return true
	}
	_, ok := matchRoles(picksOf(append(slices.Clone(f.chosen[team]), extra...)), f.roles)
	return ok
}

// search adds the waiting parties from start on, with count players chosen, until the goal is met.
func (f *filler) search(start, count int) bool {
	if count >= f.goal {
		return f.ruleset.Mode != guidname.ModeYetiHunter || len(f.chosen) == 2 && len(f.chosen[0]) > 0 && len(f.chosen[1]) > 0
	}
	for index := start; index < len(f.tickets); index++ {
		f.steps++
		if f.steps > searchLimit {
			return false
		}
		ticket := f.tickets[index]
		extra := make([]chosenSeat, len(ticket.Members))
		for i, m := range ticket.Members {
			extra[i] = chosenSeat{ticket, m}
		}
		var found bool
		if f.ruleset.FreeForAll { // every player on a team of their own
			found = f.placeFreeForAll(index, extra, count)
		} else {
			found = f.placeOnTeam(index, extra, count)
		}
		if found {
			return true
		}
	}
	return false
}

// placeFreeForAll puts each of the party's players on a team of their own and searches on.
func (f *filler) placeFreeForAll(index int, extra []chosenSeat, count int) bool {
	var free []int
	for team := range f.chosen {
		if len(f.chosen[team]) == 0 {
			free = append(free, team)
		}
	}
	if len(free) < len(extra) {
		return false
	}
	for i, entry := range extra {
		f.chosen[free[i]] = append(f.chosen[free[i]], entry)
	}
	if f.search(index+1, count+len(extra)) {
		return true
	}
	for _, team := range free[:len(extra)] {
		f.chosen[team] = nil
	}
	return false
}

// placeOnTeam tries the party on each team that fits it, the emptiest first, and searches on.
func (f *filler) placeOnTeam(index int, extra []chosenSeat, count int) bool {
	order := make([]int, len(f.chosen))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return (len(f.chosen[a]) - f.capacity[a]) - (len(f.chosen[b]) - f.capacity[b])
	})
	preferTeam(order, yetiPreferredTeam(f.tickets[index].Card))
	for _, team := range order {
		if !f.fits(team, extra) {
			continue
		}
		f.chosen[team] = append(f.chosen[team], extra...)
		if f.search(index+1, count+len(extra)) {
			return true
		}
		f.chosen[team] = f.chosen[team][:len(f.chosen[team])-len(extra)]
	}
	return false
}

// roster is the chosen seats with the role each player takes.
func (f *filler) roster() *Roster {
	result := make([][]Seat, len(f.chosen))
	for t, team := range f.chosen {
		picks := picksOf(team)
		var given map[int]int
		if len(f.roles) > 0 {
			given, _ = matchRoles(picks, f.roles)
			spreadRoles(given, picks, f.roles, nil)
		}
		seats := make([]Seat, len(team))
		for i, s := range team {
			seats[i] = Seat{s.ticket, s.member.Account, given[i]}
		}
		result[t] = seats
	}
	return &Roster{Teams: result}
}

// Room is a match that is on and has free places (gamehost.RoomInfo), as the matchmaker tracks it while it
// places parties.
type Room struct {
	Free     []int
	Roles    []map[int]int
	Accounts [][]uint64 // per team: the accounts playing on it
}

func preferTeam(order []int, preferred int) {
	if i := slices.Index(order, preferred); i > 0 {
		copy(order[1:i+1], order[:i])
		order[0] = preferred
	}
}

// place fits a whole party into an open match. It tries the preferred team first, then the team with the most room.
func place(members []Member, room Room, slots map[int]int, avoid Apart, preferred int) (team int, given map[int]int, ok bool) {
	picks := make([][]int, len(members))
	for i, m := range members {
		picks[i] = m.picks()
	}
	order := make([]int, len(room.Free))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return room.Free[b] - room.Free[a] })
	preferTeam(order, preferred)
	for _, t := range order {
		if room.Free[t] < len(picks) || avoid.Across(members, room.Accounts, t) {
			continue
		}
		if len(slots) == 0 {
			return t, map[int]int{}, true
		}
		left := map[int]int{}
		for role, count := range slots {
			if n := count - room.Roles[t][role]; n > 0 {
				left[role] = n
			}
		}
		if g, matched := matchRoles(picks, left); matched {
			spreadRoles(g, picks, left, room.Roles[t])
			return t, g, true
		}
	}
	return 0, nil, false
}
