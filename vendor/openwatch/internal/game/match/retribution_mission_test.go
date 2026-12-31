// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"testing"
	"time"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
)

// missionSection is what the whole-mission check saw in one section of the route.
type missionSection struct {
	name         string
	units        int // the made units that came in it
	ticks        int
	worst, total time.Duration
	// round 36: the CPU the process used over the section's ticks (every goroutine: the way search's and the field's too), and
	// each tick's cost (threadTime; its 99th percentile)
	cpu   time.Duration
	walls []time.Duration
}

// cpuPerTick is the CPU the process used a tick, in ms, over the section.
func (s *missionSection) cpuPerTick() float64 {
	if s.ticks == 0 {
		return 0
	}
	return float64(s.cpu.Microseconds()) / float64(s.ticks) / 1000
}

// p99 is the 99th percentile of the section's ticks' costs.
func (s *missionSection) p99() time.Duration {
	if len(s.walls) == 0 {
		return 0
	}
	w := slices.Clone(s.walls)
	slices.Sort(w)
	return w[len(w)*99/100]
}

func (s *missionSection) String() string {
	mean := 0.0
	if s.ticks > 0 {
		mean = float64(s.total.Microseconds()) / float64(s.ticks) / 1000
	}
	return fmt.Sprintf("%-10s units %3d | ticks %5d mean %5.2f ms p99 %5.1f ms worst %6.1f ms cpu %5.2f ms",
		s.name, s.units, s.ticks, mean, float64(s.p99().Microseconds())/1000,
		float64(s.worst.Microseconds())/1000, s.cpuPerTick())
}

// Guards (round 32, the user: "make sure everything works"): the whole Retribution route over the map's own collision with two
// players, at Normal and Legendary: every director starts and ends, no player is left pinned, the server's tick stays within
// budget, and the mission is won. A unit (a made body on its made controller, deciding by its own graphs) lives for unitLife
// from when it came. What a unit does in that time is its graphs' (the hand unit AI's checks went with it, PLAN-2 step 4.4).
func TestARetributionWholeMissionPlays(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision and plays the whole mission")
	}
	for _, card := range []uint64{guidname.CardRetributionStoryNormal, guidname.CardRetributionStoryLegendary} {
		t.Run(fmt.Sprintf("%X", card), func(t *testing.T) { wholeMission(t, card) })
	}
}

const (
	unitLife     = 25.0 // seconds a unit is left to fight after it came
	pinLongest   = 5.0  // seconds a player may stay pinned
	tickMeanMost = 8.0  // ms: the mean a section may take on the bench
	// the worst single tick on the bench (a director's spawn round with its creates); live it was 122 ms
	tickWorstMost = 60 * time.Millisecond
	// round 36 (live round 35: ticks of 20-26 ms at the breach, the latency at 2,000): the CPU the server's process uses a tick
	// over a section, every goroutine counted (the way search's worker and the units' field run off the tick but on the same
	// machine as the two clients). Round 35's tree used 4.8-5.4 ms at the breach and up to 13.4-15.2 at 834 (two runs); round
	// 36's 4.2-4.4 and 10-11.6. A guard against the background work coming back, not the live cause: the bench never showed
	// the live ticks (its mean stays 2-5 ms); server/slowprofile.go profiles a live run for that. And the 99th percentile of
	// the ticks' costs.
	cpuPerTickMost = 14.0
	tickP99Most    = 25 * time.Millisecond
)

func wholeMission(t *testing.T, card uint64) {
	lib := gameModels(t)
	game, _ := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	// s51: the way searches and the units' field answer on the tick that asked (inlineOffTick), so the run plays the same every
	// time, under the package's load too (they came whenever their goroutine ended: 11-14 units that hurt nobody, a different
	// count each run); the tick's cost below leaves their work out (offTickCost), as it runs off the tick on a server
	var offTickCost time.Duration
	inlineOffTick, inlineOffTickRun = true, func(work func()) { offTickCost += threadTime(work) }
	defer func() { inlineOffTick, inlineOffTickRun = false, func(work func()) { work() } }()
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, card, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	if a.m.baseWorld() == nil {
		t.Skip("the map's collision did not load")
	}
	players := []*Player{p, q}
	var sections []*missionSection
	byName := map[string]*missionSection{}
	sec := &missionSection{name: "start"}
	sections = append(sections, sec)
	byName[sec.name] = sec
	// the section is the director that runs now (the last one a player started), else the one before
	current := func() *missionSection {
		for _, d := range a.m.waves.directors {
			if len(d.hit) > 0 && !d.done {
				name := fmt.Sprint(d.index)
				if byName[name] == nil {
					byName[name] = &missionSection{name: name}
					sections = append(sections, byName[name])
				}
				sec = byName[name]
			}
		}
		if a.m.over() || a.m.objectivePhase(a.m.waves) >= archives.PhaseDropship {
			if byName["extraction"] == nil {
				byName["extraction"] = &missionSection{name: "extraction"}
				sections = append(sections, byName["extraction"])
			}
			sec = byName["extraction"]
		}
		return sec
	}
	pinnedSince := map[*Player]float64{}
	pinOf, pinBegun := map[*Player]any{}, map[*Player]int{} // round 33: the pin instance a player holds, and how often it began
	madeCame := map[uint32]float64{}
	tick := func() {
		cpu := processCPU()
		defer func() { sec.cpu += processCPU() - cpu }()
		for _, pl := range players {
			a.combatHeal(pl)
			frame := commandsOf(pl) + 1
			at := pl.mover.Position
			pl.TakeCommands([]commands.Command{{Frame: frame, Subframe: commands.NoSubframe}})
			pl.mover.Position = at
		}
		current()
		// round 36: a tick's cost is the CPU time of the thread that ran it (threadTime), not its wall time, which the full
		// suite's load stretched past the budgets (a mean of 10 ms and a 99th percentile of 47 ms at 834 beside other packages)
		runtime.LockOSThread()
		offTickCost = 0
		d := threadTime(func() { a.run(0.016) }) - offTickCost
		runtime.UnlockOSThread()
		sec.ticks++
		sec.total += d
		sec.worst = max(sec.worst, d)
		sec.walls = append(sec.walls, d)
		for _, pl := range players {
			var in any
			if pl.bodyScript != nil && pl.bodyScript.Comp.Running(0x1407) != nil {
				in = pl.bodyScript.Comp.Running(0x1407)
			}
			if in != nil {
				if _, ok := pinnedSince[pl]; !ok {
					pinnedSince[pl], pinBegun[pl] = a.now, 0
				}
				if in != pinOf[pl] {
					pinOf[pl] = in
					if pinBegun[pl]++; pinBegun[pl] == 2 { // round 33 (item 3): one pin a hit, not one a tick
						t.Errorf("%s: %s's pin began again while he was pinned", sec.name, pl.name)
					}
				}
				if a.now-pinnedSince[pl] > pinLongest {
					t.Errorf("%s: %s pinned for %.0f s", sec.name, pl.name, a.now-pinnedSince[pl])
					delete(pinnedSince, pl)
				}
			} else {
				delete(pinnedSince, pl)
				delete(pinOf, pl)
			}
		}
		// the made units (the directors on their own graphs, the old-form spawn requests) live unitLife from when they came
		for _, e := range a.stormUnits() {
			if came, seen := madeCame[e.ID]; !seen {
				madeCame[e.ID] = a.now
				sec.units++
			} else if a.now-came > unitLife {
				a.m.scriptHealth(e.ID, -1e6)
			}
		}
	}
	fight := func(seconds float64, until func() bool) {
		for end := a.now + seconds; a.now < end && !until(); {
			tick()
		}
	}
	place := func(at [3]float64) {
		for i, pl := range players {
			pl.mover.Relocate([3]float64{at[0] + float64(i), at[1], at[2]})
		}
	}
	fight(2, func() bool { return false })
	place([3]float64{-91, 3.15, -100.5})
	fight(2, func() bool { return false })
	for i := 0; i < 3; i++ {
		frame := commandsOf(p) + 1
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = at
		a.run(0.016)
	}
	fight(30, func() bool { return a.m.objectivePhase(a.m.waves) == archives.PhaseArming })
	fight(120, func() bool { return false }) // the breach's waves while the device arms
	// Let the original graph's device timer finish. A forced charge value hid
	// regressions in the breach's timing and completion signal.
	_, breachDone := routeStop(t, a.m, 618)
	fight(300, func() bool { return breachDone() && a.m.objectivePhase(a.m.waves) >= archives.PhaseRendezvous })
	for _, index := range []int{1422, 1105, 472, 1668, 1606, 461, 834} {
		start, done := routeStop(t, a.m, index)
		if index == 461 {
			// Leave room for the Heavy Assault's charge. The nearest ground is by the canal.
			place([3]float64{90, -0.4, -22})
			for _, pl := range players {
				if at := pl.feet(); !archives.Inside([]archives.Box{start}, at) || !a.m.bodySafeGround(at) {
					t.Fatalf("director %d: %s starts at %v, want safe ground inside the trigger area", index, pl.name, at)
				}
			}
		} else {
			place(walkableIn(t, a.m, start))
		}
		fight(240, done)
		fight(unitLife+2, func() bool { return livingUnits(a) == 0 })
		if !done() {
			t.Errorf("director %d did not end", index)
		}
	}
	place(archives.Rendezvous)
	fight(30, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseHold })
	hold, _ := routeStop(t, a.m, 2195)
	place(walkableIn(t, a.m, hold))
	fight(600, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseDropship })
	place(aboard)
	fight(90, func() bool { return a.m.over() })
	fight(3, func() bool { return false })
	if !a.m.over() {
		t.Errorf("the mission did not end")
	} else if team, named := a.m.wonBy(); !named || team != 0 {
		t.Errorf("the mission ended without the players' win (%d, %v)", team, named)
	}
	for _, s := range sections {
		t.Log(s)
		mean := 0.0
		if s.ticks > 0 {
			mean = float64(s.total.Microseconds()) / float64(s.ticks) / 1000
		}
		if mean > tickMeanMost || s.worst > tickWorstMost || s.p99() > tickP99Most {
			t.Errorf("%s: a tick took %.2f ms on the mean (most %.0f), %v at worst (most %v), %v at the 99th percentile (most %v)",
				s.name, mean, tickMeanMost, s.worst, tickWorstMost, s.p99(), tickP99Most)
		}
		if s.ticks > 300 && s.cpuPerTick() > cpuPerTickMost {
			t.Errorf("%s: the server used %.2f ms of CPU a tick (most %.0f)", s.name, s.cpuPerTick(), cpuPerTickMost)
		}
	}
}

// walkableIn is the ground nearest a start box's centre, under it and within the box, that a player can walk from
// and that is out of the water. Round 34: 461's and 1668's centres are over the canal, so the players were dropped into it
// (25 m from 461's quay units, which could never reach them); and the floor it stands on must be an island of the navigation of
// openFloor nodes at least (461's and 834's nearest ground were pockets).
const openFloor = 2000

func walkableIn(t *testing.T, m *Match, box archives.Box) [3]float64 {
	t.Helper()
	return walkableInWhere(t, m, box, nil)
}

func walkableInWhere(t *testing.T, m *Match, box archives.Box, accepts func([3]float64) bool) [3]float64 {
	t.Helper()
	w, c, grid := m.collisionWorld(), box.Centre, m.navigation()
	if grid == nil {
		t.Fatal("the map has no navigation")
	}
	for r := 0.0; r <= 30; r++ {
		steps := max(1, int(2*math.Pi*r))
		for i := 0; i < steps; i++ {
			s, co := math.Sincos(float64(i) / float64(steps) * 2 * math.Pi)
			x, z := c[0]+r*s, c[2]+r*co
			g, ok := w.Ground(x, z, c[1], c[1]-box.Half[1], collision.Mover)
			if p := [3]float64{x, g.Y, z}; ok && g.Normal[1] >= 0.6 && archives.Inside([]archives.Box{box}, p) &&
				m.safeGround(p) && (accepts == nil || accepts(p)) && walkRoom(w, p, 6) >= 5 &&
				islandNodes(grid, p) >= openFloor {
				return p
			}
		}
	}
	t.Fatalf("no walkable ground in the box at %.1f %.1f %.1f", c[0], c[1], c[2])
	return c
}

// livingUnits are the mission's units alive now: the living made bodies of the other team than the players'.
func livingUnits(a *bench) int { return len(madeFoes(a, 0)) }
