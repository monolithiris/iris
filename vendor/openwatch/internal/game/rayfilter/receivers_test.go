// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rayfilter

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// A receiver answers a cast its filter leaves undecided by the caster's hostility, its first override that lists the cast's
// filter first, else its own pair; an entity without one keeps a hostile caster's cast and drops a friendly one's.
func TestAReceiverAnswersByTheCastsFilterAndTheCastersHostility(t *testing.T) {
	t.Parallel()
	r, err := ParseReceivers([]byte(`{"receivers": {"0x0E90000000000001": {"friend": 0, "foe": 7, "overrides": [
		{"filters": ["0x069000000000002B"], "friend": 0, "foe": 0},
		{"filters": ["0x0690000000000015", "0x069000000000002B"], "friend": 2, "foe": 1}]}},
		"definitions": {"0x0400000000000001": "0x0E90000000000001"}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		definition, filter uint64
		hostile            bool
		want               int
	}{
		{guidname.EntityTracer, guidname.FilterHitscan, true, 7},
		{guidname.EntityTracer, guidname.FilterHitscan, false, 0},
		{guidname.EntityTracer, guidname.FilterLineOfSight, true, 0}, // the first override that lists it
		{guidname.EntityTracer, guidname.Filter15, false, 2},
		{0x0400000000000099, guidname.FilterHitscan, true, noReceiverHostile},
		{0x0400000000000099, guidname.FilterHitscan, false, 0},
	} {
		if got := r.Result(c.definition, c.filter, c.hostile); got != c.want {
			t.Errorf("definition %#x, filter %#x, hostile %v: %d, want %d", c.definition, c.filter, c.hostile, got, c.want)
		}
	}
}

// The install's receivers, read from the graph data: a hostile caster's sight rays of the default filter 0x2D meet an entity
// of the barrier receiver 0x...2A, the line-of-sight rays 0x2B and 0x2C pass it, and a friendly caster's pass it.
func TestTheInstallsReceiversAreReadFromTheGraphData(t *testing.T) {
	t.Parallel()
	_, r := install(t)
	var barrier uint64
	for def, rc := range r.definitions {
		if rc == guidname.ReceiverBarrier && (barrier == 0 || def < barrier) {
			barrier = def
		}
	}
	if barrier == 0 {
		t.Fatal("no definition of the graph data carries the receiver 0x0E9000000000002A")
	}
	for _, c := range []struct {
		filter  uint64
		hostile bool
		met     bool
	}{
		{guidname.FilterDefaultSight, true, true}, {guidname.FilterLineOfSight, true, false}, {guidname.FilterTrackingSight, true, false},
		{guidname.FilterDefaultSight, false, false},
	} {
		if met := r.Result(barrier, c.filter, c.hostile) != 0; met != c.met {
			t.Errorf("the barrier %#x to filter %#x, hostile %v: met %v, want %v", barrier, c.filter, c.hostile, met, c.met)
		}
	}
}

// A hero body's definition has no receiver component; the client gives it receiver 0x...15 for its STUHealthComponent
// , so Swift Strike's aim filter 0x.29 drops it (0 / 0) and the default shot filter 0x.01
// meets it for a hostile caster (7) and passes it for a friendly one (0): MEASURED live s66 on a training Roadhog's body.
func TestAHeroBodyAnswersByTheReceiverItsHealthComponentGives(t *testing.T) {
	t.Parallel()
	_, r := install(t)
	for _, body := range []uint64{guidname.EntityGenji, guidname.EntityRoadhog} { // Genji's and Roadhog's bodies
		if got := r.definitions[body]; got != guidname.ReceiverHealth {
			t.Errorf("body %#x: receiver %#x, want 0x0E90000000000015", body, got)
		}
		for _, c := range []struct {
			filter  uint64
			hostile bool
			want    int
		}{{guidname.FilterSwiftStrike, true, 0}, {guidname.FilterSwiftStrike, false, 0}, {guidname.FilterHitscan, true, 7}, {guidname.FilterHitscan, false, 0}} {
			if got := r.Result(body, c.filter, c.hostile); got != c.want {
				t.Errorf("body %#x, filter %#x, hostile %v: %d, want %d", body, c.filter, c.hostile, got, c.want)
			}
		}
	}
}
