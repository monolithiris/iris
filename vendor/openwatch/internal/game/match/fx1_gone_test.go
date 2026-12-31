// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: an instance sent Gone while the client still has its synced states on. The client destroys an instance before it reads
// a chunk's states (SyncMgr apply, destroy first), so the client-only effect states under a synced state (STUStatescriptStateEffect stops
// when its state exits) never ended and the effect played on. The decoded client of Winston's beam-hit instance (0x011A) must
// see its states off in a chunk before the instance goes.
func TestAnInstanceThatGoesFirstHasItsStatesToldOffToTheOtherClient(t *testing.T) {
	t.Parallel()
	const winston uint64 = guidname.HeroWinston
	const hit = 0x11A
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Winston", winston, 0}, sceneHero{"Left", tankHero, 1})
	w, left := s.order[0], s.order[1]
	s.placeFrom(w, w, [3]float64{0, 0, 30})
	s.placeFrom(left, w, [3]float64{0, 0, 4})
	view := newRemoteView(t, s.a, w, left.body, tankHero)
	present, quiet, vanished := false, false, false
	s.a.onTick = func() {
		view.take(s.a.tick)
		id := 0
		for i, g := range view.client.Instances {
			if g == hit {
				id = i
			}
		}
		if id == 0 {
			vanished = vanished || present
			return
		}
		on := false
		for k, a := range view.client.States {
			on = on || (k[0] == id && a)
		}
		if present && !on {
			quiet = true
		}
		present = true
	}
	s.drive(1, actor{w, steady(input{})}, actor{left, steady(input{})})
	s.drive(1, actor{w, steady(input{buttons: btnPrimary, held: true})}, actor{left, steady(input{})})
	s.drive(3, actor{w, steady(input{})}, actor{left, steady(input{})})
	if !present || !vanished {
		t.Fatalf("the beam-hit instance was seen %v and went %v", present, vanished)
	}
	if !quiet {
		t.Fatal("the instance went with its states still on in the other client")
	}
}
