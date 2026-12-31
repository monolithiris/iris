// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// A unit made and destroyed leaves nothing of it in the match's tables by its entity: its drive (madeDrives), its plate states
// (madePlated), its break counter or its faulted script (deaf); a unit still there keeps them. madeDrives and madePlated kept every
// unit of a mission with its whole script (about 210 KB a unit: 6 MB a minute at 30 units a minute).
func TestAGoneUnitLeavesNoDrivePlateOrFaultBehind(t *testing.T) {
	t.Parallel()
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.runToPlay()
	goal := [3]float64{-105, 2, -101}
	gone := a.stormMake(guidname.HeroTrooper, [3]float64{-104.04, 6.61, -110.04}, goal)
	stays := a.stormMake(guidname.HeroTrooper, [3]float64{-113.71, 6.84, -97.86}, goal)
	if gone == nil || stays == nil || gone.Script() == nil || p.bodyScript == nil {
		t.Fatal("no unit made, or the player has no body script")
	}
	a.run(3)
	plates := func(id uint32) (n int) {
		for key := range a.m.madePlated {
			if key.inst.Comp.Entity == id {
				n++
			}
		}
		return n
	}
	if a.m.madeDrives[gone.ID] == nil || plates(gone.ID) == 0 {
		t.Fatalf("the unit has no drive or no plate state (%v, %d): the test sees nothing", a.m.madeDrives[gone.ID] != nil, plates(gone.ID))
	}
	if a.m.madeBreaks == nil {
		a.m.madeBreaks = map[uint32]int{}
	}
	if a.m.deaf == nil {
		a.m.deaf = map[*driver.BodyScript]bool{}
	}
	a.m.madeBreaks[gone.ID], a.m.madeBreaks[stays.ID] = 1, 1
	a.m.deaf[gone.Script()], a.m.deaf[p.bodyScript] = true, true // as after a fault when told something (bodyTold)
	a.m.made.DestroyEntity(0, gone.ID)
	a.run(1)
	if a.m.madeDrives[gone.ID] != nil || plates(gone.ID) != 0 || a.m.madeBreaks[gone.ID] != 0 || a.m.deaf[gone.Script()] {
		t.Errorf("the gone unit's drive %v, plate states %d, break counter %d, faulted script %v are kept",
			a.m.madeDrives[gone.ID] != nil, plates(gone.ID), a.m.madeBreaks[gone.ID], a.m.deaf[gone.Script()])
	}
	if a.m.madeDrives[stays.ID] == nil || plates(stays.ID) == 0 || a.m.madeBreaks[stays.ID] != 1 || !a.m.deaf[p.bodyScript] {
		t.Errorf("the unit still there lost its drive (%v), plate states (%d) or break counter (%d), or the player body's fault (%v)",
			a.m.madeDrives[stays.ID] != nil, plates(stays.ID), a.m.madeBreaks[stays.ID], a.m.deaf[p.bodyScript])
	}
}

// A body pet's drive (petDrive, main's entities drive): keys with no point to run to are refused; a dash aimed at the point a
// pending run goes to is kept for the run (the reach taken along the way once it is found); a dash at another point puts the
// body there, facing the way it went, and ends the run.
// Catches: keys taken with no point, a dash that drops the pending run's reach, a dash that leaves the old facing.
func TestABodyPetsDriveTakesKeysOnlyWithAPointAndDashesAsMainsDoes(t *testing.T) {
	t.Parallel()
	d := &petDrive{m: &Match{}, e: &entities.Entity{}}
	if d.HoldInput(1, 0) {
		t.Fatal("the drive took keys with no point to run to")
	}
	d.RunToward(expr.Vec3{X: 10}, 3)
	if d.ahead == nil || *d.ahead != [3]float64{10, 0, 0} {
		t.Fatalf("the point to run to is %v", d.ahead)
	}
	d.goal = &[3]float64{10, 0, 0}
	d.dashOverride([3]float64{10, 0, 0.2}, 7.5)
	if d.dashed != 7.5 {
		t.Fatalf("a dash at the pending run's point kept %.1f m, want 7.5", d.dashed)
	}
	d.dashOverride([3]float64{0, 0, -4}, 7.5)
	if d.goal != nil || d.dashed != 0 || d.e.Position != (expr.Vec3{Z: -4}) {
		t.Fatalf("a dash elsewhere: goal %v, dashed %.1f, at %v", d.goal, d.dashed, d.e.Position)
	}
	if math.Abs(math.Remainder(d.e.Yaw-math.Pi, 2*math.Pi)) > 1e-9 {
		t.Fatalf("after the dash to -z it faces %.3f rad, want pi", d.e.Yaw)
	}
}
