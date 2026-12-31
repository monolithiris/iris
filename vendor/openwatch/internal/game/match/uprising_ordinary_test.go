// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// TestUprisingsHacksArePlayedByOrdinaryCommands plays Uprising on Normal by the hands alone from the hero select to the end of the
// three hacks (the objective director 0xD47's first stage).
func TestUprisingsHacksArePlayedByOrdinaryCommands(t *testing.T) {
	r := newOrdinaryRun(t, ordinaryUprising)
	r.toPlay()
	// The terminal marker is shared with clients as the mode's #7595 (see TestUprisingReplicatesHackProgression).
	// Check it before navigation so a missing marker is distinguishable from a failure to walk or hold the area.
	first := r.a.m.mode.Comp.EntityVar(sharedObjectiveMarker, false)
	if first == nil {
		t.Fatalf("%.1f s: the mode has no shared terminal target", r.a.now-1000)
	}
	at, located := r.a.m.spawnPosition(first.Value())
	markers := r.markers()
	if !located || len(markers) != 1 || markers[0].at != at {
		t.Fatalf("%.1f s: the hands read %v, want the first terminal marker at %.1f (located %t)", r.a.now-1000, markers, at, located)
	}
	if end := r.play(600, uprisingHacks); end.stage <= uprisingHacks {
		t.Fatalf("the hacks did not end: %+v", end)
	}
}
