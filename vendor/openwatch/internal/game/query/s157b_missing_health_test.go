// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
)

// healthWorld is a tableWorld that knows its entities' health (Healths).
type healthWorld struct {
	*tableWorld
	health map[uint32][2]float64 // now, most
}

func (w healthWorld) HealthOf(entity uint32) (float64, float64, bool) {
	h, ok := w.health[entity]
	return h[0], h[1], ok
}

// packRanking is Repair Pack's ranking (0EDD n28 m_sortTargetsRule): the angle off the view (0 to 1, weight 1), the distance (0 to 40 m,
// weight 0.01) and the missing restorable health (STUStatescriptTrackTargetsSortRuleByHealthMissingRestorableHealth, 0 to 150, weight -0.05).
const packRanking = `"m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleMultiWeighted", "m_weights": [` +
	`{"$": "STUStatescriptTrackTargetsSortRuleWeight", "m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleDistanceFromCenterOfScreen", "m_minDistance": {"$": "STUConfigVarInt", "m_value": 0}, ` +
	`"m_maxDistance": {"$": "STUConfigVarInt", "m_value": 1}}, "m_weight": {"$": "STUConfigVarInt", "m_value": 1}}, ` +
	`{"$": "STUStatescriptTrackTargetsSortRuleWeight", "m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleDistanceFromTrackTargetsPos", "m_minDistance": {"$": "STUConfigVarInt", "m_value": 0}, ` +
	`"m_maxDistance": {"$": "STUConfigVarInt", "m_value": 40}}, "m_weight": {"$": "STUConfigVarFloat", "m_value": 0.01}}, ` +
	`{"$": "STUStatescriptTrackTargetsSortRuleWeight", "m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleByHealthMissingRestorableHealth", "m_minHealth": {"$": "STUConfigVarInt", "m_value": 0}, ` +
	`"m_maxHealth": {"$": "STUConfigVarInt", "m_value": 150}}, "m_weight": {"$": "STUConfigVarFloat", "m_value": -0.05}}]}`

// Catches: Repair Pack's ranking dropped whole for the angle alone because the server scored no STUStatescriptTrackTargetsSortRuleByHealthMissingRestorableHealth (s157b). CODE,
// (rankMissingClass): the key gains clamp((most - now - lo)/(hi - lo), 0, 1) x the weight. Two allies 10 m ahead: one
// on the crosshair missing 10 of 200, one just beside it (its box 0.03 off the view's look point) missing 150. The client's
// keys are -0.0008 and -0.0175, so the one beside comes first; with equal health the one on the crosshair does. A ranking with
// a criterion neither side scores keeps the others.
func TestS157bRepairPackRanksTheMoreHurtAllyFirst(t *testing.T) {
	t.Parallel()
	const on, beside = 0x201, 0x202
	body := func(id uint32, x float64) Facts {
		return Facts{Entity: id, Position: [3]float64{x, 0, 10}, Eye: 1.5, Height: 2, Radius: 0.5, Team: 0, Hero: true}
	}
	search := func(ranking string) string {
		return `{"m_radius": {"$": "STUConfigVarFloat", "m_value": 40}, "m_coneWidthInDegrees": {"$": "STUConfigVarFloat", "m_value": 30}, ` +
			`"m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, "m_filter": {"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": 1, "m_rejectRelativeBitmask": 4}, ` +
			`"m_sortTargetsBy": 3, ` + ranking + `}`
	}
	unknown := `"m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleMultiWeighted", "m_weights": [` +
		`{"$": "STUStatescriptTrackTargetsSortRuleWeight", "m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRule"}, "m_weight": {"$": "STUConfigVarInt", "m_value": 1}}, ` +
		`{"$": "STUStatescriptTrackTargetsSortRuleWeight", "m_sortTargetsRule": {"$": "STUStatescriptTrackTargetsSortRuleByHealthMissingRestorableHealth", "m_minHealth": {"$": "STUConfigVarInt", "m_value": 0}, ` +
		`"m_maxHealth": {"$": "STUConfigVarInt", "m_value": 150}}, "m_weight": {"$": "STUConfigVarFloat", "m_value": -0.05}}]}`
	for _, c := range []struct {
		what    string
		ranking string
		hurt    float64 // what the ally beside the crosshair lacks
		want    []uint32
	}{
		{"the one beside missing 150", packRanking, 150, []uint32{beside, on}},
		{"both missing 10", packRanking, 10, []uint32{on, beside}},
		{"an unscored criterion beside the health one", unknown, 150, []uint32{beside, on}},
	} {
		tw := &tableWorld{
			facts: map[uint32]Facts{
				searcher: {Entity: searcher, Eye: 1.5, Height: 2, Radius: 0.5, Team: 0, Hero: true},
				on:       body(on, 0),
				beside:   body(beside, 0.5+0.21+0.02),
			},
			masters:    map[uint32]uint32{},
			candidates: []uint32{searcher, on, beside},
		}
		w := healthWorld{tw, map[uint32][2]float64{on: {190, 200}, beside: {200 - c.hurt, 200}}}
		a := &tableAsker{w: tw, entity: searcher, vars: map[int]expr.Value{}}
		if got := Search(w, searchObj(t, search(c.ranking)), a); !slices.Equal(got, c.want) {
			t.Errorf("%s: %#x, want %#x", c.what, got, c.want)
		}
	}
}
