// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// registerAnimSelect registers nothing since the s25 merge: STUStatescriptActionFindAnimation is botanim.go's playBotAnimation, read from the
// client's slot (CODE), which answers an identifier through the sets' tagged query; animSelect (INFERRED) stays for
// reference.
func registerAnimSelect(r *runtime.Registry) {
	_ = animSelect
}

// animSelect is STUStatescriptActionFindAnimation, the choice of the clip an entity plays: its request m_searchMode names an alias (STUStatescriptActionFindAnimation_SearchMode_AnimAlias
// m_animAlias) and/or an identifier (STUStatescriptActionFindAnimation_SearchMode_AnimAlias m_optionalMetadataHintId, STUStatescriptActionFindAnimation_SearchMode_SpawnPerformance m_performanceID: the spawn group an arrival came with,
// docs/RETRIBUTION.md round 24). The client's exec slot of the class is the shared empty function (class: the server
// runs it), and its outputs are remote-synced: the alias m_out_AnimAlias, which the graph's Anim state plays, and the clip's length
// m_out_AnimDuration. An identifier is answered by the entity's blend set's selectors (Component.Aliases: the set's m_metadataItems entries
// keyed on it, DATA); else the alias asked is the one played (INFERRED: the set's own remaps are not read). Its other outputs
// (positions m_out_StartMainPosMS/m_out_EndMainPosMS, the clip's game data m_out_Metadata) are left unset.
func animSelect(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	var alias, id uint64
	if req := data.Obj(node.Fields["m_searchMode"]); req != nil {
		if cfg := req["m_animAlias"]; cfg != nil {
			alias = assetOf(inst.Evaluate(cfg, caller))
		}
		for _, f := range []string{"m_optionalMetadataHintId", "m_performanceID", "m_reactID"} { // m_reactID: the HitReaction search's m_reactID
			if cfg := req[f]; cfg != nil && id == 0 {
				id = assetOf(inst.Evaluate(cfg, caller))
			}
		}
	}
	if id != 0 && inst.Comp.Aliases != nil {
		if picked := inst.Comp.Aliases(id); picked != 0 {
			alias = picked
		}
	}
	if alias != 0 {
		if out, ok := expr.Lvalue(node.Fields["m_out_AnimAlias"]); ok {
			inst.Write(out, true, expr.Asset{GUID: alias})
		}
		if length, ok := clipLength(inst.Comp, alias); ok {
			if out, ok := expr.Lvalue(node.Fields["m_out_AnimDuration"]); ok {
				inst.Write(out, true, float64(length))
			}
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// clipLength is the length (seconds) of an alias's clip in the entity's applied sets.
func clipLength(c *runtime.Component, alias uint64) (float32, bool) {
	return animLength(c.Graphs(), c.AnimSets, alias, 0)
}

// ClipLength is the length (seconds) of an alias's clip in a blend set.
func ClipLength(graphs *graph.Store, set, alias uint64) (float32, bool) {
	return animLength(graphs, [4]uint64{1: set}, alias, 0)
}
