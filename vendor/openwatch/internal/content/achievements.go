// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"slices"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamgroups"
)

// Achievement messages (ClientInLobbyAchievement, group 0x267FDE9E):
// - 28001 +0x78 [{+0x0 achievement, +0x8 i64}] is the earned list; +0x90 [u64] is the full achievement catalogue.
// - 28002 +0x78 {+0x0 achievement, +0x8 i64} grants a single newly earned achievement and triggers the notice.
// - +0x8 carries the Unix timestamp (seconds) when the achievement was earned.
//
// Match results are filed into Profile.Career before achievements are checked so career-based achievements are evaluated
// from persisted totals and never counted twice.

// Feats are what a player did toward the achievements: the statescript criteria a graph met (gamehost.Progress), or the
// player's result of a queue match (its game over or its leave), already filed into the career, and whether the player
// played it in a group with a friend. Mode is the match's queue mode (QueueMode): an achievement limited to some modes
// (catalog.Achievement.Modes, "in Quick or Competitive Play") is met only by a match of one of them.
type Feats struct {
	Criteria []uint64
	Result   *gamehost.Result
	Friend   bool
	Mode     string
}

// AchievementRules keep the achievements of a profile: what is earned and the rewards.
type AchievementRules struct {
	table       *catalog.Achievements
	collection  *Collection
	clock       Clock
	careerStats map[uint64]bool
}

// NewAchievementRules wires the rules over the game's achievements.
func NewAchievementRules(table *catalog.Achievements, collection *Collection, clock Clock) *AchievementRules {
	r := &AchievementRules{table: table, collection: collection, clock: clock, careerStats: map[uint64]bool{}}
	for _, e := range table.List {
		if e.Career && (e.Kind == catalog.AchieveStat || e.Kind == catalog.AchieveDistinct) {
			r.careerStats[statOf(e)] = true
		}
	}
	return r
}

// Table is the game's achievements.
func (r *AchievementRules) Table() *catalog.Achievements { return r.table }

// List is 28001: the achievements the profile earned, and every achievement of the game.
func (r *AchievementRules) List(p *accounts.Profile) Message {
	catalogue := make([]any, len(r.table.List))
	for i, id := range r.table.IDs() {
		catalogue[i] = id
	}
	return Message{"+0x78": EarnedAchievements(p), "+0x90": catalogue}
}

// EarnedAchievements returns the profile's earned achievements as {+0x0 achievement, +0x8 timestamp} entries in GUID
// order, used in both 28001 +0x78 and the career profile's +0x110 (20807 +0x90).
func EarnedAchievements(p *accounts.Profile) []any {
	ids := make([]uint64, 0, len(p.Achievements))
	for key := range p.Achievements {
		if id, err := parseGUID(key); err == nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = Message{"+0x0": id, "+0x8": p.Achievements[guidText(id)]}
	}
	return out
}

// Achieved is 28002: one achievement the profile earned. The client adds it and shows its notice.
func Achieved(p *accounts.Profile, id uint64) Msg {
	return Msg{jamgroups.Achievements, 28002, Message{"+0x78": Message{"+0x0": id, "+0x8": p.Achievements[guidText(id)]}}}
}

// Apply earns what a player did and what the profile meets as it stands after it. It returns the achievements earned and
// the rewards given, in order; the profile holds both.
func (r *AchievementRules) Apply(p *accounts.Profile, f Feats) (earned, rewards []uint64) {
	var met []*catalog.Achievement
	for _, id := range f.Criteria {
		for _, e := range r.table.ForCriterion(id) {
			if e.CountsIn(f.Mode) {
				met = append(met, e)
			}
		}
	}
	if f.Result != nil {
		for _, e := range r.table.List {
			switch {
			case !e.CountsIn(f.Mode):
			case e.Kind == catalog.AchieveStat && !e.Career && gameValue(f.Result, e) >= e.Amount:
				met = append(met, e)
			case e.Kind == catalog.AchieveFriend && f.Friend:
				met = append(met, e)
			}
		}
	}
	met = append(met, r.standing(p)...)
	return r.earn(p, met)
}

// Check earns what the profile meets as it stands (its level, its unlocks, its career): at login, so a career filed
// before the achievements were kept earns them too.
func (r *AchievementRules) Check(p *accounts.Profile) (earned, rewards []uint64) {
	return r.earn(p, r.standing(p))
}

// standing are the achievements the profile meets as it stands.
func (r *AchievementRules) standing(p *accounts.Profile) []*catalog.Achievement {
	var met []*catalog.Achievement
	careers := map[string]map[uint64]map[uint64]float64{} // by modes: stat, owner: the career's value over them, read once
	read := func(e *catalog.Achievement) map[uint64]map[uint64]float64 {
		modes := strings.Join(e.Modes, ",")
		if careers[modes] == nil {
			careers[modes] = r.careerByStat(p, e)
		}
		return careers[modes]
	}
	for _, e := range r.table.List {
		ok := false
		switch e.Kind {
		case catalog.AchieveLevel:
			ok = float64(p.Level) >= e.Amount
		case catalog.AchieveStat:
			ok = e.Career && careerTotal(read(e), e) >= e.Amount
		case catalog.AchieveDistinct:
			ok = e.Career && distinctOwners(read(e), e) >= e.Count
		case catalog.AchieveHeroUnlocks:
			ok = r.mostForAHero(p) >= e.Count
		}
		if ok {
			met = append(met, e)
		}
	}
	return met
}

// statOf is the stat an achievement reads of the career or a result: the stored stat a derived sum adds up, else its own.
func statOf(e *catalog.Achievement) uint64 {
	if e.Of != 0 {
		return e.Of
	}
	return e.Stat
}

// summed reports whether an achievement's value over several owners is their sum (a derived sum, or every hero or map:
// low word 0xFFFFFFFF); else it is the highest of one owner (each hero: 0xFFFFFFFE, or one owner).
func summed(e *catalog.Achievement) bool { return e.Of != 0 || uint32(e.Owner) == 0xFFFFFFFF }

// ownerMatches reports whether a career owner (a hero or a map) counts for an achievement's owner: itself, or one of its
// kind when the achievement names every hero or map (a list owner, catalog.AnyOwner, counts for none but itself).
func ownerMatches(want, got uint64) bool {
	switch {
	case got == want:
		return true
	case catalog.AnyOwner(got):
		return false
	case want == 0:
		return true
	}
	return catalog.AnyOwner(want) && catalog.IsType(got, want)
}

// gameValue is a result's value of a one-game achievement: the stat its heroes reached in the match (a total or a best of
// one life, game or run), summed or the highest (summed).
func gameValue(res *gamehost.Result, e *catalog.Achievement) float64 {
	stat, sum, out := statOf(e), summed(e), 0.0
	for _, h := range res.Heroes {
		if !ownerMatches(e.Owner, h.Hero) {
			continue
		}
		v := h.Totals[stat] + h.Bests[stat]
		if sum {
			out += v
		} else {
			out = max(out, v)
		}
	}
	return out
}

// careerByStat is the profile's career by stat and owner, each value added up over the categories an achievement counts in:
// those of its modes (Quick Play and the competitive seasons for "in Quick or Competitive Play"), every category for one
// that names none (Quick Play, Arcade, Play vs A.I., the seasons).
func (r *AchievementRules) careerByStat(p *accounts.Profile, e *catalog.Achievement) map[uint64]map[uint64]float64 {
	out := map[uint64]map[uint64]float64{}
	p.EachCareer(func(category, owner, stat uint64, value float64) {
		if !r.careerStats[stat] || len(e.Modes) > 0 && !e.CountsIn(categoryMode(category)) {
			return
		}
		if out[stat] == nil {
			out[stat] = map[uint64]float64{}
		}
		out[stat][owner] += value
	})
	return out
}

// careerTotal is the career's value of a career achievement's stat over its owners, summed or the highest (summed).
func careerTotal(career map[uint64]map[uint64]float64, e *catalog.Achievement) float64 {
	sum, out := summed(e), 0.0
	for owner, v := range career[statOf(e)] {
		if !ownerMatches(e.Owner, owner) {
			continue
		}
		if sum {
			out += v
		} else {
			out = max(out, v)
		}
	}
	return out
}

// distinctOwners is how many owners (maps or heroes) of the career reached a distinct achievement's amount of its stat.
func distinctOwners(career map[uint64]map[uint64]float64, e *catalog.Achievement) int {
	n := 0
	for owner, v := range career[statOf(e)] {
		if !catalog.AnyOwner(owner) && v >= e.Amount {
			n++
		}
	}
	return n
}

// mostForAHero is the most unlocks the profile was given for one hero (its defaults left out).
func (r *AchievementRules) mostForAHero(p *accounts.Profile) int {
	perHero := map[uint64]int{}
	most := 0
	for g := range p.UnlockedGUIDs() {
		if hero, ok := r.collection.HeroOf(g); ok && hero != 0 {
			perHero[hero]++
			most = max(most, perHero[hero])
		}
	}
	return most
}

// earn marks the achievements earned that the profile had not, and gives their rewards it does not own.
func (r *AchievementRules) earn(p *accounts.Profile, met []*catalog.Achievement) (earned, rewards []uint64) {
	now := int64(ServerTime(p, r.clock))
	for _, e := range met {
		key := guidText(e.ID)
		if _, done := p.Achievements[key]; done {
			continue
		}
		if p.Achievements == nil {
			p.Achievements = map[string]int64{}
		}
		p.Achievements[key] = now
		earned = append(earned, e.ID)
		if e.Reward != 0 && !r.collection.Owns(p, e.Reward) {
			given, _ := p.ChangeUnlocks([]uint64{e.Reward}, false)
			rewards = append(rewards, given...)
		}
	}
	return earned, rewards
}
