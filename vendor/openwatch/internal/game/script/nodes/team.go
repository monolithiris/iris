// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// TeamIndexWorld is a world whose entities have a team index a graph can give them (STUStatescriptActionSetTeamIndex), which the entity answers as
// its team from then on.
type TeamIndexWorld interface {
	// SetTeamIndex gives an entity a team index (-1 none, 0 and 1 the two teams, 4 everyone's enemy); false when the entity's
	// team is not one the world takes from a graph (a player's, which its team choice decides).
	SetTeamIndex(entity uint32, team int) bool
}

const setTeamIndexClass = stuname.STUStatescriptActionSetTeamIndex

func registerTeams(r *runtime.Registry) { r.Handler(setTeamIndex, setTeamIndexClass) }

// setTeamIndex is STUStatescriptActionSetTeamIndex, after commit c6a7e5c6: the
// team index m_teamIndex is given to every entity of m_targets (the graph's own entity when it names none), then m_outPlug.
// MEASURED (d36 graph cache): 21 nodes in 14 graphs, none client-only; 11 give their own entity a team (a map object's 0x1CE by
// its variable 1016, the made entities' 0xC20, 0xCA7, 0xCDE, 0xE61, 0xF65, 0xFD2, 0x11E0 and 0x222F by a team constant, an
// expression or variable 1777, and a mode's team body 0x1A5A -1), 6 take the team of the entities a body graph lists (0x5FE,
// 0x622: -1) and 4 set a mode's players' (its graph 0x112A and its controller 0x11D0: 0 and 1). The client has no code of its own for it (vm's
// reading: the factory builds the shared action), so what the team means is the server's. An entity the world does not take a
// team for is noted once.
func setTeamIndex(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	world, ok := inst.Comp.World.(TeamIndexWorld)
	if cfg := node.Fields[stuname.M_teamIndex]; cfg != nil {
		team := expr.ToInt(inst.Evaluate(cfg, nil), -1)
		for _, entity := range ownOrTargets(inst, node.Fields["m_targets"]) {
			if !ok || !world.SetTeamIndex(entity, team) {
				inst.Comp.Warn().Once(setTeamIndexClass, "node class %s: the world takes no team index for entity %08X", setTeamIndexClass, entity)
			}
		}
	}
	return noOp(inst, node, caller)
}

// ownOrTargets are the entities of a targets field, the graph's own entity when it has none.
func ownOrTargets(inst *runtime.Instance, cfg any) []uint32 {
	if cfg == nil {
		return []uint32{inst.Comp.Entity}
	}
	return expr.Entities(inst.EvaluateRef(cfg, nil))
}
