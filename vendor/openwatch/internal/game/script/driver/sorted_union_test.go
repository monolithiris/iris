// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"maps"
	"math/rand"
	"slices"
	"testing"
)

// sortedChanged gives what sorting the keys of a map of the union and dropping the unchanged ones gave.
func TestSortedChangedGivesTheChangedKeysOfTheUnionInOrder(t *testing.T) {
	var room keyLists[VarKey]
	r := rand.New(rand.NewSource(174))
	key := func() VarKey { return VarKey{r.Intn(6) - 1, r.Intn(6) - 1} }
	for round := 0; round < 20000; round++ {
		var snap, base Table[VarKey, SnapVar]
		touched := map[VarKey]bool{}
		union := map[VarKey]bool{}
		for i := r.Intn(9); i > 0; i-- {
			k := key()
			snap.Set(k, SnapVar{})
			union[k] = true
		}
		for i := r.Intn(9); i > 0; i-- {
			k := key()
			base.Set(k, SnapVar{})
			union[k] = true
		}
		for i := r.Intn(5); i > 0; i-- {
			k := key()
			touched[k] = true
			union[k] = true
		}
		sorted := slices.SortedFunc(maps.Keys(union), func(a, b VarKey) int { return comparePair(a, b) })
		seed := r.Intn(4)
		for name, changed := range map[string]func(VarKey) bool{
			"all":  func(VarKey) bool { return true },
			"none": func(VarKey) bool { return false },
			"some": func(k VarKey) bool { return (k[0]*7+k[1]*3+seed)%4 == 0 },
		} {
			want := slices.DeleteFunc(slices.Clone(sorted), func(k VarKey) bool { return !changed(k) })
			if got := sortedChanged(snap, base, slices.SortedFunc(maps.Keys(touched), func(a, b VarKey) int { return comparePair(a, b) }), &room, func(k VarKey, _, _ *SnapVar, _ bool) bool { return changed(k) }); !slices.Equal(got, want) {
				t.Fatalf("round %d, %s: %v, the union's %v", round, name, got, want)
			}
		}
	}
}
