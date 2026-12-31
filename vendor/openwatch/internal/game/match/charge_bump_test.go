// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// The charge's bumps (graph 0x7D), what the data does:
// - into another charger: TrackTargets n155 (state of n150, which holds #596 true while the charge is on; its filter
// takes an enemy whose #596 is on) writes #597; n154 (count > 0) -> n152 (#597[0]'s #9161 or #6601): false -> n156
// #59 = 2 (the run ends) and PlayScript n153 runs 0x224E on the charger, n160 #11401 = true and n161 runs 0x224E on
// #597. The first to find the other ends both runs: the other's 0x224E takes its charge down.
// - into a solid deployable: TrackTargets n122 (in the run n88, radius 0.5 + #9339) takes an enemy with kind 0x40 whose
// #961 is on or which passes kind 0x80 (its condition: #8.#961 || STUConfigVarGetEntityPassesFilter(#8, kinds 128)); n123 -> n52 #59 = 2,
// ModifyHealth n125 deals m_amount 175 to #6836, n124 runs 0x224E on it. The graphs that set #961: 0x636 (Mei's Ice Wall),
// 0xD00 (body 0x174E), 0x11E0 (Gunship), 0x1547 (Boat), 0x1688 (Torbjorn's turret 0x28B7). Reinhardt's barrier sets
// none, so the run goes through it (INFERRED from the data: the barrier's kind bits are the server's HYPOTHESIS,
// gap-object-kinds).
const (
	chargeBumpScript = 0x224E // the bump's knock, played on both chargers (n153, n161)
	chargeBumpWall   = 175.0  // n125's m_amount
)

// chargeBumped reports whether the player's script runs the bump's 0x224E now.
func chargeBumped(p *Player) bool {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == chargeBumpScript {
			return true
		}
	}
	return false
}

// Catches: two chargers that meet running through each other or carrying each other (n155 finding no charger: #596 not
// read off the other's instance), the bump dealing damage, or 0x224E not played on both.
func TestTwoChargesThatMeetBothEndWithTheBump(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", chargeHero, 0}, sceneHero{"Bravo", chargeHero, 1})
	a, b := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(b, a, [3]float64{0, 0, 14})
	s.acked = map[*Player]int{}
	ha, hb := healthOf(s, a), healthOf(s, b)
	ended := map[*Player]int{}
	bumped := map[*Player]bool{}
	i := 0
	s.a.onTick = func() {
		i++
		for _, p := range []*Player{a, b} {
			if victim := expr.ToEntity(chargeVar(p, chargeVictim)); victim == a.body || victim == b.body {
				t.Fatalf("tick %d: %s carries the other charger", i, p.name)
			}
			if _, done := ended[p]; !done && i > 40 && expr.Int(chargeVar(p, chargeRunning)) != 1 {
				ended[p] = i
			}
			bumped[p] = bumped[p] || chargeBumped(p)
		}
	}
	s.drive(3, actor{a, steady(input{buttons: btnShift})}, actor{b, steady(input{buttons: btnShift, yaw: 32767})})
	for _, p := range []*Player{a, b} {
		at, done := ended[p]
		if !done || at > 80 {
			t.Errorf("%s's run ended at tick %d (done %v): want it ended where the two met (about tick 60)", p.name, at, done)
		}
		if !bumped[p] {
			t.Errorf("%s never ran the bump's 0x%X", p.name, chargeBumpScript)
		}
	}
	if la, lb := ha-healthOf(s, a), hb-healthOf(s, b); la != 0 || lb != 0 {
		t.Errorf("the chargers lost %.0f and %.0f: the bump deals nothing", la, lb)
	}
}

// Catches: the charge running through an enemy's Ice Wall piece (n122 not taking #961) or the bump not dealing the piece
// n125's 175.
func TestTheChargeStopsAtAnIceWallPieceForItsHundredSeventyFive(t *testing.T) {
	t.Parallel()
	s, mei, r, pieces := iceWallScene(t, modelFloorLibrary(t, practice([2]int{1, 1})), chargeHero)
	if len(pieces) == 0 {
		t.Fatal("no Ice Wall piece stands")
	}
	s.placeFrom(r, mei, [3]float64{0, 0, 16}) // 11 m beyond the wall, facing it
	s.acked = map[*Player]int{}
	host := madeHost{s.a.m}
	before := map[uint32]float64{}
	for _, p := range pieces {
		h, _ := host.Health(p.ID)
		before[p.ID] = h[0]
	}
	s.drive(3, actor{mei, steady(input{})}, actor{r, steady(input{buttons: btnShift, yaw: 32768})})
	lost := 0.0
	for _, p := range pieces {
		h, _ := host.Health(p.ID)
		lost += before[p.ID] - h[0]
	}
	if lost != chargeBumpWall {
		t.Errorf("the wall's pieces lost %.0f, want n125's %.0f", lost, chargeBumpWall)
	}
	if z := r.mover.Position[2]; z < pieces[0].Position.Z {
		t.Errorf("the charger ends at z %.2f, past the wall at z %.2f", z, pieces[0].Position.Z)
	}
}

// Catches: an enemy Reinhardt's barrier stopping the charge. No node of 0x7D takes it (above), so the run goes on and catches
// the Reinhardt behind it.
func TestTheChargeGoesThroughABarrierAndCatchesItsHolder(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, serverOnly(func(d *Deps) { d.Collision = modelFloorLibrary(t, practice(sizes)) }),
		sceneHero{"Alpha", chargeHero, 0}, sceneHero{"Bravo", chargeHero, 1})
	a, b := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	for i := 0; i < 20 && (a.handingOver() || b.handingOver()); i++ {
		s.drive(0.1, actor{a, steady(input{})}, actor{b, steady(input{})})
	}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(b, a, [3]float64{0, 0, 14})
	shield := input{buttons: btnSecondary, held: true, yaw: 32768}
	s.drive(1, actor{a, steady(input{})}, actor{b, steady(shield)})
	if len(s.madeAll()) == 0 {
		t.Fatal("no barrier up")
	}
	caught := false
	s.a.onTick = func() { caught = caught || expr.ToEntity(chargeVar(a, chargeVictim)) == b.body }
	s.drive(2, actor{a, steady(input{buttons: btnShift})}, actor{b, steady(shield)})
	if !caught {
		t.Fatal("the charge never caught the Reinhardt behind his barrier")
	}
}
