// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/query"
	"openwatch/internal/game/script/expr"
)

var _ query.Markers = searchWorld{}

// MarkersTagged implements query.Markers: the map's markers that carry one of the tags, with all their tags (from main,
// madebodies.go searchWorld.MarkersTagged): the tutorial's player's 0xB40 TrackTargets n95 holds 0x1CEB while the sprint area's
// marker (tag 0x2DF) is within 5 m, which lets 0xB58 n61 on.
func (w searchWorld) MarkersTagged(tags []uint64) []query.Facts {
	m := w.m
	if m.deps.Objects == nil {
		return nil
	}
	var out []query.Facts
	for _, o := range m.deps.Objects.Markers(m.maps.MapGUID, m.maps.ModeGUID) {
		for _, tag := range tags {
			if slices.Contains(o.Tags, tag) {
				out = append(out, query.Facts{Entity: o.Entity(), Position: o.Position, Team: query.NoTeam, Marker: true,
					Tags: append([]uint64{}, o.Tags...)})
				break
			}
		}
	}
	return out
}

// markerPlace is where the map's marker stands; false for an entity that is none.
func (m *Match) markerPlace(entity uint32) (expr.Vec3, bool) {
	if m.deps.Objects == nil {
		return expr.Vec3{}, false
	}
	for _, o := range m.deps.Objects.Markers(m.maps.MapGUID, m.maps.ModeGUID) {
		if o.Entity() == entity {
			return expr.Vec3{X: o.Position[0], Y: o.Position[1], Z: o.Position[2]}, true
		}
	}
	return expr.Vec3{}, false
}
