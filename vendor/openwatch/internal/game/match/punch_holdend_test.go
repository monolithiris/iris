// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"sync"
	"testing"
)

// punchHoldEnd runs a full-charge Rocket Punch (0xD06) by the first scene player, with a foe gap metres ahead (gap 0: no foe
// in its way, the punch runs out), and returns the match's lines about the end of the hold of the body (restepAtHoldEnd).
func punchHoldEnd(t *testing.T, gap float64) []string {
	t.Helper()
	doom := heroNamed(t, "Doomfist")
	var mu sync.Mutex
	var lines []string
	library := floorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision, d.Log = library, recLog{parentRuleLog{t}, &mu, &lines} },
		sceneHero{"Alpha", doom, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	far := [3]float64{40, 0, 0} // beside the punch's way
	if gap > 0 {
		far = [3]float64{0, 0, gap}
	}
	s.placeFrom(e, a, far)
	s.drive(5, actor{a, steady(input{})}, actor{e, steady(input{})}) // the start cooldowns
	s.placeFrom(e, a, far)
	press := func(i int) input {
		if i < punchHold {
			return input{buttons: btnSecondary, held: true}
		}
		return input{}
	}
	s.drive(3, actor{a, press}, actor{e, steady(input{})})
	mu.Lock()
	defer mu.Unlock()
	var out []string
	for _, l := range lines {
		if strings.Contains(l, "the hold of the body ended") {
			out = append(out, l)
		}
	}
	return out
}

// TestAPunchThatRunsOutEndsTheHoldOnTheClientToo (type L, live 20261107-1032 at 28531, 30527, 33648, 42011): a punch that runs
// its course ends on its Wait n10's own time, which the owner's client runs as well, so the client steps the frame the hold
// ends in itself without the server-only mods, and the server runs that frame's tick again without them.
func TestAPunchThatRunsOutEndsTheHoldOnTheClientToo(t *testing.T) {
	t.Parallel()
	lines := punchHoldEnd(t, 0)
	if len(lines) != 1 || !strings.Contains(lines[0], "runs again without it") {
		t.Fatalf("hold end lines %q; want one tick run again", lines)
	}
}

// TestAPunchEndedByAHitKeepsTheDriveInTheHoldsLastFrame (type D, live 20261107-1032 at 32397, 39668, 40134, 45203, 48316: the
// client had no prediction of the frame and mismatched the next at 17-30 m/s against the server's 6): a punch that meets a foe
// is ended by the server-only Defer n166 aborting n10, which the client learns from the server, so it holds the frame too; the
// server's tick of it keeps the drive and the next frame is the first without it on both sides.
func TestAPunchEndedByAHitKeepsTheDriveInTheHoldsLastFrame(t *testing.T) {
	t.Parallel()
	lines := punchHoldEnd(t, 4)
	if len(lines) != 1 || !strings.Contains(lines[0], "by a server-only state") {
		t.Fatalf("hold end lines %q; want one end by a server-only state", lines)
	}
}
