// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"encoding/json"

	"openwatch/internal/game/script/data"
)

// A MovementMod state's component entry gives the mover a
// whole STUCharacterMoverComponent in place of the body's while the state is on: the ball form of graph 0x1203 (its state at
// node 1) runs on its own speeds, accelerations and frictions (run 10, ground acceleration 4, ground deceleration 1 and 0 over 18
// m/s), not the walking body's, after commit e94a48c6 (internal/game/mover/component.go, velmods.go
// baseAt). The component's block is loaded as the body's is (the loader, called for a movement mod's component at
// : rules.loaded), and the scalar mods then act on it as on the body's own values (beginTick).

// ComponentValues are the values of a STUCharacterMoverComponent as the graph data keeps it (a MovementMod's component entry)
// in place of the mover's body's: a field the role table names (mover_component) that the component holds as a number or a
// boolean takes its value, float32 as the client's block holds it (an integer field cut toward zero by its setter); the
// others keep the body's.
func (m *Mover) ComponentValues(component data.Object) MoverData {
	return m.r.componentValues(component, m.data)
}

func (r *rules) componentValues(component data.Object, base MoverData) MoverData {
	out := base
	for name, set := range r.mover {
		switch v := component[name].(type) {
		case json.Number, float64, int, bool:
			set(&out, f32(data.Float(v)))
		}
	}
	return r.loaded(out)
}

// baseAt is the mover component of a frame: the last of the components that act, in the order of the mods (priority, then
// start), else the body's own values.
func (m *Mover) baseAt(frame int) MoverData {
	var acting []*Mod
	for _, mod := range m.components {
		if mod.acts(frame) && mod.Values != nil {
			acting = append(acting, mod)
		}
	}
	if len(acting) == 0 {
		return m.data
	}
	sortedMods(acting)
	return *acting[len(acting)-1].Values
}
