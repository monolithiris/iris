// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stats"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
)

// TestTheEndSummaryCarriesTheStatsAndMedalsTheClientReads: 25801's entries carry the stat, its value (+0x18 f32) and the medal
// (+0x24) the presenter matches, and 25802's page names the hero (+0x30) with the player stats in +0x18; both encode
// with the client's schemas. Without them the summary shows six empty circles (run 20261101-133340-hl18_end_stats).
func TestTheEndSummaryCarriesTheStatsAndMedalsTheClientReads(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "..", "data")
	d, err := stats.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "game_schemas_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	const mode, soldier = guidname.ModeAssault, guidname.HeroSoldier76
	r := stats.NewRecord()
	r.Add(guidname.StatEliminations, 3)
	all, pages := summaryMessages(d, matchValues{record: r}, mode, soldier, map[uint64]int{guidname.StatEliminations: stats.Gold}, nil)
	page := pages[0]
	for id, v := range map[uint32]jamcodec.Message{25801: all, 25802: page} {
		body, err := schemas.Encode(0x9F0A9F88, id, v)
		if err != nil {
			t.Fatalf("%d: %v", id, err)
		}
		back, err := schemas.Decode(0x9F0A9F88, id, body, true)
		if err != nil {
			t.Fatalf("%d decode: %v", id, err)
		}
		block, _ := back["+0x78"].(jamcodec.Message)
		key := "+0x0"
		if id == 25802 {
			key = "+0x18"
			if jamcodec.UintAt(block, "+0x30") != soldier {
				t.Errorf("25802 page hero %v", block["+0x30"])
			}
		}
		entries, _ := block[key].([]any)
		found := false
		for _, e := range entries {
			e := e.(jamcodec.Message)
			if jamcodec.UintAt(e, "+0x0") == guidname.StatEliminations {
				found = true
				if v := e["+0x18"]; v != float32(3) && v != 3.0 {
					t.Errorf("%d eliminations value %v (%T)", id, v, v)
				}
				if id == 25801 && jamcodec.UintAt(e, "+0x24") != stats.Gold {
					t.Errorf("25801 medal %v", e["+0x24"])
				}
			}
		}
		if !found || len(entries) < 6 {
			t.Errorf("%d: %d entries, eliminations found %v", id, len(entries), found)
		}
	}
}

// TestEachHeroPlayedGetsItsOwnSummaryPage: a player who swapped heroes gets one 25802 page per hero played, in the order first
// played, each with the numbers counted while that hero was played (the presenter then adds the All Heroes page from 25801's
// whole-match entries itself, /). Before, one page carried the hero the player ended on with the match totals.
func TestEachHeroPlayedGetsItsOwnSummaryPage(t *testing.T) {
	t.Parallel()
	d, err := stats.Load(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	const mode, soldier, reaper = guidname.ModeAssault, guidname.HeroSoldier76, guidname.HeroReaper
	r := stats.NewRecord()
	r.PlayAs(soldier)
	r.Kill()
	r.Shot(true)
	r.Shot(false)
	r.Died()
	r.PlayAs(reaper)
	r.Kill()
	r.Kill()
	r.Shot(true)
	r.PlayAs(soldier)
	r.Eliminate()
	all, pages := summaryMessages(d, matchValues{record: r}, mode, soldier, nil, nil)
	if len(pages) != 2 {
		t.Fatalf("%d pages, want 2 (Soldier, Reaper)", len(pages))
	}
	value := func(m jamcodec.Message, key string, stat uint64) float64 {
		entries, _ := m["+0x78"].(jamcodec.Message)[key].([]any)
		for _, e := range entries {
			if e := e.(jamcodec.Message); jamcodec.UintAt(e, "+0x0") == stat {
				return float64(e["+0x18"].(float32))
			}
		}
		return -1
	}
	if v := value(all, "+0x0", guidname.StatEliminations); v != 4 {
		t.Errorf("25801 eliminations %v, want the match total 4", v)
	}
	for i, want := range []struct {
		hero       uint64
		elims, acc float64
	}{{soldier, 2, 0.5}, {reaper, 2, 1}} {
		block := pages[i]["+0x78"].(jamcodec.Message)
		if jamcodec.UintAt(block, "+0x30") != want.hero {
			t.Errorf("page %d hero %v, want %x", i, block["+0x30"], want.hero)
		}
		if v := value(pages[i], "+0x18", guidname.StatEliminations); v != want.elims {
			t.Errorf("page %d eliminations %v, want %v", i, v, want.elims)
		}
		if v := r.OfHero(want.hero).Value(guidname.StatWeaponAccuracy); v != want.acc {
			t.Errorf("page %d accuracy %v, want %v", i, v, want.acc)
		}
	}
}

// careerStore is graph data with the stat assets of the career tests, each with its install's event, update type and time
// frame (MEASURED, stat assets of build 104319): totals, bests of one game and one life, the games played, won and tied, the
// board's derived totals and a ratio best.
func careerStore(t *testing.T) *graph.Store {
	t.Helper()
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {}, "stats": {
		"0x0860000000000021": {"event": 14, "update": 0, "frame": 3},
		"0x08600000000004BE": {"event": 14, "update": 0, "frame": 3},
		"0x086000000000002B": {"event": 0, "update": 0, "frame": 3},
		"0x08600000000002DB": {"event": 0, "update": 1, "frame": 2},
		"0x086000000000001F": {"event": 1, "update": 0, "frame": 3},
		"0x0860000000000022": {"event": 1, "update": 1, "frame": 1},
		"0x0860000000000025": {"event": 68, "derived": 1, "of": "0x086000000000001F", "update": 4, "frame": 5},
		"0x08600000000001C1": {"event": 7, "update": 0, "frame": 3},
		"0x08600000000001D1": {"event": 68, "derived": 1, "of": "0x08600000000001C1", "update": 4, "frame": 5},
		"0x0860000000000030": {"event": 9, "update": 0, "frame": 3},
		"0x0860000000000031": {"event": 10, "update": 0, "frame": 3},
		"0x08600000000001BB": {"event": 10, "op": 1, "update": 1, "frame": 2},
		"0x0860000000000038": {"event": 25, "update": 0, "frame": 3},
		"0x0860000000000039": {"event": 26, "update": 0, "frame": 3},
		"0x086000000000042D": {"event": 61, "update": 0, "frame": 3}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

const (
	gamesPlayed, gamesWon, timeSince112, elimsInLife, finalBlowsInGame uint64 = guidname.StatGamesPlayed, guidname.StatMatchesWon,
		guidname.StatTimePlayedSince112, guidname.StatEliminationsMostInLife, guidname.StatFinalBlowsBest
)

// careerMatch is a match of one player (account 7) with the career stats of careerStore, on a card and a map.
func careerMatch(t *testing.T) (*Match, *Player) {
	d, err := stats.Load(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	const deathmatch uint64 = guidname.ModeLucioball
	m := &Match{maps: catalogMap{ModeGUID: deathmatch, MapGUID: 0x0800000000000ABC}, card: 0x0C70000000000001,
		deps: &Deps{Log: logx.New(io.Discard), Stats: d}}
	m.statTable = stats.NewTable(careerStore(t))
	p := &Player{identity: identity{account: 7, name: "A"}}
	p.stats = stats.NewRecordOf(m.statTable)
	p.loadedAt.Set(0) // its game loaded the map: a player that never did gets no result
	m.players = []*Player{p}
	return m, p
}

// pick is what switchHeroAt does with the record at a time.
func pick(m *Match, p *Player, at float64, hero uint64) {
	m.now = at
	m.heroTime(p)
	p.hero = catalog.GameHero{GUID: hero}
	p.stats.PlayAs(hero)
}

// A player's result carries its career numbers per hero by the install's kinds: the lifetime totals (the seconds each hero was
// played, from its pick to the next switch and to the game over for the last, in every Time Played counter; the final blows;
// the healing), the bests (most in game, most in life, the match's accuracy), and on the hero played longest the game played and
// won. No derived stat (the board's totals 0x...25 and 0x...1D1, the accuracy share 0x...2F) is in it, and the card and the map
// are. A bot gets no result.
func TestTheResultCarriesEachHerosTotalsAndBests(t *testing.T) {
	t.Parallel()
	const soldier, mercy uint64 = guidname.HeroSoldier76, guidname.HeroMercy
	m, p := careerMatch(t)
	pick(m, p, 5, soldier)
	p.stats.Kill()
	p.stats.Kill()
	p.stats.Died()
	p.stats.Kill()
	p.stats.Shot(true)
	p.stats.Shot(false)
	pick(m, p, 35, mercy)
	p.stats.Event(stats.EventHealing, 120)
	m.now = 55
	m.winner.Set(0)
	m.noteResults(true)
	results := m.Results()
	if len(results) != 1 {
		t.Fatalf("%d results, want 1", len(results))
	}
	r := results[0]
	if r.Card != m.card || r.Map != 0x0800000000000ABC || r.Left {
		t.Errorf("card %#x map %#x left %v, want the match's and no leave", r.Card, r.Map, r.Left)
	}
	if len(r.Heroes) != 3 || r.Heroes[0].Hero != soldier || r.Heroes[1].Hero != mercy || r.Heroes[2].Hero != allHeroes {
		t.Fatalf("heroes %+v, want Soldier, Mercy, then the all-heroes bests", r.Heroes)
	}
	s, me, all := r.Heroes[0], r.Heroes[1], r.Heroes[2]
	if all.Bests[finalBlowsInGame] != 3 || len(all.Totals) != 0 {
		t.Errorf("all heroes: bests %v totals %v, want the match's final blows in game and no totals", all.Bests, all.Totals)
	}
	for _, w := range []struct {
		name      string
		got, want float64
	}{
		{"Soldier's seconds", s.Totals[guidname.StatTimePlayed], 30}, {"Soldier's seconds since 1.12", s.Totals[timeSince112], 30},
		{"Mercy's seconds", me.Totals[guidname.StatTimePlayed], 20}, {"Soldier's final blows", s.Totals[guidname.StatFinalBlows], 3},
		{"Soldier's eliminations", s.Totals[guidname.StatHeroEliminations], 3}, {"Mercy's healing", me.Totals[guidname.StatHeroHealing], 120},
		{"Soldier's final blows in game", s.Bests[finalBlowsInGame], 3}, {"Soldier's eliminations in life", s.Bests[elimsInLife], 2},
		{"Soldier's accuracy best", s.Bests[guidname.StatWeaponAccuracyBest], 0.5}, {"Soldier's games played", s.Totals[gamesPlayed], 1},
		{"Soldier's games won", s.Totals[gamesWon], 1}, {"Mercy's games played", me.Totals[gamesPlayed], 0},
		{"Mercy's final blows", me.Totals[guidname.StatFinalBlows], 0},
	} {
		if w.got != w.want {
			t.Errorf("%s: %v, want %v", w.name, w.got, w.want)
		}
	}
	for _, h := range r.Heroes {
		for _, derived := range []uint64{guidname.StatEliminations, guidname.StatHealing, guidname.StatWeaponAccuracy} {
			_, inTotals := h.Totals[derived]
			_, inBests := h.Bests[derived]
			if inTotals || inBests {
				t.Errorf("hero %#x: a stat the install does not store (%#x) is in the result", h.Hero, derived)
			}
		}
	}
}

// A player who leaves a queue match before its game over has its result then: a loss, marked Left, with its numbers up to the
// leave and the game played on the hero played longest; the game over notes it no second time. A dropped game (it may rejoin)
// and a match without a card note none.
func TestALeaverHasItsResultOnce(t *testing.T) {
	t.Parallel()
	const soldier, mercy uint64 = guidname.HeroSoldier76, guidname.HeroMercy
	m, p := careerMatch(t)
	pick(m, p, 0, mercy)
	pick(m, p, 10, soldier)
	p.stats.Kill()
	m.now = 50
	m.leaverResult(p)
	results := m.Results()
	if len(results) != 1 {
		t.Fatalf("%d results, want the leaver's", len(results))
	}
	r := results[0]
	if !r.Left || r.Outcome != int(accounts.Loss) || r.Card != m.card || len(r.Heroes) != 3 || r.Heroes[2].Hero != allHeroes {
		t.Fatalf("result %+v, want a loss, left, on the card, two heroes and the all-heroes bests", r)
	}
	if s := r.Heroes[1]; s.Hero != soldier || s.Totals[gamesPlayed] != 1 || s.Totals[guidname.StatTimePlayed] != 40 ||
		s.Totals[guidname.StatFinalBlows] != 1 || s.Totals[gamesWon] != 0 {
		t.Errorf("Soldier %+v, want 40 s, a final blow, the game played and not won", s)
	}
	if me := r.Heroes[0]; me.Totals[gamesPlayed] != 0 {
		t.Errorf("Mercy has the game played: %+v", me)
	}
	m.leaverResult(p)
	m.winner.Set(0)
	m.noteResults(true)
	if again := m.Results(); len(again) != 0 {
		t.Errorf("the leaver is noted again: %+v", again)
	}

	dropped, q := careerMatch(t)
	pick(dropped, q, 0, soldier)
	q.dropped = true
	dropped.leaverResult(q)
	noCard, c := careerMatch(t)
	noCard.card = 0
	pick(noCard, c, 0, soldier)
	noCard.leaverResult(c)
	unloaded, u := careerMatch(t) // a hand-off that never connected (TakeOut, a timed-out join)
	u.loadedAt.Clear()
	unloaded.leaverResult(u)
	if n := len(dropped.Results()) + len(noCard.Results()) + len(unloaded.Results()); n != 0 {
		t.Errorf("%d results for a dropped game, a match without a card and a player never loaded, want none", n)
	}
}

// A player whose game dropped and never came back has a leaver's result once the drop is final: at the game over, with its
// numbers up to the drop (the seconds after it are not played) and the game played, not won; and when the match ends with its
// last player gone without a game over. An account that came back has no result for its dropped entry: its rejoin's entry
// took the numbers and is noted at the game over as any player.
func TestADropThatNeverRejoinsIsALeaverOnceFinal(t *testing.T) {
	t.Parallel()
	const soldier = guidname.HeroSoldier76
	m, p := careerMatch(t)
	pick(m, p, 0, soldier)
	p.stats.Kill()
	m.now = 30
	p.dropped, p.gone = true, true
	m.heroTime(p) // what Leave does at the drop
	m.leaverResult(p)
	if got := m.Results(); len(got) != 0 {
		t.Fatalf("the drop noted %+v before it was final", got)
	}
	m.now = 90
	m.winner.Set(0)
	m.noteResults(true)
	results := m.Results()
	if len(results) != 1 {
		t.Fatalf("%d results at the game over, want the dropped player's", len(results))
	}
	r := results[0]
	if !r.Left || r.Outcome != int(accounts.Loss) || r.Account != 7 || len(r.Heroes) == 0 {
		t.Fatalf("result %+v, want a leaver's loss", r)
	}
	if s := r.Heroes[0]; s.Hero != soldier || s.Totals[guidname.StatTimePlayed] != 30 || s.Totals[gamesPlayed] != 1 ||
		s.Totals[gamesWon] != 0 || s.Totals[guidname.StatFinalBlows] != 1 {
		t.Errorf("Soldier %+v, want 30 s, a final blow, the game played and not won", s)
	}
	m.noteResults(true)
	if again := m.Results(); len(again) != 0 {
		t.Errorf("noted again: %+v", again)
	}

	// the match ends with its last player gone, no game over: the drop is final then
	ended, q := careerMatch(t)
	pick(ended, q, 0, soldier)
	ended.now = 20
	q.dropped, q.gone = true, true
	ended.finalDrops()
	if got := ended.Results(); len(got) != 1 || !got[0].Left {
		t.Fatalf("the match's end noted %+v", got)
	}

	// a drop that came back: the new entry (the same account) is noted, the dropped one is not
	back, d := careerMatch(t)
	pick(back, d, 0, soldier)
	d.dropped, d.gone = true, true
	rejoin := &Player{identity: identity{account: 7, name: "A"}}
	rejoin.stats = d.stats
	rejoin.loadedAt.Set(40)
	back.players = append(back.players, rejoin)
	back.now = 100
	back.winner.Set(0)
	back.noteResults(true)
	if got := back.Results(); len(got) != 1 || got[0].Left || got[0].Outcome != int(accounts.Win) {
		t.Fatalf("a rejoined account's results %+v, want its rejoin's win alone", got)
	}
}

func TestAnUnconnectedCompetitiveRejoinKeepsItsPartialCareerResult(t *testing.T) {
	t.Parallel()
	for _, expired := range []bool{false, true} {
		m, p := careerMatch(t)
		p.rank = &gamehost.Rank{}
		pick(m, p, 0, guidname.HeroSoldier76)
		p.stats.Kill()
		m.now = 30
		m.Disconnected(p)
		p.gone = true
		m.heroTime(p)
		m.now = 60
		handoff := &Player{identity: identity{account: p.account, name: p.name, rank: p.rank}}
		handoff.stats = stats.NewRecordOf(m.statTable)
		m.keepStats(handoff)
		m.players = append(m.players, handoff)
		handoff.gone = expired

		m.now = 100
		m.winner.Set(0)
		m.noteResults(true)
		got := m.Results()
		if len(got) != 1 || !got[0].Left || got[0].Played != 30 || len(got[0].Heroes) == 0 {
			t.Fatalf("expired %v: results %+v, want one leaver's result at the drop", expired, got)
		}
		if hero := got[0].Heroes[0]; hero.Totals[guidname.StatTimePlayed] != 30 || hero.Totals[guidname.StatFinalBlows] != 1 {
			t.Fatalf("expired %v: partial career %+v, want 30 seconds and one final blow", expired, hero)
		}
	}
}

func TestAConnectedCompetitiveRejoinKeepsItsPlayedTime(t *testing.T) {
	t.Parallel()
	m, p := careerMatch(t)
	p.rank = &gamehost.Rank{}
	pick(m, p, 0, guidname.HeroSoldier76)
	p.stats.Kill()
	m.now = 30
	m.Disconnected(p)
	p.gone = true
	m.heroTime(p)
	m.now = 60
	rejoin := &Player{identity: identity{account: p.account, name: p.name, rank: p.rank}}
	rejoin.stats = stats.NewRecordOf(m.statTable)
	m.keepStats(rejoin)
	m.players = append(m.players, rejoin)
	m.now = 75
	m.Connected(rejoin)
	rejoin.loadedAt.Set(80)
	pick(m, rejoin, 80, guidname.HeroSoldier76)

	m.now = 100
	m.winner.Set(0)
	m.noteResults(true)
	got := m.Results()
	if len(got) != 1 || got[0].Left || got[0].Outcome != int(accounts.Win) || got[0].Played != 50 || len(got[0].Heroes) == 0 {
		t.Fatalf("results %+v, want one win with 50 seconds played", got)
	}
	if hero := got[0].Heroes[0]; hero.Totals[guidname.StatTimePlayed] != 50 || hero.Totals[guidname.StatFinalBlows] != 1 {
		t.Fatalf("career %+v, want 50 seconds and one final blow", hero)
	}
}

// A tie is a game tied on the hero played longest, not a game won.
func TestATieIsAGameTied(t *testing.T) {
	t.Parallel()
	m, p := careerMatch(t)
	pick(m, p, 0, guidname.HeroSoldier76)
	m.now = 20
	m.noteResults(true) // no winner named: a draw
	r := m.Results()
	if len(r) != 1 || len(r[0].Heroes) != 1 {
		t.Fatalf("results %+v", r)
	}
	if h := r[0].Heroes[0]; h.Totals[guidname.StatGamesTied] != 1 || h.Totals[gamesWon] != 0 || h.Totals[gamesPlayed] != 1 {
		t.Errorf("hero %+v, want played and tied", h)
	}
}

// The install's stat events are the career's counters: each event the engine raises adds to the counters the stat names say it
// is (MEASURED, stat names of the kb against the install's stat assets), each kept by its update type and time frame. Reads the
// install's graph data (skipped without it; the cache of DecoderVersion 102 has the kinds).
func TestTheInstallsStatEventsAreTheCareersCounters(t *testing.T) {
	t.Parallel()
	graphs := testDeps(t).Graphs
	for _, w := range []struct {
		event         int
		stat          uint64
		update, frame int
		name          string
	}{
		{stats.EventFinalBlow, guidname.StatFinalBlows, 0, 3, "Final Blows"},
		{stats.EventFinalBlow, guidname.StatFinalBlowsBest, 1, 2, "Final Blows - Most in Game"},
		{stats.EventElimination, guidname.StatHeroEliminations, 0, 3, "Eliminations"},
		{stats.EventElimination, guidname.StatEliminationsMostInLife, 1, 1, "Eliminations - Most in Life"},
		{stats.EventElimination, guidname.StatKillstreakBest, 1, 1, "Kill Streak - Best"},
		{stats.EventSoloKill, guidname.StatSoloKills, 0, 3, "Solo Kills"},
		{stats.EventDeath, guidname.StatDeaths2A, 0, 3, "Deaths"},
		{stats.EventDamage, guidname.StatAllDamage, 0, 3, "All Damage Done"},
		{stats.EventDamage, guidname.StatAllDamageMostInLife, 1, 1, "All Damage Done - Most in Life"},
		{stats.EventDamageTaken, guidname.StatDamageTaken, 0, 3, "Damage Taken"},
		{stats.EventHealing, guidname.StatHeroHealing, 0, 3, "Healing Done"},
		{stats.EventHealed, 0x08600000000006B4, 0, 3, "Healing Received"},
		{stats.EventShotFired, guidname.StatShotsFired, 0, 3, "Shots Fired"},
		{stats.EventShotHit, guidname.StatShotsHit, 0, 3, "Shots Hit"},
		{stats.EventShotMissed, 0x08600000000005F2, 0, 3, "Shots Missed"},
		{stats.EventCriticalHit, guidname.StatCriticalHits, 0, 3, "Critical Hits"},
		{stats.EventTimePlayed, guidname.StatTimePlayed, 0, 3, "Time Played"},
		{stats.EventTimePlayed, guidname.StatTimePlayedSince112, 0, 3, "Time Played Since 1.12"},
		{stats.EventCriticalHitKill, guidname.StatCriticalHitKills, 0, 3, "Critical Hit Kills"},
		{stats.EventGamePlayed, guidname.StatGamesPlayed, 0, 3, "Games Played"},
		{stats.EventGameWon, guidname.StatMatchesWon, 0, 3, "Games Won"},
		{stats.EventGameTied, guidname.StatGamesTied, 0, 3, "Games Tied"},
		{stats.EventAssist, 0x0860000000000527, 0, 3, "Assists"},
		{stats.EventOffensiveAssist, guidname.StatOffensiveAssists, 0, 3, "Offensive Assists"},
		{stats.EventGoldMedal, guidname.StatMedalsGold, 0, 3, "Medals - Gold"},
		{stats.EventSilverMedal, guidname.StatMedalsSilver, 0, 3, "Medals - Silver"},
		{stats.EventBronzeMedal, guidname.StatMedalsBronze, 0, 3, "Medals - Bronze"},
		{stats.EventMedal, guidname.StatMedals, 0, 3, "Medals"},
		{stats.EventCard, guidname.StatCards, 0, 3, "Cards"},
		{stats.EventOnFire, guidname.StatTimeOnFire, 0, 3, "Time Spent on Fire"},
		{stats.EventEnvironmentalKill, guidname.StatEnvironmentalKills, 0, 3, "Environmental Kills"},
		{stats.EventEnvironmentalDeath, guidname.StatEnvironmentalDeaths, 0, 3, "Environmental Deaths"},
		{stats.EventHeroDamage, guidname.StatHeroDamage4B7, 0, 3, "Hero Damage Done"},
		{stats.EventHeroDamage, guidname.StatHeroDamageMostInLife, 1, 1, "Hero Damage Done - Most in Life"},
		// the board's totals over the counters, on their events too
		{stats.EventElimination, guidname.StatEliminations, -1, -1, "the board's Eliminations"},
		{stats.EventDeath, guidname.StatDeaths, -1, -1, "the board's Deaths"},
		{stats.EventHeroDamage, guidname.StatHeroDamage, -1, -1, "the board's Hero Damage Done"},
		{stats.EventHealing, guidname.StatHealing, -1, -1, "the board's Healing Done"},
	} {
		if !slices.Contains(graphs.StatsOf(w.event), w.stat) {
			t.Errorf("event %d does not add to %s %#x", w.event, w.name, w.stat)
		}
		update, frame, ok := graphs.StatKind(w.stat)
		if w.update < 0 {
			if ok {
				t.Errorf("%s %#x has a kind (%d, %d): it is derived", w.name, w.stat, update, frame)
			}
		} else if !ok || update != w.update || frame != w.frame {
			t.Errorf("%s %#x: update %d frame %d %v, want %d %d", w.name, w.stat, update, frame, ok, w.update, w.frame)
		}
	}
	if update, frame, ok := graphs.StatKind(guidname.StatWeaponAccuracyBest); !ok || update != 1 || frame != 2 ||
		slices.Contains(graphs.StatsOf(stats.EventShotHit), guidname.StatWeaponAccuracyBest) {
		t.Errorf("Weapon Accuracy - Best in Game: update %d frame %d %v, want a best of one game no event adds to", update, frame, ok)
	}
}

// averageStore is graph data with the stat assets of the career averages (MEASURED, stat assets of build 104319): the counters
// of eliminations, final blows, shots hit and missed and games played, the board's Eliminations 0x...25 (the total of 0x...1F),
// Shots Fired 0x...5F3 (hit plus missed), Weapon Accuracy 0x...2F (hit over 0x...5F3) and a best of one life, Kill Streak 0x...223.
func averageStore(t *testing.T) *graph.Store {
	t.Helper()
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {}, "stats": {
		"0x086000000000001F": {"event": 1, "update": 0, "frame": 3},
		"0x0860000000000025": {"event": 68, "derived": 1, "op": 0, "of": "0x086000000000001F", "update": 4, "frame": 5},
		"0x0860000000000021": {"event": 14, "update": 0, "frame": 3},
		"0x0860000000000026": {"event": 68, "derived": 1, "op": 0, "of": "0x0860000000000021"},
		"0x08600000000004B0": {"event": 68, "derived": 1, "op": 1, "of": "0x0860000000000025", "with": "0x0860000000000026"},
		"0x08600000000004D4": {"event": 68, "derived": 1, "op": 1, "of": "0x086000000000001F", "with": "0x0860000000000021"},
		"0x086000000000002B": {"event": 0, "update": 0, "frame": 3},
		"0x0860000000000223": {"event": 1, "update": 1, "frame": 1},
		"0x0860000000000031": {"event": 10, "update": 0, "frame": 3},
		"0x08600000000005F2": {"event": 63, "update": 0, "frame": 3},
		"0x08600000000005F3": {"event": 68, "derived": 1, "op": 3, "of": "0x0860000000000031", "with": "0x08600000000005F2"},
		"0x086000000000002F": {"event": 68, "derived": 1, "op": 1, "of": "0x0860000000000031", "with": "0x08600000000005F3"},
		"0x0860000000000038": {"event": 25, "update": 0, "frame": 3}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestEndSummaryUsesAuthoredCareerComparisons(t *testing.T) {
	t.Parallel()
	d, err := stats.Load(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	const soldier, mercy = guidname.HeroSoldier76, guidname.HeroMercy
	const shotsMissed = 0x08600000000005F2
	career := map[uint64]map[uint64]float64{
		soldier:   {guidname.StatHeroEliminations: 20, guidname.StatTimePlayed: 200, guidname.StatShotsHit: 30, shotsMissed: 70},
		mercy:     {guidname.StatHeroEliminations: 10, guidname.StatTimePlayed: 400},
		allHeroes: {guidname.StatHeroEliminations: 900},
	}
	r := stats.NewRecord()
	r.PlayAs(soldier)
	all, pages := summaryMessages(d, matchValues{record: r}, guidname.ModeAssault, soldier, nil, newCareerAverages(averageStore(t), career))
	for _, w := range []struct {
		page         jamcodec.Message
		list         string
		stat, format uint64
		value        float32
	}{
		{all, "+0x0", guidname.StatEliminations, 0x08600000000004B0, 0.05},
		{pages[0], "+0x18", guidname.StatEliminations, 0x08600000000004D4, 0.1},
		{pages[0], "+0x0", guidname.StatWeaponAccuracy, guidname.StatWeaponAccuracy, 0.3},
		{pages[0], "+0x0", guidname.StatKillstreakBest, 0, 0},
	} {
		var found bool
		for _, raw := range w.page["+0x78"].(jamcodec.Message)[w.list].([]any) {
			e := raw.(jamcodec.Message)
			if jamcodec.UintAt(e, "+0x0") != w.stat {
				continue
			}
			found = true
			if g, v := jamcodec.UintAt(e, "+0x8"), e["+0x1C"]; g != w.format || v != w.value {
				t.Errorf("stat %X formats %v with %X, want %v with %X", w.stat, v, g, w.value, w.format)
			}
			if jamcodec.UintAt(e, "+0x10") != 0 || e["+0x20"] != float32(0) {
				t.Errorf("stat %X unexpectedly has a career best", w.stat)
			}
		}
		if !found {
			t.Errorf("missing stat %X", w.stat)
		}
	}
}

// A derived stat the match does not keep is computed for the end summary from its operands, as the client computes it: Ana's
// Unscoped Accuracy (0x...411, Unscoped Hits 0x...410 over Unscoped Shots 0x...40F) after 8 shots with 5 hits is 0.625, a
// chain (Weapon Accuracy over a sum) the same, a ratio over nothing is 0, and a value the match keeps is taken as it is.
// Seen in game 2026-11-17: the page showed 0%. Catches: a hero's own ratio sent as 0, or a kept value recomputed.
func TestTheEndSummaryComputesAStatTheMatchDoesNotKeep(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {}, "stats": {
		"0x086000000000040F": {"event": 67, "update": 0, "frame": 3},
		"0x0860000000000410": {"event": 67, "update": 0, "frame": 3},
		"0x0860000000000411": {"event": 68, "derived": 1, "op": 1, "of": "0x0860000000000410", "with": "0x086000000000040F"},
		"0x0860000000000031": {"event": 10, "update": 0, "frame": 3},
		"0x08600000000005F2": {"event": 63, "update": 0, "frame": 3},
		"0x08600000000005F3": {"event": 68, "derived": 1, "op": 3, "of": "0x0860000000000031", "with": "0x08600000000005F2"},
		"0x086000000000002F": {"event": 68, "derived": 1, "op": 1, "of": "0x0860000000000031", "with": "0x08600000000005F3"},
		"0x0860000000000218": {"event": 68, "derived": 1, "op": 1, "of": "0x0860000000000216", "with": "0x0860000000000217"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	record := stats.NewRecordOf(stats.NewTable(store))
	for stat, value := range map[uint64]float64{0x086000000000040F: 8, 0x0860000000000410: 5,
		0x0860000000000031: 5, 0x08600000000005F2: 3, 0x0860000000000064: 0.9} {
		record.Set(stat, value)
	}
	m := matchValues{src: store, record: record}
	for _, w := range []struct {
		name string
		stat uint64
		want float64
	}{
		{"Unscoped Accuracy", 0x0860000000000411, 0.625},
		{"Weapon Accuracy over a sum", 0x086000000000002F, 0.625},
		{"a ratio over nothing", 0x0860000000000218, 0},
		{"a kept value", 0x0860000000000064, 0.9},
		{"a stat the install does not have", 0x0860000000000999, 0},
	} {
		if got := m.of(w.stat); got != w.want {
			t.Errorf("%s: %v, want %v", w.name, got, w.want)
		}
	}
	if got := (matchValues{record: record}).of(0x0860000000000411); got != 0 {
		t.Errorf("without the stat assets: %v, want 0", got)
	}
}

// A ranked match a player drops out of at its start is cancelled (server cancelEarly, Match.Cancel): the player who dropped keeps
// its leaver's result once the drop is final, as one who left by the menu does, and a player the cancel sends home gets none.
// Catches: a match-wide no-result rule that also spared the dropped player who caused the cancel.
func TestACancelSparesThoseStillInItNotTheDropThatCausedIt(t *testing.T) {
	t.Parallel()
	m, p := careerMatch(t)
	pick(m, p, 0, guidname.HeroSoldier76)
	other := &Player{identity: identity{account: 8, name: "B"}}
	other.stats = stats.NewRecordOf(m.statTable)
	other.loadedAt.Set(0)
	m.players = append(m.players, other)
	m.now = 10
	p.dropped, p.gone = true, true // the drop: Leave notes no result yet (leaverResult waits on dropped)
	m.heroTime(p)
	m.leaverResult(p)
	m.Cancel(false)
	other.gone = true // sent home by the cancel
	m.leaverResult(other)
	m.finalDrops()
	got := m.Results()
	if len(got) != 1 || got[0].Account != 7 || !got[0].Left {
		t.Fatalf("results %+v, want the dropped player's leaver result alone", got)
	}
}
