// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/runtime"
)

// dropshipLandingState is 0x146E n10, the landing clip (state 2); dropshipLiftOffState its n13, the lift-off clip (state 5).
const (
	dropshipLandingState = 2
	dropshipLiftOffState = 5
)

// stepDropship flies the escape dropship and ends its landing clip at its length (archives.DropshipLanding), which the server's
// clip table does not know: the graph's landed states follow as in the game. From the landing on, the runner follows the clips'
// roots (mapobjs.Runner.Flown), and with it the records, the shapes and 0x146E's #16228 (the world marker: the ship's hard point).
func (m *Match) stepDropship() {
	if m.objects == nil || m.waves == nil {
		return
	}
	for _, r := range m.objects.Runners {
		if r.Gone || r.Definition != guidname.EntityDropship || len(r.Roots) == 0 {
			continue
		}
		landing, lifting := r.Roots[0].State(dropshipLandingState), r.Roots[0].State(dropshipLiftOffState)
		var st *runtime.State
		alias := uint64(guidname.AnimDropshipLand)
		switch {
		case landing != nil && landing.Active:
			st = landing
		case lifting != nil && lifting.Active:
			st, alias = lifting, uint64(guidname.AnimDropshipLiftOff)
		default:
			continue
		}
		elapsed := float64(st.Now()-st.Start) / 1000
		if clip, linked := m.deps.Graphs.ClipOf(r.Definition, alias); linked {
			if root, keyed := clip.PoseAt(rootBone, elapsed); keyed {
				m.flyDropship(r, root)
			}
		}
		if st == landing && elapsed >= archives.DropshipLanding {
			st.RequestFinish(0)
		}
	}
}

// flyDropship puts the ship where its clip's root is, about the marker it lands by (archives.DropshipOrigin): from the first time on
// its records go every frame and its shapes follow them. DATA: the root moves the entity whole, its place and its turn: the main
// motion of the clips in the blend set 0x8C7 (m_mainMotionDatas) has the root track's m_translation and m_orientation, and their
// baked poses (m_poseDatas) hold the root bone still. The landing turns the ship 90 degrees, the lift-off 70 with a bank.
func (m *Match) flyDropship(r *mapobjs.Runner, root props.BonePose) {
	if !r.Flown {
		m.logf("the dropship flies in, to %.1f %.1f %.1f", archives.DropshipOrigin[0], archives.DropshipOrigin[1], archives.DropshipOrigin[2])
	}
	r.Flown = true
	for k := range r.Position {
		r.Position[k] = archives.DropshipOrigin[k] + float64(root.Position[k]) // the marker is unturned: the track's axes are the world's
	}
	for k := range r.Rotation {
		r.Rotation[k] = float64(root.Rotation[k])
	}
	o := m.byID[r.Entity()]
	o.Rotation = r.Rotation
	m.byID[r.Entity()] = o
	for i := range m.solids {
		if s := &m.solids[i]; s.object.Entity() == r.Entity() {
			s.object.Rotation = r.Rotation
		}
	}
}

// flown reports whether the entity is a map object the match flies (mapobjs.Runner.Flown).
func (m *Match) flown(entity uint32) bool {
	if m.objects == nil {
		return false
	}
	r := m.objects.Runner(entity)
	return r != nil && r.Flown
}
