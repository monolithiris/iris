// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"maps"
	"slices"
	"testing"

	"openwatch/internal/accounts"
)

// Catches: a role queue match that starts short giving every player their first pick (#239). Retail role queue never
// holds more than 2 of a role per team: six All Roles players (tank first, as the client sends them) make one tank, one
// damage and one support per team, and eight tank-only players start with two tanks a team while the rest wait.
func TestAShortRoleQueueStartKeepsTheRoleSlots(t *testing.T) {
	t.Parallel()
	slots := map[int]int{2: 2, 1: 2, 3: 2} // tank, damage, support
	ruleset := Ruleset{TeamSizes: []int{6, 6}}
	roles := func(r *Roster) []map[int]int {
		var out []map[int]int
		for _, team := range r.Teams {
			count := map[int]int{}
			for _, s := range team {
				count[s.Role]++
			}
			out = append(out, count)
		}
		return out
	}
	queue := func(picks []int, n int) []*Ticket {
		var out []*Ticket
		for i := range n {
			out = append(out, solo(uint64(i+1), 0, picks...))
		}
		return out
	}
	allRoles := []int{2, 1, 3}
	if r := BuildRoster(queue(allRoles, 6), ruleset, slots, 4, nil); r == nil {
		t.Fatal("six All Roles players with four to start made no match")
	} else if got, want := roles(r), []map[int]int{{2: 1, 1: 1, 3: 1}, {2: 1, 1: 1, 3: 1}}; !slices.EqualFunc(got, want, maps.Equal) {
		t.Errorf("six All Roles players play %v, want %v", got, want)
	}
	if r := BuildRoster(queue([]int{2}, 8), ruleset, slots, 4, nil); r == nil {
		t.Fatal("eight tanks with four to start made no match")
	} else if got, want := roles(r), []map[int]int{{2: 2}, {2: 2}}; !slices.EqualFunc(got, want, maps.Equal) {
		t.Errorf("eight tanks play %v, want two tanks a team", got)
	}
	if r := BuildRoster(queue(allRoles, 12), ruleset, slots, 4, nil); r == nil {
		t.Fatal("twelve All Roles players made no match")
	} else if got, want := roles(r), []map[int]int{{2: 2, 1: 2, 3: 2}, {2: 2, 1: 2, 3: 2}}; !slices.EqualFunc(got, want, maps.Equal) {
		t.Errorf("twelve All Roles players play %v, want 2/2/2", got)
	}
}

// Catches: a player joining a running role queue match taking a role its team already has while another is empty, or
// a third of a role. A team with a tank takes an All Roles player as damage; a team with two tanks refuses a tank.
func TestAJoinTakesTheRoleTheTeamLacks(t *testing.T) {
	t.Parallel()
	slots := map[int]int{2: 2, 1: 2, 3: 2}
	member := func(picks ...int) []Member { return []Member{{Account: &accounts.Account{ID: 9}, Roles: picks}} }
	room := Room{Free: []int{5, 0}, Roles: []map[int]int{{2: 1}, {2: 2, 1: 2, 3: 2}}, Accounts: [][]uint64{{1}, nil}}
	if team, given, ok := place(member(2, 1, 3), room, slots, nil, -1); !ok || team != 0 || given[0] != 1 {
		t.Errorf("an All Roles player joins team %d as role %d (%t), want team 0 as damage", team, given[0], ok)
	}
	room.Roles[0] = map[int]int{2: 2}
	if _, _, ok := place(member(2), room, slots, nil, -1); ok {
		t.Error("a third tank joined a team with two tanks")
	}
}
