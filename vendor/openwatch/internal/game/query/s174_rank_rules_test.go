// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
)

// s174Search is a TrackTargets search around its asker (45 m, a 90 degree cone, enemies) ranked by one rule.
func s174Search(rule string) string {
	return `{` + aroundSelf + `, "m_radius": {"$": "STUConfigVarFloat", "m_value": 45}, ` +
		`"m_coneWidthInDegrees": {"$": "STUConfigVarFloat", "m_value": 90}, "m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, ` +
		`"m_posOffset": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 1.5, "z": 0}}, ` +
		`"m_filter": {"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": 2}, "m_sortTargetsBy": 3, "m_sortTargetsRule": ` + rule + `}`
}

// s174World is the asker at the origin facing +z (yaw 0) and enemies standing where given.
func s174World(at map[uint32][3]float64) (*tableWorld, *tableAsker) {
	w := &tableWorld{
		facts:      map[uint32]Facts{searcher: {Entity: searcher, Eye: 1.5, Height: 2, Radius: 0.5, Team: 0, Hero: true}},
		masters:    map[uint32]uint32{},
		candidates: []uint32{searcher},
	}
	for id, p := range at {
		w.facts[id] = Facts{Entity: id, Position: p, Eye: 1.5, Height: 2, Radius: 0.5, Team: 1, Hero: true}
	}
	for id := uint32(0x201); id < 0x210; id++ {
		if _, ok := at[id]; ok {
			w.candidates = append(w.candidates, id)
		}
	}
	return w, &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
}

// deadeyeRule is Cassidy's Deadeye ranking (0x22F n26/n86 m_sortTargetsRule): STUStatescriptTrackTargetsSortRuleDistanceFromScreenPos, the screen point (1, 0.5), flattened
// (m_flattenAxis 1), 0 to 99999.
func deadeyeRule(flatten int) string {
	return `{"$": "STUStatescriptTrackTargetsSortRuleDistanceFromScreenPos", "m_minDistance": {"$": "STUConfigVarInt", "m_value": 0}, ` +
		`"m_maxDistance": {"$": "STUConfigVarInt", "m_value": 99999}, ` +
		`"m_screenPosNormalized": {"$": "STUConfigVarVec3", "m_value": {"x": 1, "y": 0.5, "z": 0}}, "m_flattenAxis": ` + string(rune('0'+flatten)) + `}`
}

// Catches: STUStatescriptTrackTargetsSortRuleDistanceFromScreenPos adding nothing (the KNOWN-GAP before s174), so Deadeye's targets kept the scan's order. CODE:
// sends it to the view block, where its m_screenPosNormalized replaces the look point on the normalised
// screen and m_flattenAxis 1 zeroes the
// corners' screen y. Facing +z the screen's right is -x: of two enemies 10 m ahead, the one 3 m to the
// right comes before the one 3 m to the left. Unflattened, one high above and a little further right comes after one on the
// eye line (its box is 0.33 off the point's y, 0.48 in all against 0.38); flattened, the across distance alone orders them.
func TestS174DeadeyeRanksByTheDistanceFromItsScreenPoint(t *testing.T) {
	t.Parallel()
	const a, b = 0x201, 0x202
	for _, c := range []struct {
		what    string
		at      map[uint32][3]float64
		flatten int
		want    []uint32
	}{
		{"right before left", map[uint32][3]float64{a: {3, 0, 10}, b: {-3, 0, 10}}, 1, []uint32{b, a}},
		{"right before left, either listed first", map[uint32][3]float64{a: {-3, 0, 10}, b: {3, 0, 10}}, 1, []uint32{a, b}},
		{"unflattened: the one on the eye line first", map[uint32][3]float64{a: {-2, 0, 10}, b: {-2.5, 6.5, 10}}, 0, []uint32{a, b}},
		{"flattened: the one further right first", map[uint32][3]float64{a: {-2, 0, 10}, b: {-2.5, 6.5, 10}}, 1, []uint32{b, a}},
	} {
		w, asker := s174World(c.at)
		if got := Search(w, searchObj(t, s174Search(deadeyeRule(c.flatten))), asker); !slices.Equal(got, c.want) {
			t.Errorf("%s: %#x, want %#x", c.what, got, c.want)
		}
	}
}

// Catches: STUStatescriptTrackTargetsSortRuleDistanceFromPosition adding nothing (the KNOWN-GAP before s174). CODE: the cast reads its m_position (+0x18) by
// (a vector itself, an entity its world position) and scores each candidate's distance from it
// in the range's clamp. From the point (8, 0, 10) the enemy at (6, 0, 10) comes before the one at
// (0, 0, 4), though that one is nearer the asker; from the asker's own entity (STUConfigVarGetOwner, as the control point 0xE8E n7
// names it) the nearer one comes first.
func TestS174DistanceFromPositionRanksByItsPosition(t *testing.T) {
	t.Parallel()
	const near, far = 0x201, 0x202
	rule := func(position string) string {
		return `{"$": "STUStatescriptTrackTargetsSortRuleDistanceFromPosition", "m_minDistance": {"$": "STUConfigVarInt", "m_value": 0}, ` +
			`"m_maxDistance": {"$": "STUConfigVarInt", "m_value": 40}, "m_position": ` + position + `}`
	}
	for _, c := range []struct {
		what, position string
		want           []uint32
	}{
		{"from a point", `{"$": "STUConfigVarVec3", "m_value": {"x": 8, "y": 0, "z": 10}}`, []uint32{far, near}},
		{"from the asker", `{"$": "STUConfigVarGetOwner"}`, []uint32{near, far}},
	} {
		w, asker := s174World(map[uint32][3]float64{far: {6, 0, 10}, near: {0, 0, 4}})
		if got := Search(w, searchObj(t, s174Search(rule(c.position))), asker); !slices.Equal(got, c.want) {
			t.Errorf("%s: %#x, want %#x", c.what, got, c.want)
		}
	}
}
