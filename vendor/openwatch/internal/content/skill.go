// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"openwatch/internal/accounts"
	"openwatch/internal/skill"
)

// Skill keys: a competitive queue's name ("tank", "damage", "support", "open", "ctf", "lucio"), "qp:<role>" for role
// queue Quick Play, "qp" for Quick Play without roles and Quick Play Classic. Retail kept Quick Play ratings per role
// (Kaplan 2018-01-04; role queue blog: "Quick Play uses the MMR of the chosen role").

// quickPlayClassicCard is Quick Play Classic (0C7 0xEF): Quick Play without roles in the Arcade.
const quickPlayClassicCard = 0xEF

// roleNames name the matchmaker's role numbers.
var roleNames = map[int]string{1: "damage", 2: "tank", 3: "support"}

// SkillKey is the hidden rating key of a match of the card in role (0 for none); "" for a card that keeps none.
func (r *Ranked) SkillKey(p *accounts.Profile, card uint64, role int, competitive bool) string {
	if card == 0 {
		return ""
	}
	if competitive {
		guid, _ := RoleGUID(role)
		if q := r.Queue(p, card, guid); q != "" {
			return q
		}
		return r.Queue(p, card, 0)
	}
	switch card & 0xFFFFFFFF {
	case quickPlayCard:
		if name, ok := roleNames[role]; ok {
			return "qp:" + name
		}
		return "qp"
	case quickPlayNoRolesCard, quickPlayClassicCard:
		return "qp"
	}
	return ""
}

// MMR is the player's hidden rating in a skill key. With none kept, it seeds from an older SR in the queue, else from
// seeds, else a new rating.
func MMR(p *accounts.Profile, key string) skill.Rating {
	if r, ok := p.Skill[key]; ok && r.Valid() {
		return r
	}
	if sr, ok := p.Ratings[key]; ok && sr > 0 {
		return skill.From(skill.Rating{Mu: float64(sr), Sigma: skill.SettledSigma})
	}
	for _, from := range seeds(key) {
		if r, ok := p.Skill[from]; ok && r.Valid() && r.Games > 0 {
			return skill.From(r)
		}
	}
	return skill.New()
}

// seeds are the keys a rating with no matches starts from, the closest first.
func seeds(key string) []string {
	switch key {
	case "tank", "damage", "support":
		return []string{"qp:" + key, "qp"}
	case "open":
		return openSeeds
	case "qp:tank", "qp:damage", "qp:support":
		return []string{"qp", key[3:]}
	case "qp":
		return []string{"qp:damage", "qp:support", "qp:tank"}
	}
	for _, e := range eventQueues {
		if e.Queue == key {
			return openSeeds // an event card has no roles, as open queue
		}
	}
	return nil
}

var openSeeds = []string{"qp", "qp:damage", "qp:support", "qp:tank"}

// SetMMR keeps a hidden rating.
func SetMMR(p *accounts.Profile, key string, r skill.Rating) {
	if p.Skill == nil {
		p.Skill = map[string]skill.Rating{}
	}
	p.Skill[key] = r
}
