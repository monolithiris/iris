// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/bots"
	"openwatch/internal/game/nav"
)

// botWayBudget is the most voxels a training bot's way search looks at in a tick (wayPart) when the world's rays only answer (pure,
// Match.raysOnlyAnswer), botWayBudgetFull when they may do more. A search under it ends on the tick it starts, as a whole one did; a
// longer one goes on at the next ticks while its bot stands (bots.Pacer). A count of voxels, not a time, so that a replay walks its
// bots as the match did. MEASURED (2026-12-16 21:48, live Practice Range match 7038, build fb44d35d5, slow-tick trace): one search held
// its tick 44 ms. MEASURED (2026-12-18, bench, the two legs from the raised deck of TestATrainingBotsWaySearchRunsAPartATick and 15
// between the bots): a search of nav.ClearLimit voxels took 4-6 ms pure and 62-75 ms with the rays asked in full; parts of 128 voxels
// in full took 2.3-3 ms at the median and 10-14 ms at the worst (parts of 512: 12 and 26 ms); a pure search asks about a quarter as
// often (nav's pure test: 231662 asks against 882356), and its parts of 512 took at most 5 ms.
const (
	botWayBudget     = 512
	botWayBudgetFull = 128
)

// botWay is the training bot's way search that runs a part a tick (wayPart), and the way it ended with.
type botWay struct {
	bot         *bots.Bot
	nav         *nav.Grid  // the navigation it searches
	from, to    [3]float64 // the leg as the bot asked for it (bots.Pacer.Spare) when the search began
	start, goal [3]float32 // the leg's ends on their floor (floor.walkAnchor), taken when the search began
	asking      [3]float64 // the goal its bot asks for now, which Way is asked for once it is spared
	// moved says its bot's goal moved once while a search from its leg's start ran, and this search began then: it goes on to its end
	// whatever the goal does, and its way is given for the goal asked for then (asking). Else a goal that moved at each tick began the
	// search again at each, and held the tick's turn from the other bots for ever.
	moved    bool
	search   *nav.ClearSearch
	asked    int // the last tick its bot asked for it
	way      [][3]float64
	ok, done bool
}

// drop gives back the space of a search that has not ended.
func (w *botWay) drop() {
	if w != nil && w.search != nil {
		w.search.Drop()
	}
}

// wayPart runs a part of a spared training bot's way search for its leg (botWayBudget or botWayBudgetFull voxels; another leg begins
// another search) and says whether the search has ended: Way then gives the way it ended with (foundWay). The part asks the geometry as
// it stands at this tick, with the rays frozen as a whole search's are (floor.clearAsks).
func (m *Match) wayPart(f floor, b *bots.Bot, from, to [3]float64) bool {
	if !f.clearSearch() {
		return true // Way searches the whole leg
	}
	w := m.botWay
	same := w != nil && w.bot == b && w.nav == f.nav && w.from == from
	if !same || w.to != to && !w.moved {
		w.drop()
		w = &botWay{bot: b, nav: f.nav, from: from, to: to, start: f32x3(f.walkAnchor(from)), goal: f32x3(f.walkAnchor(to)), moved: same}
		m.botWay = w
	}
	w.asked, w.asking = m.tick, to
	if w.done {
		return true
	}
	clear, clearFrom, pure, thaw := f.clearAsks(w.start)
	defer thaw()
	if w.search == nil {
		w.search = f.nav.StartClearSearch(w.start, w.goal, float32(f.radius), clearFrom, pure, f.limit)
	}
	budget := botWayBudget
	if !pure {
		budget = botWayBudgetFull
	}
	way, ok, done := w.search.Run(budget, clear, clearFrom, pure)
	if !done {
		return false
	}
	w.search, w.done, w.ok = nil, true, ok
	if ok {
		w.way = make([][3]float64, len(way))
		for i, p := range way {
			w.way[i] = [3]float64{float64(p[0]), float64(p[1]), float64(p[2])}
		}
	}
	return true
}

// foundWay is the way a training bot's search ended with for the leg from to to, to being the goal its bot asked for last (have: there is
// one), which it gives once.
func (m *Match) foundWay(from, to [3]float64) (way [][3]float64, ok, have bool) {
	w := m.botWay
	if w == nil || !w.done || w.from != from || w.asking != to {
		return nil, false, false
	}
	m.botWay = nil
	return w.way, w.ok, true
}
