// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A Defer in mode 1 (m_scope) waits in the component's deferred list, not its instance's: the stock begin queues
// mode 1 through on instance+0x10 (the component, list +0x330), which runs after every instance of the
// component has updated. Mode 0 keeps the instance list. Both run their out plug in the frame.
func TestADeferInMode1WaitsInTheComponentList(t *testing.T) {
	t.Parallel()
	for _, mode := range []int{0, 1} {
		c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0},
			node(0, 0, stuname.STUStatescriptStateDefer, `, "m_scope": `+itoa(mode)+`, "m_onDeferredPlug": `+outPlugTo(1)),
			setVarThen(1, 5, 1, -1))
		inst.State(0).Begin(0)
		onComponent, onInstance := len(c.Deferred), len(inst.Deferred)
		if mode == 1 && (onComponent != 1 || onInstance != 0) || mode == 0 && (onComponent != 0 || onInstance != 1) {
			t.Errorf("mode %d: component list %d, instance list %d entries", mode, onComponent, onInstance)
		}
		c.RunFrame(1, nil)
		if !varIs(inst, 5, 1) || len(c.Deferred) != 0 {
			t.Errorf("mode %d: out plug ran %v, component list left %d", mode, varIs(inst, 5, 1), len(c.Deferred))
		}
	}
}

// The player card (STUStatescriptStateUXMatchPlayer, a UX presenter child) holds its handle {kind 4, instance, state, 0} in m_out_ViewModelHandle while on: its
// begin is the presenter's, which links +0x140 through.
func TestThePlayerCardHoldsItsPresenterHandle(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0},
		node(0, 0, stuname.STUStatescriptStateUXMatchPlayer, `, "m_out_ViewModelHandle": `+dynamicVar(77)))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	want := expr.Handle{Kind: 4, Instance: inst.ID, State: 0}
	if got := varOf(inst, 77); !expr.Same(got, want) {
		t.Fatalf("the variable holds %v while the card is on, want %v", got, want)
	}
}

// An end of a projectile speed state writes 1, so ending the newer of two states
// leaves the projectile at full speed although the older one is still on: the component keeps one value, last write wins.
func TestAProjectileSpeedEndWritesFullSpeed(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0, 1},
		node(0, 0, stuname.STUStatescriptStateModifyProjectile, `, "m_movementScale": `+floatVar(0.5)),
		node(1, 1, stuname.STUStatescriptStateModifyProjectile, `, "m_movementScale": `+floatVar(0.25)))
	inst.State(0).Begin(0)
	inst.State(1).Begin(0)
	c.RunFrame(1, nil)
	if got := nodes.ProjectileSpeed(c); got != 0.25 {
		t.Fatalf("speed %v with both on, want the last begin's 0.25", got)
	}
	inst.State(1).End(false)
	if got := nodes.ProjectileSpeed(c); got != 1 {
		t.Fatalf("speed %v after the newer state ended, want the end's write of 1", got)
	}
}

// A delayed switch (STUStatescriptStateBooleanSwitchAdvanced) whose start condition m_initialValueIsNeither holds begins off with its pending bit set and follows no
// plug: the stock follow takes the false side only while +0x239 is clear.
func TestADelayedSwitchStartingPendingFollowsNoPlug(t *testing.T) {
	t.Parallel()
	for _, pending := range []int{0, 1} {
		c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0},
			node(0, 0, stuname.STUStatescriptStateBooleanSwitchAdvanced, `, "m_initialValueIsNeither": `+boolVar(pending)+`, "m_onFalsePlug": `+outPlugTo(1)),
			setVarThen(1, 5, 1, -1))
		inst.State(0).Begin(0)
		c.RunFrame(1, nil)
		if ran := varIs(inst, 5, 1); ran == (pending == 1) {
			t.Errorf("start condition %d: false plug ran %v", pending, ran)
		}
	}
}

// A Defer in mode 3 waits in the world's tick list (stock begin: list +0x210 of a world
// component), which the statescript system's tick runs after the entities' updates, posting each entry
// at the component's time and updating the entity at no elapsed time (
// with 0). The rig is Reinhardt's Charge pin (0x7D): a wait (n200) finishes mid-frame, the mode-3 Defer n201 begins, and its
// out plug begins n30 and aborts n201 itself: at the frame's end (16F+15), not at the finish. One queued between frames runs at
// the next tick's start, at the time the last frame ended.
func TestADeferInMode3RunsAfterTheFrame(t *testing.T) {
	t.Parallel()
	for _, between := range []bool{false, true} {
		c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0, 1, 2},
			node(0, 0, "STUStatescriptStateWait", `, "m_timeout": `+floatVar(0.005)+`, "m_onFinishedPlug": `+plug(1)),
			node(1, 1, "STUStatescriptStateDefer", `, "m_scope": 3, "m_onDeferredPlug": {"$": "STUStatescriptOutputPlug", "links": [[2, "m_beginPlug"], [1, "m_abortPlug"]]}`),
			node(2, 2, "STUStatescriptStateWait", `, "m_timeout": `+floatVar(5)))
		want := 31
		if between {
			inst.State(1).Begin(0) // the Defer itself, at 15, after frame 0
			want = 15
		} else {
			inst.State(0).Begin(0) // at 15: the wait finishes at 20, in frame 1
		}
		if len(inst.Deferred) != 0 {
			t.Fatalf("between frames %v: the mode-3 Defer waits in its instance's list", between)
		}
		c.RunFrame(1, nil)
		if s := inst.State(2); !s.Active || s.Start != want || inst.State(1).Active {
			t.Errorf("between frames %v: out plug's state on %v from %d (Defer on %v), want on from %d",
				between, s.Active, s.Start, inst.State(1).Active, want)
		}
	}
}
