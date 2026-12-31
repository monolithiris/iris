// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamgroups"
)

// The career profile screen: per-hero stats, mode rules and the full profile answer.

const (
	// All modes has key 0. Regular Role Queue and Open Queue share (season << 16) | 3.
	// The 0x20 flag denotes the crossplay opt-out pool, as read by A228B0 and 442E00.
	allModes      = 0
	seasonKeyKind = 3
	seasonKeyFlag = 0x20
	// The other categories the career fills (settled on the 1.74 client: each shows on its own line of the profile).
	quickPlayKey = 1
	versusAIKey  = 2
	arcadeKey    = 4
	// quickPlayNoRolesCard is the Quick Play card without role queue (0C7), the other card of the Quick Play category.
	quickPlayNoRolesCard = 0x6D
)

// CareerMessages builds the career profile.
type CareerMessages struct {
	collection *Collection
	menuHero   *MenuHero
	player     *PlayerMessages
	ranked     *Ranked
	stats      catalog.CareerStats
	lists      map[uint64]map[uint64]bool // the stats each hero's and each map's career counts (stats.Heroes, stats.Maps)
}

// NewCareerMessages wires the career builders. stats are the stat lists of 27202.
func NewCareerMessages(c *Collection, m *MenuHero, p *PlayerMessages, r *Ranked, stats catalog.CareerStats) *CareerMessages {
	lists := map[uint64]map[uint64]bool{}
	for _, l := range slices.Concat(stats.Heroes, stats.Maps) {
		lists[l.Owner] = map[uint64]bool{}
		for _, id := range l.Stats {
			lists[l.Owner][id] = true
		}
	}
	return &CareerMessages{collection: c, menuHero: m, player: p, ranked: r, stats: stats, lists: lists}
}

func stat(id uint64, value float64) Message { return Message{"+0x0": id, "+0x8": value} }

func category(statsByHero *ordered[uint64, []any], key uint64) Message {
	heroes := make([]any, 0, len(statsByHero.keys))
	for _, hero := range statsByHero.keys {
		heroes = append(heroes, Message{"+0x0": statsByHero.m[hero], "+0x18": hero})
	}
	return Message{"+0x0": heroes, "+0x18": key}
}

// Stats are the stat categories of the career kept in the profile (Profile.Career, from the matches played:
// RecordMatch): "All modes" always, which the client fills itself by adding the categories up, the running competitive
// season always, and every other category the profile holds. Each role queue's season wins
// the profile sets (Wins) are added to the running season, on one hero of the role.
func (c *CareerMessages) Stats(p *accounts.Profile) []any {
	season := c.ranked.Current().Number
	running := uint64(season)<<16 | seasonKeyKind
	byCategory := map[uint64]map[uint64][]careerValue{allModes: {}, running: {}}
	seconds := map[uint64]float64{} // each hero's time played over every category, for matchesWon
	p.EachCareer(func(category, hero, id uint64, value float64) {
		if category == allModes || !catalog.IsType(hero, guidname.TypeHero) {
			return // a map's own lines are kept, not shown: no career screen reads them
		}
		if byCategory[category] == nil {
			byCategory[category] = map[uint64][]careerValue{}
		}
		byCategory[category][hero] = append(byCategory[category][hero], careerValue{id, value})
		if id == guidname.StatTimePlayed {
			seconds[hero] += value
		}
	})
	if p.RatedSeason == 0 || p.RatedSeason == season {
		won := c.matchesWon(p, seconds, byCategory[running])
		for _, hero := range won.keys {
			byCategory[running][hero] = append(byCategory[running][hero], careerValue{guidname.StatMatchesWon, float64(won.m[hero])})
		}
	}
	keys := slices.Sorted(maps.Keys(byCategory))
	out := make([]any, 0, len(keys))
	for _, key := range keys {
		heroes := careerHeroStats(byCategory[key])
		out = append(out, category(heroes, key))
	}
	return out
}

// careerValue is one value of a hero in a career category.
type careerValue struct {
	stat  uint64
	value float64
}

// careerHeroStats are a category's heroes and their stat lists, both in GUID order; values of one stat add up (the season's
// matches won the profile sets, on top of the career's own).
func careerHeroStats(heroes map[uint64][]careerValue) *ordered[uint64, []any] {
	out := newOrdered[uint64, []any]()
	for _, hero := range slices.Sorted(maps.Keys(heroes)) {
		values := heroes[hero]
		slices.SortFunc(values, func(a, b careerValue) int { return cmp.Compare(a.stat, b.stat) })
		list := make([]any, 0, len(values))
		for i := 0; i < len(values); i++ {
			v := values[i]
			for i+1 < len(values) && values[i+1].stat == v.stat {
				i++
				v.value += values[i].value
			}
			list = append(list, stat(v.stat, v.value))
		}
		out.set(hero, list)
	}
	return out
}

// CareerCategory is the career category a match's numbers go to: its card's season for regular competitive play, Play vs A.I.
// for a card that gives a team to the AI, Quick Play for its two cards, Arcade for any other queue card. A match without a
// card (a custom game, the Practice Range) counts in none: false.
func (c *CareerMessages) CareerCategory(card uint64, ranked, versusAI bool) (uint64, bool) {
	switch QueueMode(card, ranked, versusAI) {
	case "":
		return 0, false
	case catalog.ModeCompetitive:
		if season, ok := c.ranked.SeasonForCard(card); ok {
			return uint64(season.Number)<<16 | seasonKeyKind, true
		}
		return uint64(c.ranked.Current().Number)<<16 | seasonKeyKind, true
	case catalog.ModeVersusAI:
		return versusAIKey, true
	case catalog.ModeQuickPlay:
		return quickPlayKey, true
	}
	return arcadeKey, true
}

// QueueMode is the queue mode of a match by its card (catalog.Mode*), as its career category goes (CareerCategory):
// competitive for a competitive card, Play vs A.I. for a card that gives a team to the AI, Quick Play for its two cards,
// arcade for any other queue card; "" for a match without a card.
func QueueMode(card uint64, ranked, versusAI bool) string {
	switch {
	case card == 0:
		return ""
	case ranked:
		return catalog.ModeCompetitive
	case versusAI:
		return catalog.ModeVersusAI
	case card&0xFFFFFFFF == quickPlayCard, card&0xFFFFFFFF == quickPlayNoRolesCard:
		return catalog.ModeQuickPlay
	}
	return catalog.ModeArcade
}

// categoryMode is the queue mode of a career category the profile keeps (CareerCategory's keys); "" for any other.
func categoryMode(key uint64) string {
	switch {
	case key&0xFFFF&^seasonKeyFlag == seasonKeyKind && key>>16 != 0:
		return catalog.ModeCompetitive
	case key == versusAIKey:
		return catalog.ModeVersusAI
	case key == quickPlayKey:
		return catalog.ModeQuickPlay
	case key == arcadeKey:
		return catalog.ModeArcade
	}
	return ""
}

// Before is the player's career in the category a match of the card counts in (CareerCategory), before the match: the heroes'
// lines and the all-heroes one (075 owners; a map's lines are left out), by owner then stored stat (gamehost.PlayerSpec.Career).
// nil when the match counts in no category or the profile has nothing in it.
func (c *CareerMessages) Before(p *accounts.Profile, card uint64, ranked, versusAI bool) map[uint64]map[uint64]float64 {
	if c == nil {
		return nil
	}
	category, ok := c.CareerCategory(card, ranked, versusAI)
	if !ok {
		return nil
	}
	var out map[uint64]map[uint64]float64
	p.EachCareerIn(category, func(owner, stat uint64, value float64) {
		if !catalog.IsType(owner, guidname.TypeHero) {
			return
		}
		if out == nil {
			out = map[uint64]map[uint64]float64{}
		}
		line := out[owner]
		if line == nil {
			line = map[uint64]float64{}
			out[owner] = line
		}
		line[stat] = value
	})
	return out
}

// RecordMatch files a match's career numbers (gamehost.Result) into the profile's category: each hero's stored stats its career
// list (27202 +0x90) counts, the totals added up, the bests and lowest kept when better (the game server sorts them by the
// install's update type and time frame), and the map's own lines: entered, and won, tied or left.
func (c *CareerMessages) RecordMatch(p *accounts.Profile, category uint64, r gamehost.Result) {
	for _, h := range r.Heroes {
		counts := c.lists[h.Hero]
		if counts == nil {
			continue
		}
		line := p.CareerLine(category, h.Hero)
		for id, value := range h.Totals {
			if counts[id] {
				line.Add(id, value)
			}
		}
		for id, value := range h.Bests {
			if counts[id] {
				line.Max(id, value)
			}
		}
		for id, value := range h.Lowest {
			if counts[id] {
				line.Min(id, value)
			}
		}
	}
	counts := c.lists[r.Map]
	if counts == nil {
		return
	}
	// A map's own lines of the career (27202 +0xC0 lists them per map; the career screen shows none): the games it was entered,
	// won, tied and left. Its losses, not-wins and all-maps totals are the client's (STUStat derived).
	lines := []uint64{guidname.StatMapEnters}
	switch {
	case r.Left:
		lines = append(lines, guidname.StatGameLeaves)
	case accounts.Outcome(r.Outcome) == accounts.Win:
		lines = append(lines, guidname.StatMapWins)
	case accounts.Outcome(r.Outcome) == accounts.Draw:
		lines = append(lines, guidname.StatMapTies)
	}
	line := p.CareerLine(category, r.Map)
	for _, id := range lines {
		if counts[id] {
			line.Add(id, 1)
		}
	}
}

// matchesWon is each role queue's wins of the season the profile sets (Wins) on one hero of the role: the one played longest
// in the career (seconds: each hero's time played), else the menu's hero, else the first of the catalog. Only the wins the
// running season's career does not hold already are added (season: its heroes' values): a won match filed into the career
// is in both, as the profile's Wins counts every won match of the queue too.
func (c *CareerMessages) matchesWon(p *accounts.Profile, seconds map[uint64]float64, season map[uint64][]careerValue) *ordered[uint64, int] {
	classes := c.collection.Items.HeroClasses
	heroes := slices.SortedFunc(maps.Keys(seconds), func(a, b uint64) int {
		return cmp.Or(cmp.Compare(seconds[b], seconds[a]), cmp.Compare(a, b))
	})
	if main := c.menuHero.Picked(p); main != 0 {
		heroes = append(heroes, main)
	}
	heroes = append(heroes, c.collection.Heroes...)
	won := newOrdered[uint64, int]()
	for _, role := range roleQueueOrder {
		queue := roleQueues[role]
		wins := WinsOf(p, queue)
		for h, values := range season {
			if strings.ToLower(classes[h]) != queue {
				continue
			}
			for _, v := range values {
				if v.stat == guidname.StatMatchesWon {
					wins -= int(v.value)
				}
			}
		}
		var hero uint64
		for _, h := range heroes {
			if strings.ToLower(classes[h]) == queue {
				hero = h
				break
			}
		}
		if wins > 0 && hero != 0 {
			prior, _ := won.get(hero)
			won.set(hero, prior+wins)
		}
	}
	return won
}

// ModeRules is 27202: the player's career stats (+0x78 and +0xA8, the categories of the career profile's +0xB0 and
// +0xC8) and the stats each hero, role (+0x90) and map (+0xC0) counts, from data/lobby_career_stats_174.json. The
// retail service sent these lists at login. A run with 27202 sent empty showed "CAREER PROFILE IS EMPTY" on the
// Overview of a profile whose career profile (20807) carried stats; which of the four fields the screen needs is
// not known, so all four go out.
func (c *CareerMessages) ModeRules(p *accounts.Profile) Message {
	stats := c.Stats(p) // the same categories in both: the encoder only reads them
	return Message{
		"+0x78": stats,
		"+0x90": statLists(c.stats.Heroes),
		"+0xA8": stats,
		"+0xC0": statLists(c.stats.Maps),
	}
}

func statLists(lists []catalog.StatList) []any {
	out := make([]any, len(lists))
	for i, l := range lists {
		out[i] = Message{"+0x0": l.Owner, "+0x8": guids(l.Stats)}
	}
	return out
}

// Profile answers 22206. The client matches 20807 by the request ID and reads +0x130 for a private profile.
func (c *CareerMessages) Profile(p *accounts.Profile, id Identity, requestID Message, visible bool) []Msg {
	var requested any = id.Account()
	if requestID != nil {
		requested = requestID
	}
	profile := Msg{jamgroups.Lobby, 20807, Message{
		"+0x78":  requested,
		"+0x88":  false, // inline body
		"+0x218": []byte{},
	}}
	if !visible {
		// Include progression record so the private profile header still displays portrait and level.
		profile.Value["+0x90"] = Message{
			"+0x0": c.collection.progressionRecord(p, false), "+0x100": id.Account(), "+0x130": true,
		}
		return []Msg{profile}
	}
	profile.Value["+0x90"] = c.profileBody(p, id)
	return []Msg{profile, {jamgroups.Profiles, 39002, c.player.Summary(p, id)}}
}

func (c *CareerMessages) profileBody(p *accounts.Profile, id Identity) Message {
	stats := c.Stats(p) // the same categories in both: the encoder only reads them
	return Message{
		"+0x0":   c.collection.progressionRecord(p, true),
		"+0x80":  c.collection.HeroCatalog(p)["+0x80"],
		"+0x98":  Message{"+0x0": c.ranked.Cards(p, id.Patched)}, // the ratings 36300 carries
		"+0xB0":  stats,
		"+0xC8":  stats,
		"+0xE0":  Endorsement(p),
		"+0x100": id.Account(),
		"+0x110": EarnedAchievements(p), // the Achievements tab (content/achievements.go)
		"+0x128": 0,
		"+0x12C": 0,
		"+0x130": false,
		"+0x138": p.PlayerName,
		"+0x160": "",
	}
}
