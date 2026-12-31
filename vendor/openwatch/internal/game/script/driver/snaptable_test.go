// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math/rand"
	"reflect"
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/statescript"
)

// A table held as runs reads as the same entries in one block: its length, lookups, order, cursor and side-by-side walk.
func TestATableHeldAsRunsReadsAsItsEntries(t *testing.T) {
	random := rand.New(rand.NewSource(7))
	for round := range 500 {
		var flat Table[VarKey, SnapVar]
		for owner := range random.Intn(8) {
			for id := range random.Intn(5) {
				flat = append(flat, Entry[VarKey, SnapVar]{VarKey{owner * 2, id * 3}, SnapVar{Value: random.Intn(9)}})
			}
		}
		var runs []Table[VarKey, SnapVar]
		for i := 0; i < len(flat); {
			j := i + 1
			for j < len(flat) && flat[j].Key[0] == flat[i].Key[0] {
				j++
			}
			runs = append(runs, flat[i:j:j])
			i = j
		}
		held, one := TableOfRuns(runs), TableOf(flat)
		if len(flat) == 0 && (!held.Same(one) || !one.Same(held)) {
			t.Fatalf("round %d: two empty tables, one held as runs, are not one", round)
		}
		sameEntry := func(a, b Entry[VarKey, SnapVar]) bool { return a.Key == b.Key && a.Value.Value == b.Value.Value }
		if held.Len() != len(flat) || !slices.EqualFunc(held.Flat(), flat, sameEntry) {
			t.Fatalf("round %d: %d entries %v, want %v", round, held.Len(), held.Flat(), flat)
		}
		var walked []VarKey
		for e := range held.All() {
			walked = append(walked, e.Key)
		}
		var cursor []VarKey
		for c := held.Cursor(); !c.Done(); c.Next() {
			cursor = append(cursor, c.At().Key)
		}
		var want []VarKey
		for _, e := range flat {
			want = append(want, e.Key)
		}
		if !slices.Equal(walked, want) || !slices.Equal(cursor, want) {
			t.Fatalf("round %d: All %v, Cursor %v, want %v", round, walked, cursor, want)
		}
		for owner := -1; owner < 18; owner++ {
			for id := -1; id < 16; id++ {
				k := VarKey{owner, id}
				got, ok := held.Get(k)
				exp, expOK := one.Get(k)
				if ok != expOK || got.Value != exp.Value {
					t.Fatalf("round %d: Get(%v) = %v %v, want %v %v", round, k, got, ok, exp, expOK)
				}
				block, at, found := held.Find(k)
				if found != expOK || found && block[at].Key != k {
					t.Fatalf("round %d: Find(%v) = %v at %d", round, k, found, at)
				}
			}
		}
		// against another table, one changed entry and one key less
		other := slices.Clone(flat)
		if len(other) > 0 {
			other[random.Intn(len(other))].Value.Value = 99
			other = slices.Delete(other, 0, 1)
		}
		type call struct {
			k    VarKey
			a, b any
		}
		record := func(out *[]call) func(k VarKey, a, b *SnapVar) {
			return func(k VarKey, a, b *SnapVar) {
				c := call{k: k}
				if a != nil {
					c.a = a.Value
				}
				if b != nil {
					c.b = b.Value
				}
				*out = append(*out, c)
			}
		}
		var plain, tables []call
		Walk(flat, other, record(&plain))
		WalkTables(held, TableOf(other), record(&tables))
		if !slices.Equal(plain, tables) {
			t.Fatalf("round %d: WalkTables %v, Walk %v", round, tables, plain)
		}
	}
}

// A cursor at a key starts at that key, or at the first one after it, and walks on across the runs, an owner's cut in pieces
// too, as it does in the table held in one block.
func TestACursorAtAKeyWalksOnFromItsPlace(t *testing.T) {
	random := rand.New(rand.NewSource(11))
	for round := range 300 {
		var flat Table[VarKey, SnapVar]
		for owner := range random.Intn(6) {
			for id := range random.Intn(7) {
				flat = append(flat, Entry[VarKey, SnapVar]{VarKey{owner * 2, id * 3}, SnapVar{Value: id}})
			}
		}
		piece := 1 + random.Intn(3)
		var runs []Table[VarKey, SnapVar]
		for i := 0; i < len(flat); {
			j := i + 1
			for j < len(flat) && flat[j].Key[0] == flat[i].Key[0] && j-i < piece {
				j++
			}
			runs = append(runs, flat[i:j:j])
			i = j
		}
		for _, table := range []SnapTable[VarKey, SnapVar]{TableOfRuns(runs), TableOf(flat)} {
			for owner := -1; owner <= 11; owner++ {
				for id := -1; id <= 19; id++ {
					k := VarKey{owner, id}
					from, _ := slices.BinarySearchFunc(flat, k, func(e Entry[VarKey, SnapVar], k VarKey) int {
						return comparePair([2]int(e.Key), [2]int(k))
					})
					var got []VarKey
					for c := table.CursorAt(k); !c.Done(); c.Next() {
						got = append(got, c.At().Key)
					}
					var want []VarKey
					for _, e := range flat[from:] {
						want = append(want, e.Key)
					}
					if !slices.Equal(got, want) {
						t.Fatalf("round %d, pieces of %d, key %v: walked %v, want %v", round, piece, k, got, want)
					}
				}
			}
		}
	}
}

// A value set in a table held as runs changes that table alone: the runs and the list of them may be another snapshot's too.
func TestSetInATableOfRunsLeavesTheSharedRuns(t *testing.T) {
	entry := func(owner, id, v int) Entry[VarKey, int] { return Entry[VarKey, int]{VarKey{owner, id}, v} }
	runs := []Table[VarKey, int]{{entry(0, 1, 10), entry(0, 4, 40)}, {entry(2, 1, 21)}}
	shared, own := TableOfRuns(runs), TableOfRuns(runs)
	own.Set(VarKey{0, 4}, 44)
	if v, _ := shared.Get(VarKey{0, 4}); v != 40 {
		t.Errorf("the other table reads %d, want 40", v)
	}
	if v, _ := own.Get(VarKey{0, 4}); v != 44 || own.Len() != 3 || own.Same(shared) {
		t.Errorf("the table reads %d with %d entries (one with the other: %v), want 44 with 3 and false", v, own.Len(), own.Same(shared))
	}
	if &own.Runs()[1][0] != &shared.Runs()[1][0] {
		t.Error("a run without the key was copied")
	}
	own.Set(VarKey{1, 0}, 100) // a key between the runs
	if v, ok := own.Get(VarKey{1, 0}); !ok || v != 100 || own.Len() != 4 || shared.Len() != 3 {
		t.Errorf("the new key reads %d (%v), %d and %d entries, want 100, 4 and 3", v, ok, own.Len(), shared.Len())
	}
}

// Catches: an entry of a room's past filling left where PutVar or AppendVars took it for the new one.
func TestAVariableIsPutOverThePastFilling(t *testing.T) {
	random := rand.New(rand.NewSource(4))
	values := []expr.Value{nil, 0, 1, 1.0, 1000, true, "a", "b", expr.Array{1, 2}, expr.Array{1, 3}, expr.Vec3{X: 1}, expr.Vec3{X: 2}}
	links := [][]statescript.Binding{nil, {}, make([]statescript.Binding, 1), make([]statescript.Binding, 2)}
	var room SnapTable[VarKey, SnapVar]
	for round := range 300 {
		*room.Edit() = (*room.Edit())[:0]
		var want, segment Table[VarKey, SnapVar]
		for i := range random.Intn(12) {
			k, v := VarKey{i / 4, i}, SnapVar{Value: values[random.Intn(len(values))], Bindings: links[random.Intn(len(links))]}
			want.Put(k, v)
			if random.Intn(2) == 0 {
				segment.Put(k, v)
				continue
			}
			AppendVars(room.Edit(), segment)
			segment = nil
			PutVar(&room, k, &v)
		}
		AppendVars(room.Edit(), segment)
		if got := room.Flat(); len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: %v, want %v", round, got, want)
		}
	}
}

// Catches: an entry of a room's past filling left where PutState took it for the new one.
func TestAStateIsPutOverThePastFilling(t *testing.T) {
	random := rand.New(rand.NewSource(3))
	lists := [][]PayloadItem{nil, {}, {{Name: "a", Value: 1}}, {{Name: "a", Value: 2}}, {{Name: "a", Value: 1}, {Name: "b"}}}
	lists = append(lists, lists[4][:1])
	var room SnapTable[StateKey, StateInfo]
	for round := range 300 {
		*room.Edit() = (*room.Edit())[:0]
		var want Table[StateKey, StateInfo]
		for i := range random.Intn(12) {
			k := StateKey{i / 4, i}
			v := StateInfo{Class: []string{"x", "y"}[random.Intn(2)], Active: random.Intn(2) == 0, Payload: lists[random.Intn(len(lists))], Join: lists[random.Intn(len(lists))]}
			PutState(&room, k, v.Class, v.Active, v.Payload, v.Join)
			want.Put(k, v)
		}
		if got := room.Flat(); len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: %v, want %v", round, got, want)
		}
	}
}
