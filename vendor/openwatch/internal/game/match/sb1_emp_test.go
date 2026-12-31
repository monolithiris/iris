// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
)

// empCase is a target for Sombra's EMP: the hero, what it holds before the EMP (its barrier), whether that needs the ult.
type empCase struct {
	hero    string
	in      input
	ult     bool
	barrier bool
}

var empCases = []empCase{
	{"Reinhardt", input{buttons: btnSecondary, held: true}, false, true},
	{"Sigma", input{buttons: btnSecondary}, false, true},
	{"Winston", input{buttons: zBtnE}, false, true},
	{"Brigitte", input{buttons: btnSecondary, held: true}, false, true},
	{"D.Va", input{buttons: btnSecondary, held: true}, false, false},
	{"Zenyatta", input{}, false, false},
	{"Symmetra", input{}, false, false},
	{"Torbjörn", input{}, false, false},
	// sb4: a made entity that is no barrier (0x0B32 n8 false -> n9, the shield-strip tags) keeps its health and armour: D.Va's
	// mech 0x0407 (300 + 300) went 600 -> 0 live (client healthsync) and died; Torbjörn's turret 0x28B7 is the bench's.
	{"Torbjörn", input{buttons: btnShift}, false, false},
	// sb2: the ults that hold a barrier or a pool (bench rows; the barrier check only where the row makes one).
	// Lúcio's Sound Barrier: 722 temporary shields -> 0. Not rows: Brigitte's Rally (its armour grows 80 -> 100 during the
	// run, the kept-armour check cannot judge it) and Symmetra's Photon Barrier (one press does not place it here).
	{"Lúcio", input{buttons: zBtnUltimate}, true, false},
}

// empRunMade is empRun and the made entities' pools that changed (entity -> before, after; gone: after all -1).
func empRunMade(t *testing.T, c empCase) (before, after [3]float64, madeBefore, madeAfter int, changed map[uint32][2][3]float64) {
	changed = map[uint32][2][3]float64{}
	pools := map[uint32][3]float64{}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Sombra", empHero(t, "Sombra"), 0}, sceneHero{"Target", empHero(t, c.hero), 1})
	so, tg := s.order[0], s.order[1]
	s.placeFrom(so, so, [3]float64{0, 0, 30})
	s.placeFrom(tg, so, [3]float64{0, 0, 8})
	so.bodyScript.SetUltCharge(so.bodyScript.UltCost())
	if c.ult {
		tg.bodyScript.SetUltCharge(tg.bodyScript.UltCost())
	}
	face := c.in
	face.yaw = 32768 // toward Sombra
	s.drive(0.3, actor{so, steady(input{})}, actor{tg, steady(input{yaw: 32768})})
	s.drive(1.0, actor{so, steady(input{})}, actor{tg, steady(face)})
	if s.a.m.made != nil {
		madeBefore = len(bodiesMade(s.a.m))
	}
	before = s.a.m.combat.VitalsOf(tg).Now
	if s.a.m.made != nil {
		for _, e := range bodiesMade(s.a.m) {
			if v := s.a.m.combat.Vitals(e.ID); v != nil {
				t.Logf("MADE before %s %08X def %X pools %v", c.hero, e.ID, e.Definition, v.Now)
				pools[e.ID] = v.Now
			} else {
				t.Logf("MADE before %s %08X def %X no pools", c.hero, e.ID, e.Definition)
			}
		}
	}
	hold := face
	hold.buttons = face.buttons
	if !face.held {
		hold.buttons = 0
	}
	s.drive(0.3, actor{so, steady(input{buttons: zBtnUltimate})}, actor{tg, steady(hold)})
	s.drive(1.5, actor{so, steady(input{})}, actor{tg, steady(hold)})
	after = s.a.m.combat.VitalsOf(tg).Now
	if s.a.m.made != nil {
		for _, e := range bodiesMade(s.a.m) {
			if v := s.a.m.combat.Vitals(e.ID); v != nil {
				t.Logf("MADE after %s %08X def %X pools %v pos %v", c.hero, e.ID, e.Definition, v.Now, e.Position)
				if was, ok := pools[e.ID]; ok {
					if was != v.Now {
						changed[e.ID] = [2][3]float64{was, v.Now}
					}
					delete(pools, e.ID)
				}
			}
		}
	}
	if s.a.m.made != nil {
		// a broken barrier is gone (no dead clip in its set: entities.PlaysDead, DeadSeconds after the EMP) or, one a
		// StateUnkillable spends to 1 (Sigma's 0x2D25, Brigitte's 0x2284), stands spent at 1 for its owner to regrow
		// (TestSombrasEMPBreaksASpentBarrierWhichLivesAndRegrows)
		for _, e := range bodiesMade(s.a.m) {
			if v := s.a.m.combat.Vitals(e.ID); v == nil || v.Total() > 1 {
				madeAfter++
			}
		}
	}
	for id, was := range pools { // stood before with pools, gone after
		changed[id] = [2][3]float64{was, {-1, -1, -1}}
	}
	return
}

// Catches: Sombra's EMP (0x0B31 n40 -> 0x0B32 on each target) leaving a barrier standing or touching more than the shields.
// DATA: 0x0B32 n8 (tag 0x3A, the barriers) -> n3, ModifyHealth 10000 with m_evenIfInvincible = 1 (lethal: through a StateUnkillable);
// the heroes -> n9, 10000 with tags 0x25A/0x2DA6/0x2910 whose mods leave only the shields (all of them) to take it, then the
// hack 0x0B1F. Sigma's 0x2D25 and Brigitte's 0x2284 barriers stop at the spent floor (1), which breaks them (p110_dead2).
func TestSombrasEMPBreaksEveryBarrierAndTakesOnlyShields(t *testing.T) {
	for _, c := range empCases {
		c := c
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			b, a, mb, ma, changed := empRunMade(t, c)
			t.Logf("%s pools(h,a,s) %v -> %v made %d -> %d", c.hero, b, a, mb, ma)
			if !c.barrier {
				for id, ch := range changed {
					if ch[1][0] < ch[0][0] || ch[1][1] < ch[0][1] { // a turret still building grows
						t.Errorf("%s: made entity %08X pools %v -> %v, want health and armour not lower (no barrier: n9)", c.hero, id, ch[0], ch[1])
					}
				}
			}
			if c.barrier && (mb == 0 || ma != 0) {
				t.Errorf("%s: barrier made %d before, %d standing after the EMP, want 1 -> 0", c.hero, mb, ma)
			}
			if a[0] != b[0] || a[1] != b[1] || a[2] != 0 {
				t.Errorf("%s: pools %v -> %v, want health and armour kept and the shields at 0", c.hero, b, a)
			}
		})
	}
}

func empHero(t *testing.T, name string) uint64 {
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == name {
			return h.GUID
		}
	}
	t.Fatalf("no hero %s", name)
	return 0
}
