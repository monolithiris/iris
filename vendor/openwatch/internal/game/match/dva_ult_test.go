// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
)

// heldGrowth bounds what a kept charge can gain until the mech after the respawn reads it: 5 a second (0x026A n132) over a
// respawn's wait, with room to spare. A charge clamped to the mech's full cost is over it.
const heldGrowth = 5 * 40

// dvaRespawn waits out D.Va's death and her new mech's start, and gives the respawned mech's charge.
func dvaRespawn(t *testing.T, s *scene, a *Player) float64 {
	t.Helper()
	for i := 0; i < 30*62 && s.a.m.combat.IsDead(a); i++ {
		s.drive(0.016, actor{a, steady(input{})})
	}
	for i := 0; i < 50 && a.driven() == nil; i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	if a.driven() == nil {
		t.Fatal("no mech after the respawn")
	}
	s.drive(0.5, actor{a, steady(input{})}) // the mech sets its charge 0.1 s after its start (0x276 n132, n17)
	charge, _ := steeredCharge(t, a)
	return charge
}

// dvaMechAt is D.Va in her mech with its charge at the share of its cost given.
func dvaMechAt(t *testing.T, share float64) (*scene, *Player, *Player, float64) {
	t.Helper()
	s, a, foe := mechVersus(t, tankHero)
	d := a.driven()
	d.script.SetUltCharge(d.script.UltCost() * share)
	s.drive(0.1, actor{a, steady(input{})})
	return s, a, foe, ultCharge(d.script)
}

// Catches: D.Va respawning with an empty Self-Destruct after the pilot dies. When her mech lets her go the pilot keeps its
// charge (0x26A n147) and her next mech starts from it (0x276 n17); the new pilot after a respawn kept none, so the mech after
// the respawn started at none (playtest report 2026-12-05).
func TestDVasMechChargeSurvivesThePilotsDeath(t *testing.T) {
	t.Parallel()
	s, a, foe, before := dvaMechAt(t, 0.6)
	if !s.a.m.combat.Kill(a, foe) {
		t.Fatal("the hit on the mech did not land")
	}
	for i := 0; i < 40 && (a.driven() != nil || s.a.m.heldShare(a) == 0); i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	if a.driven() != nil || s.a.m.combat.IsDead(a) {
		t.Fatal("the mech never let the pilot go")
	}
	if !s.a.m.combat.Kill(a, foe) {
		t.Fatal("the pilot kill did not land")
	}
	if after := dvaRespawn(t, s, a); after < before-1e-3 || after > before+heldGrowth {
		t.Errorf("the mech had %.1f, the one after the pilot's death starts at %.1f: want it kept", before, after)
	}
}

// Catches: the charge lost when D.Va dies in her mech (a kill volume takes the mech and the pilot at once, so the mech never lets
// her go and nothing copies its charge to her).
func TestDVasMechChargeSurvivesADeathInTheMech(t *testing.T) {
	t.Parallel()
	s, a, _, before := dvaMechAt(t, 0.6)
	if !s.a.m.combat.KillByWorld(a) {
		t.Fatal("the world's kill did not land")
	}
	if after := dvaRespawn(t, s, a); after < before-1e-3 || after > before+heldGrowth {
		t.Errorf("the mech had %.1f, the one after a death in it starts at %.1f: want it kept", before, after)
	}
}

// Catches: the mech's charge carried to another hero, or back to D.Va after one.
func TestDVasMechChargeGoesWithAHeroSwap(t *testing.T) {
	t.Parallel()
	s, a, _, _ := dvaMechAt(t, 0.6)
	dva := a.hero.GUID
	for _, hero := range []uint64{tankHero, dva} {
		s.a.m.SwitchHero(a, hero) // the admin pick: the body stands out of its spawn room, where the screen's pick is refused
		for i := 0; i < 30*62 && a.hero.GUID != hero; i++ {
			s.drive(0.016, actor{a, steady(input{})})
		}
		if a.hero.GUID != hero {
			t.Fatalf("the pick of %#x never came", hero)
		}
		if hero == tankHero {
			s.drive(0.5, actor{a, steady(input{})})
			if charge := ultCharge(a.bodyScript); charge > 10 {
				t.Errorf("the hero after D.Va starts at %.1f: want her mech's charge left behind", charge)
			}
		}
	}
	if after := dvaRespawn(t, s, a); after > 10 {
		t.Errorf("D.Va back after another hero starts her mech at %.1f: want the charge dropped", after)
	}
}

// pressUlt holds the ultimate's button for a few ticks.
func pressUlt(s *scene, a *Player) {
	for range 3 {
		s.drive(0.016, actor{a, steady(input{buttons: btnUltimate})})
	}
}

// Catches: a mech called after the pilot charged her Call Mech starting at none instead of the charge her last mech had.
func TestDVasNextMechStartsWithTheLastOnesCharge(t *testing.T) {
	t.Parallel()
	s, a, foe, before := dvaMechAt(t, 0.6)
	if !s.a.m.combat.Kill(a, foe) {
		t.Fatal("the hit on the mech did not land")
	}
	for i := 0; i < 40 && (a.driven() != nil || s.a.m.heldShare(a) == 0); i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	s.drive(2, actor{a, steady(input{})})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.1, actor{a, steady(input{})})
	pc, pcost := steeredCharge(t, a)
	pressUlt(s, a)
	for i := 0; i < 50 && a.driven() == nil; i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	if a.driven() == nil {
		t.Fatalf("Call Mech (%.1f of %.1f) brought no mech", pc, pcost)
	}
	s.drive(0.5, actor{a, steady(input{})})
	if after, _ := steeredCharge(t, a); after < before-1e-3 {
		t.Errorf("the last mech had %.1f, the called one starts at %.1f", before, after)
	}
}

// Catches: Self-Destruct leaving the pilot without her Call Mech, or the spent charge coming back with the next mech. The
// blast fills the pilot's Call Mech (0xB2F n18 sends 0x592, 0x26A n75 to n77) and the mech's charge is spent (n32).
func TestDVasSelfDestructFillsCallMechAndSpendsTheMechsCharge(t *testing.T) {
	t.Parallel()
	s, a, _, _ := dvaMechAt(t, 1)
	pressUlt(s, a)
	for i := 0; i < 40 && a.driven() != nil; i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	if a.driven() != nil {
		t.Fatal("Self-Destruct never put the pilot out")
	}
	s.drive(4, actor{a, steady(input{})}) // the fuse is 3 s
	if charge, cost := steeredCharge(t, a); cost <= 0 || charge < cost {
		t.Errorf("the pilot's Call Mech is at %.1f of %.1f after the blast: want it full", charge, cost)
	}
	pressUlt(s, a)
	for i := 0; i < 50 && a.driven() == nil; i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	if a.driven() == nil {
		t.Fatal("Call Mech brought no mech")
	}
	s.drive(0.5, actor{a, steady(input{})})
	if after, cost := steeredCharge(t, a); after > 0.1*cost {
		t.Errorf("the mech after a Self-Destruct starts at %.1f of %.1f: want the spent charge gone", after, cost)
	}
}

// Catches: Echo dying while she drives a Duplicate copy handing the copy's charge to her next body as if it were D.Va's mech.
// Only D.Va's pilot holds a kept mech charge; a clone keeps none (0x0B49 n23, n25 on #28985e).
func TestEchoDrivingACopyKeepsNoMechCharge(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Echo"), 0}, sceneHero{"Bravo", heroNamed(t, "Ashe"), 1})
	s.acked = map[*Player]int{}
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, steady(input{})})
	for i := 0; i < 120 && a.driven() == nil; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
	}
	d := a.driven()
	if d == nil || d.script == nil {
		t.Fatal("Duplicate never gave Echo a copy to drive")
	}
	d.script.SetUltCharge(d.script.UltCost() * 0.6)
	if held := s.a.m.heldShare(a); held != 0 {
		t.Errorf("Echo driving a copy keeps a mech charge of %.2f: want none", held)
	}
}

// Catches: the Self-Destruct bomb (0xB2F, made by the mech's graph) no longer hurting or crediting D.Va once its owner walk
// (STUConfigVarGetProjectileOwner modes 0 and 1) stops at the mech, a body pet, instead of walking on to the pilot. The blast
// kills the foe 10 m ahead and the kill is D.Va's.
func TestDVasSelfDestructKillsAndCreditsHer(t *testing.T) {
	t.Parallel()
	s, a, foe, _ := dvaMechAt(t, 1)
	pressUlt(s, a)
	for i := 0; i < 40 && a.driven() != nil; i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	if a.driven() != nil {
		t.Fatal("Self-Destruct never put the pilot out")
	}
	s.drive(4, actor{a, steady(input{})}) // the fuse is 3 s
	killer, dead, known := s.a.m.combat.KilledBy(foe.body)
	if !known || !dead {
		t.Fatalf("the foe 10 m from the mech lives after the blast (known %v)", known)
	}
	if killer != a.entity && killer != a.body {
		t.Errorf("the blast's kill is credited to %08X, want D.Va's player %08X", killer, a.entity)
	}
}
