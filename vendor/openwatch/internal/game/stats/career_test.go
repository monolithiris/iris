// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stats

import (
	"maps"
	"openwatch/internal/game/guidname"
	"testing"
)

// The stat GUIDs of these tests and their kinds, as the install has them (MEASURED, stat assets of build 104319).
const (
	elims, elimsInLife, elimsInGame uint64 = 0x086000000000001F, 0x0860000000000022, 0x08600000000002DA
	allDamage, damageInGame         uint64 = 0x08600000000001BF, 0x08600000000002A4
	heroDamage, heroDamageInLife    uint64 = 0x08600000000004B7, 0x08600000000004BC
	shotsFired, shotsHit, missed    uint64 = 0x0860000000000030, 0x0860000000000031, 0x08600000000005F2
	fastest                         uint64 = 0x0860000000000525
	// event 67's Helix Rocket Kills and its Most in Game (the graphs' TrackStat); Solo Kills (event 2) and Solo Kills - Most in
	// Game 0x...36B, whose own event in the install is 0 (the final blow's), which it follows
	helix, helixInGame         uint64 = 0x0860000000000236, 0x0860000000000235
	soloKills, soloKillsInGame uint64 = 0x086000000000002D, 0x086000000000036B
	// event 67's Transcendence Healing and its Best (update 1, frame 6: one run, each TrackStat one use of the ultimate)
	transcendence, transcendenceBest uint64 = 0x0860000000000352, 0x086000000000023B
)

// testSource is a stat assets source of a few stats: each an event, its update type and time frame; derived ones have no kind.
type testSource struct {
	events map[int][]uint64
	kinds  map[uint64][2]int
}

func (s testSource) StatsOf(event int) []uint64 { return s.events[event] }

func (s testSource) StatKind(stat uint64) (update, frame int, ok bool) {
	k, ok := s.kinds[stat]
	return k[0], k[1], ok
}

func careerSource() testSource {
	return testSource{
		events: map[int][]uint64{
			EventElimination: {elims, elimsInLife, elimsInGame, guidname.StatEliminations, guidname.StatKillstreakBest},
			EventDamage:      {allDamage, damageInGame},
			EventHeroDamage:  {heroDamage, heroDamageInLife, guidname.StatHeroDamage},
			EventShotFired:   {shotsFired},
			EventShotHit:     {shotsHit},
			EventShotMissed:  {missed},
			EventFinalBlow:   {soloKillsInGame},
			EventSoloKill:    {soloKills},
			67:               {helix, helixInGame, transcendence, transcendenceBest},
		},
		kinds: map[uint64][2]int{
			elims: {0, 3}, elimsInLife: {1, 1}, elimsInGame: {1, 2}, guidname.StatKillstreakBest: {1, 1}, allDamage: {0, 3},
			damageInGame: {1, 2}, heroDamage: {0, 3}, heroDamageInLife: {1, 1}, shotsFired: {0, 3}, shotsHit: {0, 3},
			missed: {0, 3}, fastest: {2, 6}, helix: {0, 3}, helixInGame: {1, 2}, soloKills: {0, 3}, soloKillsInGame: {1, 2},
			transcendence: {0, 3}, transcendenceBest: {1, 6},
		},
	}
}

// A best of one life is the highest sum of a life: a death ends it, and so does a switch to another hero (the hero left starts
// a new life when it comes back); a best of one game is the match's sum on the hero; the lifetime total is the sum.
func TestALifeBestClosesAtADeathAndAHeroSwitch(t *testing.T) {
	t.Parallel()
	const a, b = 0x02E0000000000001, 0x02E0000000000002
	r := NewRecordOf(NewTable(careerSource()))
	r.PlayAs(a)
	r.Kill()
	r.Kill()
	r.Died()
	r.Eliminate()
	r.Eliminate()
	r.Kill() // a's life: 3
	r.PlayAs(b)
	r.Kill() // b's life: 1
	r.PlayAs(a)
	r.Kill()
	r.Kill() // a's new life: 2, below its best 3
	for _, w := range []struct {
		name      string
		got, want float64
	}{
		{"a's most in life", r.OfHero(a).Value(elimsInLife), 3}, {"a's most in game", r.OfHero(a).Value(elimsInGame), 7},
		{"a's eliminations", r.OfHero(a).Value(elims), 7}, {"b's most in life", r.OfHero(b).Value(elimsInLife), 1},
		{"a's kill streak", r.OfHero(a).Value(guidname.StatKillstreakBest), 3},
		// the whole record's life goes on over a hero switch (the board's killstreak: 3 then 1 and 2 more, 6)
		{"the board's killstreak", r.Value(guidname.StatKillstreakBest), 6}, {"the board's eliminations", r.Value(guidname.StatEliminations), 8},
	} {
		if w.got != w.want {
			t.Errorf("%s: %v, want %v", w.name, w.got, w.want)
		}
	}
	totals, bests, lowest := r.OfHero(a).Career()
	if want := map[uint64]float64{elims: 7}; !maps.Equal(totals, want) {
		t.Errorf("a's totals %v, want %v", totals, want)
	}
	if want := map[uint64]float64{elimsInLife: 3, elimsInGame: 7, guidname.StatKillstreakBest: 3, soloKillsInGame: 5}; !maps.Equal(bests, want) {
		t.Errorf("a's bests %v, want %v (no derived 0x...25; 0x...36B by the final blows of its event)", bests, want)
	}
	if lowest != nil {
		t.Errorf("a's lowest %v, want none", lowest)
	}
}

// A best follows its own event as the install gives it (0x...36B, Solo Kills - Most in Game, is of event 0, the final blow's), a
// best of one life closes at a death, and a graph's TrackStat that names a total and its best (Record.Add of each, as the
// install's nodes do) gives the best the amount once.
func TestABestFollowsItsEventAndATrackStatCountsOnce(t *testing.T) {
	t.Parallel()
	const a, b = 0x02E0000000000001, 0x02E0000000000002
	r := NewRecordOf(NewTable(careerSource()))
	r.PlayAs(a)
	r.Event(EventHeroDamage, 100)
	r.Died()
	r.Event(EventHeroDamage, 60)
	r.Event(EventHeroDamage, 30) // a's lives: 100 then 90
	for _, n := range []float64{2, 1} {
		r.Add(helix, n)
		r.Add(helixInGame, n)
	}
	r.PlayAs(b)
	r.Kill()                  // a final blow: 0x...36B's own event
	r.Event(EventSoloKill, 1) // b's solo kill: Solo Kills only
	for _, w := range []struct {
		name      string
		got, want float64
	}{
		{"a's helix", r.OfHero(a).Value(helix), 3}, {"a's helix most in game", r.OfHero(a).Value(helixInGame), 3},
		{"a's hero damage most in life", r.OfHero(a).Value(heroDamageInLife), 100},
		{"b's solo kills most in game", r.OfHero(b).Value(soloKillsInGame), 1}, {"b's solo kills", r.OfHero(b).Value(soloKills), 1},
		{"the game's solo kills most in game", r.Value(soloKillsInGame), 1},
	} {
		if w.got != w.want {
			t.Errorf("%s: %v, want %v", w.name, w.got, w.want)
		}
	}
}

// A best of one run keeps the highest amount one TrackStat gave, not the match's sum: Zenyatta's graph tracks each use of
// Transcendence once, at its end, so two uses of 800 are a best of 800 (with a third of 1500 the best is 1500), while the
// total adds them all. The career files that best, which "The Iris Embraces You" (1500 in a single use) reads.
func TestABestOfOneRunIsTheHighestUse(t *testing.T) {
	t.Parallel()
	const zenyatta = 0x02E0000000000020
	r := NewRecordOf(NewTable(careerSource()))
	r.PlayAs(zenyatta)
	for _, use := range []float64{800, 800} {
		r.Add(transcendence, use)
		r.Add(transcendenceBest, use)
	}
	totals, bests, _ := r.OfHero(zenyatta).Career()
	if totals[transcendence] != 1600 || bests[transcendenceBest] != 800 || r.Value(transcendenceBest) != 800 {
		t.Fatalf("total %v (want 1600), best %v and %v (want 800)", totals[transcendence], bests[transcendenceBest], r.Value(transcendenceBest))
	}
	r.Died() // a run is not a life: a death keeps the best
	r.Add(transcendenceBest, 1500)
	r.Add(transcendenceBest, 300)
	if _, bests, _ := r.OfHero(zenyatta).Career(); bests[transcendenceBest] != 1500 {
		t.Fatalf("best %v, want 1500", bests[transcendenceBest])
	}
}

// A shot raises fired and hit or missed; a rocket's later hit is a miss less; the match's accuracy is the hero's best of the
// game (WeaponAccuracyBest), the board's accuracy a share no career gets. The lowest stat keeps the lowest amount.
func TestShotsAndTheLowest(t *testing.T) {
	t.Parallel()
	r := NewRecordOf(NewTable(careerSource()))
	r.PlayAs(0x02E0000000000001)
	r.Shot(true)
	r.Shot(false)
	r.Shot(false)
	r.Hit()
	r.Add(fastest, 0.5)
	r.Add(fastest, 0.3)
	r.Add(fastest, 0.4)
	totals, bests, lowest := r.OfHero(0x02E0000000000001).Career()
	if want := map[uint64]float64{shotsFired: 3, shotsHit: 2, missed: 1}; !maps.Equal(totals, want) {
		t.Errorf("totals %v, want %v", totals, want)
	}
	if bests[guidname.StatWeaponAccuracyBest] != 2.0/3 {
		t.Errorf("accuracy best %v, want 2/3", bests[guidname.StatWeaponAccuracyBest])
	}
	if _, ok := totals[guidname.StatWeaponAccuracy]; ok {
		t.Error("the board's accuracy is in the career")
	}
	if lowest[fastest] != 0.3 {
		t.Errorf("lowest %v, want 0.3", lowest[fastest])
	}
}

// A record made without the install's stat assets (NewRecord) counts the board's stats as the board did: eliminations, final
// blows, deaths and the killstreak.
func TestTheBoardsOwnStatsWithoutTheInstall(t *testing.T) {
	t.Parallel()
	r := NewRecord()
	r.Kill()
	r.Eliminate()
	r.Died()
	r.Kill()
	r.Event(EventHeroDamage, 40)
	r.Event(EventHealing, 25)
	for stat, want := range map[uint64]float64{guidname.StatEliminations: 3, guidname.StatHeroEliminations: 3, guidname.StatFinalBlows: 2, guidname.StatDeaths: 1, guidname.StatKillstreakBest: 2,
		guidname.StatHeroDamage: 40, guidname.StatHealing: 25} {
		if got := r.Value(stat); got != want {
			t.Errorf("stat %#x: %v, want %v", stat, got, want)
		}
	}
	if NewTable(testSource{}) != boardTable {
		t.Error("a source without stats does not give the board's own")
	}
}

// The per-hit path: a strike's damage raises events 5 and 62 on a record that plays a hero (the stats of each as the install has
// them, the board's total among 62's).
func BenchmarkADamageEvent(b *testing.B) {
	r := NewRecordOf(NewTable(careerSource()))
	r.PlayAs(0x02E0000000000001)
	b.ReportAllocs()
	for b.Loop() {
		r.Event(EventDamage, 12)
		r.Event(EventHeroDamage, 12)
	}
}
