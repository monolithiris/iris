// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// An objective's completion in the PvE missions (docs/RETRIBUTION.md, "Round 5"). Main's stepSequence and indexedSequence
// (steps.go) run the cards and their steps; STUStatescriptActionSendAIObjectiveComplete and STUStatescriptActionSendAITaskComplete below have no client code, so what they do is read from
// the graphs that use them (0x1424, 0x1428, 0x14D9, 0x1458, 0x1426): INFERRED. STUStatescriptStateAITask is STUStatescriptStateAITask, which
// has.
//
// - STUStatescriptActionSendAIObjectiveComplete, the objective's completion (0x1424 n4), and STUStatescriptActionSendAITaskComplete, a part's (0x1426 n4, once the breach prompt's
// #13627e is set): the step that runs the graph ends.
func registerObjectives(r *runtime.Registry) {
	r.Handler(completeObjective, "STUStatescriptActionSendAIObjectiveComplete") // STUStatescriptActionSendAITaskComplete: mission.go taskEnd, which ends the step too
}

// runningPartVar is the entity variable that holds the graph of the objective part running (STUStatescriptStateAITask): the client's HUD
// switches its text on it (0x1458 n19: #13939e == 0x1467, "DROPSHIP INCOMING", else "GET IN THE DROPSHIP"). No graph writes it; the
// AITask's own code does, under the key 0x36730000: writeRunningPart, clearRunningPart.
const runningPartVar = 13939

// armedObjectiveVar is the entity variable that holds the graph of the step sequencer armed (STUStatescriptStateAIObjective):
// its arming and disarming write it under the key 0x36720000 by runningPartVar's rule, with the instance's
// graph (+0x1E8: the GUID the instance's loader names when the graph is not resident, and the sync registration
// sends). No graph of the data reads it; it reaches the clients as an entity variable.
const armedObjectiveVar = 13938

// completionHold is how long (ms) a completed part's graph stays after its completion: 0x1428 n8 sets #6723 right after n3,
// and the client's own n12 shows "Objective Complete" (n20: 0xFCE with 0x7F7A) only on a frame that has the instance with it
// set; ended at once, the instance left the clients in the frame that would have carried it (round 39; INFERRED, the length).
const completionHold = 500

// completeObjective is STUStatescriptActionSendAIObjectiveComplete: the step whose child the instance is ends (completionHold later).
func completeObjective(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if host := objectiveHolder(inst); host != nil {
		host.RequestFinish(completionHold) // the sequencer that holds it takes its next step when it has ended
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// objectiveHolder is the step that plays the objective's graph: the card or task whose child the instance is, or, for the child of an
// objective wrapper (STUStatescriptStateAIObjectiveWrapper, missionTaskList: Storm Rising's cards play 0x1279, whose wrapper n0 plays the objective 0x19C7),
// the card that plays the wrapper's graph. INFERRED, as the completion's own reading above: the wrapper is a part of its card (the card's
// activation activates it), so the objective it holds is the card's. Nil for an instance no step holds.
func objectiveHolder(inst *runtime.Instance) *runtime.State {
	for inst.Parent != nil {
		host := inst.Parent.State(inst.ParentState)
		if host == nil || !host.Active {
			return nil
		}
		switch host.H.(type) {
		case *missionTaskList:
			inst = inst.Parent
		case *subScriptOverrides, *subScriptCard:
			return host
		default:
			return nil
		}
	}
	return nil
}

// writeRunningPart is the AITask's begin: the part's graph (slot 57, the SubScript's: the id of the graph the
// node names) goes into runningPartVar only when the variable is unset or holds id 0 (: the lookup
// found nothing, or ss_value_to_id of what it found is 0): a part that begins while another runs leaves the first one's.
func writeRunningPart(inst *runtime.Instance, part uint64) { keepGraph(inst, runningPartVar, part) }

// clearRunningPart is the AITask's end: runningPartVar goes back to id 0 only when it still holds this part's graph
func clearRunningPart(inst *runtime.Instance, part uint64) { dropGraph(inst, runningPartVar, part) }

// keepGraph writes the graph into the entity variable when the variable is unset or holds id 0.
func keepGraph(inst *runtime.Instance, id int, g uint64) {
	if v := inst.FindVar(expr.EntityScope, id, false); v != nil && graphOf(v.Value()) != 0 {
		return
	}
	inst.Write(expr.VarRef{Scope: expr.EntityScope, ID: id}, true, expr.Asset{GUID: g})
}

// dropGraph sets the entity variable back to id 0 when it still holds the graph.
func dropGraph(inst *runtime.Instance, id int, g uint64) {
	if v := inst.FindVar(expr.EntityScope, id, false); v == nil || graphOf(v.Value()) != g {
		return
	}
	inst.Write(expr.VarRef{Scope: expr.EntityScope, ID: id}, true, expr.Asset{GUID: 0})
}

// graphOf is the graph a value of these variables names: an asset's GUID, else 0 (only the client writes them, always
// an asset).
func graphOf(v expr.Value) uint64 {
	if a, ok := v.(expr.Asset); ok {
		return a.GUID
	}
	return 0
}

// valueID is ss_value_to_id for an asset (its GUID) or an integer (the face-aim request's weapon, aifire.go).
func valueID(v expr.Value) uint64 {
	switch x := v.(type) {
	case expr.Asset:
		return x.GUID
	case int32:
		return uint64(uint32(x))
	case int64:
		return uint64(x)
	case uint64:
		return x
	}
	return 0
}
