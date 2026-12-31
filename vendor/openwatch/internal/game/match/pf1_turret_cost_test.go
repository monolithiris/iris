// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"openwatch/internal/game/stu/stuname"
)

// Catches: a Torbjörn turret alive that made the server tick cost grow until collapse (cc1 night1101: 625 -> 70 ticks/10 s
// within ~60 s of the build). The wall time of a 5 s window of match time 60 s after the build must stay within a small factor
// of the window just after the build.
// tf3: the parent is not parallel, so nothing but its own rows share the machine with these rows, and each row is judged on its own
// windows' ratio under the same load: 41 s alone -> ~13 s.
func TestTorbjornsTurretTickCostStaysFlat(t *testing.T) {
	t.Run("enemy_in_range", func(t *testing.T) { t.Parallel(); turretCost(t, 6, "") })
	t.Run("enemy_out_of_range", func(t *testing.T) { t.Parallel(); turretCost(t, 60, "") })
	t.Run("practice_range", func(t *testing.T) { t.Parallel(); practiceTurretCost(t, true) })
	t.Run("practice_range_no_turret", func(t *testing.T) { t.Parallel(); practiceTurretCost(t, false) })
	t.Run("master_now_sombra", func(t *testing.T) { t.Parallel(); turretCost(t, 6, "Sombra") })
}

func turretCost(t *testing.T, far float64, swap string) {
	if testing.Short() {
		t.Skip("70 s of match time")
	}
	var torb uint64
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, "Torbj") {
			torb = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", torb, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, far})
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	s.drive(3, actor{a, steady(look)}, actor{foe, steady(input{})})
	if swap != "" {
		var to uint64
		for _, h := range testDeps(t).Heroes.All() {
			if h.Name == swap {
				to = h.GUID
			}
		}
		s.a.m.SwitchHero(a, to)
		for i := 0; i < 20*62 && a.hero.GUID != to; i++ {
			s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
		}
		if a.hero.GUID != to {
			t.Fatalf("the switch to %s was not made", swap)
		}
		s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{})})
		s.drive(0.05, actor{a, steady(input{buttons: btnShift})}, actor{foe, steady(input{})})
	}
	var windows []time.Duration
	for w := 0; w < 14; w++ {
		start := time.Now()
		s.drive(5, actor{a, steady(look)}, actor{foe, steady(input{})})
		windows = append(windows, time.Since(start))
		t.Logf("window %d (%d-%d s): %v made=%d", w, w*5, w*5+5, windows[w], len(s.madeAll()))
	}
	switch {
	case swap != "" && torbTurretOf(s) != nil:
		t.Fatalf("the turret stands after its master changed hero to %s (pet flag "+stuname.M_deathGeneratesCombatEvent+", dl1)", swap)
	case swap == "" && torbTurretOf(s) == nil:
		t.Fatalf("no turret after 70 s")
	}
	early, late := windows[1], windows[len(windows)-1]
	if late > 3*early+time.Second {
		t.Fatalf("a 5 s window costs %v at 65-70 s of turret life vs %v at 5-10 s, want flat", late, early)
	}
}

// practiceTurretCost is the cc1 row: the Practice Range with its range bots, Torbjorn at 54.5,1,38.5 building his turret.
func practiceTurretCost(t *testing.T, build bool) {
	var torb uint64
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, "Torbj") {
			torb = h.GUID
		}
	}
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), nil), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.drive(2, actor{p, steady(input{})})
	s.a.m.SwitchHero(p, torb)
	for i := 0; i < 20*62 && p.hero.GUID != torb; i++ {
		s.drive(0.016, actor{p, steady(input{})})
	}
	s.drive(1, actor{p, steady(input{})})
	if err := s.a.m.Teleport(p, [3]float64{54.5, 1.1, 38.5}); err != nil {
		t.Fatal(err)
	}
	look := input{pitch: 4000, held: true}
	s.drive(0.5, actor{p, steady(look)})
	if build {
		press := look
		press.buttons = btnShift
		s.drive(0.05, actor{p, steady(press)})
	}
	var windows []time.Duration
	var heap []uint64
	for w := 0; w < 14; w++ {
		start := time.Now()
		s.drive(5, actor{p, steady(look)})
		windows = append(windows, time.Since(start))
		heap = append(heap, liveHeap())
		t.Logf("window %d (%d-%d s): %v made=%d heap=%d MiB", w, w*5, w*5+5, windows[w], len(s.madeAll()), heap[w]>>20)
	}
	if build && torbTurretOf(s) == nil {
		t.Fatalf("no turret after 70 s")
	}
	// pf2: the live heap stays flat too (an install a placement opened stayed in it, ~230 MB, and starved the collector)
	if grown := int64(heap[len(heap)-1]) - int64(heap[1]); grown > 64<<20 {
		t.Fatalf("the live heap grew %d MiB from 5-10 s to 65-70 s of the turret's life, want flat", grown>>20)
	}
	early, late := windows[1], windows[len(windows)-1]
	if late > 3*early+time.Second {
		t.Fatalf("a 5 s window costs %v at 65-70 s vs %v at 5-10 s, want flat", late, early)
	}
}

// liveHeap is the heap's live bytes after a collection.
func liveHeap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}
