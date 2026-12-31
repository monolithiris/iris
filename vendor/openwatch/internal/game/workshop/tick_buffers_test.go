// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"slices"
	"testing"
)

func TestWorkshopKeepsPriorRosterAndDefersEventsRaisedByRules(t *testing.T) {
	const died = 8
	x := &Executor{
		EventNames: map[string]int{"Player Died": died},
		Rules:      []Rule{{Event: died}, {Event: died}},
		threads:    map[threadKey]*thread{},
	}
	x.Logf = func(format string, args ...any) {
		if format == "workshop: rule %d %q fires for %08X" && x.Fired == 1 {
			x.Trigger("Player Died", Event{Player: 2})
		}
	}
	both := []Player{{Entity: 1}, {Entity: 2}}
	x.Trigger("Player Died", Event{Player: 1})
	x.Tick(1, both)
	prior := x.present
	if x.Fired != 2 || len(x.queue) != 1 {
		t.Fatalf("first tick fired %d rules and queued %d events, want 2 and 1", x.Fired, len(x.queue))
	}
	x.Tick(2, both)
	if x.Fired != 4 || len(x.queue) != 0 {
		t.Fatalf("second tick fired %d rules in total and queued %d events, want 4 and 0", x.Fired, len(x.queue))
	}
	if &prior[0] != &x.present[0] {
		t.Fatal("an unchanged Workshop roster was allocated again")
	}
	x.Tick(3, both[1:])
	if !slices.Equal(x.present, []uint32{2}) || !slices.Equal(prior, []uint32{1, 2}) {
		t.Fatalf("current roster %v, prior roster %v", x.present, prior)
	}
}
