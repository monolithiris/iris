// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/nodes"
)

// A RayCast state begun in a frame's update reads a miss in its begin and casts in the same update round: the begin
// zeroes the outputs and only lists the state, DoBeginState sets its last update to -1 so the instance update
// updates it after the drain that began it. A switch its begin plug begins reads the miss; the cast's
// change of m_out_HitSomething tells it (Echo's glide 0x1DFC n1 -> n17 needs that), so it ends on the hit branch.
// Catches: the cast at the begin (09dd30dfe: the switch never read a miss), a first cast only in the next frame, and a
// change of the output that tells no watcher (s147: Echo's glide stayed off with jump held).
func TestARayCastBegunInAFrameReadsAMissAtItsBeginAndHitsInThatFrame(t *testing.T) {
	t.Parallel()
	w := &castWorld{answer: nodes.RayResult{Ran: true, Hit: true}}
	ray := `, "m_startPosWS": ` + vec3Cfg(0, 1, 0) + `, "m_dirWS": ` + vec3Cfg(0, -1, 0) + `, "m_castLength": ` + floatVar(3.5) +
		`, "m_out_hitSomething": ` + dynamicVar(40) + `, "m_subgraphPlug": ` + subgraphPlug(2)
	sw := `, "m_condition": ` + dynamicVar(40) + `, "m_onFalsePlug": ` + outPlugTo(5) + `, "m_trueSubgraphPlug": ` +
		subgraphOf(3, 2) + `, "m_falseSubgraphPlug": ` + subgraphOf(4, 3)
	store := storeOf(t, graphJSON(1, []int{1, 2, 3, 4}, []int{0},
		node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+plug(1)),
		node(1, 0, "STUStatescriptStateRaycast", ray),
		node(2, 1, "STUStatescriptStateBooleanSwitch", sw),
		node(3, 2, "STUStatescriptState", ""),
		node(4, 3, "STUStatescriptState", ""),
		setVarThen(5, 41, 1, -1)))
	c, inst := componentOf(t, victim, w, store, nil)
	c.RunFrame(0, nil)
	if !inst.State(0).Active {
		t.Fatalf("rig: the entry did not begin the RayCast")
	}
	if !varIs(inst, 41, 1) {
		t.Errorf("the switch begun by the RayCast's begin did not read a miss (the begin cast)")
	}
	if len(w.rays) == 0 || varOf(inst, 40) != true {
		t.Fatalf("frame of the begin: %d casts, hit %v: want a cast in that frame, hit true", len(w.rays), varOf(inst, 40))
	}
	c.RunFrame(1, nil)
	if !inst.State(2).Active || inst.State(3).Active {
		t.Errorf("the switch: hit branch %v, miss branch %v: want the hit, told by the output's change", inst.State(2).Active,
			inst.State(3).Active)
	}
}

// subgraphOf is a subgraph plug to one state node: its position and its state index.
func subgraphOf(pos, state int) string {
	return fmt.Sprintf(`{"$": "STUStatescriptOutputPlug", "links": [[%d, "m_beginPlug"]], "m_subgraphStateIndices": [%d]}`, pos, state)
}
