// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"encoding/json"
	"strconv"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
)

// A match's career numbers go into the profile and back out in its stat categories: the totals each hero's career list counts
// add up, a best keeps the highest and a lowest the lowest, a stat no list names is left out, the map gets its own lines (kept,
// not shown), and All modes stays empty: the client adds the categories up itself.
func TestAMatchGoesIntoTheCareer(t *testing.T) {
	t.Parallel()
	c := newFixture(t).content.Career
	const soldier, mercy, hanamura, notCounted = guidname.HeroSoldier76, guidname.HeroMercy, guidname.MapTempleOfAnubis, guidname.StatEliminations
	const mostInLife, gamesPlayed, eliminations, fastestGun = guidname.StatEliminationsMostInLife, guidname.StatGamesPlayed, guidname.StatHeroEliminations, 0x0860000000000525
	match := gamehost.Result{Card: guidname.CardQuickPlay, Map: hanamura, Outcome: int(accounts.Win), Heroes: []gamehost.HeroResult{
		{Hero: soldier, Totals: map[uint64]float64{guidname.StatTimePlayed: 300, eliminations: 4, gamesPlayed: 1, notCounted: 4},
			Bests: map[uint64]float64{mostInLife: 3}},
		{Hero: mercy, Totals: map[uint64]float64{guidname.StatTimePlayed: 60}, Lowest: map[uint64]float64{fastestGun: 2}},
	}}
	category, ok := c.CareerCategory(match.Card, false, false)
	if !ok || category != quickPlayKey {
		t.Fatalf("category %d %v, want Quick Play", category, ok)
	}
	p := accounts.New()
	c.RecordMatch(p, category, match)
	match.Heroes[0].Bests[mostInLife] = 2
	match.Heroes[1].Lowest[fastestGun] = 5
	match.Outcome = int(accounts.Loss)
	c.RecordMatch(p, category, match)

	value := func(owner, stat uint64) float64 { return p.Career["1"][guid.Format(owner)][guid.Format(stat)] }
	for _, w := range []struct {
		name        string
		owner, stat uint64
		want        float64
	}{
		{"time played", soldier, guidname.StatTimePlayed, 600}, {"eliminations", soldier, eliminations, 8},
		{"games", soldier, gamesPlayed, 2}, {"most in life", soldier, mostInLife, 3}, {"Mercy's time", mercy, guidname.StatTimePlayed, 120},
		{"not in the list", soldier, notCounted, 0}, {"map entered", hanamura, guidname.StatMapEnters, 2}, {"map won", hanamura, guidname.StatMapWins, 1},
	} {
		if got := value(w.owner, w.stat); got != w.want {
			t.Errorf("%s: %v, want %v", w.name, got, w.want)
		}
	}
	if counts := c.lists[mercy]; counts[fastestGun] {
		if got := value(mercy, fastestGun); got != 2 {
			t.Errorf("lowest: %v, want 2", got)
		}
	}

	keys := map[uint64][]any{}
	for _, cat := range c.Stats(p) {
		m := cat.(Message)
		keys[m["+0x18"].(uint64)] = m["+0x0"].([]any)
	}
	if len(keys[allModes]) != 0 {
		t.Errorf("All modes carries %d heroes, want none", len(keys[allModes]))
	}
	if quick := keys[quickPlayKey]; len(quick) != 2 {
		t.Fatalf("Quick Play: %d owners, want the 2 heroes (the map is kept, not shown)", len(quick))
	}
	running := uint64(c.ranked.Current().Number)<<16 | seasonKeyKind
	if _, ok := keys[running]; !ok {
		t.Errorf("no running season category %#x", running)
	}
}

func TestCompetitiveCareerReadsEachStoredPoolOnce(t *testing.T) {
	t.Parallel()
	c := newFixture(t).content.Career
	p := accounts.New()
	const ana = guidname.HeroAna
	running := uint64(c.ranked.Current().Number)<<16 | seasonKeyKind
	previous := running - 1<<16
	p.CareerLine(running, ana).Add(guidname.StatTimePlayed, 100)
	p.CareerLine(running|seasonKeyFlag, ana).Add(guidname.StatTimePlayed, 20)
	p.CareerLine(previous, ana).Add(guidname.StatTimePlayed, 50)
	got := map[uint64]float64{}
	for _, row := range c.Stats(p) {
		category := row.(Message)
		for _, owner := range category["+0x0"].([]any) {
			hero := owner.(Message)
			if hero["+0x18"].(uint64) != ana {
				continue
			}
			for _, value := range hero["+0x0"].([]any) {
				stat := value.(Message)
				if stat["+0x0"].(uint64) == guidname.StatTimePlayed {
					got[category["+0x18"].(uint64)] = stat["+0x8"].(float64)
				}
			}
		}
	}
	if len(got) != 3 || got[running] != 100 || got[running|seasonKeyFlag] != 20 || got[previous] != 50 {
		t.Errorf("Career seconds by pool = %#v, want the three stored rows and no duplicate", got)
	}
}

func TestCareerAccuracyKeepsShotCountsAndMatchBestFractions(t *testing.T) {
	t.Parallel()
	c := newFixture(t).content.Career
	const scopedHits, scopedShots, scopedBest = 0x0860000000000216, 0x0860000000000217, 0x0860000000000378
	const unscopedShots, unscopedHits, unscopedBest = 0x086000000000040F, 0x0860000000000410, 0x0860000000000415
	const shotMisses = 0x08600000000005F2
	const multikills, multikillBest = 0x0860000000000345, 0x0860000000000346
	const enemiesSlept, enemiesSleptAvg10 = 0x0860000000000412, 0x08600000000004C5
	p := accounts.New()
	// Legacy bests stored hit counts, including the ambiguous value 1.
	if err := json.Unmarshal([]byte(`{"career":{"1":{"0x02E000000000013B":{
		"0x0860000000000216":69,"0x0860000000000217":150,"0x0860000000000378":69,
		"0x086000000000040F":25,"0x0860000000000410":12,"0x0860000000000415":1,
		"0x0860000000000345":1,"0x0860000000000346":3
	}}}}`), p); err != nil {
		t.Fatal(err)
	}
	for _, h := range []gamehost.HeroResult{
		{Hero: guidname.HeroAna, Totals: map[uint64]float64{
			scopedHits: 1, scopedShots: 2, unscopedHits: 3, unscopedShots: 4,
			guidname.StatShotsFired: 6, guidname.StatShotsHit: 4, shotMisses: 2,
			enemiesSlept: 1, guidname.StatTimePlayed: 60,
		}, Bests: map[uint64]float64{scopedBest: 0.5, unscopedBest: 0.75, guidname.StatWeaponAccuracyBest: 2.0 / 3}},
		{Hero: guidname.HeroAna, Totals: map[uint64]float64{
			scopedHits: 2, scopedShots: 8, unscopedHits: 1, unscopedShots: 4,
			guidname.StatShotsFired: 12, guidname.StatShotsHit: 3, shotMisses: 9,
			enemiesSlept: 2, guidname.StatTimePlayed: 240,
		}, Bests: map[uint64]float64{scopedBest: 0.25, unscopedBest: 0.25, guidname.StatWeaponAccuracyBest: 0.25}},
	} {
		c.RecordMatch(p, quickPlayKey, gamehost.Result{Heroes: []gamehost.HeroResult{h}})
	}
	want := map[uint64]float64{
		scopedHits: 72, scopedShots: 160, scopedBest: 0.5,
		unscopedHits: 16, unscopedShots: 33, unscopedBest: 0.75,
		guidname.StatShotsFired: 18, guidname.StatShotsHit: 7, shotMisses: 11, guidname.StatWeaponAccuracyBest: 2.0 / 3,
		multikills: 1, multikillBest: 3,
		enemiesSlept: 3, guidname.StatTimePlayed: 300,
	}
	profile := c.Profile(p, Identity{}, nil, true)[0].Value["+0x90"].(Message)
	rules := c.ModeRules(p)
	for _, payload := range []struct {
		name       string
		categories []any
	}{
		{"profile +0xB0", profile["+0xB0"].([]any)},
		{"profile +0xC8", profile["+0xC8"].([]any)},
		{"mode rules +0x78", rules["+0x78"].([]any)},
		{"mode rules +0xA8", rules["+0xA8"].([]any)},
	} {
		got := map[uint64]float64{}
		for _, v := range payload.categories {
			category := v.(Message)
			if category["+0x18"].(uint64) != quickPlayKey {
				continue
			}
			for _, entry := range category["+0x0"].([]any) {
				hero := entry.(Message)
				if hero["+0x18"].(uint64) != guidname.HeroAna {
					continue
				}
				for _, value := range hero["+0x0"].([]any) {
					stat := value.(Message)
					got[stat["+0x0"].(uint64)] = stat["+0x8"].(float64)
				}
			}
		}
		for id, value := range want {
			if got[id] != value {
				t.Errorf("%s stat %#x = %v, want %v", payload.name, id, got[id], value)
			}
		}
		for _, derived := range []uint64{guidname.StatWeaponAccuracy, 0x0860000000000218, 0x0860000000000411, enemiesSleptAvg10} {
			if _, present := got[derived]; present {
				t.Errorf("%s sent derived stat %#x", payload.name, derived)
			}
		}
	}
}

// A leaver's result files its career numbers and the map's leave, no win.
func TestALeaversMatchGoesIntoTheCareer(t *testing.T) {
	t.Parallel()
	c := newFixture(t).content.Career
	const soldier, hanamura, gamesPlayed = guidname.HeroSoldier76, guidname.MapTempleOfAnubis, guidname.StatGamesPlayed
	p := accounts.New()
	c.RecordMatch(p, arcadeKey, gamehost.Result{Card: 0x0630000000000001, Map: hanamura, Left: true, Heroes: []gamehost.HeroResult{
		{Hero: soldier, Totals: map[uint64]float64{guidname.StatTimePlayed: 30, gamesPlayed: 1}}}})
	line := p.Career["4"]
	if line[guid.Format(soldier)][guid.Format(gamesPlayed)] != 1 || line[guid.Format(hanamura)][guid.Format(guidname.StatGameLeaves)] != 1 ||
		line[guid.Format(hanamura)][guid.Format(guidname.StatMapWins)] != 0 {
		t.Errorf("leaver's career %v", line)
	}
}

// The category of a match: none without a card, the running season's for a competitive card, Play vs A.I. for an AI card,
// Quick Play for its two cards, Arcade for any other.
func TestTheCareerCategoryOfAMatch(t *testing.T) {
	t.Parallel()
	c := newFixture(t).content.Career
	current := c.ranked.Current()
	season := uint64(current.Number)<<16 | seasonKeyKind
	previous := c.ranked.Seasons[current.Number-1]
	pastSeason := uint64(previous.Number)<<16 | seasonKeyKind
	for _, w := range []struct {
		card       uint64
		ranked, ai bool
		want       uint64
		counts     bool
	}{
		{0, false, false, 0, false}, {guidname.CardQuickPlay, false, false, quickPlayKey, true},
		{0x063000000000006D, false, false, quickPlayKey, true}, {guidname.CardPlayVsAIAILevel1, false, true, versusAIKey, true},
		{0x0630000000000001, false, false, arcadeKey, true}, {guidname.CardQuickPlay, true, false, season, true},
		{current.Card, true, false, season, true}, {current.OpenCard, true, false, season, true},
		{previous.Card, true, false, pastSeason, true}, {previous.OpenCard, true, false, pastSeason, true},
	} {
		if got, ok := c.CareerCategory(w.card, w.ranked, w.ai); got != w.want || ok != w.counts {
			t.Errorf("card %#x ranked %v AI %v: %#x %v, want %#x %v", w.card, w.ranked, w.ai, got, ok, w.want, w.counts)
		}
	}
}

// The career a match starts with is the profile's in the category the match counts in: the heroes' lines and the all-heroes
// one, not a map's and not another category's; none for a match without a card, nor for a profile with nothing in it.
func TestTheCareerBeforeAMatchIsItsCategorys(t *testing.T) {
	t.Parallel()
	c := newFixture(t).content.Career
	const soldier, all, hanamura, gamesPlayed, mostInGame = 0x02E000000000006E, 0x02E00000FFFFFFFF, 0x080000000000005B,
		0x0860000000000038, 0x08600000000002DB
	const quickPlay, arcade = 0x06300000000000ED, 0x0630000000000001
	p := accounts.New()
	if got := c.Before(p, quickPlay, false, false); got != nil {
		t.Errorf("an empty career gives %v, want nil", got)
	}
	c.RecordMatch(p, quickPlayKey, gamehost.Result{Map: hanamura, Heroes: []gamehost.HeroResult{
		{Hero: soldier, Totals: map[uint64]float64{gamesPlayed: 1, guidname.StatTimePlayed: 300}}}})
	c.RecordMatch(p, arcadeKey, gamehost.Result{Heroes: []gamehost.HeroResult{{Hero: soldier, Totals: map[uint64]float64{gamesPlayed: 1}}}})
	p.CareerLine(quickPlayKey, all).Max(mostInGame, 4)
	p.CareerLine(quickPlayKey, soldier).Add(gamesPlayed, 1)

	got := c.Before(p, quickPlay, false, false)
	if len(got) != 2 || got[soldier][gamesPlayed] != 2 || got[soldier][guidname.StatTimePlayed] != 300 || got[all][mostInGame] != 4 {
		t.Errorf("Quick Play career %v, want Soldier's 2 games and 300 s and the all-heroes best, no map", got)
	}
	if got := c.Before(p, arcade, false, false); len(got) != 1 || got[soldier][gamesPlayed] != 1 {
		t.Errorf("Arcade career %v, want its one game", got)
	}
	if got := c.Before(p, 0, false, false); got != nil {
		t.Errorf("a match without a card gives %v, want nil", got)
	}
	if got := c.Before(p, quickPlay, true, false); got != nil {
		t.Errorf("a competitive match gives %v, want nil (no season played)", got)
	}
}

// benchCareer is a match of three heroes with up to perHero of the stats their career lists count (0: every one), and a
// profile that played every hero in two categories with them.
func benchCareer(b *testing.B, perHero int) (*CareerMessages, *accounts.Profile, []gamehost.HeroResult) {
	b.Helper()
	items, err := catalog.LoadItems(dataDir)
	if err != nil {
		b.Fatal(err)
	}
	schemas, err := readSchemas()
	if err != nil {
		b.Fatal(err)
	}
	all, err := New(schemas, items, fixedClock, firstPick, dataDir)
	if err != nil {
		b.Fatal(err)
	}
	c := all.Career
	var match []gamehost.HeroResult
	for _, l := range c.stats.Heroes {
		h := gamehost.HeroResult{Hero: l.Owner, Totals: map[uint64]float64{}}
		for i, id := range l.Stats {
			if perHero == 0 || i < perHero {
				h.Totals[id] = 3
			}
		}
		h.Totals[guidname.StatTimePlayed] = 200
		match = append(match, h)
	}
	p := accounts.New()
	c.RecordMatch(p, quickPlayKey, gamehost.Result{Heroes: match})
	c.RecordMatch(p, versusAIKey, gamehost.Result{Heroes: match})
	return c, p, match[:3]
}

// The lobby's cost of a match result's career (under its state lock, once a player a match) and of the career's categories
// (twice at login, 27202 and 20807, and once a career profile request): a match's record counts about 20 stats of a hero
// (its board's and the time, games and shots), so "typical" is a career of every hero with 20 each; "every" fills all of
// every list (202 stats a hero), which no match does.
func BenchmarkCareerRecordMatch(b *testing.B) {
	c, p, match := benchCareer(b, 20)
	b.ReportAllocs()
	for b.Loop() {
		c.RecordMatch(p, quickPlayKey, gamehost.Result{Card: guidname.CardQuickPlay, Map: guidname.MapTempleOfAnubis, Heroes: match})
	}
}

func BenchmarkCareerStats(b *testing.B) {
	for _, w := range []struct {
		name    string
		perHero int
	}{{"typical", 20}, {"every", 0}} {
		b.Run(w.name, func(b *testing.B) {
			c, p, _ := benchCareer(b, w.perHero)
			b.ReportAllocs()
			for b.Loop() {
				c.Stats(p)
			}
		})
	}
}

func BenchmarkCareerBefore(b *testing.B) {
	c, p, _ := benchCareer(b, 20)
	for season := uint64(1); season <= 32; season++ {
		p.Career[strconv.FormatUint(season<<16|seasonKeyKind, 10)] = p.Career["1"]
	}
	b.ReportAllocs()
	for b.Loop() {
		c.Before(p, guidname.CardQuickPlay, false, false)
	}
}

func TestCareerBeforeReadsLegacyDecimalCategoryKeys(t *testing.T) {
	t.Parallel()
	c := newFixture(t).content.Career
	p := accounts.New()
	if err := json.Unmarshal([]byte(`{"career":{"01":{"0x02E000000000006E":{"0x0860000000000021":360}}}}`), p); err != nil {
		t.Fatal(err)
	}
	got := c.Before(p, guidname.CardQuickPlay, false, false)
	if got[guidname.HeroSoldier76][guidname.StatTimePlayed] != 360 {
		t.Fatalf("career before Quick Play = %v, want the legacy category's six minutes", got)
	}
}

// The running season's Matches Won is the career's own wins plus only the profile's queue wins (Wins) the career does not
// hold: a won match filed into the career counts in both, and must show once.
func TestASeasonsWinsCountOnce(t *testing.T) {
	t.Parallel()
	c := newFixture(t).content.Career
	soldier := uint64(guidname.HeroSoldier76) // a damage hero
	running := uint64(c.ranked.Current().Number)<<16 | seasonKeyKind
	won := func(p *accounts.Profile) float64 {
		var sum float64
		for _, cat := range c.Stats(p) {
			m := cat.(Message)
			if m["+0x18"].(uint64) != running {
				continue
			}
			for _, h := range m["+0x0"].([]any) {
				for _, st := range h.(Message)["+0x0"].([]any) {
					if s := st.(Message); s["+0x0"].(uint64) == guidname.StatMatchesWon {
						sum += s["+0x8"].(float64)
					}
				}
			}
		}
		return sum
	}
	p := accounts.New()
	p.Matches, p.Wins = map[string]int{"damage": 5}, map[string]int{"damage": 3}
	if got := won(p); got != 3 {
		t.Fatalf("no career: %v wins in the season, want the profile's 3", got)
	}
	c.RecordMatch(p, running, gamehost.Result{Ranked: true, Outcome: int(accounts.Win), Heroes: []gamehost.HeroResult{
		{Hero: soldier, Totals: map[uint64]float64{guidname.StatTimePlayed: 600, guidname.StatGamesPlayed: 1, guidname.StatMatchesWon: 1}}}})
	c.RecordMatch(p, running, gamehost.Result{Ranked: true, Outcome: int(accounts.Win), Heroes: []gamehost.HeroResult{
		{Hero: soldier, Totals: map[uint64]float64{guidname.StatTimePlayed: 600, guidname.StatGamesPlayed: 1, guidname.StatMatchesWon: 1}}}})
	if got := won(p); got != 3 {
		t.Fatalf("2 won matches in the career and 3 queue wins: %v wins, want 3 (2 + the 1 the career lacks)", got)
	}
	p.Wins["damage"] = 2
	if got := won(p); got != 2 {
		t.Fatalf("2 won matches in the career and 2 queue wins: %v wins, want 2", got)
	}
	p.RatedSeason = c.ranked.Current().Number - 1
	p.Wins["damage"], p.Matches["damage"] = 7, 10
	if got := won(p); got != 2 {
		t.Fatalf("2 wins in the current career and 7 wins from a previous rating season: %v current wins, want 2", got)
	}
}
