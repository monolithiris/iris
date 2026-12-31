// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
)

// A stat event adds to the counters whose event it is and to the per-match totals over one of them, not to a ratio (the board's
// Objective Time 0x...327 is operator 0 over the counter 0x...31D of event 44; Weapon Accuracy 0x...2F operator 1 over two).
func TestAStatEventAddsToItsCountersAndTheirTotals(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {}, "stats": {
		"0x086000000000031D": {"event": 44, "derived": 0, "op": 0},
		"0x0860000000000327": {"event": 68, "derived": 1, "op": 0, "of": "0x086000000000031D"},
		"0x0860000000000031": {"event": 10, "derived": 0, "op": 0},
		"0x086000000000002F": {"event": 68, "derived": 1, "op": 1, "of": "0x0860000000000031", "with": "0x08600000000005F3"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := store.StatsOf(44), []uint64{guidname.StatObjectiveTime31D, guidname.StatObjectiveTime}; !slices.Equal(got, want) {
		t.Errorf("event 44 adds to %#x, want %#x", got, want)
	}
	if got, want := store.StatsOf(10), []uint64{guidname.StatShotsHit}; !slices.Equal(got, want) {
		t.Errorf("event 10 adds to %#x, want %#x (not the ratio)", got, want)
	}
	if got := store.StatsOf(68); len(got) != 0 {
		t.Errorf("event 68, the derived stats' own, adds to %#x, want none", got)
	}
}

// A stored stat keeps its update type and time frame for the career (STUStat m_updateType, m_timeframe): Eliminations 0x...1F a
// lifetime sum, Eliminations - Most in Life 0x...22 the highest of one life; a derived stat has no kind (the client computes it),
// and a stored best of a ratio (Weapon Accuracy - Best in Game 0x...1BB, operator 1) is no sum of its event.
func TestAStoredStatHasItsKindAndARatioBestIsNoSum(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {}, "stats": {
		"0x086000000000001F": {"event": 1, "derived": 0, "op": 0, "update": 0, "frame": 3},
		"0x0860000000000022": {"event": 1, "derived": 0, "op": 0, "update": 1, "frame": 1},
		"0x0860000000000025": {"event": 68, "derived": 1, "op": 0, "of": "0x086000000000001F", "update": 4, "frame": 5},
		"0x08600000000001BB": {"event": 10, "derived": 0, "op": 1, "update": 1, "frame": 2},
		"0x0860000000000031": {"event": 10, "derived": 0, "op": 0, "update": 0, "frame": 3}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		stat          uint64
		update, frame int
		ok            bool
	}{{guidname.StatHeroEliminations, 0, 3, true}, {guidname.StatEliminationsMostInLife, 1, 1, true}, {guidname.StatWeaponAccuracyBest, 1, 2, true}, {guidname.StatEliminations, 0, 0, false}} {
		update, frame, ok := store.StatKind(w.stat)
		if update != w.update || frame != w.frame || ok != w.ok {
			t.Errorf("stat %#x: update %d frame %d %v, want %d %d %v", w.stat, update, frame, ok, w.update, w.frame, w.ok)
		}
	}
	if got, want := store.StatsOf(1), []uint64{guidname.StatHeroEliminations, guidname.StatEliminationsMostInLife, guidname.StatEliminations}; !slices.Equal(got, want) {
		t.Errorf("event 1 adds to %#x, want %#x", got, want)
	}
	if got, want := store.StatsOf(10), []uint64{guidname.StatShotsHit}; !slices.Equal(got, want) {
		t.Errorf("event 10 adds to %#x, want %#x (not the accuracy best)", got, want)
	}
}

// A stored best names the total it is the best of ("best_of", stu/graphmap): Helix Rocket Kills - Most in Game 0x...235 is the
// best of Helix Rocket Kills 0x...236 (both event 67, the graphs' TrackStat); a total and a best of no total have none.
func TestAStoredBestNamesItsTotal(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {}, "stats": {
		"0x0860000000000236": {"event": 67, "derived": 0, "op": 0, "update": 0, "frame": 3},
		"0x0860000000000235": {"event": 67, "derived": 0, "op": 0, "update": 1, "frame": 2, "best_of": "0x0860000000000236"},
		"0x0860000000000223": {"event": 1, "derived": 0, "op": 0, "update": 1, "frame": 1}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if total, ok := store.BestOf(0x0860000000000235); !ok || total != 0x0860000000000236 {
		t.Errorf("0x...235 is the best of %#x %v, want 0x...236", total, ok)
	}
	for _, none := range []uint64{0x0860000000000236, 0x0860000000000223} {
		if total, ok := store.BestOf(none); ok {
			t.Errorf("%#x is the best of %#x, want none", none, total)
		}
	}
}

// A derived stat names its operator and operands (Derivation): the board's Eliminations 0x...25 the total of 0x...1F, Weapon
// Accuracy 0x...2F the ratio of 0x...31 over 0x...5F3, which is 0x...31 plus 0x...5F2; a stored stat has none.
func TestADerivedStatNamesItsOperatorAndOperands(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {}, "stats": {
		"0x086000000000001F": {"event": 1, "derived": 0, "op": 0, "update": 0, "frame": 3},
		"0x0860000000000025": {"event": 68, "derived": 1, "op": 0, "of": "0x086000000000001F", "update": 4, "frame": 5},
		"0x086000000000002F": {"event": 68, "derived": 1, "op": 1, "of": "0x0860000000000031", "with": "0x08600000000005F3"},
		"0x08600000000005F3": {"event": 68, "derived": 1, "op": 3, "of": "0x0860000000000031", "with": "0x08600000000005F2"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		stat, of, with uint64
		op             int
	}{
		{0x0860000000000025, 0x086000000000001F, 0, 0},
		{0x086000000000002F, 0x0860000000000031, 0x08600000000005F3, 1},
		{0x08600000000005F3, 0x0860000000000031, 0x08600000000005F2, 3},
	} {
		if op, of, with, ok := store.Derivation(w.stat); !ok || op != w.op || of != w.of || with != w.with {
			t.Errorf("%#x: op %d of %#x with %#x %v, want %d %#x %#x", w.stat, op, of, with, ok, w.op, w.of, w.with)
		}
	}
	if _, _, _, ok := store.Derivation(0x086000000000001F); ok {
		t.Error("the stored 0x...1F has a derivation")
	}
}
