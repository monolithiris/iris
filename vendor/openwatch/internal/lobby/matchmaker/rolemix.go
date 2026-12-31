// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"fmt"
	"sort"

	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
)

// RoleMix is how many seats of each hero role a team of the size holds, for the bots a match fills its seats with. A card that has
// role slots of its own (QueueRules.Roles, the 22 role-queue cards of the install: 2 tanks, 2 damage and 2 support in a team of six,
// one 3/1/2 and one with none) says it itself. The Play vs AI cards list none (data/game_queues_174.json: roles {}), so a card
// without slots takes the slots most of the install's cards give a team of that size, the cards whose slots add up to the size
// (the ties go to the mix that sorts first). The result is keyed by the hero role's name ("Tank", "Damage", "Support"); it is empty
// when no card of the install fits the size (a team of one: the bots take any role).
func RoleMix(rules map[uint64]QueueRules, card uint64, size int) map[string]int {
	if own := rules[card].Roles; roleTotal(own) == size {
		return roleNames(own)
	}
	count := map[string]int{}
	byKey := map[string]map[int]int{}
	for _, r := range rules {
		if roleTotal(r.Roles) != size {
			continue
		}
		key := fmt.Sprint(sortedRoles(r.Roles))
		count[key]++
		byKey[key] = r.Roles
	}
	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if count[keys[i]] != count[keys[j]] {
			return count[keys[i]] > count[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if len(keys) == 0 {
		return nil
	}
	return roleNames(byKey[keys[0]])
}

func roleTotal(roles map[int]int) int {
	n := 0
	for _, c := range roles {
		n += c
	}
	return n
}

// sortedRoles is the slots as [number, count] pairs by role number, a stable key for a mix.
func sortedRoles(roles map[int]int) [][2]int {
	var out [][2]int
	for number, c := range roles {
		out = append(out, [2]int{number, c})
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

// roleNames keys the slots by the hero role's name instead of the client's role number.
func roleNames(roles map[int]int) map[string]int {
	out := map[string]int{}
	for number, c := range roles {
		guid, ok := content.RoleGUID(number)
		if !ok || c <= 0 {
			continue
		}
		switch guid {
		case guidname.IdentifierTank:
			out["Tank"] = c
		case guidname.IdentifierDamage:
			out["Damage"] = c
		case guidname.IdentifierSupport:
			out["Support"] = c
		}
	}
	return out
}
