// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"fmt"
	"slices"
	"testing"
)

// groundWorld is a search world over a floor at height 0 with, from x = wall on, a raised floor at height step.
type groundWorld struct {
	*tableWorld
	wall, step float64
	none       bool
}

func (w *groundWorld) Ground(from, to [3]float64) (float64, bool, bool) {
	if w.none {
		return 0, false, false
	}
	h := 0.0
	if from[0] >= w.wall {
		h = w.step
	}
	if from[1] < h || to[1] > h {
		return 0, false, true
	}
	return h, true, true
}

// Catches: a non-ticked Shockwave (Doomfist's 01B:B27, Wrecking Ball's 01B:C51) hitting a body up a ledge higher than its
// rise m_maxStepUpHeight, and a ticked one (m_useNewShockwave) walking at all.
func TestAGroundWaveSkipsATargetUpALedgeHigherThanItsRise(t *testing.T) {
	t.Parallel()
	tw := searchWorld()
	foeAt := tw.facts[foe]
	foeAt.Position = [3]float64{4, 0, 0}
	tw.facts[foe] = foeAt
	tw.candidates = []uint32{searcher, foe}
	w := &groundWorld{tableWorld: tw, wall: 2, step: 0}
	a := &tableAsker{w: tw, entity: searcher}
	wave := `{"m_radius": {"$": "STUConfigVarFloat", "m_value": 10}, "m_maxStepUpHeight": {"$": "STUConfigVarFloat", "m_value": 1.45}, ` +
		`"m_maxStepDownHeight": {"$": "STUConfigVarFloat", "m_value": 1.45}, "m_targetMaxHeightOffGround": {"$": "STUConfigVarFloat", "m_value": 1.45}`
	find := func(extra string) []uint32 {
		got := Search(w, searchObj(t, wave+extra+`}`), a)
		return slices.DeleteFunc(got, func(e uint32) bool { return e != foe })
	}
	if got := find(""); len(got) != 1 {
		t.Fatalf("flat ground: %#x, want the foe", got)
	}
	foeAt.Position[1], w.step = 3, 3
	tw.facts[foe] = foeAt
	if got := find(""); len(got) != 0 {
		t.Errorf("foe on a 3 m ledge, rise 1.45: %#x, want nobody", got)
	}
	foeAt.Position[1], w.step = 1, 1
	tw.facts[foe] = foeAt
	if got := find(""); len(got) != 1 {
		t.Errorf("foe on a 1 m step, rise 1.45: %#x, want the foe", got)
	}
	foeAt.Position[1], w.step = 3, 3
	tw.facts[foe] = foeAt
	if got := find(`, "m_useNewShockwave": {"$": "STUConfigVarBool", "m_value": 1}`); len(got) != 1 {
		t.Errorf("a ticked wave walked the ground: %#x, want the foe", got)
	}
	w.none = true
	if got := find(""); len(got) != 1 {
		t.Errorf("a world with no map: %#x, want the foe", got)
	}
	if !walks(w, [3]float64{4, 0, 0}, [3]float64{4, 1, 0}, [3]float64{}, 1, 1, 1) {
		t.Error("walk with no map failed")
	}
	w.none, w.step = false, -3
	foeAt.Position[1] = -3
	tw.facts[foe] = foeAt
	if got := find(""); len(got) != 0 {
		t.Errorf("foe 3 m down a drop of at most 1.45: %#x, want nobody", got)
	}
}

// Catches: a ticked Shockwave (m_useNewShockwave, Reinhardt's Earthshatter 01B:BE n1) hitting a foe who jumps over it (the band
// test wants the ground below the body no more than the rise m_maxStepUpHeight down), and its band wider than the
// segment list's half spread allows (: min(m_coneWidthInDegrees / 2, 0.5672 rad) plus the body's radius over its distance).
func TestATickedWaveMissesAFoeInTheAirAndKeepsToItsSegmentsSpread(t *testing.T) {
	t.Parallel()
	tw := searchWorld()
	tw.candidates = []uint32{foe}
	foeAt := tw.facts[foe]
	w := &groundWorld{tableWorld: tw, wall: 100}
	a := &tableAsker{w: tw, entity: searcher}
	wave := func(cone int) string {
		return fmt.Sprintf(`{"m_radius": {"$": "STUConfigVarFloat", "m_value": 20}, `+
			`"m_maxStepUpHeight": {"$": "STUConfigVarFloat", "m_value": 1.75}, "m_maxStepDownHeight": {"$": "STUConfigVarFloat", "m_value": 1.75}, `+
			`"m_targetMaxHeightOffGround": {"$": "STUConfigVarFloat", "m_value": 1.75}, "m_useNewShockwave": {"$": "STUConfigVarBool", "m_value": 1}, `+
			`"m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, "m_coneWidthInDegrees": {"$": "STUConfigVarInt", "m_value": %d}}`, cone)
	}
	at := func(p [3]float64, cone int) int {
		foeAt.Position = p
		tw.facts[foe] = foeAt
		return len(Search(w, searchObj(t, wave(cone)), a))
	}
	if got := at([3]float64{0, 0, 4}, 50); got != 1 {
		t.Fatalf("foe on the ground 4 m ahead: %d found, want 1", got)
	}
	// 2.5 m up: the band's ray still meets the floor. A miss
	// measures from the origin's height (fx13), so a foe beyond the ray's reach is judged against the wave's origin.
	if got := at([3]float64{0, 2.5, 10}, 50); got != 0 {
		t.Errorf("foe 2.5 m in the air over the band 10 m ahead, rise 1.75: %d found, want 0", got)
	}
	if got := at([3]float64{0, 1, 4}, 50); got != 1 {
		t.Errorf("foe a metre up, rise 1.75: %d found, want 1", got)
	}
	if got := at([3]float64{4, 0, 4}, 120); got != 0 {
		t.Errorf("foe 45 degrees off a 120 degree wave whose segments spread 32.5: %d found, want 0", got)
	}
	if got := at([3]float64{2, 0, 4}, 120); got != 1 {
		t.Errorf("foe 27 degrees off a 120 degree wave: %d found, want 1", got)
	}
}

// floorWorld is a flat floor at height floor (none: no ground at all) whose ray, like a map collision's, finds nothing when
// it starts on or below the surface.
type floorWorld struct {
	floor float64
	none  bool
}

func (w floorWorld) Ground(from, to [3]float64) (float64, bool, bool) {
	if w.none || from[1] <= w.floor || to[1] > w.floor {
		return 0, false, true
	}
	return w.floor, true, true
}

// Catches (fx13): Reinhardt's Earthshatter (01B:BE n1: m_maxStepUpHeight = m_maxStepDownHeight = 1.75, m_coneWidthInDegrees 50, origin 2 m over the
// feet) passing over a foe standing 6 m ahead on a flat floor: the band's ground ray started at the feet, inside the
// floor, missed, and a miss failed. Stock starts it a metre up and on a miss measures from the
// origin's height.
func TestTheEarthshatterBandFindsAFoeOnAFlatFloor(t *testing.T) {
	t.Parallel()
	const rise, drop, cone, radius = 1.75, 1.75, 50, 0.7
	origin, axis := [3]float64{0, 3, 0}, [3]float64{0, 0, 1}
	if !inBand(floorWorld{floor: 1}, origin, axis, [3]float64{0, 1, 6}, radius, cone, rise, drop) {
		t.Errorf("foe on the floor 6 m ahead: out of the band, want in")
	}
	if inBand(floorWorld{floor: 1}, origin, axis, [3]float64{0, 3, 6}, radius, cone, rise, drop) {
		t.Errorf("foe 2 m over the floor (jumped): in the band, want out")
	}
	if !inBand(floorWorld{none: true}, origin, axis, [3]float64{0, 4.5, 6}, radius, cone, rise, drop) {
		t.Errorf("no ground, feet 1.5 m over the origin: out, want in (a miss measures from the origin)")
	}
	if inBand(floorWorld{none: true}, origin, axis, [3]float64{0, 5, 6}, radius, cone, rise, drop) {
		t.Errorf("no ground, feet 2 m over the origin: in, want out")
	}
}
