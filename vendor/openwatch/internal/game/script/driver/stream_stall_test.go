// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/bits"
)

// Deltas built between two sends (Join), as after a server stall: past the first join a delta that begins or ends no state is
// covered by the next one, one that does stays chained, and past maxStateJoins every one is covered, so the client, which
// applies one C = 1 chunk a step, is left only so many steps behind.
func TestJoinCoversWhatBeginsNothingPastTheFirstAndAllPastTheBound(t *testing.T) {
	s := NewStream(1)
	s.Delta(&bits.Writer{}, newSnapshot(0), KeySet{})
	s.Arrived(1)
	v := Key{Kind: KindVar, A: 1, B: 1}
	st := Key{Kind: KindState, A: 1, B: 2}
	delta := func(on bool, keys KeySet) int {
		snap := newSnapshot(0)
		snap.States.Put(StateKey{1, 2}, StateInfo{Active: on})
		first := s.Delta(&bits.Writer{}, snap, keys).ChunkFirst
		s.Join()
		return first
	}
	var got []int
	for _, d := range []struct {
		on   bool
		keys KeySet
	}{
		{false, KeySet{v: true}},  // joined: the first join
		{false, KeySet{v: true}},  // begins nothing: covered
		{true, KeySet{st: true}},  // begins the state: joined
		{false, KeySet{st: true}}, // ends it: joined, the third
		{true, KeySet{st: true}},  // past the bound: covered
		{true, KeySet{v: true}},
	} {
		got = append(got, delta(d.on, d.keys))
	}
	want := []int{2, 3, 3, 4, 5, 5}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("the deltas begin at %v, want %v", got, want)
		}
	}
	s.Went()
	if first := s.Delta(&bits.Writer{}, newSnapshot(0), KeySet{}).ChunkFirst; first != 2 {
		t.Fatalf("after the datagram the next delta begins at %d, want 2: from the base", first)
	}
}
