// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"slices"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

func BenchmarkAchievementCareerCheck(b *testing.B) {
	c, p, _ := benchCareer(b, 20)
	table, err := catalog.LoadAchievements(dataDir)
	if err != nil {
		b.Fatal(err)
	}
	rules := NewAchievementRules(table, c.collection, fixedClock)
	b.ReportAllocs()
	for b.Loop() {
		rules.Check(p)
	}
}

// Achievements of the data the tests name.
const (
	reaperUlt      uint64 = 0x0E60000000000002 // Reaper's Death Blossom one: criterion 0x0D80000000001B63, reward spray 0x0760
	reaperCriteria uint64 = 0x0D80000000001B63
	reaperSpray    uint64 = 0x0250000000000760
	wins100        uint64 = 0x0E60000000000156 // 100 games won (0x...099, the sum of 0x...08D over the maps)
	level10        uint64 = 0x0E60000000000157
	level50        uint64 = 0x0E60000000000159
	killstreak     uint64 = 0x0E6000000000015D // a kill streak of 20 in one game (0x...223 of one hero)
	medals50       uint64 = 0x0E60000000000160 // 50 medals (0x...374, the sum of 0x...373 over the heroes)
	unlocksForHero uint64 = 0x0E60000000000162 // 50 unlocks of one hero
	tracerUlt      uint64 = 0x0E6000000000016C // four Pulse Bombs stuck in one game (0x...1C7 of Tracer)
	manyMaps       uint64 = 0x0E60000000000191 // a win on 12 maps (0x...08D on 12 owners)
	friends        uint64 = 0x0E60000000000192 // a game with a friend
)

func newPlayer() *accounts.Profile {
	p := accounts.Default()
	p.Level = 1
	return p
}

func has(p *accounts.Profile, id uint64) bool { _, ok := p.Achievements[guidText(id)]; return ok }

// 28001 lists every achievement of the data as the catalogue and the earned ones with when; with nothing earned it is the
// 1240 bytes of the retail capture's (154 ids). 28002 names one earned.
func TestTheAchievementsListIsTheCatalogueAndWhatIsEarned(t *testing.T) {
	c := newFixture(t).content
	r := c.Achievements
	p := newPlayer()
	body, err := c.schemas.Encode(jamgroups.Achievements, 28001, r.List(p))
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != 1240 {
		t.Errorf("28001 with nothing earned is %d bytes, the retail capture's 1240", len(body))
	}
	r.Apply(p, Feats{Criteria: []uint64{reaperCriteria}, Mode: catalog.ModeQuickPlay})
	list := r.List(p)
	earned := list["+0x78"].([]any)
	if len(earned) != 1 || jamcodec.UintAt(earned[0].(Message), "+0x0") != reaperUlt || earned[0].(Message)["+0x8"] != int64(now) {
		t.Fatalf("earned %v", earned)
	}
	if len(list["+0x90"].([]any)) != 154 {
		t.Errorf("the catalogue lists %d", len(list["+0x90"].([]any)))
	}
	if _, err := c.schemas.Encode(jamgroups.Achievements, 28001, list); err != nil {
		t.Fatal(err)
	}
	popup := Achieved(p, reaperUlt)
	if popup.CRC != jamgroups.Achievements || popup.ID != 28002 {
		t.Fatalf("28002 is %08X/%d", popup.CRC, popup.ID)
	}
	if _, err := c.schemas.Encode(popup.CRC, popup.ID, popup.Value); err != nil {
		t.Fatal(err)
	}
}

// A graph's criterion earns its achievement once and gives its reward once; a criterion of no achievement earns nothing.
func TestACriterionEarnsItsAchievementAndReward(t *testing.T) {
	r := newFixture(t).content.Achievements
	p := newPlayer()
	earned, rewards := r.Apply(p, Feats{Criteria: []uint64{reaperCriteria, 0x0D80000000000001}, Mode: catalog.ModeQuickPlay})
	if !slices.Equal(earned, []uint64{reaperUlt}) || !slices.Equal(rewards, []uint64{reaperSpray}) {
		t.Fatalf("earned %X, rewards %X", earned, rewards)
	}
	if !p.UnlockedGUIDs()[reaperSpray] {
		t.Error("the spray is not in the profile's unlocks")
	}
	if earned, rewards = r.Apply(p, Feats{Criteria: []uint64{reaperCriteria}, Mode: catalog.ModeQuickPlay}); earned != nil || rewards != nil {
		t.Errorf("earned again: %X, %X", earned, rewards)
	}
	// "in Quick or Competitive Play": the same Death Blossom in an arcade card, vs A.I. or with no mode earns nothing
	q := newPlayer()
	for _, mode := range []string{catalog.ModeArcade, catalog.ModeVersusAI, ""} {
		if earned, _ := r.Apply(q, Feats{Criteria: []uint64{reaperCriteria}, Mode: mode}); earned != nil {
			t.Errorf("mode %q earned %X", mode, earned)
		}
	}
	if earned, _ := r.Apply(q, Feats{Criteria: []uint64{reaperCriteria}, Mode: catalog.ModeCompetitive}); !slices.Equal(earned, []uint64{reaperUlt}) {
		t.Errorf("competitive earned %X", earned)
	}
}

// A stat of one game earns from the player's result at its amount, on the hero it names; one below does not, and the
// same number on another hero does not either.
func TestAGameStatEarnsFromTheResult(t *testing.T) {
	r := newFixture(t).content.Achievements
	p := newPlayer()
	bombs := uint64(0x08600000000001C7)
	res := gamehost.Result{Heroes: []gamehost.HeroResult{
		{Hero: guidname.HeroReaper, Totals: map[uint64]float64{bombs: 4}, Bests: map[uint64]float64{guidname.StatKillstreakBest: 19}},
		{Hero: guidname.HeroTracer, Totals: map[uint64]float64{bombs: 3}, Bests: map[uint64]float64{guidname.StatKillstreakBest: 20}},
	}}
	r.Apply(p, Feats{Result: &res, Mode: catalog.ModeArcade})
	if has(p, killstreak) {
		t.Error("an arcade game earned a kill streak of 20 in Quick or Competitive Play")
	}
	r.Apply(p, Feats{Result: &res, Mode: catalog.ModeCompetitive})
	if !has(p, killstreak) || has(p, tracerUlt) {
		t.Errorf("kill streak %v (want true), four Pulse Bombs %v (want false)", has(p, killstreak), has(p, tracerUlt))
	}
	res.Heroes[1].Totals[bombs] = 4
	r.Apply(p, Feats{Result: &res, Mode: catalog.ModeQuickPlay})
	if !has(p, tracerUlt) {
		t.Error("four Pulse Bombs on Tracer did not earn it")
	}
}

// The career's achievements read the career the results filed, in the categories of their modes: 100 games won (the maps'
// wins added up), a win on 12 maps and 50 medals (the heroes' medals added up) all say "in Quick or Competitive Play", so
// Quick Play and the competitive seasons count and Arcade and Play vs A.I. do not. A loss counts as no win. A PvE mode's
// own (Junkenstein's Revenge won with 4 heroes) counts wherever its stat was filed.
func TestTheCareerEarnsItsAchievements(t *testing.T) {
	c := newFixture(t).content
	r, career := c.Achievements, c.Career
	var maps []uint64
	for _, l := range career.stats.Maps {
		if !catalog.AnyOwner(l.Owner) && slices.Contains(l.Stats, guidname.StatMapWins) {
			maps = append(maps, l.Owner)
		}
	}
	if len(maps) < 12 {
		t.Fatalf("%d maps count their wins", len(maps))
	}
	season, _ := career.CareerCategory(guidname.CardQuickPlay, true, false)
	p := newPlayer()
	won := func(category, mapGUID uint64, medals float64) {
		res := gamehost.Result{Outcome: int(accounts.Win), Map: mapGUID, Heroes: []gamehost.HeroResult{
			{Hero: guidname.HeroSoldier76, Totals: map[uint64]float64{guidname.StatMedals: medals}}}}
		career.RecordMatch(p, category, res)
		r.Apply(p, Feats{Result: &res, Mode: categoryMode(category)})
	}
	// Arcade and Play vs A.I.: 100 wins on 12 maps with 50 medals count for none of them
	for i := range 100 {
		won([]uint64{arcadeKey, versusAIKey}[i%2], maps[i%12], 1)
	}
	if has(p, wins100) || has(p, manyMaps) || has(p, medals50) {
		t.Fatal("Arcade and Play vs A.I. counted for Quick or Competitive Play")
	}
	for i := range 99 {
		won([]uint64{quickPlayKey, season}[i%2], maps[i%11], 0)
	}
	if has(p, wins100) || has(p, manyMaps) || has(p, medals50) {
		t.Fatal("earned before the count")
	}
	loss := gamehost.Result{Outcome: int(accounts.Loss), Map: maps[11]}
	career.RecordMatch(p, quickPlayKey, loss)
	r.Apply(p, Feats{Result: &loss, Mode: catalog.ModeQuickPlay})
	if has(p, wins100) || has(p, manyMaps) {
		t.Fatal("a loss counted as a win")
	}
	won(season, maps[11], 50)
	for id, name := range map[uint64]string{wins100: "100 wins", manyMaps: "12 maps", medals50: "50 medals"} {
		if !has(p, id) {
			t.Errorf("%s not earned", name)
		}
	}
	// a career filed before the achievements were kept earns them at the next check (the login)
	q := newPlayer()
	q.Career = p.Career
	if earned, _ := r.Check(q); !slices.Contains(earned, wins100) {
		t.Errorf("the check of the same career earned %X", earned)
	}
	// Junkenstein's Revenge won with 4 different heroes (0x...450 Halloween Wins on 4 heroes), filed in Arcade
	const halloweenWins, fourHeroes uint64 = 0x0860000000000450, 0x0E60000000000199
	pve := newPlayer()
	for _, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroReaper, guidname.HeroTracer, guidname.HeroMercy} {
		pve.CareerLine(arcadeKey, hero).Add(halloweenWins, 1)
	}
	if earned, _ := r.Check(pve); !slices.Contains(earned, fourHeroes) {
		t.Errorf("Junkenstein's Revenge with 4 heroes in Arcade: earned %X", earned)
	}
}

// The standing achievements: the level, 50 unlocks of one hero; and the game played with a friend.
func TestStandingAndFriendAchievements(t *testing.T) {
	r := newFixture(t).content.Achievements
	p := newPlayer()
	if earned, _ := r.Check(p); earned != nil {
		t.Fatalf("a new player earned %X", earned)
	}
	p.Level = 25
	r.Check(p)
	if !has(p, level10) || has(p, level50) {
		t.Errorf("level 25: 10 %v, 50 %v", has(p, level10), has(p, level50))
	}
	var hero uint64
	var given []uint64
	for _, g := range r.collection.heroOf.keys {
		if h, ok := r.collection.HeroOf(g); ok && h != 0 && (hero == 0 || h == hero) && !r.collection.Owns(p, g) {
			hero = h
			given = append(given, g)
		}
	}
	if len(given) < 50 {
		t.Fatalf("the item table has %d unlocks of one hero", len(given))
	}
	for _, g := range given[:49] {
		p.UnlockedItems = append(p.UnlockedItems, guidText(g))
	}
	r.Check(p)
	if has(p, unlocksForHero) {
		t.Fatal("49 unlocks earned it")
	}
	p.UnlockedItems = append(p.UnlockedItems, guidText(given[49]))
	r.Check(p)
	if !has(p, unlocksForHero) {
		t.Error("50 unlocks of one hero did not earn it")
	}
	r.Apply(p, Feats{Result: &gamehost.Result{}, Friend: true, Mode: catalog.ModeVersusAI})
	if has(p, friends) {
		t.Error("a Play vs A.I. game with a friend earned the Quick or Competitive Play one")
	}
	r.Apply(p, Feats{Result: &gamehost.Result{}, Friend: true, Mode: catalog.ModeQuickPlay})
	if !has(p, friends) {
		t.Error("a game with a friend did not earn it")
	}
}

// The career profile (20807) carries the viewed profile's earned achievements at +0x110, in the entry form 28001 uses.
func TestTheCareerProfileCarriesTheEarnedAchievements(t *testing.T) {
	c := newFixture(t).content
	p := newPlayer()
	c.Achievements.Apply(p, Feats{Criteria: []uint64{reaperCriteria}, Mode: catalog.ModeQuickPlay})
	full := c.Career.Profile(p, identity, nil, true)[0]
	if _, err := c.schemas.Encode(full.CRC, full.ID, full.Value); err != nil {
		t.Fatal(err)
	}
	got := full.Value["+0x90"].(Message)["+0x110"].([]any)
	if len(got) != 1 || jamcodec.UintAt(got[0].(Message), "+0x0") != reaperUlt {
		t.Fatalf("20807 +0x110 lists %v", got)
	}
}
