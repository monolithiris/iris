// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"weak"

	"openwatch/internal/game/script/runtime"
)

// heldCriteria are the Statescript identifiers the graphs hold for entities (nodes.CriterionHolder, the state STUStatescriptStateCriteria),
// after commit c6a7e5c6 (match/criteria.go): by entity and identifier, the states that hold it. A
// voice line's statescript criterion holds for a speaker while one does (comms.Ask.Held). The states are held weakly: a state whose
// instance went with its body never ends, so its hold stays, as before, but it does not keep the instance and its component alive
// (load run 2026-11-25: gone bodies' statescripts, thousands of states, held here alone).
type heldCriteria map[uint32]map[uint64][]weak.Pointer[runtime.State]

// hold keeps (on) or lets go of a state's hold of an identifier for an entity.
func (h heldCriteria) hold(entity uint32, identifier uint64, key *runtime.State, on bool) {
	byID := h[entity]
	if byID == nil {
		if !on {
			return
		}
		byID = map[uint64][]weak.Pointer[runtime.State]{}
		h[entity] = byID
	}
	k := weak.Make(key)
	states := slices.DeleteFunc(byID[identifier], func(s weak.Pointer[runtime.State]) bool { return s == k })
	if on {
		states = append(states, k)
	}
	if len(states) == 0 {
		delete(byID, identifier)
		if len(byID) == 0 {
			delete(h, entity)
		}
		return
	}
	byID[identifier] = states
}

// of are the identifiers that hold for any of the entities (a speaker's body and its player's own entity), once each, in order.
func (h heldCriteria) of(entities ...uint32) []uint64 {
	var out []uint64
	for _, entity := range entities {
		for id := range h[entity] {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	slices.Sort(out)
	return out
}
