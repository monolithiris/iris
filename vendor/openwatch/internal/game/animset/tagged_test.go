// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package animset

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// The bot animation query over a tagged table: exact ids
// must all be there, a category word must be counted as (exact words only by the very category), a carried range must hold
// the value in 1/64 units (a reversed range is the outside), and the scores rank the very category over a parent and the
// middle of a range over its edge.
// Catches: a missing exact id passing, the word's exact bit ignored, a range read in metres, a wrapped range read as empty.
func TestTheTaggedQueryAndItsScores(t *testing.T) {
	t.Parallel()
	const (
		child  = guidname.AnimCategoryHitRight
		parent = guidname.AnimCategoryStill
	)
	rng := func(lo, hi int16) uint32 { return uint32(uint16(lo)) | uint32(uint16(hi))<<16 }
	s := &Set{Parents: map[uint64][]uint64{child: {parent}}, Tagged: []Tagged{
		{Alias: 1, ExactIDs: []uint32{13294, 10644}, Words: []uint32{0, 0x205}, RangeIDs: []uint32{10645}, Ranges: []uint32{rng(0, 128)}},
		{Alias: 2, ExactIDs: []uint32{13294, 10644}, Words: []uint32{0, 0x09}, RangeIDs: []uint32{10645}, Ranges: []uint32{rng(-64, 64)}},
		{Alias: 3, ExactIDs: []uint32{13294, 10644}, Words: []uint32{0, 0x80000009}},
		{Alias: 4, ExactIDs: []uint32{13385, 10644}, Words: []uint32{0, 0x205}},
		{Alias: 5, ExactIDs: []uint32{13294}, RangeIDs: []uint32{10645}, Ranges: []uint32{rng(64, -64)}},
	}}
	aliases := func(es []*Tagged) []uint64 {
		var out []uint64
		for _, e := range es {
			out = append(out, e.Alias)
		}
		return out
	}
	got := aliases(s.Query([]Exact{{ID: 13294}, {ID: 10644, Value: child}}, []Within{{ID: 10645, X: 0.5}}))
	if want := []uint64{1, 2}; !equal(got, want) {
		t.Errorf("query at 0.5 m: %v, want %v (3: exact parent, 4: other request, 5: no category tag)", got, want)
	}
	if got := aliases(s.Query([]Exact{{ID: 13294}}, []Within{{ID: 10645, X: 1.5}})); !equal(got, []uint64{1, 3, 5}) {
		t.Errorf("query at 1.5 m: %v, want [1 3 5] (2 is -1..1 m; 5's reversed range holds 1.5)", got)
	}
	if a, b := s.ExactScore(&s.Tagged[0], 10644, child), s.ExactScore(&s.Tagged[1], 10644, child); a != 64 || b != 60 {
		t.Errorf("category scores %d / %d, want 64 for the very category and 60 for its first parent", a, b)
	}
	if mid, edge := s.RangeScore(&s.Tagged[0], 10645, 1), s.RangeScore(&s.Tagged[0], 10645, 0); mid != 64 || edge != 1 {
		t.Errorf("range scores %d at the middle / %d at the edge, want 64 / 1", mid, edge)
	}
	if got := s.RangeScore(&s.Tagged[4], 10645, 1.5); got != 32 {
		t.Errorf("reversed range score %d, want 32", got)
	}
}

func equal(a, b []uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
