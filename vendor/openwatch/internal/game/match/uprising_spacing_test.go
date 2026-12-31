// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/driver"
)

// Catches: units of a wave choosing one destination and shaking against each other: 0xD8F reserves each unit's destination in the
// spatial registry (radius 2.2) and keeps the next one's fit sphere (radius 1) out of it, and 0xD80 bends the walk away from neighbours
// within 1.5 m. All of it has to come off the graphs that are running.
func TestUprisingUnitsReserveTheirDestinationsAndKeepApart(t *testing.T) {
	a, p := payloadDefenceWithPlayer(t)
	var reserved []driver.Reservation
	reach := 0.0
	for waited := 0; waited < 90 && (len(reserved) == 0 || reach == 0); waited++ {
		wakeAnAmbush(t, a, p, waited)
		a.run(1)
		if found := a.m.made.Reservations(); len(found) > 0 {
			reserved = found
		}
		for e := range a.m.madeSet().Each() {
			if e.Mover() != nil {
				reach = max(reach, a.m.made.MoveMutators(e.ID).SeparationReach)
			}
		}
	}
	if len(reserved) == 0 {
		t.Fatal("no unit reserved its destination")
	}
	if got := reserved[0]; got.Radius != 2.2 && math.Abs(got.Radius-2.2) > 1e-6 {
		t.Errorf("a reservation of radius %v, the graph's is 2.2", got.Radius)
	}
	if reach != 1.5 {
		t.Errorf("the separation reach is %v, 0xD80's is 1.5", reach)
	}
}

// wakeAnAmbush stands the player around a Nulltrooper, a side a second: they wait in ambush (0xEB6) until a foe is in front of them.
func wakeAnAmbush(t *testing.T, a *bench, p *Player, second int) {
	t.Helper()
	for e := range a.m.madeSet().Each() {
		if e.Definition&0xFFFFFF != 0x184A || e.Mover() == nil || e.Died() {
			continue
		}
		at, turn := e.Mover().Position, float64(second)*math.Pi/2
		if err := a.m.Teleport(p, [3]float64{at[0] + 6*math.Sin(turn), at[1] + 0.2, at[2] + 6*math.Cos(turn)}); err != nil {
			t.Log(err)
		}
		return
	}
}

// Catches: a walk that shook on the spot: the heading of a unit that is moving turning back on itself update after update.
func TestUprisingWalkingUnitsDoNotShake(t *testing.T) {
	a := startPayloadDefence(t)
	type track struct {
		last, step [2]float64
		seen       bool
	}
	tracks := map[uint32]*track{}
	reversals, steps := 0, 0
	for tick := 0; tick < 60*30; tick++ {
		a.run(1.0 / 60)
		for e := range a.m.madeSet().Each() {
			if e.Mover() == nil || e.Died() {
				continue
			}
			at := e.Mover().Position
			now := [2]float64{at[0], at[2]}
			tr := tracks[e.ID]
			if tr == nil {
				tracks[e.ID] = &track{last: now}
				continue
			}
			step := [2]float64{now[0] - tr.last[0], now[1] - tr.last[1]}
			tr.last = now
			if math.Hypot(step[0], step[1]) < 0.005 {
				tr.seen = false
				continue
			}
			steps++
			if tr.seen && step[0]*tr.step[0]+step[1]*tr.step[1] < 0 {
				reversals++
			}
			tr.step, tr.seen = step, true
		}
	}
	if steps == 0 {
		t.Fatal("no unit walked")
	}
	if share := float64(reversals) / float64(steps); share > 0.05 {
		t.Errorf("%d of %d steps turned back on the one before (%.1f%%)", reversals, steps, share*100)
	} else {
		t.Logf("%d of %d steps turned back", reversals, steps)
	}
}
