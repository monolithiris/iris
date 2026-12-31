// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math/rand"
	"slices"
	"testing"
)

// Catches: a solid's box asked before its refresh (posedHere) while the refresh would still move it.
func TestASolidIsPosedOnlyForTheTickAndViewItWasRefreshedAt(t *testing.T) {
	for name, change := range map[string]func(*Match){
		"the next tick": func(m *Match) { m.tick++ }, "another view": func(m *Match) { m.viewLag = 0.05 }, "other leaves": func(m *Match) { m.leafLag++ },
	} {
		m := &Match{}
		m.tick = 100
		s := &solid{idle: &idleLoop{}}
		if m.posedHere(s) {
			t.Fatal("a solid never refreshed is posed")
		}
		s.stamp, s.stamped, s.lag, s.leafLag = m.clock(), true, 0, m.leafLag // as refresh leaves it
		if !m.posedHere(s) {
			t.Fatal("a refreshed solid is not posed")
		}
		if change(m); m.posedHere(s) {
			t.Errorf("%s: still posed", name)
		}
	}
}

// scanOrder takes, in number order and once each, every solid that moves and every fixed solid whose box meets the scan's box
// (x, z), over solids filed while the match grows, small and wide boxes, and nested scans.
func TestScanOrderTakesEverySolidAScanCanPass(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	m := &Match{}
	box := func(span float64) ([3]float64, [3]float64) {
		x, z := r.Float64()*200-100, r.Float64()*200-100
		w, d := r.Float64()*span, r.Float64()*span
		return [3]float64{x, 0, z}, [3]float64{x + w, 3, z + d}
	}
	add := func(n int) {
		for range n {
			s := solid{}
			s.low, s.high = box(30)
			if r.Intn(5) == 0 {
				s.idle = &idleLoop{} // moves: every scan takes it
			}
			if r.Intn(40) == 0 {
				s.low[0], s.high[0] = -500, 500 // too wide to file
			}
			m.solids = append(m.solids, s)
		}
	}
	add(300)
	check := func(low, high [3]float64) {
		order := m.scanOrder(low[0], low[2], high[0], high[2])
		defer m.scanDone(order)
		if !slices.IsSorted(order) || len(slices.Compact(slices.Clone(order))) != len(order) {
			t.Fatalf("not in number order once each: %v", order)
		}
		for i := range m.solids {
			s := &m.solids[i]
			meets := !(high[0] < s.low[0] || low[0] > s.high[0] || high[2] < s.low[2] || low[2] > s.high[2])
			if (!s.fixed() || meets) && !slices.Contains(order, i) {
				t.Fatalf("box %v..%v left out solid %d (%v..%v, fixed %v)", low, high, i, s.low, s.high, s.fixed())
			}
		}
	}
	for round := range 2000 {
		if round == 1000 {
			add(50) // solids made after the first scans
		}
		low, high := box([]float64{0, 2, 20, 400}[round%4])
		check(low, high)
		if round%10 == 0 { // a scan within a scan has a list of its own
			outer := m.scanOrder(low[0], low[2], high[0], high[2])
			kept := slices.Clone(outer)
			check(box(5))
			if !slices.Equal(outer, kept) {
				t.Fatal("a scan within a scan changed the outer list")
			}
			m.scanDone(outer)
		}
	}
}
