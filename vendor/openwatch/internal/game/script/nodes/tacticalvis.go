// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// StatePathGoal_TacticalVisibility by the map's tactical volumes (DATA): {m_visibilityToVolumeIDs, m_visibilityToEntities,
// m_minimumVisibilityValue, m_preferVisible, m_failNonMainIslandVolumes, m_rejectUnpreferred, m_minPreference, m_maxPreference,
// m_preferenceAdjustPerVolumeOrEntity}. The map holds which volume sees which and how much (the supplemental asset's m_visibilityTo,
// joined to the map by the path data's CRC: nav.Grid.Visibility) and which volumes are on its main islands (m_mainIslandIDs); a
// place's volume is the client's lookup. The data's goals: 0x0D1C n61, 0x0F72 n0 and
// 0x0F63 n13 (minimum 0.05), 0x0F63 n14 (0.33), each failing non-main-island volumes, adjust 20, no volume list.
//
// The goal has no client code (no PC for the class; the path search's evaluators are the 's service, not
// ported), so how the inputs combine is INFERRED, from the field names:
// - a candidate in no volume, or in one off the main islands, fails when m_failNonMainIslandVolumes is set;
// - the sources are the volumes of m_visibilityToEntities' places and the ids of m_visibilityToVolumeIDs; a source sees the
// candidate when the source's factor for the candidate's volume is at least m_minimumVisibilityValue, its own volume seen whole
// (a volume lists no entry for itself);
// - the preference starts at m_maxPreference (m_minPreference with m_preferVisible) and each source that sees the candidate moves
// it by m_preferenceAdjustPerVolumeOrEntity toward the other end, held between the two; with m_rejectUnpreferred a candidate
// left at the lower of the two is refused.

// VolumeWorld is a world that knows the map's tactical volumes: a place's volume (TacticalWorld), how much of one volume another
// sees (listed false when the source lists no entry for it), and whether a volume is on a main island.
type VolumeWorld interface {
	TacticalWorld
	VolumeVisibility(from, to int) (factor float64, listed bool)
	MainIslandVolume(id int) bool
	// HasVolumes reports whether the map has tactical volumes and their visibility.
	HasVolumes() bool
}

// tacticalGoal is a visibility goal's inputs, read once per search.
type tacticalGoal struct {
	world                   VolumeWorld
	sources                 []int
	minimum, adjust         float64
	low, high               float64
	preferVisible, failsOff bool
	reject                  bool
}

// tacticalGoalOf reads a visibility goal against the world's volumes; false when the world has none (the goal then falls back to
// the line traces of its scorer).
func tacticalGoalOf(world any, node *graph.Node, read readField, places []expr.Vec3) (tacticalGoal, bool) {
	w, ok := world.(VolumeWorld)
	if !ok || !w.HasVolumes() {
		return tacticalGoal{}, false
	}
	number := func(name string) float64 { return expr.Float(read(name)) }
	g := tacticalGoal{world: w, minimum: number("m_minimumVisibilityValue"), adjust: number("m_preferenceAdjustPerVolumeOrEntity"),
		low: number(fieldMinPreference), high: number(fieldMaxPreference), preferVisible: expr.Truthy(read("m_preferVisible")),
		failsOff: expr.Truthy(read("m_failNonMainIslandVolumes")), reject: expr.Truthy(read("m_rejectUnpreferred"))}
	for _, at := range places {
		if id, in := w.TacticalVolumeID(at); in {
			g.sources = append(g.sources, id)
		}
	}
	switch ids := read("m_visibilityToVolumeIDs").(type) {
	case expr.Array:
		for _, id := range ids {
			g.sources = append(g.sources, expr.Int(id))
		}
	case nil:
	default:
		g.sources = append(g.sources, expr.Int(ids))
	}
	return g, true
}

// score is the goal's preference of a candidate place; refused for a candidate it fails or rejects.
func (g tacticalGoal) score(at expr.Vec3) (preference float64, refused bool) {
	volume, in := g.world.TacticalVolumeID(at)
	if g.failsOff && (!in || !g.world.MainIslandVolume(volume)) {
		return 0, true
	}
	seen := 0
	for _, source := range g.sources {
		factor, listed := g.world.VolumeVisibility(source, volume)
		if in && source == volume {
			factor, listed = 1, true
		}
		if in && listed && factor >= g.minimum {
			seen++
		}
	}
	start, end := g.high, g.low
	if g.preferVisible {
		start, end = g.low, g.high
	}
	if end < start {
		preference = max(end, start-g.adjust*float64(seen))
	} else {
		preference = min(end, start+g.adjust*float64(seen))
	}
	return preference, g.reject && preference <= min(g.low, g.high)
}
