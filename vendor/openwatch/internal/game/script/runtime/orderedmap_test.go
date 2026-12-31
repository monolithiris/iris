// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"testing"
)

// Catches: the open-addressing table of orderedMap losing, keeping or misplacing a key through grows and deletes (a delete
// that leaves a hole in a probe run hides the keys past it). Each step is checked against a Go map and a list in insertion order.
func TestOrderedMapAnswersAsAMapAndAList(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for round := 0; round < 50; round++ {
		var m orderedMap[int, int]
		want, order := map[int]int{}, []int(nil)
		span := 4 + r.IntN(300) // dense to sparse
		for step := 0; step < 2000; step++ {
			key := r.IntN(span) - span/8
			switch r.IntN(3) {
			case 0, 1:
				if _, ok := want[key]; !ok {
					order = append(order, key)
				}
				want[key] = step
				m.set(key, step)
			case 2:
				if i := slices.Index(order, key); i >= 0 {
					order = slices.Delete(order, i, i+1)
				}
				delete(want, key)
				m.delete(key)
			}
			for k := -span / 8; k < span-span/8; k++ {
				got, ok := m.get(k)
				w, wok := want[k]
				if ok != wok || got != w {
					t.Fatalf("round %d step %d: key %d is %d %v, want %d %v", round, step, k, got, ok, w, wok)
				}
			}
		}
		list := make([]int, 0, len(order))
		for _, k := range order {
			list = append(list, want[k])
		}
		if !slices.Equal(m.list(), list) || !slices.Equal(m.keys, order) {
			t.Fatalf("round %d: list %v keys %v, want %v %v", round, m.list(), m.keys, list, order)
		}
		sorted := slices.Sorted(slices.Values(order))
		byKey := make([]int, 0, len(sorted))
		for _, k := range sorted {
			byKey = append(byKey, want[k])
		}
		if !slices.Equal(m.keyOrder(cmp.Compare[int]), byKey) {
			t.Fatalf("round %d: key order %v, want %v", round, m.keyOrder(cmp.Compare[int]), byKey)
		}
	}
}
