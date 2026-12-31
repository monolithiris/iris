// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"slices"

	"openwatch/internal/game/statescript"
)

func comparePair(a, b [2]int) int {
	x, y := a[0], b[0]
	if x == y {
		x, y = a[1], b[1]
		if x == y {
			return 0
		}
	}
	if x < y {
		return -1
	}
	return 1
}

// deltaRoom is the room of the lists a body's owner deltas are made with, none kept past its delta: new ones for each player each tick
// were 9 KB a tick of a fight (MEASURED 2026-12-28, e2e TestPerfFight).
type deltaRoom struct {
	wires  []*statescript.InstanceWire
	vars   keyLists[VarKey]
	states keyLists[StateKey]
}

// keyLists is the room for one kind of key: touchedOf's and sortedChanged's.
type keyLists[K ~[2]int] struct {
	packed       []uint64
	touched, out []K
}

// sortedChanged is the keys of a snapshot's table, the base's table and the touched set that changed says go, each once and in
// order: an owner frame's delta asks for it for each player each tick, and few of the keys go. changed must not depend on what the
// caller does with the keys it gets. The answer is in room, until the next.
func sortedChanged[K ~[2]int, V any](snap, base Table[K, V], touched []K, room *keyLists[K], changed func(k K, now, was *V, touched bool) bool) []K {
	out := room.out[:0]
	sorted := true
	next := 0 // touched is sorted, and the walk goes in the same order
	left := func(k K) {
		if changed(k, nil, nil, true) {
			out = append(out, k)
			sorted = false
		}
	}
	Walk(snap, base, func(k K, now, was *V) {
		for next < len(touched) && comparePair([2]int(touched[next]), [2]int(k)) < 0 {
			left(touched[next]) // in neither table
			next++
		}
		isTouched := next < len(touched) && touched[next] == k
		if isTouched {
			next++
		}
		if changed(k, now, was, isTouched) {
			out = append(out, k)
		}
	})
	for ; next < len(touched); next++ {
		left(touched[next])
	}
	if !sorted {
		slices.SortFunc(out, func(a, b K) int { return comparePair([2]int(a), [2]int(b)) })
	}
	room.out = out
	return out
}

// touchedOf are the keys of one kind the unacknowledged chunks carried, sorted, in room, until the next.
func touchedOf[K ~[2]int](touched Carried, kind KeyKind, room *keyLists[K]) []K {
	// keys of two halves in [0, 2^32) sort as one number each, in the same order (the usual case: ids)
	packed := room.packed[:0]
	fits := true
	for key := range touched {
		if key.Kind == kind {
			if uint64(key.A) > math.MaxUint32 || uint64(key.B) > math.MaxUint32 {
				fits = false
				break
			}
			packed = append(packed, uint64(key.A)<<32|uint64(key.B))
		}
	}
	room.packed = packed
	out := room.touched[:0]
	if fits {
		slices.Sort(packed)
		for _, p := range packed {
			out = append(out, K{int(p >> 32), int(p & math.MaxUint32)})
		}
		room.touched = out
		return out
	}
	for key := range touched {
		if key.Kind == kind {
			out = append(out, K{key.A, key.B})
		}
	}
	slices.SortFunc(out, func(a, b K) int { return comparePair([2]int(a), [2]int(b)) })
	room.touched = out
	return out
}
