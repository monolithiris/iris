// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// Catches: hero swaps leaving things behind (w158: tick 5 ms -> 270 ms after repeated swaps). Per swap it logs tick cost,
// made entities, heap; the heap and made count must stay flat across cycles.
func TestRepeatedHeroSwapsStayFlat(t *testing.T) {
	if testing.Short() {
		t.Skip("long")
	}
	names := []string{"Widowmaker", "Sombra", "Soldier", "Wrecking Ball", "Torbj", "Symmetra"}
	guid := map[string]uint64{}
	for _, h := range testDeps(t).Heroes.All() {
		for _, n := range names {
			if strings.HasPrefix(h.Name, n) {
				guid[n] = h.GUID
			}
		}
	}
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), nil), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.drive(2, actor{p, steady(input{})})
	var heaps []uint64
	var costs []time.Duration
	for i := 0; i < 18; i++ {
		n := names[i%len(names)]
		s.a.m.SwitchHero(p, guid[n])
		for j := 0; j < 20*62 && p.hero.GUID != guid[n]; j++ {
			s.drive(0.016, actor{p, steady(input{})})
		}
		s.drive(1, actor{p, steady(input{buttons: btnShift})})
		s.drive(0.3, actor{p, steady(input{held: true, buttons: btnPrimary})})
		start := time.Now()
		s.drive(3, actor{p, steady(input{})})
		d := time.Since(start)
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		heaps = append(heaps, ms.HeapAlloc)
		costs = append(costs, d)
		t.Logf("swap %d to %s: 3 s costs %v made=%d heap=%d MB goroutines=%d", i, n, d, len(s.madeAll()), ms.HeapAlloc>>20, runtime.NumGoroutine())
	}
	if h0, h1 := heaps[5], heaps[len(heaps)-1]; h1 > h0+h0/4+64<<20 {
		t.Fatalf("heap grew %d -> %d MB over swaps", h0>>20, h1>>20)
	}
	if c0, c1 := costs[5], costs[len(costs)-1]; c1 > 3*c0+time.Second {
		t.Fatalf("3 s costs %v after 18 swaps vs %v, want flat", c1, c0)
	}
}
