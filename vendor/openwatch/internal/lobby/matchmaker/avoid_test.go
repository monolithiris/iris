// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"fmt"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/gamehost"
	"openwatch/internal/services"
)

var avoidNow = time.Unix(1_800_000_000, 0)

// avoidTickets are solo tickets of named accounts with profiles, oldest first.
func avoidTickets(names ...string) ([]*Ticket, map[string]*accounts.Account) {
	byName := map[string]*accounts.Account{}
	var tickets []*Ticket
	for i, name := range names {
		a := &accounts.Account{Name: name, ID: accounts.ID(name), Profile: &accounts.Profile{}}
		byName[name] = a
		tickets = append(tickets, &Ticket{Party: &services.Party{}, Since: float64(i), Members: []Member{{Account: a}}})
	}
	return tickets, byName
}

func avoids(t *testing.T, a *accounts.Account, others ...*accounts.Account) {
	t.Helper()
	for _, o := range others {
		if _, err := a.Profile.AddAvoid(o.Name, avoidNow); err != nil {
			t.Fatal(err)
		}
	}
}

// teamOf is the team each account sits on.
func teamOf(r *Roster) map[uint64]int {
	out := map[uint64]int{}
	for team, seats := range r.Teams {
		for _, s := range seats {
			out[s.Account.ID] = team
		}
	}
	return out
}

func names(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("P%d", i)
	}
	return out
}

// Catches: an avoided player put on the avoider's team. Twelve solo players for a 6v6, the oldest avoids the second:
// the roster holds all twelve, the pair on opposite teams; the avoided player's own avoid keeps them apart the same way.
func TestAnAvoidedPlayerIsNeverOnTheAvoidersTeam(t *testing.T) {
	t.Parallel()
	for _, who := range []string{"avoider first", "avoided first"} {
		tickets, by := avoidTickets(names(12)...)
		if who == "avoider first" {
			avoids(t, by["P0"], by["P1"])
		} else {
			avoids(t, by["P1"], by["P0"])
		}
		roster := BuildRoster(tickets, Ruleset{TeamSizes: []int{6, 6}}, nil, 0, apartOf(tickets, avoidNow))
		if roster == nil {
			t.Fatalf("%s: no roster", who)
		}
		teams := teamOf(roster)
		if len(teams) != 12 || teams[by["P0"].ID] == teams[by["P1"].ID] {
			t.Fatalf("%s: teams %v, want the pair apart", who, teams)
		}
	}
}

// Catches: an avoid relaxed after a wait. Six avoiders of one player fill the other team of a 6v6; a seventh leaves no
// roster with all twelve. An avoid that ended no longer counts.
func TestAPlayerAvoidedByTooManyWaitsForAnotherMatch(t *testing.T) {
	t.Parallel()
	tickets, by := avoidTickets(names(12)...)
	for i := 1; i <= 6; i++ {
		avoids(t, by[fmt.Sprintf("P%d", i)], by["P0"])
	}
	r := BuildRoster(tickets, Ruleset{TeamSizes: []int{6, 6}}, nil, 0, apartOf(tickets, avoidNow))
	if r == nil {
		t.Fatal("no roster with six avoiders, who fit the other team")
	}
	for i := 1; i <= 6; i++ {
		if teamOf(r)[by[fmt.Sprintf("P%d", i)].ID] == teamOf(r)[by["P0"].ID] {
			t.Fatalf("P%d on P0's team", i)
		}
	}
	avoids(t, by["P7"], by["P0"])
	if r := BuildRoster(tickets, Ruleset{TeamSizes: []int{6, 6}}, nil, 0, apartOf(tickets, avoidNow)); r != nil {
		t.Fatalf("a roster with P0 and seven of its avoiders: %v", teamOf(r))
	}
	if r := BuildRoster(tickets, Ruleset{TeamSizes: []int{6, 6}}, nil, 0, apartOf(tickets, avoidNow.Add(accounts.AvoidTime))); r == nil {
		t.Fatal("no roster after the avoids ended")
	}
}

// Catches: a party split or refused for an avoid inside it. Two players in one party who avoid each other play on one
// team: the party chose that.
func TestAnAvoidInsideAPartyKeepsThePartyTogether(t *testing.T) {
	t.Parallel()
	tickets, by := avoidTickets(names(4)...)
	avoids(t, by["P0"], by["P1"])
	tickets[0].Members = append(tickets[0].Members, tickets[1].Members...)
	tickets = append(tickets[:1], tickets[2:]...)
	roster := BuildRoster(tickets, Ruleset{TeamSizes: []int{2, 2}}, nil, 0, apartOf(tickets, avoidNow))
	if roster == nil {
		t.Fatal("no roster")
	}
	if teams := teamOf(roster); teams[by["P0"].ID] != teams[by["P1"].ID] {
		t.Fatalf("teams %v, want the party on one team", teams)
	}
}

// Catches: role slots lost to the avoid rule. A 2-2-2 role queue with one tank who avoids the other: each team still
// gets two of each role, and the two tanks play on opposite teams.
func TestARoleQueueKeepsItsSlotsAndTheAvoid(t *testing.T) {
	t.Parallel()
	tickets, by := avoidTickets(names(12)...)
	roles := []int{2, 2, 2, 2, 1, 1, 1, 1, 3, 3, 3, 3} // tank, damage, support
	for i, tk := range tickets {
		tk.Members[0].Roles = []int{roles[i]}
	}
	avoids(t, by["P0"], by["P1"])
	slots := map[int]int{1: 2, 2: 2, 3: 2}
	roster := BuildRoster(tickets, Ruleset{TeamSizes: []int{6, 6}}, slots, 0, apartOf(tickets, avoidNow))
	if roster == nil {
		t.Fatal("no roster")
	}
	if teams := teamOf(roster); teams[by["P0"].ID] == teams[by["P1"].ID] {
		t.Fatalf("teams %v, want the two tanks apart", teams)
	}
	for team, seats := range roster.Teams {
		count := map[int]int{}
		for _, s := range seats {
			count[s.Role]++
		}
		if count[1] != 2 || count[2] != 2 || count[3] != 2 {
			t.Fatalf("team %d roles %v, want 2-2-2", team, count)
		}
	}
}

// Catches: a backfill that seats a player with someone they avoid, or with someone in the match who avoids them. The
// open match has the avoided player on team 0 and a free seat on each team: the joining player gets team 1, though team 0
// has more room.
func TestABackfillTakesTheTeamWithoutTheAvoidedPlayer(t *testing.T) {
	t.Parallel()
	_, by := avoidTickets("Joiner", "InMatch")
	room := Room{Free: []int{2, 1}, Accounts: [][]uint64{{by["InMatch"].ID}, {}}}
	member := []Member{{Account: by["Joiner"]}}
	if team, _, ok := place(member, room, nil, nil, -1); !ok || team != 0 {
		t.Fatalf("no avoid: team %d, %v, want team 0, the one with the most room", team, ok)
	}
	for _, avoider := range []*accounts.Account{by["Joiner"], by["InMatch"]} {
		avoid := Apart{}
		avoids(t, avoider, map[bool]*accounts.Account{true: by["InMatch"], false: by["Joiner"]}[avoider == by["Joiner"]])
		avoid.Add(avoider, avoidNow)
		if team, _, ok := place(member, room, nil, avoid, -1); !ok || team != 1 {
			t.Fatalf("%s avoids: team %d, %v, want team 1", avoider.Name, team, ok)
		}
	}
	room.Free = []int{2, 0}
	avoid := apartOf([]*Ticket{{Members: member}}, avoidNow)
	if _, _, ok := place(member, room, nil, avoid, -1); ok {
		t.Fatal("seated on the avoided player's team when the other team is full")
	}
}

// Catches: a wait estimate that says "< 1 min" for a match the avoids never start. In a 2v2 with three players who each
// avoid the other two, one more player starts no match; without the avoids it does.
func TestTheWaitEstimateSeesTheAvoids(t *testing.T) {
	t.Parallel()
	tickets, by := avoidTickets("A", "B", "C")
	in := waitInput{hostable: true, rules: QueueRules{Rulesets: []Ruleset{{TeamSizes: []int{2, 2}}}}, waiting: tickets}
	if !in.startsNow(nil) {
		t.Fatal("no avoids: one more player does not start the match")
	}
	avoids(t, by["A"], by["B"], by["C"])
	avoids(t, by["B"], by["C"])
	in.avoid = apartOf(tickets, avoidNow)
	if in.startsNow(nil) {
		t.Fatal("with the avoids, one more player starts the match")
	}
}

// seatEnv is an Env that knows the saved accounts and the players who may rejoin a match.
type seatEnv struct {
	Env
	saved  map[uint64]*accounts.Account
	rejoin map[uint64]int
}

func (e seatEnv) Account(id uint64) *accounts.Account        { return e.saved[id] }
func (e seatEnv) Rejoinable(gamehost.MatchID) map[uint64]int { return e.rejoin }
func (e seatEnv) Player(uint64) Player                       { return nil }

// Catches: a backfill that reads only the avoids of players in the lobby, and leaves out a player who dropped and may
// rejoin. The match has Away (dropped, team 0, may rejoin) and Offline (team 0, no lobby session), both avoiding the
// joiner: the joiner goes to team 1 both times, though team 0 has more room.
func TestABackfillKeepsAwayAndOfflinePlayersAvoidsApart(t *testing.T) {
	t.Parallel()
	_, by := avoidTickets("Joiner", "Away", "Offline")
	member := []Member{{Account: by["Joiner"]}}
	for _, c := range []struct {
		name   string
		room   Room
		rejoin map[uint64]int
		avoids *accounts.Account
	}{
		{"a player who may rejoin", Room{Free: []int{3, 1}, Accounts: [][]uint64{{}, {}}}, map[uint64]int{by["Away"].ID: 0}, by["Away"]},
		{"a player with no lobby session", Room{Free: []int{3, 1}, Accounts: [][]uint64{{by["Offline"].ID}, {}}}, nil, by["Offline"]},
	} {
		c.avoids.Profile = &accounts.Profile{}
		avoids(t, c.avoids, by["Joiner"])
		m := &Matchmaker{env: seatEnv{saved: by2(by), rejoin: c.rejoin}}
		room, avoid := m.seatsOf(gamehost.MatchID{1}, c.room, avoidNow)
		if team, _, ok := place(member, room, nil, avoid, -1); !ok || team != 1 {
			t.Errorf("%s: team %d, %v, want team 1", c.name, team, ok)
		}
	}
}

func by2(by map[string]*accounts.Account) map[uint64]*accounts.Account {
	out := map[uint64]*accounts.Account{}
	for _, a := range by {
		out[a.ID] = a
	}
	return out
}

// Catches: the avoid rule applied to a free for all room, whose one entry holds every player: an avoided player is not
// kept out of it.
func TestAFreeForAllRoomTakesAnAvoidedPlayer(t *testing.T) {
	t.Parallel()
	_, by := avoidTickets("Joiner", "Other")
	avoids(t, by["Joiner"], by["Other"])
	room := Room{Free: []int{3}, Accounts: [][]uint64{{by["Other"].ID}}}
	avoid := apartOf([]*Ticket{{Members: []Member{{Account: by["Joiner"]}}}}, avoidNow)
	if _, _, ok := place([]Member{{Account: by["Joiner"]}}, room, nil, avoid, -1); !ok {
		t.Fatal("a free for all room refused an avoided player")
	}
}
