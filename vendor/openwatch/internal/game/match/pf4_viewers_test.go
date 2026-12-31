// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"runtime"
	"testing"
	"time"
)

// Cost and garbage of a tick with twelve players whose clients acknowledge everything, as live clients do: each of them watches the
// eleven other bodies, so the work per viewer per body shows (TestTwelvePlayersTickGarbage's viewers never get past their full frames).
func TestTwelveViewersTickCost(t *testing.T) {
	if testing.Short() {
		t.Skip("long")
	}
	names := []string{"Soldier", "Tracer", "Genji", "Widowmaker", "Reinhardt", "Mercy", "Pharah", "Reaper", "Winston", "Lucio", "Hanzo", "McCree"}
	guid := map[string]uint64{}
	for _, h := range testDeps(t).Heroes.All() {
		for _, n := range names {
			if len(h.Name) >= len(n) && h.Name[:len(n)] == n {
				guid[n] = h.GUID
			}
		}
	}
	var who []sceneHero
	for i, n := range names {
		who = append(who, sceneHero{n, guid[n], i % 2})
	}
	s := newSceneTuned(t, [2]int{6, 6}, nil, who...)
	var actors []actor
	for i, p := range s.order {
		actors = append(actors, actor{p, steady(input{held: true, buttons: btnPrimary, forward: 1, yaw: i * 30})})
	}
	seen := map[*Player]int{}
	chunks := 0
	s.a.onTick = func() {
		for _, p := range s.order {
			box := s.a.boxes[p]
			for ; seen[p] < len(box.entities); seen[p]++ {
				u := box.entities[seen[p]]
				if ack, ok := u.Stream.(interface{ Arrived(int) }); ok {
					ack.Arrived(u.ChunkLast)
					chunks++
				}
			}
		}
	}
	s.drive(3, actors...)
	before := chunks
	runtime.GC()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	start := time.Now()
	const secs = 10
	s.drive(secs, actors...)
	d := time.Since(start)
	runtime.ReadMemStats(&b)
	ticks := uint64(secs / 0.016)
	if chunks-before < 1000 {
		t.Fatalf("only %d chunks in %d s: the viewers do not get their deltas, so this measures nothing", chunks-before, secs)
	}
	t.Logf("12 viewers %d s: %v wall, %.2f ms/tick, %.0f KB/tick, %d allocs/tick, %d GCs, %d chunks", secs, d, d.Seconds()*1000/float64(ticks), float64(b.TotalAlloc-a.TotalAlloc)/float64(ticks)/1024, (b.Mallocs-a.Mallocs)/ticks, b.NumGC-a.NumGC, chunks-before)
}
