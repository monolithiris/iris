// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"runtime"
	"runtime/pprof"
	"testing"
	"time"
)

// Garbage and cost of the tick with twelve players fighting: allocations per tick and collections per 10 s of game time
// (PF3_ALLOC=file writes the allocation profile).
func TestTwelvePlayersTickGarbage(t *testing.T) {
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
	s.drive(3, actors...)
	runtime.GC()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	if p := os.Getenv("PF3_ALLOC"); p != "" {
		runtime.MemProfileRate = 4096
	}
	if p := os.Getenv("PF3_ALLOC"); p != "" {
		f, _ := os.Create(p + ".base")
		pprof.Lookup("allocs").WriteTo(f, 0)
		f.Close()
	}
	start := time.Now()
	const secs = 10
	s.drive(secs, actors...)
	d := time.Since(start)
	runtime.ReadMemStats(&b)
	ticks := uint64(secs / 0.016)
	t.Logf("12 players %d s: %v wall, %.0f KB/tick, %d allocs/tick, %d GCs", secs, d, float64(b.TotalAlloc-a.TotalAlloc)/float64(ticks)/1024, (b.Mallocs-a.Mallocs)/ticks, b.NumGC-a.NumGC)
	if p := os.Getenv("PF3_ALLOC"); p != "" {
		f, _ := os.Create(p)
		pprof.Lookup("allocs").WriteTo(f, 0)
		f.Close()
	}
}
