// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// CharacterPriorityClass is "Set a priority" STUStatescriptActionSetCollisionPriority {m_targets +0x90, m_priority +0x98}. CODE, its
// execute:
// - it collects the ids of m_targets, leaving out the invalid id and ids whose low 29 bits are all set;
// - with at least one, it evaluates m_priority through (expr.ToInt; no field: 0) and keeps its low 16 bits;
// - for each target that carries the mover it calls, which writes the word to mover
// +0x14C4 and through to word +0x3A of the body's physics character record (the 80-byte entries at +0x610 of
// the physics world table).
//
// The physics character solve reads that word back through: it skips a contact with
// another character whose priority, as a signed word, is below its own. A body of higher priority
// is therefore not stopped by bodies of lower priority. Those bodies still meet it and are pushed out of it, because their
// own solve sees a priority that is not below theirs. The mover's constructor starts the word at 0.
//
// The graphs set it in pairs: 1 when a state of one ability begins and 0 when it ends (Hanzo), and 2 and 0 around the
// configurations of another (Bastion). The node hands its world an Order with the evaluated targets and priority, and the
// match keeps the priority on the movers of those entities (match.characterPriority).
const CharacterPriorityClass = "STUStatescriptActionSetCollisionPriority"

func registerCharacterPriority(r *runtime.Registry) {
	r.Handler(characterPriority, CharacterPriorityClass)
}

// characterPriority gives the Order of a Set a priority action (see CharacterPriorityClass), then follows m_outPlug.
func characterPriority(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	var targets expr.Array
	for _, id := range expr.Entities(inst.EvaluateRef(node.Fields["m_targets"], nil)) {
		if id&0x1FFFFFFF != 0x1FFFFFFF {
			targets = append(targets, expr.Entity{ID: id})
		}
	}
	if len(targets) > 0 {
		priority := 0
		if cfg := node.Fields["m_priority"]; cfg != nil {
			priority = int(int16(expr.ToInt(inst.Evaluate(cfg, nil), 0)))
		}
		giveOrder(inst, Order{Class: node.Class, Source: inst.Comp.Entity,
			Fields: map[string]expr.Value{"m_targets": targets, "m_priority": priority}})
	}
	return noOp(inst, node, caller)
}
