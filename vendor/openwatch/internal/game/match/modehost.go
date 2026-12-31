// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"

	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/expr"
)

// modeHosted shows the run of the mode the map objects that the match hosts: those it sends to the clients, moves and
// collides with run in package mapobjs, outside the directory of the run.
type modeHosted struct{ m *Match }

var _ modescript.Hosted = modeHosted{}

// Hosts reports whether the match runs the entity as a map object.
func (h modeHosted) Hosts(entity uint32) bool {
	if h.m.objects == nil {
		return false
	}
	r := h.m.objects.Runner(entity)
	return r != nil && !r.Gone
}

// Var is a variable of a hosted object, else of a player's controller for the player's entity or of the script the match runs
// for a body: Deathmatch's scoreboard 0xF75 watches each listed player's score 0x9C3 on its controller (n45) and tells the mode
// of a change (0x81D, n44), which reranks the players (0xF73 n80 0x105D). After commit f6a9bd90
// (match/mode.go modeHost.EntityVar over route.comp).
func (h modeHosted) Var(entity uint32, id int) expr.Value {
	if h.m.objects != nil {
		if v := h.m.objects.EntityVar(entity, id); v != nil {
			return v
		}
	}
	for _, p := range h.m.players {
		if !p.gone && p.entity == entity && p.controller != nil && !p.controller.Retired() {
			if v := p.controller.Comp.EntityVar(id, false); v != nil {
				return v.Value()
			}
			return nil
		}
	}
	if s := h.m.scriptOf(entity); s != nil && !s.Retired() {
		if v := s.Comp.EntityVar(id, false); v != nil {
			return v.Value()
		}
	}
	return nil
}

// otherVar is a variable of any other entity of the match as the graphs of one entity read it: the game mode entity's (its
// settings, its graphs' variables), a hosted object's (entity variable, else a public variable of one of its graphs), a player's
// entity (the controller's, else its body's), a training bot's or a made entity's. Every world that answers another entity's
// variable falls back on it for what its own kind of entity does not know (ov1: the mode's, the objects' and the made entities'
// worlds each answered some kinds of entity and were blind to the others).
func (m *Match) otherVar(entity uint32, id int) expr.Value {
	if mode := m.modePlay.mode; mode != nil && mode.Has(entity) {
		return mode.EntityVar(entity, id)
	}
	return modeHosted{m}.Var(entity, id)
}

// Entities are the hosted objects that stand and the players' entities: a mode broadcast reaches the players' controllers and
// bodies too (deliver gives a player's entity's message to both), a dead body's included (Elimination's round start tells the
// dead to ask for their respawn this way, 0x6B6). After commit ecebf592 (match/mode.go
// modeHost.Broadcast). The training bots too (from main, modeHost.Broadcast): the tutorial's ability step broadcasts 0x574 when
// it ends (0xB58), which ends each of its bots (their 0x0A5B).
func (h modeHosted) Entities() []uint32 {
	var out []uint32
	if h.m.objects != nil {
		out = h.m.objects.All()
	}
	for _, p := range h.m.players {
		if !p.gone {
			out = append(out, p.entity)
		}
	}
	for _, b := range h.m.bots {
		out = append(out, b.Entity)
	}
	return out
}

// scriptLog is where the script of a map object reports what has no model: a node class nobody knows, a config var the
// server has no value for, a message no one claims. As for a hero's script that is the server's log, once each, after the
// name of the graphs (source, read when a line is written). So a piece of a mode's rules that is missing is named there,
// and does not show only as a door that never opens.
func (m *Match) scriptLog(source *string) func(format string, args ...any) {
	return func(format string, args ...any) { m.logf("%s: %s", *source, fmt.Sprintf(format, args...)) }
}

// withoutMode deals with the objects that obey the mode's graph alone, when that graph did not start or has panicked. The
// walls and doors, which are the pieces with a model that listen to messages (takesOrders), are taken away as a failed
// object is (objectHost.ObjectFailed): a setup door that never opens would keep a team locked in. The assembly ends by the
// match's countdown then (assemblyOver). Objects without a model (points, rooms) and those on a route (the cart, lifts) had
// only the phases from the mode, and they go on.
func (m *Match) withoutMode() {
	if m.objects == nil {
		return
	}
	dropped := 0
	for _, r := range m.objects.Runners {
		if !r.Gone && !r.Routed() && m.deps.Objects.Has(r.Definition, 'M') && m.takesOrders(r.Object) {
			r.Drop()
			m.removeObject(r)
			dropped++
		}
	}
	if dropped > 0 {
		m.logf("%d walls and doors are taken away with the mode's graph", dropped)
	}
}

// takesOrders reports whether a graph of the object takes messages: such an object waits for orders that no one but the
// mode sends. A graph the install does not have takes none.
func (m *Match) takesOrders(o mapobjs.Object) bool {
	for _, g := range o.Graphs {
		if gr := m.deps.Graphs.Graph(g.Index); gr != nil && gr.TakesMessages() {
			return true
		}
	}
	return false
}
