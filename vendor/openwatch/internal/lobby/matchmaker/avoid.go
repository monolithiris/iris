// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"time"

	"openwatch/internal/accounts"
)

// Apart is the pairs of accounts that are never put on one team: one of them avoids the other as a teammate. It is read
// from the profiles with the lobby's state lock held, so that a roster search with no lock held reads no profile.
type Apart map[[2]uint64]bool

func pairOf(a, b uint64) [2]uint64 {
	if a > b {
		a, b = b, a
	}
	return [2]uint64{a, b}
}

// Has reports whether the two accounts are kept apart.
func (x Apart) Has(a, b uint64) bool { return x[pairOf(a, b)] }

// Add adds the avoids the account's profile holds at now.
func (x Apart) Add(account *accounts.Account, now time.Time) {
	if account == nil || account.Profile == nil {
		return
	}
	for _, a := range account.Profile.ActiveAvoids(now) {
		x[pairOf(account.ID, accounts.ID(a.Name))] = true
	}
}

// Across reports whether a member is kept apart from an account on the team. A free for all room (one entry for all its
// players) has no teams to keep apart.
func (x Apart) Across(members []Member, teams [][]uint64, team int) bool {
	if len(x) == 0 || len(teams) < 2 || team >= len(teams) {
		return false
	}
	for _, m := range members {
		for _, other := range teams[team] {
			if x.Has(m.Account.ID, other) {
				return true
			}
		}
	}
	return false
}

// apartOf is the avoids of the tickets' players at now. The caller holds the lobby's state lock.
func apartOf(tickets []*Ticket, now time.Time) Apart {
	x := Apart{}
	for _, t := range tickets {
		for _, m := range t.Members {
			x.Add(m.Account, now)
		}
	}
	return x
}

// among is how many pairs have both accounts among the tickets' players.
func (x Apart) among(tickets []*Ticket) int {
	in := map[uint64]bool{}
	for _, t := range tickets {
		for _, m := range t.Members {
			in[m.Account.ID] = true
		}
	}
	n := 0
	for pair := range x {
		if in[pair[0]] && in[pair[1]] {
			n++
		}
	}
	return n
}
