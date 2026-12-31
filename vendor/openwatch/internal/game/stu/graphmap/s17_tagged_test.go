// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

// The tagged alias table of a blend-tree set (m_metadataItems, STUAnimBlendTree_CompiledMetadata), which the bot animation query of the client walks at
// the set's +0x118, MEASURED on the PvE Trooper's set 0x79C (s17, 2026-11-06): 117 entries, each naming one of the
// set's aliases, with its exact tags (m_categoryIds / m_packedCategoryData) and range tags (m_rangeIds / m_packedRangeData) side by side; the
// Retribution-style requests carry the category tag 10644 and the height range 10645.
// Catches: the table not read (every bot animation query of STUStatescriptActionFindAnimation_SearchMode_SpawnPerformance then finds nothing), or the id and value lists
// paired with the wrong partner.
func TestABlendSetReadsItsTaggedAliasTable(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	sets, _ := graphmap.NewMapper(reg).BlendSets(gamedatatest.Source(t))
	s := sets["0x004000000000079C"]
	if s == nil {
		t.Fatal("no blend set 0x79C")
	}
	if len(s.Tagged) != 117 {
		t.Fatalf("%d tagged entries, want 117", len(s.Tagged))
	}
	var height int
	for _, e := range s.Tagged {
		if !slices.Contains(s.Aliases, e.Alias) {
			t.Errorf("entry alias 0x%016X is not one of the set's aliases", e.Alias)
		}
		if len(e.ExactIDs) != len(e.Words) || len(e.RangeIDs) != len(e.Ranges) {
			t.Errorf("alias 0x%016X: %d exact ids / %d words, %d range ids / %d ranges", e.Alias, len(e.ExactIDs), len(e.Words),
				len(e.RangeIDs), len(e.Ranges))
		}
		if slices.Contains(e.ExactIDs, 10644) && slices.Contains(e.RangeIDs, 10645) {
			height++
		}
	}
	if height == 0 {
		t.Error("no entry carries the category tag 10644 with the height range 10645")
	}
}
