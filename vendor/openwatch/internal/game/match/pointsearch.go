// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/tasks"
)

const (
	// searchEveryVoxels is how often along x and z a walkable voxel is kept as a point a search may use: every metre. RECONSTRUCTION:
	// the server's sampling is not in the client.
	searchEveryVoxels = 4
	// searchClearance is a made unit's body radius, the metres a kept point stands off the walkable set's edge (the walks' floor.radius).
	searchClearance = 0.5
	// reachShare is the metres from a late search's place within which a new place takes its answer (walkableAround). shortcut: a
	// choice, not measured; a centre moves under a metre while a search of 150 ms runs.
	reachShare = 2.0
)

// reachSearch is the walkable points around one place, found off the tick: a search over the whole of a 70 m walk looks at
// hundreds of thousands of voxels, and a wave's every unit asks for the same place.
type reachSearch struct {
	done   chan struct{}
	points []nodes.WalkPoint
	tick   int // the tick it was asked at: its answer is taken from the next tick on, once it is done
	from   [3]float32
	travel int
	late   bool // still out on a tick after its ask
}

type reachKey struct {
	voxel  nav.Voxel
	travel int
}

// walkableAround answers a point finder's search; false while the first search of the place is out.
func (m *Match) walkableAround(center expr.Vec3, travel float64) ([]nodes.WalkPoint, bool) {
	grid := m.navigation()
	if grid == nil {
		return nil, m.deps.Collision == nil // with a collision library it may still be loading
	}
	from := [3]float32{float32(center.X), float32(center.Y), float32(center.Z)}
	key := reachKey{nav.VoxelOf(from), int(math.Ceil(travel))}
	search := m.reachSearches[key]
	if search == nil {
		if m.reachSearches == nil {
			m.reachSearches = map[reachKey]*reachSearch{}
		}
		// A place that moves (a unit's, the players' middle) is a new voxel every few ticks: a late search near it serves it, else
		// it began a search on every voxel and none was answered while it moved (MEASURED 2026-11-30, the match tests' missions
		// with their searches off the tick: the point finders asked 11104 times unanswered, 575 answered). A test's match has no
		// late search (inlineSearches).
		if search = m.lateSearch(from, key.travel); search != nil {
			m.reachSearches[key] = search
			return search.answer(m.tick)
		}
		search = &reachSearch{done: make(chan struct{}), tick: m.tick, from: from, travel: key.travel}
		m.reachSearches[key] = search
		searchOffTick(func() {
			defer close(search.done)
			tasks.Contain(m.deps.Log, "a point search's walkable set", func() {
				reached := grid.Reach(from, float32(travel), searchClearance, searchEveryVoxels)
				search.points = make([]nodes.WalkPoint, len(reached))
				for i, r := range reached {
					at := expr.Vec3{X: float64(r.Point[0]), Y: float64(r.Point[1]), Z: float64(r.Point[2])}
					search.points[i] = nodes.WalkPoint{At: at, Travel: float64(r.Travel)}
				}
			})
		})
	}
	return search.answer(m.tick)
}

// answer is the search's points from the tick after its ask on, once it is done. The tick does not wait for it: waiting held a
// tick up to 155 ms (MEASURED 2026-11-30, the match tests' missions: a 120 m search took 142 ms). A test's match runs the search
// at its ask (inlineSearches), so the answer comes on the tick after the ask, whatever the machine's load: taken as soon as it
// was done, a loaded machine gave it ticks later and a mission's units arrived elsewhere.
func (s *reachSearch) answer(tick int) ([]nodes.WalkPoint, bool) {
	if tick <= s.tick {
		return nil, false
	}
	select {
	case <-s.done:
		return s.points, true
	default:
		s.late = true
		return nil, false
	}
}

// lateSearch is a search of the same walk that was still out on a tick after its ask, from within reachShare metres (nil: none).
func (m *Match) lateSearch(from [3]float32, travel int) *reachSearch {
	for _, s := range m.reachSearches {
		s.answer(m.tick) // marks one still out late
		dx, dy, dz := float64(s.from[0]-from[0]), float64(s.from[1]-from[1]), float64(s.from[2]-from[2])
		if s.late && s.travel == travel && dx*dx+dy*dy+dz*dz <= reachShare*reachShare {
			return s
		}
	}
	return nil
}

// searchOffTick runs a search whose answer the tick takes once it is done (a point finder's walkable set, a body pet's way)
// beside the tick (offTick); with inlineSearches, at its ask, as inlineOffTickRun runs it (a test that judges the tick's cost
// leaves it out).
func searchOffTick(work func()) {
	if inlineSearches {
		inlineOffTickRun(work)
		return
	}
	offTick(work)
}

// inlineSearches is set by tests alone (TestMain): their matches then play the same every time, and as they did while the
// tick waited for these searches.
var inlineSearches bool
