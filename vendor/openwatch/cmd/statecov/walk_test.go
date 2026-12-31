// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu"
)

// A Mercy-shaped body: E4 names the AI definition 195B (graphs 456, DE9) and its own statescript graph 6D; the human walk
// keeps 6D and walls off the AI definition, the old walk (skipAI false) counted DE9 as hers.
func TestWalkHeroLeavesTheAIDefinitionsBotGraphsOut(t *testing.T) {
	t.Parallel()
	const (
		body  = guidname.EntityMercy
		aiDef = guidname.EntityMercyAI
		own   = guidname.GraphCaduceusBlaster
		bot   = guidname.GraphMercyAI
		botR  = guidname.GraphShared456
	)
	docs := map[uint64]*stu.Doc{
		body:  {Instances: []*stu.Instance{{Fields: map[uint32]any{aiDefinitionField: stu.AssetRef{GUID: aiDef}}}}},
		aiDef: {Instances: []*stu.Instance{{Fields: map[uint32]any{}}}},
	}
	refs := map[uint64][]uint64{body: {aiDef, own}, aiDef: {bot, botR}}
	decode := func(g uint64) *stu.Doc { return docs[g] }
	refOf := func(d *stu.Doc) []uint64 {
		for g, x := range docs {
			if x == d {
				return refs[g]
			}
		}
		return nil
	}

	graphs, ai := walkHero(body, nil, decode, refOf, true, nil)
	if !graphs[0x6D] || graphs[0xDE9] || graphs[0x456] {
		t.Fatalf("human walk graphs = %v, want 6D only", graphs)
	}
	if len(ai) != 1 || ai[0] != aiDef {
		t.Fatalf("AI definitions met = %x, want [195B]", ai)
	}
	old, _ := walkHero(body, nil, decode, refOf, false, nil)
	if !old[0xDE9] || !old[0x456] {
		t.Fatalf("walk with AI graphs = %v, want DE9 and 456", old)
	}
}
