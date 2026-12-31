// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// Signals: game messages that a sending state (StateSendGameMessage) keeps up on its targets for as long as it is on
// (nodes.Signals). Whoever sends one, it goes the same way:
//
//   - A state of the mode's graph, or of a map object inside the run (package modescript), is held on the run's own
//     components. For the world (nodes.WorldTarget) and for an entity outside the run, the runner calls
//     modescript.Config.Signal, which is modeSignal.
//   - A state of a map object the match hosts (package mapobjs) comes by objectSignal: to the run for the run's entities
//     and the world, else it is held on hosted objects and players' scripts.
//   - A state of a body, a pet, a controller or a made entity comes by the match's hold.
//
// A component keeps one source for each sending state (runtime.Delivery.From). runtime.Component.HoldMessage puts it up
// (HoldShared for the states of the component's own entity and of a body's world), RefreshHeld gives it new parameters, and
// DropFrom takes it away.

// modeSignal takes a signal of the mode's run for something outside the run: one for the world goes to every hosted object
// and to the players' scripts, another to its entity. Practice Range scripts use the graph's world playing signal with the
// hand-built mode owner frame.
func (m *Match) modeSignal(target uint32, change nodes.SignalChange, d runtime.Delivery) {
	if target == nodes.WorldTarget {
		if m.objects != nil {
			m.objects.SignalAll(change, d)
		}
		if m.modeFromGraph() || d.Message == guidname.MessagePlaying && m.modeRuns() {
			m.signalScripts(change, d)
		}
		return
	}
	if m.objects != nil && m.objects.Signal(target, change, d) {
		return
	}
	if m.modeFromGraph() {
		m.signalScript(target, change, d)
	}
}

// objectSignal takes a signal of a map object the match hosts. What is for the mode's run, the world included, the run
// holds, and it gives the world's part back by modeSignal.
func (m *Match) objectSignal(target uint32, change nodes.SignalChange, d runtime.Delivery) {
	if r := m.modePlay.mode; r != nil && (target == nodes.WorldTarget || r.Has(target)) {
		m.inMode("a message held up for it", func() { r.Signal(target, change, d) })
		return
	}
	if target == nodes.WorldTarget { // and no runner
		if m.objects != nil {
			m.objects.SignalAll(change, d)
		}
		return
	}
	if m.objects != nil && m.objects.Signal(target, change, d) {
		return
	}
	m.signalScript(target, change, d) // a spawn room's, for the bodies in it
}

// signalScript holds a signal on the scripts of a player. A player's entity has two: the controller comes first.
func (m *Match) signalScript(target uint32, change nodes.SignalChange, d runtime.Delivery) {
	if c := m.controllerOf(target); c != nil {
		m.bodyTold(c, func() { nodes.TakeSignal(c.Comp, change, d) })
	}
	if script := m.scriptOf(target); script != nil {
		m.bodyTold(script, func() { nodes.TakeSignal(script.Comp, change, d) })
	}
}

// signalScripts holds a signal for the world on every live script of the match, the bodies' and the controllers'
// (holdModeSignals).
func (m *Match) signalScripts(change nodes.SignalChange, d runtime.Delivery) {
	m.modePlay.scripts = slices.DeleteFunc(m.modePlay.scripts, (*driver.BodyScript).Retired)
	for _, s := range slices.Clone(m.modePlay.scripts) { // what a told script starts changes the list (holdModeSignals)
		if !s.Retired() {
			m.bodyTold(s, func() { nodes.TakeSignal(s.Comp, change, d) })
		}
	}
}

// hold puts up, or takes down, the message of a sending state of a body, a pet, a controller or a made entity on another
// entity (runtime.Holder of their worlds, by nodes.holderSignals): on the mode's run while its graph runs (modeRuns), on
// a hosted object, or on the scripts of a player's entity, one source for each sending state (HoldShared). False
// for an entity with nothing to hold it: such a one is sent the message once.
func (m *Match) hold(target uint32, d runtime.Delivery, on bool) bool {
	change := nodes.SignalDown
	if on {
		change = nodes.SignalUp
	}
	return m.holdChange(target, change, d)
}

// refreshHold gives a source hold put up on another entity its sending state's new parameters (runtime.Refresher), through the
// same holders.
func (m *Match) refreshHold(target uint32, d runtime.Delivery) {
	m.holdChange(target, nodes.SignalRefresh, d)
}

// holdChange is a held signal's change on another entity of the match (hold, refreshHold).
func (m *Match) holdChange(target uint32, change nodes.SignalChange, d runtime.Delivery) bool {
	if target == nodes.WorldTarget {
		// a signal for the world: the mode's run holds it on its components and hands it back for the objects and the players'
		// scripts (modeSignal), as one of the mode's own; with no run from the graph there is no listener of the world to hold it
		r := m.modePlay.mode
		if r == nil || !m.modeRuns() {
			return false
		}
		m.inMode("a message held up for everyone", func() { r.Signal(nodes.WorldTarget, change, d) })
		return true
	}
	if r := m.modePlay.mode; target == GameModeEntity && r != nil && m.modeRuns() {
		m.inMode("a message held up for it", func() { r.Signal(target, change, d) })
		return true
	}
	if m.objects != nil && m.objects.Signal(target, change, d) {
		return true
	}
	held := false
	for _, s := range []*driver.BodyScript{m.controllerOf(target), m.scriptOf(target)} {
		if s == nil {
			continue
		}
		m.bodyTold(s, func() {
			switch change {
			case nodes.SignalUp:
				s.Comp.HoldShared(d)
			case nodes.SignalRefresh:
				s.Comp.RefreshHeld(d)
			case nodes.SignalDown:
				s.Comp.DropFrom(d.Message, d.From)
			}
		})
		held = true
	}
	return held
}
