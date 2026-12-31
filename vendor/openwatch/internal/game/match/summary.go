// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/stats"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// The summary step of the end of a match (UX EndOfMatch_Progression 0x09A00000000000AD, presenter; C++
// game-mode-and-controller.md section 10.3, MEASURED there): the "All Heroes" page and a page per hero, six numbers each with a
// medal ring, and the experience bar (24304 from the lobby, sent on the Result this file notes).
// - 25801 clears the client's two lists and fills the entries (+0xD8) the presenter reads for
// the medals: 0x28 bytes each, +0x00 the stat GUID (the client formats the value by the stat's display type and writes its
// name), +0x18 f32 the match's value, +0x24 u8 the medal (1 gold, 2 silver, 3 bronze; 0x2bb6/0x64B4).
// - 25802 appends one 0x40-byte page: +0x00 and +0x18 stat lists, +0x30 the hero GUID (its name is
// the page title). With exactly one page the presenter matches each +0x18 stat's GUID against 25801's entries
// for its medal; with more it adds an All Heroes page of 25801's entries itself.
// So 25801 goes first, then the page. The career comparison: MEASURED (four probes on this client, 2026-11-13), a nonzero
// +0x08 makes the page print "CAREER AVG: ". Presenter uses that GUID to format the value at +0x1C separately
// from the match value, and formatter scales per-second rates to ten minutes. +0x10 and +0x20 drive a "CAREER BEST!"
// banner by a rule not settled (it showed only on Objective Kills, with +0x20 0.5 and 5 at a value of 0): both stay 0, no
// banner. HYPOTHESIS (the C++ server's): +0x18 holds the mode's player stats and +0x00
// the hero's own; refuted by numbers in the wrong rows. Each hero played gets its page from the numbers counted while it
// was played (one page: the presenter matches its stats to the medals; several: it adds the All Heroes page from 25801).

// summaryEntry is one 0x28-byte stat entry: the stat, its value and (25801 only) its medal.
func summaryEntry(stat uint64, value float64, medal int, withMedal bool) jamcodec.Message {
	e := jamcodec.Message{"+0x0": stat, "+0x8": uint64(0), "+0x10": uint64(0), "+0x18": float32(value), "+0x1C": float32(0),
		"+0x20": float32(0)}
	if withMedal {
		e["+0x24"] = uint8(medal)
	}
	return e
}

// summaryMessages are a player's 25801 (the mode's player stats with their medals, from the whole match) and one 25802 page per
// hero played, in the order first played, each from the numbers counted while that hero was played (stats.Record.PlayAs). A
// record that played no hero gives one page of the hero it ends on (0: none) with the match's totals. career gives each entry
// its career average, 25801's over all the heroes and a page's the hero's (nil: none).
func summaryMessages(d *stats.Data, values matchValues, mode, hero uint64, medals map[uint64]int, career *careerAverages) (jamcodec.Message, []jamcodec.Message) {
	var mine []any
	for _, e := range d.PlayerStats(mode) {
		mine = append(mine, career.fill(summaryEntry(e.Stat, values.of(e.Stat), medals[e.Stat], true), allHeroes, e.Average))
	}
	all := jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": nonNil(mine)}}
	played := values.record.Played()
	if len(played) == 0 {
		return all, []jamcodec.Message{heroPage(d, values, mode, hero, career)}
	}
	pages := make([]jamcodec.Message, 0, len(played))
	for _, h := range played {
		heroValues := values
		heroValues.record = values.record.OfHero(h)
		if h != hero {
			heroValues.unrecordedTime = 0
		}
		pages = append(pages, heroPage(d, heroValues, mode, h, career))
	}
	return all, pages
}

// heroPage is one 25802 page: the mode's player stats (+0x18) and the hero's own (+0x00) from the record, titled by the hero,
// with the hero's career averages (a page of no hero: the averages over all the heroes).
func heroPage(d *stats.Data, values matchValues, mode, hero uint64, career *careerAverages) jamcodec.Message {
	owner := hero
	if owner == 0 {
		owner = allHeroes
	}
	var page, own []any
	for _, e := range d.PlayerStats(mode) {
		average := e.HeroAverage
		if owner == allHeroes {
			average = e.Average
		}
		page = append(page, career.fill(summaryEntry(e.Stat, values.of(e.Stat), 0, false), owner, average))
	}
	if hero != 0 {
		for _, e := range d.HeroStats(hero, mode) {
			own = append(own, career.fill(summaryEntry(e.Stat, values.of(e.Stat), 0, false), owner, e.Average))
		}
	}
	return jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": nonNil(own), "+0x18": nonNil(page), "+0x30": hero, "+0x38": float32(0)}}
}

// matchValues reads the match stats on Tab and in the end summary. The install assets define derived values.
type matchValues struct {
	src            stats.DerivedSource
	record         *stats.Record
	unrecordedTime float64
	timed          *bool // set when the time played is asked for (nil: nobody asks)
}

func (m matchValues) of(stat uint64) float64 {
	if m.record == nil {
		return 0
	}
	value, _ := stats.ResolveValue(m.src, func(stat uint64) (float64, bool) {
		value, ok := m.record.Lookup(stat)
		if stat == guidname.StatTimePlayed && m.timed != nil {
			*m.timed = true
		}
		if stat == guidname.StatTimePlayed && m.unrecordedTime > 0 {
			return value + m.unrecordedTime, true
		}
		return value, ok
	}, stat)
	return value
}

type careerSource interface {
	StatKind(stat uint64) (update, frame int, ok bool)
	stats.DerivedSource
}

// careerAverages resolves the scoreboard's authored averages from the career before this match.
type careerAverages struct {
	src    careerSource
	career map[uint64]map[uint64]float64
}

func newCareerAverages(src careerSource, career map[uint64]map[uint64]float64) *careerAverages {
	if src == nil || len(career) == 0 {
		return nil
	}
	return &careerAverages{src: src, career: career}
}

// fill sets the entry's career average (+0x08 the stat, +0x1C the average) when the owner's career has one; a nil one sets
// none.
func (a *careerAverages) fill(e jamcodec.Message, owner, stat uint64) jamcodec.Message {
	if a == nil || stat == 0 {
		return e
	}
	v, ok := stats.ResolveValue(a.src, func(operand uint64) (float64, bool) { return a.total(owner, operand) }, stat)
	if ok {
		e["+0x8"], e["+0x1C"] = stat, float32(v)
	}
	return e
}

// total reads lifetime counters. The all-heroes line can only contain bests.
func (a *careerAverages) total(owner, stat uint64) (float64, bool) {
	update, frame, ok := a.src.StatKind(stat)
	if !ok || update != 0 || frame != 3 {
		return 0, false
	}
	if owner != allHeroes {
		value, found := a.career[owner][stat]
		return value, found
	}
	var sum float64
	var found bool
	for hero, line := range a.career {
		if hero != allHeroes {
			value, present := line[stat]
			sum += value
			found = found || present
		}
	}
	return sum, found
}

func nonNil(l []any) []any {
	if l == nil {
		return []any{}
	}
	return l
}

// sendSummary sends each connected player its summary (25801, then 25802), once, at the game over.
func (m *Match) sendSummary() {
	for _, p := range m.players {
		if p.out == nil || p.stats == nil || p.bot != nil {
			continue
		}
		var hero uint64
		if p.hero.GUID != 0 {
			hero = p.hero.GUID
		}
		var src careerSource
		if m.deps.Graphs != nil {
			src = m.deps.Graphs
		}
		all, pages := summaryMessages(m.deps.Stats, m.boardValues(p), m.maps.ModeGUID, hero, m.medalsOf(p, nil), newCareerAverages(src, p.career))
		p.out.QueueReliable(messages.MatchSummaryID, all)
		for _, page := range pages {
			p.out.QueueReliable(messages.HeroSummaryID, page)
		}
		m.logf("end summary for %s: 25801 and %d hero pages (25802)", p.name, len(pages))
	}
}

// noteResults keeps each player's result of the match for the lobby (Results): win, loss or draw by the graph's winner, the
// seconds from the player's load to the game over, and its career numbers (careerEnd, heroResults). A match without a result
// (scored false, endByRules) gives none, but the Tutorial's tells its players they have done it (gamehost.Result.Tutorial)
// its end and not when they leave. A player whose result was noted at its leave (leaverResult) is not noted again.
func (m *Match) noteResults(scored bool) {
	m.finalDrops() // the game over ends every rejoin: a dropped game that did not come back is a leaver's
	team, named := m.wonBy()
	tutorial := m.TutorialDone()
	if !scored && !tutorial {
		return
	}
	for _, p := range m.players {
		if p.gone || p.bot != nil || p.account == 0 || p.filed || p.rejoinFrom != nil {
			continue
		}
		if tutorial {
			m.results = append(m.results, gamehost.Result{Account: p.account, Match: m.id, Tutorial: true})
			continue
		}
		outcome := accounts.Loss
		switch {
		case !named && m.ffaWinner != 0:
			if p.entity == m.ffaWinner {
				outcome = accounts.Win
			}
		case !named || team != 0 && team != 1:
			outcome = accounts.Draw
		case team == p.team:
			outcome = accounts.Win
		}
		m.careerEnd(p, outcome, false)
		m.results = append(m.results, m.result(p, outcome))
	}
}

// result is the player's result with its outcome: the seconds from its load to now, the match's card and map, and its career
// numbers per hero.
func (m *Match) result(p *Player, outcome accounts.Outcome) gamehost.Result {
	r := gamehost.Result{Account: p.account, Match: m.id, Outcome: int(outcome), Played: p.playedFor(m.now), Ranked: m.Ranked(),
		VersusAI: len(m.maps.AI) > 0, Card: m.card, RulesCard: m.maps.RulesCard, Map: m.maps.MapGUID, NoXP: p.afk.noXP,
		Heroes: m.heroResults(p)}
	if p.team == gamehost.SpectatorTeam {
		r.Team = gamehost.SpectatorTeam
	} else if !m.maps.FreeForAll && (p.team == 0 || p.team == 1) {
		r.Team = p.team + 1
	}
	m.logf("career of %s (card %X, outcome %d): %s", p.name, m.card, outcome, careerText(r.Heroes))
	return r
}

func (p *Player) playedFor(now float64) float64 {
	if p.dropAt.IsSet() {
		now = p.dropAt.Get()
	}
	played := p.playedBefore.Get()
	if p.loadedAt.IsSet() {
		played += max(now-p.loadedAt.Get(), 0)
	}
	return played
}

// careerText is a result's career numbers for the log, once a player a match: per hero its id, then its totals (t), bests (b)
// and lowest (l) as stat id (the GUID's low 16 bits, hex) = value, sorted.
func careerText(heroes []gamehost.HeroResult) string {
	var b strings.Builder
	part := func(tag string, values map[uint64]float64) {
		if len(values) == 0 {
			return
		}
		b.WriteString(" " + tag + "{")
		for i, stat := range slices.Sorted(maps.Keys(values)) {
			if i > 0 {
				b.WriteByte(' ')
			}
			fmt.Fprintf(&b, "%X=%g", stat&0xFFFF, values[stat])
		}
		b.WriteByte('}')
	}
	for _, h := range heroes {
		fmt.Fprintf(&b, "[%X", h.Hero&0xFFFFFFFF)
		part("t", h.Totals)
		part("b", h.Bests)
		part("l", h.Lowest)
		b.WriteString("] ")
	}
	return strings.TrimSpace(b.String())
}

// leaverResult notes the result of a player who leaves a queue match before its game over (Leave): a loss with its career
// numbers up to now and the game played on the hero played longest (gamehost.Result.Left: no experience). A dropped game
// (Disconnected) may rejoin and notes none until its drop is final (finalDrops); neither does a match without a card (no
// career category) or a Tutorial. The
// lobby files it with the leave history (the Left that follows). Design choice (F-result-rules: no retail record of a
// leaver's career), the leaver's game counts as played and lost.
func (m *Match) leaverResult(p *Player) {
	if p.dropped || p.rejoinFrom != nil || m.over() || p.spared {
		return
	}
	m.fileLeaver(p)
}

// fileLeaver notes a leaver's result for the player (leaverResult, finalDrops): a loss marked Left with its career numbers
// and the game played. None for a player filed already, one never loaded, a match without a card or the Tutorial.
func (m *Match) fileLeaver(p *Player) {
	if p.filed || (!p.loadedAt.IsSet() && !p.playedBefore.IsSet()) || m.card == 0 || p.account == 0 || p.stats == nil ||
		m.maps.ModeGUID == guidname.ModeTutorial {
		return
	}
	p.filed = true
	m.careerEnd(p, accounts.Loss, true)
	r := m.result(p, accounts.Loss)
	r.Left = true
	m.results = append(m.results, r)
}

// finalDrops notes the result of every player whose game dropped and never came back, once the drop is final: at the game
// over (noteResults) and when the match ends with its last player gone (Leave). It is a leaver's (fileLeaver): the career of
// the game up to the drop filed, the game played and not won, no experience. A connected rejoin takes over the
// dropped entry's result. A handoff seat still waiting for its game leaves the result on the dropped entry.
func (m *Match) finalDrops() {
	for i, p := range m.players {
		if !p.gone || !p.dropped || p.filed || p.spared || p.bot != nil || p.account == 0 {
			continue
		}
		if slices.ContainsFunc(m.players[i+1:], func(q *Player) bool {
			return q.bot == nil && !q.spectator() && q.account == p.account && q.rejoinFrom == nil
		}) {
			continue
		}
		p.heroSince = m.now
		m.logf("%s's game dropped and did not come back: its result is a leaver's", p.name)
		m.fileLeaver(p)
	}
}

// heroTime raises the seconds since the player took the hero it plays on its record (Time Played, event 14: the hero's 0x...21
// and every copy of it), and starts the next stretch now: at a switch of hero (switchHeroAt), at the game over and at a leave
// (careerEnd). Before the first pick there is no hero to count for.
func (m *Match) heroTime(p *Player) {
	if p.stats != nil && p.hero.GUID != 0 {
		p.stats.Event(stats.EventTimePlayed, max(m.now-p.heroSince, 0))
	}
	p.heroSince = m.now
}

// beginMatchStats drops what every player's record counted before the match began (the setup's fights and the seconds
// played in it), once, at the first control release: the board and the career count from the match's start, as the retail
// board does (player report: setup kills and damage stayed on it). No graph does it (the four ClearStatLifespan actions clear
// lifespan 2, MAP_OBJECTIVE, never 4, MATCH), so the server does. A later round's setup (an attack map's second round, a
// Control round) is inside the match and stays counted.
func (m *Match) beginMatchStats() {
	if m.begunAt.IsSet() {
		return
	}
	m.begunAt.Set(m.now)
	for _, p := range m.players {
		if p.stats != nil {
			p.stats.Reset()
		}
		p.heroSince = m.now
		p.statsSent, p.nextStats = nil, 0
	}
	m.logf("the match begins: the stats counted before it are dropped")
}

// unrecordedHeroTime is the active stretch before heroTime records it.
func (m *Match) unrecordedHeroTime(p *Player) float64 {
	if p.hero.GUID == 0 || p.gone {
		return 0
	}
	now := m.now
	if m.over() {
		now = m.overAt.Get()
	}
	return max(now-p.heroSince, 0)
}

// careerEnd closes the player's career numbers of the match: the stretch of the hero played now (heroTime), then, on the hero
// played longest, the game played (event 25) and, at the game over, its outcome (won 26, tied 61), the board's medals (37 gold,
// 38 silver, 39 bronze, 51 all) and the post-game cards it has (52). INFERRED (F-result-rules: retail's rule is not recorded):
// one hero per game, the one played longest, as the career's Games Played sums over the heroes; the medals per match on that
// hero too.
func (m *Match) careerEnd(p *Player, outcome accounts.Outcome, left bool) {
	m.heroTime(p)
	if p.stats == nil {
		return
	}
	hero := p.stats.Longest()
	if hero == 0 {
		return
	}
	r := p.stats
	r.EventOn(hero, stats.EventGamePlayed, 1)
	if left {
		return
	}
	switch outcome {
	case accounts.Win:
		r.EventOn(hero, stats.EventGameWon, 1)
	case accounts.Draw:
		r.EventOn(hero, stats.EventGameTied, 1)
	}
	if m.deps.Stats != nil {
		var colour [stats.Bronze + 1]float64
		for _, medal := range m.medalsOf(p, nil) {
			if medal >= stats.Gold && medal <= stats.Bronze {
				colour[medal]++
			}
		}
		events := [...]int{stats.Gold: stats.EventGoldMedal, stats.Silver: stats.EventSilverMedal, stats.Bronze: stats.EventBronzeMedal}
		for medal := stats.Gold; medal <= stats.Bronze; medal++ {
			if colour[medal] > 0 {
				r.EventOn(hero, events[medal], colour[medal])
			}
		}
		if all := colour[stats.Gold] + colour[stats.Silver] + colour[stats.Bronze]; all > 0 {
			r.EventOn(hero, stats.EventMedal, all)
		}
	}
	cards := 0.0
	for _, c := range m.postGame.cards {
		if c.entity == p.body { // a card names the player by its body (dealCards)
			cards++
		}
	}
	if cards > 0 {
		r.EventOn(hero, stats.EventCard, cards)
	}
}

// heroResults are the player's career numbers per hero played (gamehost.Result.Heroes), in the order first played: each hero's
// stored stats by the install's update type and time frame (stats.Record.Career). The derived stats (the board's totals, every
// ratio) are in none: the client makes them.
func (m *Match) heroResults(p *Player) []gamehost.HeroResult {
	if p.stats == nil {
		return nil
	}
	var out []gamehost.HeroResult
	for _, hero := range p.stats.Played() {
		totals, bests, lowest := p.stats.OfHero(hero).Career()
		out = append(out, gamehost.HeroResult{Hero: hero, Totals: totals, Bests: bests, Lowest: lowest})
	}
	// The all-heroes list (27202 +0x90 owner 0x02E00000FFFFFFFF) has stored bests of its own (Eliminations - Most in Game and
	// the like): the whole match's, over every hero played. Its totals are the client's (sums over the heroes).
	if _, bests, _ := p.stats.Career(); len(bests) > 0 {
		out = append(out, gamehost.HeroResult{Hero: allHeroes, Bests: bests})
	}
	return out
}

// allHeroes is the owner of the career's all-heroes list (075, 0x02E00000FFFFFFFF): no hero, the hero GUID type with every bit
// of the index set, as the career lists (27202 +0x90) name it.
const allHeroes = guidname.TypeHero | 0xFFFFFFFF

// Results implements server.Resulter: the results noted at the game over, once.
func (m *Match) Results() []gamehost.Result {
	out := m.results
	m.results = nil
	return out
}
