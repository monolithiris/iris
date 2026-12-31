// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"slices"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// The factors a body's graphs hold on entities (nodes.ScaleWorld, nodes.FactorTableWorld), after
// commit 02f3128c (driver/engine_state.go). The world keeps the scales and the tables for the engine to read (ScaleOf,
// FactorTables; no reader of either is known yet, gap-engine-orders). The health forward STUStatescriptStateForwardModifyHealth is not modelled (the
// owner's decision, 2026-10-20).

var (
	_ nodes.ScaleWorld       = (*BodyWorld)(nil)
	_ nodes.FactorTableWorld = (*BodyWorld)(nil)
)

// heldFactors are the scales and the factor tables the world's states set on entities.
type heldFactors struct {
	scales map[uint32][]scaleOf
	tables map[uint32]map[*runtime.State]uint64
}

// scaleOf is the scale one state of the world's script has set on an entity.
type scaleOf struct {
	key   *runtime.State
	scale float64
}

// SetScale implements nodes.ScaleWorld: the multiplier of an entity is the last one a state that is on set, 1 when none is.
func (w *BodyWorld) SetScale(entity uint32, scale float64, key *runtime.State, on bool) {
	if w.factors.scales == nil {
		w.factors.scales = map[uint32][]scaleOf{}
	}
	list := slices.DeleteFunc(w.factors.scales[entity], func(s scaleOf) bool { return s.key == key })
	if on {
		list = append(list, scaleOf{key, scale})
	}
	if len(list) == 0 {
		delete(w.factors.scales, entity)
		return
	}
	w.factors.scales[entity] = list
}

// ScaleOf is the size multiplier of an entity this world's states set, 1 when none did. STUConfigVarGetEntityScale does not answer it.
func (w *BodyWorld) ScaleOf(entity uint32) float64 {
	if list := w.factors.scales[entity]; len(list) > 0 {
		return list[len(list)-1].scale
	}
	return 1
}

// SetFactorTable implements nodes.FactorTableWorld.
func (w *BodyWorld) SetFactorTable(entity uint32, key *runtime.State, table uint64, on bool) {
	if w.factors.tables == nil {
		w.factors.tables = map[uint32]map[*runtime.State]uint64{}
	}
	if !on {
		delete(w.factors.tables[entity], key)
		return
	}
	if w.factors.tables[entity] == nil {
		w.factors.tables[entity] = map[*runtime.State]uint64{}
	}
	w.factors.tables[entity][key] = table
}

// FactorTables are the table assets the graphs' states hold on an entity, in order.
func (w *BodyWorld) FactorTables(entity uint32) []uint64 {
	var out []uint64
	for _, t := range w.factors.tables[entity] {
		out = append(out, t)
	}
	slices.Sort(out)
	return out
}
