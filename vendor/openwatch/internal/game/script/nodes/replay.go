// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// makeReplayClass is the server-only "make a replay" action (STUStatescriptActionGenerateReplayReel; the death script 0x1CB n2, the end of the match 0xD94,
// 0xF9D): a replay of m_desiredReelLength seconds (from m_desiredStartTime when given) for m_reelTeam, its id written into the output variable
// m_out_reelID (the death script's 0x55E) at once. The id is what the death script's n4 (STUStatescriptStateSpoolReel, remote-synced state 2) hands
// the client as m_reelID (= 0x55E), and the client's play handler acts only on an id other than
// -1 that a 25010 transfer filed. kill-cam-and-highlights.md 1, 2, 19.2 item 3 and
// death-and-respawn.md 15.3 (n2 at line 632).
const makeReplayClass = stuname.STUStatescriptActionGenerateReplayReel

// makeReplayOut is the action's output field: the variable the replay id goes into.
const makeReplayOut = stuname.M_out_reelID

// ReplayWorld is a world that makes replays: the id of the replay the order asks for (the kill cam's reel the match sent the
// dying player at the death), false when it makes none, and the variable keeps its value (the death script's -1).
type ReplayWorld interface {
	MakeReplay(o Order) (id int, ok bool)
}

// makeReplay writes the world's replay id into m_out_reelID, hands the engine its order as every order action does, then follows
// m_outPlug.
func makeReplay(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	o := Order{Class: node.Class, Source: inst.Comp.Entity, Fields: fieldValues(inst, node)}
	if w, ok := inst.Comp.World.(ReplayWorld); ok {
		if id, made := w.MakeReplay(o); made {
			if target, has := expr.Lvalue(node.Fields[makeReplayOut]); has {
				inst.Write(target, true, id)
			}
		}
	}
	giveOrder(inst, o)
	return noOp(inst, node, caller)
}

func transferReplay(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	params := messageParams(inst, node)
	params.Instigator, params.HasInstigator = messageInstigator(inst, node), true
	giveOrder(inst, Order{Class: node.Class, Source: inst.Comp.Entity, Fields: fieldValues(inst, node), Params: params})
	return noOp(inst, node, caller)
}
