// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Messages between the mode's graph and the other scripts of the match. They pass while that graph runs on the server
// (modeRuns); without a runner no message gets to the mode entity.
//
// From the mode: what one of its states sends to the world (STUStatescriptGameMessageTargetBroadcast) is a signal that is
// up as long as the state is on. The run's directory puts it on the components of the mode and of the map's objects
// (modescript.World.RaiseSignal), and the match on the script of every player's body (modeSignal in signal.go;
// holdModeSignals for a script made later). So a state of a body's graph that waits for it begins and ends with it. A
// message to one entity goes by deliver to the body script of that player. A state that names entities, one body or a set
// of targets, holds the message on every script it names for as long as the entity is a target (hold,
// nodes.sendMessageState).
//
// To the mode: a message for the mode's settings (STUConfigVarGetMasterEntity, which BodyWorld.Settings answers with the
// mode entity) goes by deliver to modescript.Runner.Receive.
//
// The hero select controller on the player's entity (controllergraph.go) is one more script of this kind: the mode's
// signals such as 0x692 are held on it, deliver brings its messages, what it sends to the settings goes the same way, and
// its client's frames are made from it.

// modeSettings is the entity the body worlds name when a graph asks for the game mode's settings: the mode entity, which every
// client holds (its frames come from the mode's graph or are hand-written, QueueModeFrame; the Practice Range's 0x13C0 too). The
// client's evaluator answers the first world entity with the mode component, whoever asks, so a
// Practice Range body or training bot reads it as well; a message sent to it reaches the runner only while the mode runs from
// its graph (toMode).
func (m *Match) modeSettings() uint32 { return GameModeEntity }

// hiddenFrom answers STUConfigVarIsEntityInvisible (driver.BodyWorld.HiddenFrom): a player's body by its filter word and its Set Invisible
// states (hiddenBody, invisible.go); a training bot (which runs no Set Invisible state and has neither word bit) is hidden from
// no one; so is any other entity (a bot's controller, a made or map entity, a missing one): the client writes false for a
// missing entity and finds no Set Invisible state on an entity that runs none (nl2).
func (m *Match) hiddenFrom(a, b uint32) (bool, bool) {
	for _, p := range m.players {
		if !p.gone && p.hasBody && p.body == a {
			return m.hiddenBody(p, b), true
		}
	}
	for _, b := range m.bots {
		if b.Entity == a {
			return false, true
		}
	}
	return false, true
}

// listeners are the entities that run a script in the match, ascending (driver.BodyWorld.Listeners, the "everyone" class):
// the mode entity while its graph runs, each body with a script and each bot whose script takes messages (statusHost).
func (m *Match) listeners() []uint32 {
	var out []uint32
	if m.modeRuns() {
		out = append(out, GameModeEntity)
	}
	for _, p := range m.players {
		if !p.gone && p.hasBody && p.bodyScript != nil {
			out = append(out, p.body)
		}
	}
	for _, b := range m.bots {
		if g := m.statusHost(b); g != nil && g.script != nil {
			out = append(out, b.Entity)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// holdModeSignals gives a script that starts the signals the mode holds up now, and lists it for the ones to come.
func (m *Match) holdModeSignals(script *driver.BodyScript) {
	if !m.modeRuns() {
		return
	}
	m.modePlay.scripts = append(slices.DeleteFunc(m.modePlay.scripts, (*driver.BodyScript).Retired), script)
	for _, d := range m.modePlay.mode.Held() {
		script.Comp.HoldMessage(d)
	}
}

// toMode gives a message to the mode entity; false for another target, or when the match runs no graph of the mode.
func (m *Match) toMode(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
	if target != GameModeEntity || !m.modeRuns() {
		return false
	}
	r := m.modePlay.mode
	m.inMode("a message to it", func() { r.Receive(message, params, sender) })
	return true
}

// writeEntityVar writes a variable of the mode entity for a graph of another entity (nodes.EntityVarWriter, STUStatescriptActionCGLogicSetVar: the
// controller 0x0C90 pos 248 counts the settings' 0x5760 down), when the match runs the mode's graph; the mode entity's frames
// carry it as any change of its variables. False for any other entity.
func (m *Match) writeEntityVar(entity uint32, id int, value expr.Value) bool {
	if w := m.workshop; w != nil && (entity == GameModeEntity || id >= expr.EntityVarKey(0)) {
		// a Workshop action graph on a controller (stepWorkshop): Set Global Variable writes the settings entity, Set Player
		// Variable another player's entity; the rule set's store keeps both, and the mode's graph has the global as well
		wrote := w.globals.WriteEntityVar(entity, id, value)
		if entity == GameModeEntity && m.modeRuns() {
			r := m.modePlay.mode
			m.inMode("a write of its variable", func() { r.Comp.Set(id, value) })
		}
		return wrote
	}
	if entity != GameModeEntity || !m.modeRuns() {
		return false
	}
	r := m.modePlay.mode
	return m.inMode("a write of its variable", func() { r.Comp.Set(id, value) })
}

// toModeRun gives a message to an entity of the mode's run other than the mode entity (toMode): a placed entity the match does not
// host runs its graphs there (startMode), and a body's or a controller's message to it (the callout 0xC08 a body sends the point
// it names, 0x5AD n165 to 0xE8E n163) is the run's to deliver, as a hosted object's is (objectHost.Send). The run's own graphs
// never come here for such an entity (modescript.World.SendMessage gives it its message itself), so nothing goes round. False for
// an entity the run does not have.
func (m *Match) toModeRun(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
	r := m.modePlay.mode
	if target == GameModeEntity || r == nil || !r.Has(target) {
		return false
	}
	taken := false
	m.inMode("a message to it", func() { taken = r.Deliver(target, message, params, sender) })
	return taken
}
