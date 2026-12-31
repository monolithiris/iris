// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"fmt"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/logx"
)

// Movers gives the mover values of the body definitions, from the player's install: the graph data (package graphmap) has each
// definition's STUCharacterMoverComponent and the eye heights of its STUFirstPersonComponent.
type Movers struct {
	store *graph.Store
	rules *rules

	mu     sync.RWMutex // read on every body's path by every match at once: a hit must not hold the others up
	done   map[uint64]MoverData
	warned map[uint64]bool // the definitions Find has warned of
	common *MoverData      // Default, once made
}

// NewMovers reads the mover values from the graph data, by the names and rules of cfg. A nil store knows no definition.
func NewMovers(store *graph.Store, cfg Config) *Movers {
	return &Movers{store: store, rules: newRules(cfg), done: map[uint64]MoverData{}}
}

// Data is the mover values of a definition (the 003 GUID of a hero's, a pet's or a bot's body). One the data does not know, or one
// with no STUCharacterMoverComponent, is an error that says so: it does not get another body's values.
func (m *Movers) Data(definition uint64) (MoverData, error) {
	d, why := m.lookup(definition)
	if why != "" {
		return MoverData{}, fmt.Errorf("mover: definition %#016x%s", definition, why)
	}
	return d, nil
}

// Of is Data for a caller that only asks whether the definition has a mover: a search asks it of every made entity, hundreds of
// times a tick, and most have none, so it makes no error.
func (m *Movers) Of(definition uint64) (MoverData, bool) {
	d, why := m.lookup(definition)
	return d, why == ""
}

// lookup is the mover values of a definition, or what follows its number in the error that says why it has none.
func (m *Movers) lookup(definition uint64) (MoverData, string) {
	m.mu.RLock()
	d, ok := m.done[definition]
	m.mu.RUnlock()
	if ok {
		return d, ""
	}
	if m.store == nil {
		return MoverData{}, ": no game data"
	}
	record, ok := m.store.Definition(definition)
	if !ok {
		return MoverData{}, " is not in the game data"
	}
	if record.Mover == nil {
		return MoverData{}, " has no STUCharacterMoverComponent"
	}
	d = m.rules.dataOf(record.Mover, record.Eye)
	_, d.AIHost = record.ComponentFields[AIHostComponent]
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.done == nil {
		m.done = map[uint64]MoverData{}
	}
	m.done[definition] = d
	return d, ""
}

// noteWarned notes that a definition has been warned of; false when another match has done so since.
func (m *Movers) noteWarned(definition uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	before := len(m.warned)
	if before == 0 {
		m.warned = make(map[uint64]bool)
	}
	m.warned[definition] = true
	return len(m.warned) > before
}

// Find is Data for a caller that can only leave out a body with no mover: it warns once for each definition and gives false.
func (m *Movers) Find(definition uint64, log logx.Logger) (MoverData, bool) {
	d, err := m.Data(definition)
	if err == nil {
		return d, true
	}
	m.mu.RLock()
	warned := m.warned[definition]
	m.mu.RUnlock()
	if warned {
		return MoverData{}, false
	}
	if m.noteWarned(definition) && log != nil {
		log.Warnf("%v; the body is left out of what needs its movement", err)
	}
	return MoverData{}, false
}

// Default is the body the server gives what needs a body's size where a script has none (a pickup's touch, the walker of the
// map tool), field by field from the data where the data settles the field:
// - a field that every body of the graph data with a mover sets to one value has that value (MEASURED: 20 of the 34 mover
// fields in the 1.74 data, among them the ground circle's 0.45 m and 8 rays, the crouch pogo, the jump speed 6 and the
// gravity scale 1.75);
// - else a field whose class has a schema initializer has it (the eye heights: STUFirstPersonComponent's 1.55 and 1.15;
// a body that moves and has no first-person component has the client's default eye instead, dataOf). The mover component's own initializers
// (ground_circle_radius 0.25, ground_circle_rays 4, accel_air_touching 0.5, character_collision 1) are all of fields of
// the first kind, where the bodies' one value is the evidence of a body and the initializer only that of an unset field;
// - the 14 fields left (the standing height, radius and pogo, the crouch height and radius, the step down, the three run
// speeds, the ground acceleration, the ground deceleration's base and per-speed terms, the air deceleration's base and base
// speed: the bodies differ and the schema has no initializer) keep DefaultData's hand values, the common body's record
// (17 of 39), since no data names a body for an entity that has none.
//
// A Movers without a store gives the schema's and DefaultData's values.
func (m *Movers) Default() MoverData {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.common != nil {
		return *m.common
	}
	d := DefaultData()
	for name, set := range m.rules.eye {
		if v, ok := m.rules.initial[name]; ok {
			set(&d, v)
		}
	}
	if m.store != nil {
		for name, set := range m.rules.mover {
			if v, ok := m.agreed(name); ok {
				set(&d, v)
			}
		}
	}
	m.common = &d
	return d
}

// agreed is the value every body with a mover in the graph data gives a mover field; false when they differ or none has one.
func (m *Movers) agreed(name string) (float64, bool) {
	var value float64
	seen := false
	for _, body := range m.store.Bodies() {
		if body.Mover == nil || body.NPC { // the playable bodies and the extra bodies settle the common value, not the NPCs
			continue
		}
		v := data.Float(body.Mover[name])
		if seen && v != value {
			return 0, false
		}
		value, seen = v, true
	}
	return value, seen
}

// dataOf is the MoverData of a definition's component fields (by field name, as the graph data keeps them) and its eye
// fields, each field named by its role in the role table (moverSetters, eyeSetters). A field the object lacks is 0. A body
// without a STUFirstPersonComponent (no eye object: graphmap's bodyRecord) has NoFirstPerson and the caller's default eye of
// the client's eye height, standing and crouched (mover.eye_default; EyeHeight).
func (r *rules) dataOf(mover, eye data.Object) MoverData {
	var d MoverData
	for name, set := range r.mover {
		set(&d, data.Float(mover[name]))
	}
	if eye == nil {
		d.NoFirstPerson = true
		d.Eye, d.EyeCrouched = r.eyeDefault, r.eyeDefault
		return d
	}
	for name, set := range r.eye {
		set(&d, data.Float(eye[name]))
	}
	return d
}
