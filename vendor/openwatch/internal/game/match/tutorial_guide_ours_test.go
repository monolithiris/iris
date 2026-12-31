// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// The tutorial's guide (003:350B, made by the mode entity's 0xB55 n5, no player her master) runs from her spawn to her first
// marker in the movement step: 0B56 launches 0x9D1 (AutoInput, STUStatescriptStateAutoInput: no client behaviour, the run is the server's) on
// her, then 0x992, whose dash (STUStatescriptActionBlink pos 6) puts her at the marker its parameter tags. She runs through her own mover
// (petdrive.go: her definition's movement values, stepped each frame), so she is seen on the way, not only at the marker, and
// other clients get her movement records (petMovements).
// Catches: a masterless body pet with no mover (she stood at her spawn on every client: tu10 "the guide never moves"), the
// world taking no drive (nodes.BodyDriver unimplemented: no run, only the dash), no movement record for her.
func TestTheTutorialGuideRunsFromHerSpawnToHerFirstMarker(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.m.MapLoaded(p, a.now)
	for waited := 0.0; a.phase() < 2; waited += 0.5 {
		if waited > 60 {
			t.Fatalf("step 1 did not end: %v", a.stepStates(0x0B55))
		}
		if a.tutorialGuide() != nil {
			p.bodyScript.Comp.Set(tutorialLookVar, true)
		}
		a.run(0.5)
	}
	g := a.tutorialGuide()
	if g == nil {
		t.Fatal("no guide 0x350B at the start of step 2")
	}
	if g.Mover() == nil {
		t.Fatal("the guide has no mover: her moves reach no client")
	}
	for _, v := range []int{0x180A, 0x180B, 0x180C, 0x180D} {
		p.bodyScript.Comp.Set(v, true)
	}
	spawn := g.Position
	marker := [3]float64{11.459474, -1, 5.404326} // the first spot she blinks to (0x992 on the marker 0B56 tags)
	ran, reached, recorded := false, false, false
	for waited := 0.0; !reached && waited < 20; waited += 0.1 {
		p.mover.Relocate([3]float64{g.Position.X + 1, g.Position.Y, g.Position.Z}) // keep beside her (her search 0956 n14)
		a.run(0.1)
		from := math.Hypot(g.Position.X-spawn.X, g.Position.Z-spawn.Z)
		to := math.Hypot(g.Position.X-marker[0], g.Position.Z-marker[2])
		if from > 1 && to > 2 {
			ran = true // on the way: neither at her spawn nor at the marker
		}
		reached = to < 0.5
		for _, u := range a.m.petMovements(p, nil) {
			if u.Entity == g.ID && u.Movement != nil {
				recorded = true
			}
		}
	}
	if !ran {
		t.Errorf("the guide was never seen between her spawn %v and the marker (now %v)", spawn, g.Position)
	}
	if !reached {
		t.Errorf("the guide did not reach her first marker in 20 s (at %v, %04X: %v)", g.Position, 0x0B56, a.stepStates(0x0B56))
	}
	if !recorded {
		t.Error("no movement record of the guide went to the player")
	}
}
