// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerButtons(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &logicalButton{Base: runtime.Base{State: s}} },
		"STUStatescriptStateLogicalButton")
	r.State(func(s *runtime.State) runtime.Hooks { return &disableButton{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateDisableLogicalButton)
	r.State(func(s *runtime.State) runtime.Hooks { return &buttonPressed{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateLogicalButtonClientOnly)
}

// buttonPressed is "When a button is pressed", a listener-driven button state, not the
// LogicalButton: begin keeps m_logicalButton (-1 when null) as its button, registers a listener, follows the up
// sub-graph m_upSubgraphPlug and exits the down sub-graph m_downSubgraphPlug without asking whether the button is held. An edge of its
// button down: m_onGoingDownPlug, then m_downSubgraphPlug, exit m_upSubgraphPlug; up: m_onComingUpPlug, then m_upSubgraphPlug, exit
// m_downSubgraphPlug. Slot 25 only re-reads the button; end exits both sub-graphs and unregisters.
type buttonPressed struct {
	runtime.Base
	button int
}

func (b *buttonPressed) readButton() {
	b.button = -1
	if f := b.Field("m_logicalButton"); f != nil {
		b.button = expr.Int(b.Evaluate(f, false))
	}
}

func (b *buttonPressed) Payload() runtime.Payload { return runtime.Payload{"button": b.button} }

func (b *buttonPressed) OnEnter() {
	b.readButton()
	if !slices.Contains(b.Inst.ButtonListeners, b.State) {
		b.Inst.ButtonListeners = append(b.Inst.ButtonListeners, b.State)
	}
	b.Inst.Follow(b.Node, stuname.M_upSubgraphPlug, b.State)
	b.Inst.ExitSubgraph(b.Node, stuname.M_downSubgraphPlug)
}

func (b *buttonPressed) Button(button int, pressed bool) {
	if !b.Active || button != b.button {
		return
	}
	// The class has only m_logicalButton, two plugs (+0xf0 m_onGoingDownPlug, hash 133B14AC; +0xf8 m_onComingUpPlug, hash
	// A36EEE40) and the two sub-graphs; the type table names both plugs, so the data never carries their hashes.
	on, off, plug := stuname.M_downSubgraphPlug, stuname.M_upSubgraphPlug, "m_onGoingDownPlug"
	if !pressed {
		on, off, plug = stuname.M_upSubgraphPlug, stuname.M_downSubgraphPlug, "m_onComingUpPlug"
	}
	b.Inst.Follow(b.Node, plug, b.State)
	if b.Active {
		b.Inst.Follow(b.Node, on, b.State)
	}
	b.Inst.ExitSubgraph(b.Node, off)
}

func (b *buttonPressed) DependencyChanged() { b.readButton() }

func (b *buttonPressed) OnEnd(finished bool) {
	b.Inst.ExitSubgraph(b.Node, stuname.M_downSubgraphPlug)
	b.Inst.ExitSubgraph(b.Node, stuname.M_upSubgraphPlug)
	if at := slices.Index(b.Inst.ButtonListeners, b.State); at >= 0 {
		b.Inst.ButtonListeners = slices.Delete(b.Inst.ButtonListeners, at, at+1)
	}
}

// logicalButton is "While a button is held". Its begin (slot 12,
// ) takes an early press first: a press inside m_earlyPressDuration (+0xf0) seconds before it whose stamp is this activation
// (the edge handler stamps an inactive state's press with its next counter) and the button not blocked fire
// m_onGoingDownPlug (+0x118). Then down (m_downSubgraphPlug, +0x128) when the button is held and not blocked, else down too for an
// early press with a timer 1 ms on, else
// up (m_upSubgraphPlug, +0x130). Edges: a press is dropped while the owner is dead unless
// m_allowWhenOwnerDead; a blocked button drops both; a press is stamped (time +0x238, counter +0x24c, +1 when inactive);
// then an active state goes down or up. Slot 25 re-reads held&&!blocked against +0x240.
type logicalButton struct {
	runtime.Base
	down bool
	// pressAt and pressCounter are the last press's stamp (+0x238, +0x24c); pressed is whether there was one.
	pressAt, pressCounter int
	pressed               bool
	items                 []runtime.PayloadItem // PayloadItems' list
}

// early is whether the last press is an early press for this activation.
func (b *logicalButton) early() bool {
	if !b.pressed || b.pressCounter != b.Counter {
		return false
	}
	seconds := 0.0
	if f := b.Field(stuname.M_earlyPressDuration); f != nil {
		seconds = expr.Float(b.Evaluate(f, false))
	}
	return earlyPressInside(b.Now()-b.pressAt, seconds)
}

// earlyPressInside is the begin's compare: the ms since the press as a single float times 0.001
// against the duration in seconds. It is not a compare in whole ms: 20 ms
// times 0.001 is above 0.02 as single floats, so a 0.02 s window ends at 19 ms, while 150 ms is inside 0.15 s.
func earlyPressInside(elapsedMS int, seconds float64) bool {
	return float32(elapsedMS)*float32(0.001) <= float32(seconds)
}

func (b *logicalButton) buttonID() int {
	return expr.Int(b.EvalField("m_logicalButton", false))
}

func (b *logicalButton) blocked() bool {
	if len(b.Inst.Comp.Disabled[b.buttonID()]) == 0 {
		return false
	}
	ignore := b.Field(stuname.M_ignoresDisableLogicalButtonState)
	return ignore == nil || !expr.Truthy(b.Evaluate(ignore, false))
}

func (b *logicalButton) held() bool { return slices.Contains(b.Inst.Comp.Held, b.buttonID()) }

// allowedDead is m_allowWhenOwnerDead: the edge handler evaluates it
// before it asks the component whether its owner is dead (vt+488).
func (b *logicalButton) allowedDead() bool {
	allow := b.Field(stuname.M_allowWhenOwnerDead)
	return allow != nil && expr.Truthy(b.Evaluate(allow, false))
}

func (b *logicalButton) OnEnter() {
	blocked := b.blocked()
	early := !blocked && b.early()
	if early {
		b.Inst.Follow(b.Node, "m_onGoingDownPlug", b.State)
	}
	if !blocked && b.held() {
		b.down = true
		b.Inst.Follow(b.Node, stuname.M_downSubgraphPlug, b.State)
		return
	}
	if early {
		b.down = true
		b.Inst.Follow(b.Node, stuname.M_downSubgraphPlug, b.State)
		b.TimerAt(1, 1, true)
		return
	}
	b.down = false
	b.Inst.Follow(b.Node, stuname.M_upSubgraphPlug, b.State)
}

func (b *logicalButton) Button(button int, pressed bool) {
	if button != b.buttonID() {
		return
	}
	if pressed && b.Inst.Comp.OwnerDead && !b.allowedDead() {
		return // the edge handler drops a press while the owner is dead
	}
	if b.blocked() {
		return
	}
	if pressed {
		b.pressAt, b.pressCounter, b.pressed = b.Now(), b.Counter, true
		if !b.Active {
			b.pressCounter = (b.Counter + 1) & 0xFFFF
		}
	}
	if b.Active {
		if pressed {
			b.goDown()
		} else {
			b.goUp()
		}
	}
}

func (b *logicalButton) goDown() {
	b.down = true
	b.Inst.ExitSubgraph(b.Node, stuname.M_upSubgraphPlug)
	b.Inst.Follow(b.Node, "m_onGoingDownPlug", b.State)
	if b.Active {
		b.Inst.Follow(b.Node, stuname.M_downSubgraphPlug, b.State)
	}
}

func (b *logicalButton) goUp() {
	b.down = false
	b.Inst.ExitSubgraph(b.Node, stuname.M_downSubgraphPlug)
	b.Inst.Follow(b.Node, "m_onComingUpPlug", b.State)
	if b.Active {
		b.Inst.Follow(b.Node, stuname.M_upSubgraphPlug, b.State)
	}
}

// Timer is slot 18: the early press's 1 ms timer (param 1) goes up when the button is no longer held.
func (b *logicalButton) Timer(param int) {
	if param == 1 && b.Active && !b.held() {
		b.goUp()
	}
}

func (b *logicalButton) DependencyChanged() {
	down := b.held() && !b.blocked()
	if down != b.down {
		if down {
			b.goDown()
		} else {
			b.goUp()
		}
	}
}

func (b *logicalButton) OnEnd(finished bool) {
	b.Inst.ExitSubgraph(b.Node, stuname.M_downSubgraphPlug)
	b.Inst.ExitSubgraph(b.Node, stuname.M_upSubgraphPlug)
	b.down = false
}

func (b *logicalButton) Payload() runtime.Payload { return runtime.Payload{"counter": b.Counter} }

// PayloadItems is Payload as its list, made with no map, and the one list while the counter stays: a capture every tick only holds
// and compares it.
func (b *logicalButton) PayloadItems() []runtime.PayloadItem {
	if b.items == nil || b.items[0].Value != b.Counter {
		b.items = []runtime.PayloadItem{{Name: "counter", Value: b.Counter}}
	}
	return b.items
}

// disableButton blocks the entity's LogicalButtons for its button while it is active.
type disableButton struct {
	runtime.Base
	button int
}

func (d *disableButton) OnBegin() {
	d.button = expr.Int(d.EvalField("m_logicalButton", false))
	comp := d.Inst.Comp
	comp.Disabled[d.button] = append(comp.Disabled[d.button], d.State)
	d.resync()
}

func (d *disableButton) OnEnd(finished bool) {
	comp := d.Inst.Comp
	states := slices.Clone(comp.Disabled[d.button])
	if at := slices.Index(states, d.State); at >= 0 {
		states = slices.Delete(states, at, at+1)
	}
	comp.Disabled[d.button] = states
	d.resync()
}

func (d *disableButton) resync() {
	for _, inst := range d.Inst.Comp.Instances() {
		for _, state := range inst.States() {
			if b, ok := stateOf[*logicalButton](state); ok && state.Active && b.buttonID() == d.button {
				b.DependencyChanged()
			}
		}
	}
}
