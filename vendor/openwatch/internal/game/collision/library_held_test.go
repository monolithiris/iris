// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"runtime"
	"testing"

	"openwatch/internal/game/nav"
)

// More maps in play than the library keeps: a world a match still holds is found again, not loaded again, and once no match holds it
// and the library has let it go a lookup loads it.
func TestAWorldAMatchHoldsIsNotLoadedAgain(t *testing.T) {
	loads := 0
	l := missLibrary(t.TempDir(), func(string, map[uint64]bool) (*World, error) {
		loads++
		return &World{}, nil
	})
	maps := make([]uint64, keepWorlds+2)
	holding := make([]*World, len(maps))
	for i := range maps {
		maps[i] = uint64(i + 1)
		holding[i] = l.WorldFor(maps[i], "", false, nil)
	}
	for round := 0; round < 3; round++ {
		for i, m := range maps {
			if w := l.WorldFor(m, "", false, nil); w != holding[i] {
				t.Fatalf("round %d: map %d gave another world than the one held", round, m)
			}
		}
	}
	if loads != len(maps) {
		t.Fatalf("%d loads for %d maps", loads, len(maps))
	}
	if w := l.WorldWhenReady(maps[0], "", nil); w != holding[0] {
		t.Fatal("WorldWhenReady: not the world held")
	}

	holding = nil
	for i := range keepWorlds {
		l.WorldFor(uint64(100+i), "", false, nil)
	}
	runtime.GC()
	loads = 0
	if l.WorldFor(maps[0], "", false, nil) == nil || loads != 1 {
		t.Fatalf("a world nobody holds: %d loads", loads)
	}
}

func TestAGridAMatchHoldsIsFoundAgain(t *testing.T) {
	l := missLibrary(t.TempDir(), nil)
	grid := &nav.Grid{}
	l.keepNav(1, grid)
	for i := range keepWorlds + 1 {
		l.keepNav(uint64(100+i), &nav.Grid{})
	}
	delete(l.navs, 1) // the kept ones go in no order: this one has gone
	if got := l.Navigation(1); got != grid {
		t.Fatalf("got %p, the match holds %p", got, grid)
	}
	runtime.KeepAlive(grid)
}
