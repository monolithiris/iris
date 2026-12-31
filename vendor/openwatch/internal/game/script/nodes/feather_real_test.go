// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// Catches: target selectors rated by fields read under names the data does not use (a nil field is a score of 0 and nothing tells).
func TestTheTargetSelectorFieldsAreThereInTheData(t *testing.T) {
	store := scripttest.Graphs(t)
	want := map[string][]string{
		"STUStatescriptStateTargetSelectorRange":         {"m_rangeForNearScore", "m_rangeForFarScore", "m_nearScore", "m_farScore"},
		"STUStatescriptStateTargetSelectorCanSee":        {"m_canSeeScore"},
		"STUStatescriptStateTargetSelectorProperty":      {"m_remoteCondition", "m_rejectIfTrue", "m_modifierIfTrue"},
		"STUStatescriptStateTargetSelectorDamagedFrom":   {"m_maxScore"},
		"STUStatescriptStateTargetSelectorTeamPainFrom":  {"m_teamPainForMinScore", "m_teamPainForMaxScore", "m_minScore", "m_maxScore"},
		"STUStatescriptStateTargetSelectorScriptedBonus": {"m_forEntity", "m_scriptedModifier"},
	}
	seen := map[string]bool{}
	for _, n := range store.Graph(0xD7C).Nodes {
		fields, ok := want[n.Class]
		if !ok {
			continue
		}
		seen[n.Class] = true
		for _, field := range fields {
			if n.Fields[field] == nil {
				t.Errorf("%s has no %s", n.Class, field)
			}
		}
	}
	if len(seen) != len(want) {
		t.Errorf("0xD7C has the selectors %v, want %d", seen, len(want))
	}
}

// Catches: a distance envelope's preference ramp guessed the wrong way: the type is an enum whose value the data holds: 0xD8F n3 is
// EnvelopeMidIsMaxPref, 0xD8D n13 EnvelopeMinIsMaxPref.
func TestAnEnvelopesFeatherTypeIsReadFromTheData(t *testing.T) {
	store := scripttest.Graphs(t)
	kindOf := func(graphIndex, pos int) int {
		t.Helper()
		g := store.Graph(graphIndex)
		if g == nil || g.Node(pos) == nil {
			t.Fatalf("no node %d in graph %X", pos, graphIndex)
		}
		return nodes.FeatherKind(g.Node(pos).Fields["m_featherPreferenceType"])
	}
	if got := kindOf(0xD8F, 3); got != nodes.FeatherMid {
		t.Errorf("0xD8F n3 feather %d, want %d", got, nodes.FeatherMid)
	}
	if got := kindOf(0xD8D, 13); got != nodes.FeatherMin {
		t.Errorf("0xD8D n13 feather %d, want %d", got, nodes.FeatherMin)
	}
}
