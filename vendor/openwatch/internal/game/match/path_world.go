// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/nav"
)

// pathWorld freezes current collision poses on the match goroutine. Workers can
// therefore consider scripted doors and platforms without reading a live
// runner, or keeping a mutable transform while the next frame moves it.
func (m *Match) pathWorld() *collision.World {
	base := m.baseWorld()
	if base == nil {
		return nil
	}
	var snapshot []solid
	for i := range m.solids {
		s := &m.solids[i]
		if !s.standing() {
			continue
		}
		m.refresh(s, i)
		body := s.body
		// Shape geometry belongs to immutable model/pose results. Copy the
		// shape records as well as the value-type world transform.
		body.Shapes = slices.Clone(body.Shapes)
		snapshot = append(snapshot, solid{body: body, low: s.low, high: s.high})
	}
	if len(snapshot) == 0 {
		return base
	}
	return base.WithOverlay(newStandingLayer(snapshot))
}

// A walking target can be airborne (a jumping enemy or a casualty). Resolve
// its floor within the existing navigation nearest-search extent; this only
// chooses a path anchor and never moves the actor or changes the graph target.
func (f floor) walkAnchor(point [3]float64) [3]float64 {
	if f.w != nil {
		if hit, ok := f.w.Ground(point[0], point[2], point[1]+float64(nav.VoxelY), point[1]-float64(nav.NearY)*float64(nav.VoxelY), f.movementCategory()); ok && hit.Normal[1] >= 0.6 {
			point[1] = hit.Y
		}
	}
	return point
}

func (f floor) pathGeometry() nav.Bridge {
	if f.w == nil {
		return nil
	}
	type projected struct {
		point [3]float32
		valid bool
	}
	ground := map[[3]float32]projected{}
	// recent are the last two points asked and their answers, the latest first: a search asks a voxel and each of its neighbours in
	// turn. A point equal to one (==, as the map's keys compare) has that answer in the map.
	var recent [2]struct {
		point [3]float32
		saved projected
		set   bool
	}
	project := func(point [3]float32) projected {
		if recent[0].set && point == recent[0].point {
			return recent[0].saved
		}
		if recent[1].set && point == recent[1].point {
			recent[0], recent[1] = recent[1], recent[0]
			return recent[0].saved
		}
		saved, ok := ground[point]
		if !ok {
			// A walkable voxel is the first cell ABOVE its physical ground.
			hit, ok := f.w.Ground(float64(point[0]), float64(point[2]), float64(point[1]+nav.VoxelY), float64(point[1]-2*nav.VoxelY), f.movementCategory())
			saved = projected{point: point, valid: ok && hit.Normal[1] >= 0.6}
			if saved.valid {
				saved.point[1] = float32(hit.Y)
			}
			ground[point] = saved
		}
		recent[1], recent[0].point, recent[0].saved, recent[0].set = recent[0], point, saved, true
		return saved
	}
	return func(a, b [3]float32) bool {
		from, to := project(a), project(b)
		return from.valid && to.valid && f.passage(from.point, to.point)
	}
}
