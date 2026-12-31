// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// missionTaskList is STUStatescriptStateAIObjectiveWrapper, STUStatescriptStateAIObjectiveWrapper, "Mission task list": a SubScript with overrides
// (ancestor STUStatescriptStateSubScript; the child graph is m_subscriptConfiguration.m_graphWithOverrides, as STUStatescriptStateAITask's) that is a second kind of card child:
// a card (STUStatescriptStateAIMissionFlowObjective) whose child has no step sequencer that is on activates the first mission task list of its child
// instead and
// releases it with the card.
//
// CODE, verified in client behavior: its begin only clears the armed sequencer (+0x1F0); the child is made and
// destroyed as every SubScript's. Activation registers it with the client's card system (vt+0x38, flag 1),
// arms the first step sequencer that is on in its own child and follows m_subgraphObjectiveActive
// . Release disarms that sequencer, takes m_subgraphObjectiveActive's
// subgraph out, clears +0x1F0 and unregisters it (vt+0x38, flag 0). Its end (slot 24,
// ) releases it only while a sequencer is armed, then runs the SubScript's end. m_objectiveName (0x158) and
// m_out_currentTaskIndex (0x170, a variable) are read by none of these. The card system's registration is the client's.
type missionTaskList struct {
	subScriptOverrides
	active bool          // activated and not released
	armed  *stepSequence // +0x1F0
}

func (m *missionTaskList) OnBegin() {
	m.active, m.armed = false, nil
	m.subScriptOverrides.OnBegin()
}

func (m *missionTaskList) OnEnd(finished bool) {
	if m.armed != nil {
		m.release()
	}
	m.active = false
	m.subScript.OnEnd(finished)
}

func (m *missionTaskList) activate() {
	if !m.Active {
		return
	}
	m.active = true
	m.armed = firstOnSequence(m.child)
	if m.armed != nil {
		m.armed.arm()
	}
	m.Inst.Follow(m.Node, "m_subgraphObjectiveActive", m.State)
}

func (m *missionTaskList) Tick() {
	m.subScriptOverrides.Tick()
	if m.active && m.armed == nil {
		m.armed = firstOnSequence(m.child)
		if m.armed != nil {
			m.armed.arm()
		}
	}
}

func (m *missionTaskList) release() {
	m.active = false
	if seq := m.armed; seq != nil {
		m.armed = nil
		if seq.Active && seq.armed {
			seq.disarm()
		}
	}
	if !m.Inst.Teardown {
		m.Inst.ExitSubgraph(m.Node, "m_subgraphObjectiveActive")
	}
}

// firstOnSequence is: the first step sequencer that is on in a child.
func firstOnSequence(child *runtime.Instance) *stepSequence {
	if child == nil {
		return nil
	}
	for _, st := range child.States() {
		if seq, ok := stateOf[*stepSequence](st); ok && st.Active {
			return seq
		}
	}
	return nil
}

// firstOnMission is: the first mission task list that is on in a child. CODE: it is 's loop with the
// runtime type, which is STUStatescriptStateAIObjectiveWrapper's (its IsA, slot 2 =, walks
// from; 's is STUStatescriptStateAIObjective's, slot 2 of =); the card keeps its
// result at +0x1F8 and activates it with.
func firstOnMission(child *runtime.Instance) *missionTaskList {
	if child == nil {
		return nil
	}
	for _, st := range child.States() {
		if ml, ok := stateOf[*missionTaskList](st); ok && st.Active {
			return ml
		}
	}
	return nil
}

// turretStage is STUStatescriptStateAIDeclarePursuingObjective, STUStatescriptStateAIDeclarePursuingObjective (its field m_botControllerEntity is
// m_botControllerEntity): a state of the shared bot behaviour graphs (0x340, 0xB50, 0xB5D, 0xBA7, 0xC0E: a priority state's
// child, next to the bot's movement and aim states) by which a bot's controller declares the objective it pursues; the
// earlier reading here, "Turret stage" changing a turret m_botControllerEntity, does not match the class's or the field's name. The client has no implementation record for it (static analysis index: no-impl), so the stock client runs it as the
// base state; what the declaration does is the server's AI director's, not in any file we hold. The server keeps the base
// state's part (on, plugs, subgraph, end) and evaluates the controller entity at the begin. HYPOTHESIS gap-turret-stage: the
// declaration itself (the original server's code) is unknown.
type turretStage struct {
	runtime.Base
	turret expr.Value // m_botControllerEntity at the begin (stock field table offset 0xE8)
}

func (t *turretStage) OnBegin() { t.turret = t.EvalField("m_botControllerEntity", false) }

// Task completed: the mission graphs' message for a task graph that reached its end, and the parameter that names that graph.
// The ids are the data's: the four mission graphs that hold a step sequencer (0x1424, 0x1428, 0x1458, 0x14D9) and 0x19C7 take
// 025:846 into the sequencer's step plug m_nextTask (0x19C7's parameter variable is named TaskScriptCompleted, 0x1424's
// TaskScript; parameter 026:484), and no node of any graph sends 025:846 (msgsend.sh: no sender), so the engine does.
const (
	taskCompletedParam = 0x484
)

// taskEnd is STUStatescriptActionSendAITaskComplete "End" (scriptedit: "The steps end here"), the last node of the mission task graphs: 1426 / 1427 /
// 1457 / 1467 / 14DA are the graphs the mission task lists (STUStatescriptStateAITask) of 0x1424 / 0x1428 / 0x1458 / 0x14D9 play
// (launchers.sh), and each of its 13 nodes ends a branch that finishes the task (TaskPercentComplete set to 100, a task
// with no OverrideGameMessage, a message to the payload) or the entry of 025:70D, which every task graph takes to its End. It has no field of its own and nothing links out of
// it (MEASURED: all 13 nodes). The client never instantiates the class (no impl record): server code.
// HYPOTHESIS (s16-task-end): it is the mission twin of the Workshop's "action finished" (STUStatescriptActionCGLogicActionDone, the same scriptedit
// title): the task is over (Instance.Finished) and the entity's graphs are told so once, with 025:846 naming the task graph
// in 026:484, the only data path into the sequencer's step plug; the message's sender is not in any graph, so the engine's
// task system sends it. Refuted by a mission whose sequencer steps on without the task graph reaching its End.
func taskEnd(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if !inst.Finished {
		inst.Finished = true
		task := expr.Asset{GUID: uint64(graph.GraphType)<<48 | uint64(inst.Graph.Index)}
		params := &runtime.Params{ByID: map[int]expr.Value{taskCompletedParam: task}}
		inst.Comp.SendMessage(guidname.MessageTaskCompleted, params, inst.Comp.Entity)
	}
	// Retribution's reading of the same node (objective.go, INFERRED from graphs 0x1424/0x1426): the step that runs the part
	// ends too (completeObjective). Neither reading has client code (the class has no impl record); both are kept.
	return completeObjective(inst, node, caller)
}

func registerMission(r *runtime.Registry) {
	r.Handler(taskEnd, "STUStatescriptActionSendAITaskComplete")
	r.State(func(s *runtime.State) runtime.Hooks {
		return &missionTaskList{subScriptOverrides: subScriptOverrides{subScript: subScript{Base: runtime.Base{State: s}}}}
	}, "STUStatescriptStateAIObjectiveWrapper")
	r.State(func(s *runtime.State) runtime.Hooks { return &turretStage{Base: runtime.Base{State: s}} }, "STUStatescriptStateAIDeclarePursuingObjective")
}
