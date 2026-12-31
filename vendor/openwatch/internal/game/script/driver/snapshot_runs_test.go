// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math/rand"
	"slices"
	"testing"
)

// SortRuns gives what Sort gives, whatever the table.
func TestSortRunsSortsAsSort(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	var room Table[VarKey, int]
	for round := range 2000 {
		var table Table[VarKey, int]
		owners := random.Perm(1 + random.Intn(120))
		ordered := round%3 != 0
		for _, owner := range owners {
			count := random.Intn(6)
			from := len(table)
			for id := range count {
				table = append(table, Entry[VarKey, int]{VarKey{owner, id * 2}, owner*100 + id})
			}
			if !ordered {
				random.Shuffle(count, func(i, j int) { table[from+i], table[from+j] = table[from+j], table[from+i] })
			}
		}
		want := slices.Clone(table)
		want.Sort()
		table.SortRuns(&room)
		if !slices.Equal(table, want) {
			t.Fatalf("round %d:\n got %v\nwant %v", round, table, want)
		}
	}
}

// sortRun gives what Sort gives, short or long, few keys out of place or many.
func TestSortRunSortsAsSort(t *testing.T) {
	random := rand.New(rand.NewSource(2))
	for round := range 3000 {
		n := 1 + random.Intn(200)
		table := make(Table[VarKey, int], 0, n)
		for id := range n {
			table = append(table, Entry[VarKey, int]{VarKey{7, id * 3}, id})
		}
		for range random.Intn(1 + round%12) { // move a few keys to the end, as a kept segment with linked ones read again
			i := random.Intn(len(table))
			e := table[i]
			table = append(slices.Delete(table, i, i+1), e)
		}
		if round%5 == 0 {
			random.Shuffle(len(table), func(i, j int) { table[i], table[j] = table[j], table[i] })
		}
		want := slices.Clone(table)
		want.Sort()
		table.sortRun()
		if !slices.Equal(table, want) {
			t.Fatalf("round %d:\n got %v\nwant %v", round, table, want)
		}
	}
}

// touchedOf gives the keys of its kind in key order, ids or not.
func TestTouchedOfSorts(t *testing.T) {
	var room keyLists[VarKey]
	random := rand.New(rand.NewSource(3))
	for round := range 500 {
		touched := Carried{}
		var want []VarKey
		for range random.Intn(60) {
			a, b := random.Intn(5000), random.Intn(1<<20)
			if round%4 == 0 {
				a -= 2500 // some below zero: the other path
			}
			if round%7 == 0 {
				b <<= 20 // some past 2^32
			}
			touched[Key{Kind: KindVar, A: a, B: b}] = 1
			touched[Key{Kind: KindState, A: a, B: b + 1}] = 1
		}
		for key := range touched {
			if key.Kind == KindVar {
				want = append(want, VarKey{key.A, key.B})
			}
		}
		slices.SortFunc(want, func(x, y VarKey) int { return comparePair([2]int(x), [2]int(y)) })
		if got := touchedOf(touched, KindVar, &room); !slices.Equal(got, want) {
			t.Fatalf("round %d:\n got %v\nwant %v", round, got, want)
		}
	}
}

// WalkVars finds the same differing keys as Walk, whatever runs it steps over.
func TestWalkVarsFindsWhatWalkFinds(t *testing.T) {
	random := rand.New(rand.NewSource(4))
	diffs := func(walk func(a, b *Snapshot, f func(k VarKey, av, bv *SnapVar)), a, b *Snapshot) []VarKey {
		var out []VarKey
		walk(a, b, func(k VarKey, av, bv *SnapVar) {
			if av == nil || bv == nil || av.Value != bv.Value {
				out = append(out, k)
			}
		})
		return out
	}
	plain := func(a, b *Snapshot, f func(k VarKey, av, bv *SnapVar)) { Walk(a.Vars.Flat(), b.Vars.Flat(), f) }
	// cut leaves the snapshot's table in one block, or holds each owner's entries as runs of a few, as a settled snapshot does
	cut := func(s *Snapshot) {
		piece := random.Intn(5)
		if piece == 0 {
			return
		}
		var runs []Table[VarKey, SnapVar]
		for i, e := range s.Vars.flat {
			if last := len(runs) - 1; last >= 0 && len(runs[last]) < piece && runs[last][0].Key[0] == e.Key[0] {
				runs[last] = append(runs[last], e)
			} else {
				runs = append(runs, s.Vars.flat[i:i+1:i+1])
			}
		}
		s.Vars = TableOfRuns(runs)
	}
	for round := range 2000 {
		a, b := &Snapshot{}, &Snapshot{}
		for owner := range random.Intn(12) {
			stamped := random.Intn(2) == 0 // the same run in both, stamped alike
			for id := range random.Intn(6) {
				key := VarKey{owner, id * 5}
				value := random.Intn(3)
				if random.Intn(5) > 0 || stamped {
					a.Vars.flat = append(a.Vars.flat, Entry[VarKey, SnapVar]{key, SnapVar{Value: value}})
				}
				if !stamped {
					value = random.Intn(3)
				}
				if random.Intn(5) > 0 || stamped {
					b.Vars.flat = append(b.Vars.flat, Entry[VarKey, SnapVar]{key, SnapVar{Value: value}})
				}
			}
			if stamped {
				stamp := uint64(round*100 + owner + 1)
				a.VarRuns = append(a.VarRuns, RunStamp{owner, stamp})
				b.VarRuns = append(b.VarRuns, RunStamp{owner, stamp})
			} else if random.Intn(2) == 0 { // stamped apart: walked
				a.VarRuns = append(a.VarRuns, RunStamp{owner, 1})
				b.VarRuns = append(b.VarRuns, RunStamp{owner, 2})
			}
		}
		want := diffs(plain, a, b)
		cut(a)
		cut(b)
		if got := diffs(WalkVars, a, b); !slices.Equal(got, want) {
			t.Fatalf("round %d: WalkVars %v, Walk %v", round, got, want)
		}
	}
}
