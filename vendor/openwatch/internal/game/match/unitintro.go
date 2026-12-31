// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/script/graph"
)

// A special unit's intro (docs/RETRIBUTION.md, rounds 22-26). DATA: the unit's spot's graph 0x13FB plays the special's own
// cut-scene clip (n1, the alias 0x13C, or the set's own) and, while it plays, its n17 (a StateSendGameMessage, state 14) holds
// message 0x9DB with parameter 0x5C (.026) = its owner, the unit, up for the players it found (n13 -> n2 -> #375). On a
// player's body the mission's body script 0xF45 takes it (Entry n109 -> n110, state 52, the parameter into #13537) into an
// AnimatedCamera (n111, state 53, model entity #13537, camera bone 0x7D, FOV bone 0x5F0) and n112 (state 54): the view rides
// the clip's camera bone, which only that clip moves off the body. The graph lowers 0x9DB with the
// clip, and the camera goes with it.
//
// The server plays 0x13FB on the unit and keeps 0xF45's slice with Entry n109 running on each mission player's body
// (introSlice); the 0x9DB itself is the graph's own signal, carried to the players' bodies as any held message is. Round 23's
// camera of the server's (a view entity in front of the unit for 3 s) and round 26's copy of n17's hold are gone: the camera is
// 0xF45's AnimatedCamera alone, and a special whose spot holds no 0x13FB comes with its plain arrival clip.

// The camera slice (round 24-26, DATA): 0xF45's Entry n109 takes 0x9DB's parameter 0x5C (.026, the unit) into #13537; a
// special's cut-scene graph 0x13FB holds 0x9DB to the players while its clip plays (n17: their 0xF45's camera).
const (
	introGraph = 0xF45
	introEntry = 109
)

// introSlice is 0xF45 with Entry n109 alone: what the server plays of it on a player's body; nil when the data lacks it.
func (m *Match) introSlice() *graph.Graph {
	g := m.deps.Graphs.Graph(introGraph)
	if g == nil || g.Node(introEntry) == nil {
		return nil
	}
	slice := *g
	slice.Entries = []*graph.Node{g.Node(introEntry)}
	return &slice
}
