// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"strings"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
)

// ButtonMap is the Button enum member -> logical button map the game data itself holds (docs/WORKSHOP.md 3c, MEASURED): the
// Press Button action graph (0x1380) plays 0x1381, whose STUStatescriptStateAIPressButton node lists configVars pairs {STUConfigVarIdentifier
// member, STUConfigVarLogicalButton n} (Primary Fire 20, Secondary Fire 29, Ability 1 35, Ability 2 36, Ultimate 37,
// Interact 30, Jump 11, Crouch 12, Melee 31, Reload 14). It walks the given action graph and every graph it plays, so no table
// is written here. "Is Button Held" asks whether that logical button is held on the player's statescript.
func ButtonMap(store *graph.Store, actionGraph int) map[uint64]int {
	out := map[uint64]int{}
	seen := map[int]bool{}
	var walkGraph func(index int)
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, f := range x {
				if strings.HasSuffix(k, "configVars") {
					l, _ := f.([]any)
					pairs(l, out)
				}
				if k == "m_graph" {
					if g := data.GUID(f); g>>48 == 0x0580 {
						walkGraph(int(g & 0xFFFFFFFF))
					}
				}
				walk(f)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walkGraph = func(index int) {
		if seen[index] {
			return
		}
		seen[index] = true
		g := store.Graph(index)
		if g == nil {
			return
		}
		for _, n := range g.Nodes {
			if n != nil {
				walk(n.Fields)
			}
		}
	}
	walkGraph(actionGraph)
	return out
}

// pairs reads a configVars list of identifier/logical-button pairs.
func pairs(list []any, out map[uint64]int) {
	for i := 0; i+1 < len(list); i++ {
		a, _ := list[i].(map[string]any)
		b, _ := list[i+1].(map[string]any)
		if a["$"] == "STUConfigVarIdentifier" && b["$"] == "STUConfigVarLogicalButton" {
			out[data.GUID(a["m_identifier"])] = data.Int(b["m_logicalButton"])
			i++
		}
	}
}
