// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// FireScorer is a world that puts what a graph's scored event gives on a player's On Fire score and its ultimate's charge (the
// match's chargeUltimate, after commit 051b82d5). A world that is no FireScorer gives none.
type FireScorer interface {
	ScoreFire(target uint32, event uint64, points float64)
}

func registerScore(r *runtime.Registry) {
	r.Handler(scoredEvent, stuname.STUStatescriptActionGainedScore)
}

// scoredEvent is STUStatescriptActionGainedScore, an ability's scored event: m_amount points for each entity of m_targets, under the event
// m_toastGroup; then m_outPlug. INFERRED: the identifiers are the On Fire table's popups (Blocking, Enemy Stunned), and the
// client's node only goes on to m_outPlug.
func scoredEvent(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if scorer, ok := inst.Comp.World.(FireScorer); ok {
		points := expr.Float(inst.EvalFieldOf(node.Class, node.Fields, "m_amount", nil, false))
		event := data.GUID(node.Fields[stuname.M_toastGroup])
		for _, target := range entitiesOf(inst.EvalFieldOf(node.Class, node.Fields, "m_targets", nil, true)) {
			scorer.ScoreFire(target, event, points)
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}
