// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// A message entry that begins while its message is held takes the held source at its begin, before its idle subgraph: the stock
// begin runs the held-source lookup first and follows the idle subgraph (m_idleSubgraphPlug) only when it found no
// best source, so the idle subgraph never runs.
func TestAMessageEntryBeginningOnAHeldMessageSkipsItsIdleSubgraph(t *testing.T) {
	t.Parallel()
	const message = guidname.MessagePlayAsHero
	c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0},
		node(0, 0, "STUStatescriptStateGameMessageEntry", `, "m_gameMessage": `+messageCfg(message)+
			`, "m_idleSubgraphPlug": `+outPlugTo(1)+`, "m_receivingSubgraphPlug": `+outPlugTo(2)),
		setVarThen(1, 5, 1, -1), setVarThen(2, 6, 1, -1))
	c.HoldMessage(runtime.Delivery{Message: message, Sender: 7})
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if varIs(inst, 5, 1) {
		t.Errorf("the idle subgraph ran at a begin with the message held")
	}
	if !varIs(inst, 6, 1) {
		t.Errorf("the receive subgraph did not run at a begin with the message held")
	}
}

// With no held message the entry follows its idle subgraph at its begin.
func TestAMessageEntryBeginningWithNoMessageFollowsItsIdleSubgraph(t *testing.T) {
	t.Parallel()
	const message = guidname.MessagePlayAsHero
	c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0},
		node(0, 0, "STUStatescriptStateGameMessageEntry", `, "m_gameMessage": `+messageCfg(message)+
			`, "m_idleSubgraphPlug": `+outPlugTo(1)+`, "m_receivingSubgraphPlug": `+outPlugTo(2)),
		setVarThen(1, 5, 1, -1), setVarThen(2, 6, 1, -1))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if !varIs(inst, 5, 1) || varIs(inst, 6, 1) {
		t.Errorf("idle %v receive %v at a begin with no message; want idle only", varOf(inst, 5), varOf(inst, 6))
	}
}

// A holding vibration (m_looping set) that names no record is aborted at its begin: the stock begin checks the record,
// the speed and the length before the hold.
func TestAHoldingVibrationWithNoRecordIsAborted(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0},
		node(0, 0, "STUStatescriptStateGamePadVibration", `, "m_looping": `+boolVar(1)))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if inst.State(0).Active {
		t.Errorf("a holding vibration with no record stayed on; the stock begin aborts it")
	}
}

// A UX presenter holds a handle to itself, {kind 4, instance, state, 0}, in its m_out_ViewModelHandle while it is on: the stock begin
// links the variable at +0x140 through.
func TestAUXPresenterHoldsItsHandleWhileOn(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0},
		node(0, 0, "STUStatescriptStateUXPresenter", `, "m_out_ViewModelHandle": `+dynamicVar(77)))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	want := expr.Handle{Kind: 4, Instance: inst.ID, State: 0}
	if got := varOf(inst, 77); !expr.Same(got, want) {
		t.Fatalf("the variable holds %v while the presenter is on, want %v", got, want)
	}
}
