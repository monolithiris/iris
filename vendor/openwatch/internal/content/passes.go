// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
)

// Priority passes for the role queues.
//
// The game's own texts say how they work: players get them by queueing as All Roles, more for a win than a
// loss, and spend one to find a match faster with one role. A pass taken for a search comes back when the
// search ends without a match; the matchmaker seats a party that holds one first (matchmaker/passes.go).
//
// The client keeps a count per pool, keyed by the queue card's pool identifier: one pool for Quick Play, one
// for Competitive. 58501 carries every count and replaces the client's list. The client shows "N/40"; 40 is
// server config value 17EB12A9.

// Pools are the pools in the order 58501 lists them.
var Pools = []struct {
	Name string
	Key  uint64
}{
	{"quick_play", guidname.IdentifierPoolQuickPlay},
	{"competitive", guidname.IdentifierPoolCompetitive},
}

// MaxPasses is the most passes a player can hold per pool.
const MaxPasses = 40

// Passes a match played as All Roles pays, by its result. Blizzard's notes say All Roles earns passes, more for a win
// than a loss, but none we found gives the numbers: 6 and 1 are this server's choice (UNVERIFIED against retail), and a
// draw pays what a loss does.
const (
	PassesForWin  = 6
	PassesForLoss = 1
)

// PassesFor is the passes a match played as All Roles pays for this result.
func PassesFor(outcome accounts.Outcome) int {
	if outcome == accounts.Win {
		return PassesForWin
	}
	return PassesForLoss
}

// PoolName is the profile's name for a pool key, or "" for one we do not know.
func PoolName(pool uint64) string {
	for _, p := range Pools {
		if p.Key == pool {
			return p.Name
		}
	}
	return ""
}

// PassCount is the player's passes in one pool.
func PassCount(p *accounts.Profile, pool uint64) int {
	name := PoolName(pool)
	if name == "" {
		return 0
	}
	return p.PriorityPasses[name]
}

// ChangePasses adds amount passes to a pool, keeping the count between 0 and MaxPasses.
func ChangePasses(p *accounts.Profile, pool uint64, amount int) {
	name := PoolName(pool)
	if name == "" {
		return
	}
	passes := make(map[string]int, len(p.PriorityPasses)+1)
	for k, v := range p.PriorityPasses {
		passes[k] = v
	}
	passes[name] = max(0, min(MaxPasses, passes[name]+amount))
	p.PriorityPasses = passes
}

// PassCounts is message 58501: the player's passes in every pool.
func PassCounts(p *accounts.Profile) Message {
	counts := make([]any, len(Pools))
	for i, pool := range Pools {
		counts[i] = Message{"+0x0": pool.Key, "+0x8": PassCount(p, pool.Key)}
	}
	return Message{"+0x78": Message{"+0x0": counts}}
}
