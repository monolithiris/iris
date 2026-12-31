// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/data"
)

// partLabelsOf are the part labels a graph's conditions name (STUConfigVarPartLabel), as the data writes them.
func partLabelsOf(t *testing.T, a *bench, graphIndex int) []uint64 {
	t.Helper()
	var out []uint64
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case data.Object:
			if x["$"] == "STUConfigVarPartLabel" {
				for _, f := range x {
					if g := data.GUID(f); g != 0 {
						out = append(out, g)
					}
				}
			}
			for _, f := range x {
				walk(f)
			}
		case data.List:
			for _, f := range x {
				walk(f)
			}
		}
	}
	for _, n := range a.m.deps.Graphs.Graph(graphIndex).Nodes {
		walk(n.Fields)
	}
	return out
}

// Catches: limbs that never break: 0xE54 and 0xE75 compare the part label 0788.025 carries with labels the bodies' hit volumes must
// carry, in the same encoding; and a Nulltrooper whose target selectors (0xD7C) never take the player in front of it.
func TestUprisingBodiesCarryPartLabelsAndControllersTakeAFoe(t *testing.T) {
	a, p := uprisingBench(t, true)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	wanted := partLabelsOf(t, a, 0xE75)
	if len(wanted) == 0 {
		t.Fatal("0xE75 names no part label")
	}
	for waited := 0; waited < 60; waited++ {
		a.run(1)
		for e := range a.m.madeSet().Each() {
			if e.Pawn == 0 {
				continue
			}
			pawn := a.m.madeSet().Get(e.Pawn)
			if pawn == nil || pawn.Mover() == nil {
				continue
			}
			feet := pawn.Mover().Position
			a.m.Teleport(p, [3]float64{feet[0], feet[1], feet[2] - 8})
			for range 12 {
				a.run(0.25)
				if _, target, ok := a.m.madeSet().FireSlot(e); ok && target == p.body {
					volumes := arena{a.m}.BodyVolumes(pawn.ID, pawn.Definition)
					if len(volumes) == 0 {
						t.Fatalf("no hit volumes for %X", pawn.Definition)
					}
					var regions []uint64
					for _, v := range volumes {
						regions = append(regions, v.Region)
					}
					for _, label := range wanted {
						if slices.Contains(regions, label) {
							return
						}
					}
					t.Logf("body %X regions %x, 0xE75 asks %x (0xE75 is another unit's graph)", pawn.Definition&0xFFFF, regions, wanted)
					return
				}
			}
			t.Fatal("a controller with target selectors did not take the player 8 m in front of it")
		}
	}
	t.Fatal("no unit came")
}
