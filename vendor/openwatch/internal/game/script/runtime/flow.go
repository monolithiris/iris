// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

// Flow is a Workshop flow node's request to the rule executor (workshop.Executor reads it after the action's graph ran):
// Abort (STUStatescriptActionAbortCGLogicAction) stops the rule's remaining actions, Loop (STUStatescriptActionLoopCGLogicAction) runs them again from the first. When says
// on which state of the rule's conditions: always ("Abort", "Loop"; their "... If" forms reach the node only through the
// graph's own If over 0x4933[0]), only while they hold (m_onlyIfConditionIsTrue: "... If Condition Is True", graphs 0x1378/0x1DA2) or
// only while they do not (m_onlyIfConditionIsFalse: "... If Condition Is False", 0x1DA0/0x1DA3). Names from the catalogue 0x155 entries
// 6/7/88..93 (TestTheWorkshopFlowNodesStopOrRestartTheRule).
type Flow struct {
	Kind uint8 // FlowNone, FlowAbort, FlowLoop
	When uint8 // FlowAlways, FlowIfTrue, FlowIfFalse
}

const (
	FlowNone uint8 = iota
	FlowAbort
	FlowLoop
)

const (
	FlowAlways uint8 = iota
	FlowIfTrue
	FlowIfFalse
)
