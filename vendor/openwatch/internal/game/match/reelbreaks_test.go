// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// A fence broken in the match is broken in its reels: a kill cam over the break breaks it on its tick, a later one opens with
// it broken (#247).
func TestAFenceBrokenInTheMatchIsBrokenInItsReels(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroGUID(t, testDeps(t), "Soldier: 76"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{40, 0, 0})
	s.drive(0.5, actor{a, steady(input{})}, actor{e, steady(input{})})
	fence := standFence(s, a, 1, 25, 0)
	m := s.a.m
	before := m.tick
	broke := 0
	s.drive(0.6, actor{a, func(int) input {
		if broke == 0 && !m.props.Field.Intact(fence.bit) {
			broke = m.tick
		}
		return input{buttons: hk4Melee, held: true}
	}}, actor{e, steady(input{})})
	if !fence.broken || m.props.Field.Intact(fence.bit) {
		t.Fatal("the quick melee left the fence whole")
	}
	s.drive(1, actor{a, steady(input{})}, actor{e, steady(input{})})
	want := world.BreakByte{Index: uint8(fence.bit / 8), Value: 0xFF &^ (1 << (fence.bit % 8))}
	codec := m.deps.Messages

	// a kill cam over the break: the frame of the tick the field changed breaks it, no frame before
	data, err := m.cutReel(a, a.entity, before, m.tick, codec)
	if err != nil || len(data) == 0 {
		t.Fatalf("no reel (%v)", err)
	}
	r, err := servertest.ReadReelWith(data, codec)
	if err != nil {
		t.Fatal(err)
	}
	var at []uint32
	for _, f := range r.Frames {
		if len(f.Breaks) > 0 {
			if !slices.Equal(f.Breaks, []world.BreakByte{want}) {
				t.Errorf("tick %d breaks %v, want %v", f.Tick, f.Breaks, want)
			}
			at = append(at, f.Tick)
		}
	}
	if len(at) != 1 || (broke != 0 && at[0] > uint32(broke)) {
		t.Fatalf("the field is told at ticks %v, want once, at the break (seen broken at tick %d)", at, broke)
	}

	// a reel cut after the break: its first frame opens with the fence broken
	late := int(at[len(at)-1]) + 1
	data, err = m.cutReel(a, a.entity, late, m.tick, codec)
	if err != nil || len(data) == 0 {
		t.Fatalf("no late reel of ticks %d..%d (%v)", late, m.tick, err)
	}
	if r, err = servertest.ReadReelWith(data, codec); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Frames[0].Breaks, []world.BreakByte{want}) {
		t.Errorf("the late reel's first frame breaks %v, want %v", r.Frames[0].Breaks, want)
	}
}
