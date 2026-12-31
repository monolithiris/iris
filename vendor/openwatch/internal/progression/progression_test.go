// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package progression

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

// Achievements of the data the tests name (content/achievements_test.go has what each is).
const (
	reaperUlt      uint64 = 0x0E60000000000002
	reaperCriteria uint64 = 0x0D80000000001B63
	wins100        uint64 = 0x0E60000000000156
	level10        uint64 = 0x0E60000000000157
	level25        uint64 = 0x0E60000000000158
	killstreak     uint64 = 0x0E6000000000015D
)

const dataDir = "../../data"

var day = time.Unix(1_800_000_000, 0)

func newRules(t *testing.T) (Rules, *content.Content) {
	t.Helper()
	items, err := catalog.LoadItems(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dataDir + "/schemas_174.json")
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	c, err := content.New(schemas, items, func() float64 { return 1_800_000_000 }, func(int) int { return 0 }, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	return New(c), c
}

func newPlayer() *accounts.Profile {
	p := accounts.Default()
	p.Level = 1
	return p
}

func has(p *accounts.Profile, id uint64) bool { _, ok := p.Achievements[guid.Format(id)]; return ok }

// win is a won Quick Play match on Eichenwalde of its own id, played on Reaper.
func win(n int64) gamehost.Result {
	return gamehost.Result{Account: 1, Match: gamehost.MatchID{n, 7}, Outcome: int(accounts.Win), Played: 300,
		Card: guidname.CardQuickPlay, Map: guidname.MapEichenwalde, Heroes: []gamehost.HeroResult{{Hero: guidname.HeroReaper,
			Totals: map[uint64]float64{guidname.StatTimePlayed: 300}}}}
}

func snapshot(t *testing.T, p *accounts.Profile) string {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestLateRatedResultCanSettleTheStoredPastSeasonBeforeTheNextRoll(t *testing.T) {
	t.Parallel()
	r, c := newRules(t)
	const oldNumber = 31
	old, current := c.Ranked.Seasons[oldNumber], c.Ranked.Current()
	p := newPlayer()
	p.RatedSeason, p.CompPoints = oldNumber, 100
	p.Matches["open"], p.Wins["open"] = 9, 5
	p.Placements = map[string][]int{"open": {1, 3, 1, 3, 1, 1, 1, 1, 1}}
	game := func(n int64, card uint64, outcome int) (Report, Context) {
		result := win(n)
		result.Card, result.Ranked, result.Outcome, result.NoXP = card, true, outcome, true
		return OfResult(result), Context{Now: day, Rated: &content.RatedSeat{Key: "open", Card: card, Mine: 2300, Theirs: 2300}}
	}
	oldResult, oldCtx := game(31, old.OpenCard, int(accounts.Win))
	if o := r.Apply(p, oldResult, oldCtx); o.Rating != nil || !o.CompPointsChanged {
		t.Errorf("past-season game published a current rating or lost its currency: %+v", o)
	}
	if p.RatedSeason != oldNumber || p.Matches["open"] != 10 || p.Wins["open"] != 6 || len(p.Placements["open"]) != 10 ||
		p.Placements["open"][9] != content.PlacementWin || p.Ratings["open"] == 0 || p.CompPoints != 115 {
		t.Errorf("the still-saved season did not settle: season %d, matches %v, wins %v, placements %v, ratings %v, points %d",
			p.RatedSeason, p.Matches, p.Wins, p.Placements, p.Ratings, p.CompPoints)
	}
	before := snapshot(t, p)
	if o := r.Apply(p, oldResult, oldCtx); !o.Repeat || snapshot(t, p) != before {
		t.Error("retry changed the saved past season")
	}
	currentResult, currentCtx := game(32, current.OpenCard, int(accounts.Draw))
	if o := r.Apply(p, currentResult, currentCtx); o.Rating == nil || !o.Rating.Placement {
		t.Errorf("the first current-season game did not give a new placement: %+v", o)
	}
	if p.RatedSeason != current.Number || p.Matches["open"] != 1 || p.Wins["open"] != 0 ||
		!slices.Equal(p.Placements["open"], []int{content.PlacementDraw}) || p.Ratings["open"] != 0 || p.CompPoints != 120 {
		t.Errorf("the current season did not roll normally: season %d, matches %v, wins %v, placements %v, ratings %v, points %d",
			p.RatedSeason, p.Matches, p.Wins, p.Placements, p.Ratings, p.CompPoints)
	}
	after := snapshot(t, p)
	if o := r.Apply(p, oldResult, oldCtx); !o.Repeat || snapshot(t, p) != after {
		t.Error("past result retry changed the current season after the roll")
	}
}

func TestACompletedCombatAFKMatchRecordsAResultWithZeroXP(t *testing.T) {
	r, c := newRules(t)
	p := newPlayer()
	p.Experience = 200
	res := win(1)
	if err := json.Unmarshal([]byte(`{"no_xp":true}`), &res); err != nil {
		t.Fatal(err)
	}
	o := r.Apply(p, OfResult(res), Context{Now: day, Passes: true, PassPool: guidname.IdentifierPoolQuickPlay})
	if !o.Paid || o.Gain != 0 || o.FirstWin || p.FirstWinDay != 0 || p.Experience != 200 {
		t.Fatalf("paid %v gain %d first win %v first-win day %d experience %d, want no XP and a summary",
			o.Paid, o.Gain, o.FirstWin, p.FirstWinDay, p.Experience)
	}
	if !o.Filed || !o.LeaveHistory || o.Left || o.Passes != content.PassesFor(accounts.Win) || !Resulted(p, res.Match) {
		t.Fatalf("ordinary completed result not recorded: %+v", o)
	}
	if !slices.ContainsFunc(o.Messages(c, p), func(m content.Msg) bool { return m.ID == 24304 }) {
		t.Fatal("the zero-XP summary was not sent")
	}
}

// The order: the experience comes before the achievements, so a level the result gives earns its achievement in that same
// result, with the box of the level, and the client is told in the order 24304, 20813, then 28002 and the rewards.
func TestALevelTheResultGivesEarnsItsAchievementInTheSameResult(t *testing.T) {
	r, c := newRules(t)
	p := newPlayer()
	p.Level, p.Experience = 9, accounts.LevelCost(9)-10
	o := r.Apply(p, OfResult(win(1)), Context{Now: day})
	if p.Level != 10 || !o.Paid || len(o.Boxes) != 1 || o.LevelBefore != 9 {
		t.Fatalf("level %d, paid %v, %d boxes, before %d", p.Level, o.Paid, len(o.Boxes), o.LevelBefore)
	}
	if !slices.Contains(o.Earned, level10) || !has(p, level10) {
		t.Fatalf("earned %X", o.Earned)
	}
	if !o.Filed || !o.LeaveHistory || p.LeftGames != 0 || !o.Changed {
		t.Fatalf("filed %v, leave history %v (%#x), changed %v", o.Filed, o.LeaveHistory, p.LeftGames, o.Changed)
	}
	var order []uint32
	for _, m := range o.Messages(c, p) {
		order = append(order, m.ID)
	}
	want := []uint32{24304, 20813}
	for range o.Earned {
		want = append(want, 28002)
	}
	if len(order) < len(want) || !slices.Equal(order[:len(want)], want) {
		t.Fatalf("messages %v, want %v and the rewards", order, want)
	}
	for _, id := range order[len(want):] {
		if id != 24301 && id != 24901 {
			t.Fatalf("messages %v: %d after the notices", order, id)
		}
	}
}

// The career comes before the achievements: the hundredth won match earns 100 games won in its own result, not the next one.
func TestTheHundredthWinEarnsItsAchievementInItsOwnResult(t *testing.T) {
	r, _ := newRules(t)
	p := newPlayer()
	for i := int64(1); i <= 100; i++ {
		o := r.Apply(p, OfResult(win(i)), Context{Now: day})
		if got := slices.Contains(o.Earned, wins100); got != (i == 100) {
			t.Fatalf("result %d earned 100 wins: %v", i, got)
		}
	}
}

// A leaver's result files its career and earns what it met, but pays no experience and leaves the leave history to the
// leave, which counts once and not after the match's result.
func TestALeaversResultFilesItsCareerAndTheLeaveCountsOnce(t *testing.T) {
	r, _ := newRules(t)
	p := newPlayer()
	res := win(1)
	res.Left, res.Outcome = true, int(accounts.Loss)
	res.Heroes[0].Bests = map[uint64]float64{guidname.StatKillstreakBest: 20}
	o := r.Apply(p, OfResult(res), Context{Now: day})
	if !o.Filed || o.Paid || o.LeaveHistory || p.Level != 1 || p.Experience != 0 || len(p.Career) == 0 {
		t.Fatalf("filed %v, paid %v, leave history %v, level %d, experience %d, career %v", o.Filed, o.Paid, o.LeaveHistory,
			p.Level, p.Experience, p.Career)
	}
	if !slices.Contains(o.Earned, killstreak) {
		t.Fatalf("earned %X", o.Earned)
	}
	leave := Report{Match: res.Match, LeftEarly: true, Card: res.Card}
	if o := r.Apply(p, leave, Context{Now: day}); !o.Left || !o.LeaveHistory || p.LeftGames != 1 {
		t.Fatalf("the leave: %+v, history %#x", o, p.LeftGames)
	}
	if o := r.Apply(p, leave, Context{Now: day}); !o.Repeat || o.Changed || p.LeftGames != 1 {
		t.Fatalf("the leave again: %+v, history %#x", o, p.LeftGames)
	}
	done := win(2)
	r.Apply(p, OfResult(done), Context{Now: day})
	if o := r.Apply(p, OfLeave(gamehost.Left{Match: done.Match, Card: done.Card}), Context{Now: day}); !o.Repeat || p.LeftGames != 0b10 {
		t.Fatalf("a leave after the result: %+v, history %#x", o, p.LeftGames)
	}
	if o := r.Apply(p, OfLeave(gamehost.Left{Match: gamehost.MatchID{9, 9}}), Context{Now: day}); o.Changed || p.LeftGames != 0b10 {
		t.Fatalf("a leave of a match without a card: %+v, history %#x", o, p.LeftGames)
	}
}

// A custom game (and the Practice Range: no card) files no career and earns no achievement of its numbers; it pays its
// experience under the daily limit and stays out of the leave history.
func TestACustomGameFilesNoCareerAndEarnsNothing(t *testing.T) {
	r, _ := newRules(t)
	p := newPlayer()
	res := win(1)
	res.Card = 0
	res.Heroes[0].Bests = map[uint64]float64{guidname.StatKillstreakBest: 20}
	o := r.Apply(p, OfResult(res), Context{Now: day, Custom: true})
	if o.Filed || len(o.Earned) > 0 || len(p.Career) > 0 || has(p, killstreak) {
		t.Fatalf("filed %v, earned %X, career %v", o.Filed, o.Earned, p.Career)
	}
	if !o.Paid || o.Gain == 0 || p.CustomXP != o.Gain || o.LeaveHistory || p.LeftGames != 0 {
		t.Fatalf("paid %v, gain %d, custom %d, leave history %v", o.Paid, o.Gain, p.CustomXP, o.LeaveHistory)
	}
}

// The Tutorial's result only marks the Tutorial done, once: no experience, no career, no leave history.
func TestTheTutorialsResultOnlyMarksItDone(t *testing.T) {
	r, c := newRules(t)
	p := newPlayer()
	p.TutorialOffered, p.TutorialDone = false, false
	res := gamehost.Result{Account: 1, Match: gamehost.MatchID{1, 1}, Tutorial: true, Played: 600}
	o := r.Apply(p, OfResult(res), Context{Now: day})
	if !o.Tutorial || !o.Changed || o.Paid || o.Filed || o.LeaveHistory || !p.TutorialDone || !p.TutorialOffered {
		t.Fatalf("%+v, flags %v %v", o, p.TutorialOffered, p.TutorialDone)
	}
	if p.Level != 1 || p.Experience != 0 || p.LeftGames != 0 || len(p.Career) > 0 {
		t.Fatalf("level %d, experience %d, history %#x, career %v", p.Level, p.Experience, p.LeftGames, p.Career)
	}
	var ids []uint32
	for _, m := range o.Messages(c, p) {
		ids = append(ids, m.ID)
	}
	if !slices.Equal(ids, []uint32{24300, 20812}) {
		t.Fatalf("messages %v", ids)
	}
	if o := r.Apply(p, OfResult(res), Context{Now: day}); !o.TutorialAgain || o.Changed || len(o.Messages(c, p)) > 0 {
		t.Fatalf("again: %+v", o)
	}
}

// The same result taken twice (a repeat, a restart that sends it again) changes nothing the second time; the profile keeps
// only the last reports.
func TestTheSameResultTwiceChangesNothing(t *testing.T) {
	r, c := newRules(t)
	p := newPlayer()
	r.Apply(p, OfResult(win(1)), Context{Now: day})
	before := snapshot(t, p)
	o := r.Apply(p, OfResult(win(1)), Context{Now: day})
	if !o.Repeat || o.Changed || len(o.Messages(c, p)) > 0 || snapshot(t, p) != before {
		t.Fatalf("the repeat: %+v", o)
	}
	for i := int64(2); i <= 50; i++ {
		r.Apply(p, OfResult(win(i)), Context{Now: day})
	}
	if len(p.Reported) != accounts.ReportsKept || p.HasReported(key(win(1).Match, keyResult)) || !p.HasReported(key(win(50).Match, keyResult)) {
		t.Fatalf("kept %d reports: %v", len(p.Reported), p.Reported)
	}
}

// A criteria-only report (met during the match) earns its achievement once; the second time it earns nothing and changes
// nothing, and it keeps no report key.
func TestACriterionEarnsOnce(t *testing.T) {
	r, c := newRules(t)
	p := newPlayer()
	rep := OfProgress(gamehost.Progress{Account: 1, Match: gamehost.MatchID{1, 1}, Criteria: []uint64{reaperCriteria},
		Card: guidname.CardQuickPlay})
	o := r.Apply(p, rep, Context{Now: day})
	if !slices.Equal(o.Earned, []uint64{reaperUlt}) || !o.Changed || o.Paid || o.Filed || len(p.Reported) > 0 {
		t.Fatalf("%+v, reported %v", o, p.Reported)
	}
	msgs := o.Messages(c, p)
	if len(msgs) != 2 || msgs[0].CRC != jamgroups.Achievements || msgs[0].ID != 28002 {
		t.Fatalf("messages %+v", msgs)
	}
	before := snapshot(t, p)
	if o := r.Apply(p, rep, Context{Now: day}); len(o.Earned) > 0 || o.Changed || snapshot(t, p) != before {
		t.Fatalf("again: %+v", o)
	}
}

// The modifiers come from the context: a party's group bonus is a fifth more, a chronic leaver keeps a quarter.
func TestTheContextsModifiersChangeThePay(t *testing.T) {
	r, _ := newRules(t)
	plain, grouped, leaver := newPlayer(), newPlayer(), newPlayer()
	leaver.LeftGames = 0xFF // 8 of 20 left: a chronic leaver
	base := r.Apply(plain, OfResult(win(1)), Context{Now: day}).Gain
	if o := r.Apply(grouped, OfResult(win(1)), Context{Now: day, Grouped: true}); o.Gain != base+base/5 || !o.Notices.Group {
		t.Fatalf("grouped %d of %d, notices %+v", o.Gain, base, o.Notices)
	}
	if o := r.Apply(leaver, OfResult(win(1)), Context{Now: day}); o.Gain != base-base*3/4 {
		t.Fatalf("leaver %d of %d", o.Gain, base)
	}
}

// A level the experience of a custom game gives earns its achievement in that result, though the game files no career and
// earns nothing of its numbers; a change to the profile outside a match (OfProfile: an operator's level, items given, a box
// opened, a purchase) earns what the profile then meets, once, and keeps no report key.
func TestALevelOrUnlocksFromAnyPathEarnTheirAchievements(t *testing.T) {
	r, c := newRules(t)
	p := newPlayer()
	p.Level, p.Experience = 9, accounts.LevelCost(9)-10
	res := win(1)
	res.Card = 0
	o := r.Apply(p, OfResult(res), Context{Now: day, Custom: true})
	if o.Filed || p.Level != 10 || !slices.Equal(o.Earned, []uint64{level10}) {
		t.Fatalf("filed %v, level %d, earned %X", o.Filed, p.Level, o.Earned)
	}
	q := newPlayer()
	q.Level = 25
	o = r.Apply(q, OfProfile(), Context{Now: day})
	if !o.Changed || !slices.Contains(o.Earned, level10) || !slices.Contains(o.Earned, level25) || len(q.Reported) > 0 {
		t.Fatalf("%+v, reported %v", o, q.Reported)
	}
	var notices int
	for _, m := range o.Messages(c, q) {
		if m.CRC == jamgroups.Achievements && m.ID == 28002 {
			notices++
		}
	}
	if notices != len(o.Earned) {
		t.Fatalf("%d notices for %d earned", notices, len(o.Earned))
	}
	if o := r.Apply(q, OfProfile(), Context{Now: day}); o.Changed || len(o.Earned) > 0 {
		t.Fatalf("again: %+v", o)
	}
}
