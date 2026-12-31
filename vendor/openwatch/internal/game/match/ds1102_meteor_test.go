// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/testutil"
)

// Catches: Doomfist's Meteor Strike staying at the height it took at its hang while the client's follows the secondary button
// (live 2026-11-02 09:56, frames 17027-17128: the client at y 0.076, the server below it, corrected every frame, the rest of the state
// equal). 0C51's n70 (STUStatescriptStateMoveAsColumn, class 13) takes m_useLowestResultInsteadOfHighest = !#10906 and m_maxColumnHeight = #10906 ? #10967 : #10966, and n85, n86
// and n88 write #10906 while the state is on; the client's configure writes them to the modifier again, the server read
// them once.
func TestDoomfistsMeteorStrikeTakesItsHeightFromItsVariableWhileOn(t *testing.T) {
	testutil.Alone(t)    // secondary height flakes under package load
	gamedatatest.Game(t) // the floor under him is read from the install
	t.Parallel()
	deps := testDeps(t)
	library, err := installedLibrary(t)
	if err != nil {
		t.Skip(err)
	}
	var hero uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Doomfist" {
			hero = h.GUID
		}
	}
	if hero == 0 {
		t.Skip("no Doomfist in the data")
	}
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = library },
		sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	s.placeFrom(foe, a, [3]float64{40, 0, -40})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	idle := actor{foe, steady(input{})}
	s.drive(0.3, actor{a, steady(input{})}, idle)
	library.Wait() // the map's collision loads in the background (WorldWhenReady): on a busy machine the live place has no floor yet
	drive := func(ticks, buttons int) {
		for range ticks {
			s.drive(0.016, actor{a, steady(input{held: true, buttons: buttons})}, idle)
		}
	}
	a.mover.Relocate([3]float64{83.57617, -2, -9.85449}) // where the live body stood
	drive(10, 0)
	drive(3, btnUltimate)
	for i := 0; i < 200 && !a.mover.TopDown(); i++ {
		drive(1, 0)
	}
	if !a.mover.TopDown() {
		t.Fatal("no Meteor Strike's top-down view 3 s after the press")
	}
	drive(80, 0)
	before := a.mover.Position[1]
	rises := make([]float64, 0, 3)
	for range 3 {
		drive(1, 0x02)
		rises = append(rises, a.mover.Position[1]-before)
	}
	t.Logf("from %.3f the secondary's first ticks rise %.3f", before, rises)
	if !a.mover.TopDown() {
		t.Fatal("the top-down view ended under the secondary")
	}
	if after := before + rises[len(rises)-1]; math.Abs(after-0.076) > 0.002 {
		t.Errorf("under the secondary the body stands at %.3f, the client's at 0.076", after)
	}
}
