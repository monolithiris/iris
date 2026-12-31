// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math/rand"
	"reflect"
	"testing"
)

// MayHaveOnStates answers for every state of an instance what MayHaveOn answers for each, with the snapshots held as one table and
// as runs, a base and none, and chunks that share a snapshot.
// Catches: another snapshot winning where two hold a state on, and a neighbour instance's states taken in.
func TestMayHaveOnStatesIsMayHaveOnOfEach(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	const ids, states = 5, 6
	classes := []string{"a", "b", "c", "d"}
	snap := func() *Snapshot {
		var flat Table[StateKey, StateInfo]
		var runs []Table[StateKey, StateInfo]
		for id := range ids {
			var run Table[StateKey, StateInfo]
			for index := range states {
				if rng.Intn(3) == 0 {
					run = append(run, Entry[StateKey, StateInfo]{StateKey{id, index}, StateInfo{Class: classes[rng.Intn(len(classes))], Active: rng.Intn(2) == 0}})
				}
			}
			if len(run) > 0 {
				runs = append(runs, run)
				flat = append(flat, run...)
			}
		}
		if rng.Intn(2) == 0 {
			return &Snapshot{States: TableOfRuns(runs)}
		}
		return &Snapshot{States: TableOf(flat)}
	}
	on := 0
	for round := range 2000 {
		s := &Stream{}
		if rng.Intn(3) > 0 {
			s.base = snap()
		}
		last := snap()
		for k := range rng.Intn(6) {
			if rng.Intn(3) > 0 {
				last = snap()
			}
			s.pending.put(k+1, pendingChunk{snapshot: last})
		}
		for id := range ids + 1 {
			got, n := s.MayHaveOnStates(id), 0
			for index := range states {
				want, ok := s.MayHaveOn(StateKey{id, index})
				have, held := got[index]
				if ok != held || want.Class != have.Class || want.Active != have.Active {
					t.Fatalf("round %d, state %d of %d: %v %v, want %v %v", round, index, id, have, held, want, ok)
				}
				if ok {
					n++
				}
			}
			if n != len(got) {
				t.Fatalf("round %d, instance %d: %d states, want %d", round, id, len(got), n)
			}
			on += n
		}
	}
	if on == 0 {
		t.Fatal("no state was on: the test shows nothing")
	}
}

// What a stream remembers of the pending chunks (toldOf) answers as a stream that remembers nothing, while chunks are sent and
// acknowledged between the questions.
// Catches: a chunk sent since the last question left out, and an answer kept past an acknowledgement.
func TestWhatWasToldOfAnInstanceIsAsLookedUpAnew(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	const ids, states = 4, 4
	snap := func() *Snapshot {
		s := &Snapshot{Instances: map[int]InstanceInfo{}}
		var flat Table[StateKey, StateInfo]
		for id := range ids {
			if rng.Intn(3) > 0 {
				continue
			}
			s.Instances[id] = InstanceInfo{Graph: rng.Intn(1000)}
			for index := range states {
				flat = append(flat, Entry[StateKey, StateInfo]{StateKey{id, index}, StateInfo{Class: string(rune('a' + rng.Intn(9))), Active: rng.Intn(2) == 0}})
			}
		}
		s.States = TableOf(flat)
		return s
	}
	known := 0
	for round := range 300 {
		s := &Stream{base: snap()}
		for range 60 {
			switch n := len(s.pending.list); {
			case rng.Intn(8) == 0 && n > 0:
				s.Arrived(s.pending.list[rng.Intn(n)].last)
			case rng.Intn(3) > 0:
				s.last++
				s.pending.put(s.last, pendingChunk{snapshot: snap(), first: s.baseLast + 1})
			}
			for id := range ids {
				if rng.Intn(3) == 0 {
					continue // not every question comes every tick
				}
				anew := &Stream{base: s.base, pending: s.pending}
				got, ok := s.KnownInstance(id)
				want, wantOK := anew.KnownInstance(id)
				if ok != wantOK || got.Graph != want.Graph {
					t.Fatalf("round %d, instance %d: %v %v, want %v %v", round, id, got, ok, want, wantOK)
				}
				if on, wantOn := s.MayHaveOnStates(id), anew.MayHaveOnStates(id); !reflect.DeepEqual(on, wantOn) {
					t.Fatalf("round %d, instance %d: on %v, want %v", round, id, on, wantOn)
				}
				if ok {
					known++
				}
			}
		}
	}
	if known == 0 {
		t.Fatal("no instance was known: the test shows nothing")
	}
}
