// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
)

// visorRanking is Soldier: 76's Tactical Visor's ranking (0x259 n36 m_sortTargetsRule): the angle off the view (STUStatescriptTrackTargetsSortRuleDistanceFromCenterOfScreen, 0
// to 1, weight 1) and the distance (STUStatescriptTrackTargetsSortRuleDistanceFromTrackTargetsPos, 0 to 15 m, weight 0.01).
const visorRanking = `"m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleMultiWeighted", "m_weights": [` +
	`{"$": "STUStatescriptTrackTargetsSortRuleWeight", "m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleDistanceFromCenterOfScreen", "m_minDistance": {"$": "STUConfigVarInt", "m_value": 0}, ` +
	`"m_maxDistance": {"$": "STUConfigVarInt", "m_value": 1}}, "m_weight": {"$": "STUConfigVarInt", "m_value": 1}}, ` +
	`{"$": "STUStatescriptTrackTargetsSortRuleWeight", "m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleDistanceFromTrackTargetsPos", "m_minDistance": {"$": "STUConfigVarInt", "m_value": 0}, ` +
	`"m_maxDistance": {"$": "STUConfigVarInt", "m_value": 15}}, "m_weight": {"$": "STUConfigVarFloat", "m_value": 0.01}}]}`

// Catches: the Visor's targets sorted by the angle off the axis alone (order 3) when the state names a ranking, which the
// client's sort scores instead: two bodies that both cover the crosshair score no angle, so the nearer
// comes first, and one beside the crosshair comes after both however near it is. The angle-only order puts the far one first
// (its nearest point is 1.9 degrees off the axis, the near one's 7.6).
func TestATrackTargetsRankingScoresTheViewAngleAndTheDistanceAsTheClientDoes(t *testing.T) {
	t.Parallel()
	const far, near, beside = 0x201, 0x202, 0x203
	body := func(id uint32, x, z float64) Facts {
		return Facts{Entity: id, Position: [3]float64{x, 0, z}, Eye: 1.5, Height: 2, Radius: 0.5, Team: 1, Hero: true}
	}
	w := &tableWorld{
		facts: map[uint32]Facts{
			searcher: {Entity: searcher, Eye: 1.5, Height: 2, Radius: 0.5, Team: 0, Hero: true},
			far:      body(far, 0.4, 12),
			near:     body(near, 0.4, 3),
			beside:   body(beside, 1.5, 2),
		},
		masters:    map[uint32]uint32{},
		candidates: []uint32{searcher, far, near, beside},
	}
	a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
	search := `{` + aroundSelf + `, "m_radius": {"$": "STUConfigVarFloat", "m_value": 45}, ` +
		`"m_coneWidthInDegrees": {"$": "STUConfigVarFloat", "m_value": 90}, "m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, ` +
		`"m_posOffset": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 1.5, "z": 0}}, ` +
		`"m_filter": {"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": 2}, "m_sortTargetsBy": 3, ` + visorRanking + `}`
	if got := Search(w, searchObj(t, search), a); !slices.Equal(got, []uint32{near, far, beside}) {
		t.Errorf("ranked: %#x, want the near and the far body on the crosshair, nearer first, then the one beside it", got)
	}
}

// Catches: a criterion whose range is empty (hi <= lo) scored, which the client skips: with the angle's range
// empty only the distance ranks, nearest first.
func TestARankingCriterionWithAnEmptyRangeIsSkipped(t *testing.T) {
	t.Parallel()
	const far, near = 0x201, 0x202
	w := &tableWorld{
		facts: map[uint32]Facts{
			searcher: {Entity: searcher, Eye: 1.5, Height: 2, Radius: 0.5, Team: 0, Hero: true},
			far:      {Entity: far, Position: [3]float64{0, 0, 8}, Eye: 1.5, Height: 2, Radius: 0.5, Team: 1, Hero: true},
			near:     {Entity: near, Position: [3]float64{3, 0, 3}, Eye: 1.5, Height: 2, Radius: 0.5, Team: 1, Hero: true},
		},
		masters:    map[uint32]uint32{},
		candidates: []uint32{searcher, far, near},
	}
	a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
	ranking := `"m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleMultiWeighted", "m_weights": [` +
		`{"$": "STUStatescriptTrackTargetsSortRuleWeight", "m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleDistanceFromCenterOfScreen", "m_minDistance": {"$": "STUConfigVarInt", "m_value": 1}, ` +
		`"m_maxDistance": {"$": "STUConfigVarInt", "m_value": 1}}, "m_weight": {"$": "STUConfigVarInt", "m_value": 1}}, ` +
		`{"$": "STUStatescriptTrackTargetsSortRuleWeight", "m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleDistanceFromTrackTargetsPos", "m_maxDistance": {"$": "STUConfigVarInt", "m_value": 15}}, ` +
		`"m_weight": {"$": "STUConfigVarFloat", "m_value": 0.01}}]}`
	search := `{` + aroundSelf + `, "m_radius": {"$": "STUConfigVarFloat", "m_value": 45}, ` +
		`"m_filter": {"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": 2}, "m_sortTargetsBy": 3, ` + ranking + `}`
	if got := Search(w, searchObj(t, search), a); !slices.Equal(got, []uint32{near, far}) {
		t.Errorf("ranked by the distance alone: %#x, want the nearer first", got)
	}
}
