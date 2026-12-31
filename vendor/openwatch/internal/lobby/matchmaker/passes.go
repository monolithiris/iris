// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"slices"

	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/services"
)

// Priority passes in the matchmaker. The lobby spends a member's pass when their party's search starts, and gives it
// back when the search ends without a match (handlers/matchmaking.go); the party holds it in services.Party.PassesTaken.
// Such a party is placed before the parties without one, by age among each: in a new match's roster (planMatch) and in an
// open match's free seats (nextJoin). A player a role queue's match took as All Roles, every role picked, earns passes
// by its result (PassesEarned, content.PassesFor), as retail's Flex queue did.

// priority says whether a member of the ticket's party holds a pass for this search. The caller holds the lobby's state
// lock.
func (t *Ticket) priority() bool { return t.Party != nil && len(t.Party.PassesTaken) > 0 }

// byPriority puts the tickets whose party holds a pass first, keeping the order of the others. The caller holds the
// lobby's state lock.
func byPriority(tickets []*Ticket) {
	slices.SortStableFunc(tickets, func(a, b *Ticket) int {
		switch pa, pb := a.priority(), b.priority(); {
		case pa == pb:
			return 0
		case pa:
			return -1
		}
		return 1
	})
}

// earning is a queue match a player was taken into as All Roles, and the pass pool its result pays into.
type earning struct {
	match gamehost.MatchID
	pool  uint64
}

// noteEarning keeps whether the player's new match pays passes: its card is a role queue with a pass pool and they
// picked every role. A match the player does not see to its result pays nothing. The caller holds m.mu.
func (m *Matchmaker) noteEarning(e entry, match gamehost.MatchID) {
	id := e.player.Account().ID
	delete(m.earning, id)
	c := m.env.Content()
	if c == nil || c.Arcade == nil || len(m.RulesOf(e.ticket.Card).Roles) == 0 {
		return
	}
	pool := c.Arcade.PassPool(e.ticket.Card)
	if content.PoolName(pool) == "" {
		return
	}
	i := slices.IndexFunc(e.ticket.Members, func(member Member) bool { return member.Account.ID == id })
	if i < 0 || !allRoles(e.ticket.Members[i].Roles) {
		return
	}
	if m.earning == nil {
		m.earning = map[uint64]earning{}
	}
	m.earning[id] = earning{match, pool}
}

// allRoles says whether the picks hold every role.
func allRoles(picks []int) bool {
	for _, r := range content.RoleNumbers {
		if !slices.Contains(picks, r.Number) {
			return false
		}
	}
	return true
}

// PassesEarned is the pass pool the account's result of the match pays into, once: false unless a role queue took them
// into it as All Roles.
func (m *Matchmaker) PassesEarned(account uint64, match gamehost.MatchID) (uint64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.earning[account]
	if !ok || e.match != match {
		return 0, false
	}
	delete(m.earning, account)
	return e.pool, true
}

// PassesChanged is a party whose search took a priority pass after it started (44106 follows 44103): it goes before
// the parties without one at the next pop, and the role cards' waits are sent again.
func (m *Matchmaker) PassesChanged(party *services.Party) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tickets {
		if t.Party == party {
			m.tryMatch(t.Card)
			m.reportWaits(t.Card)
		}
	}
}

// Placing says whether a pop's call to the game server is about the party's ticket now: the party is being seated in a
// match, and a pass it took for the search stays spent.
func (m *Matchmaker) Placing(party *services.Party) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.ContainsFunc(m.flying, func(t *Ticket) bool { return t.Party == party })
}
