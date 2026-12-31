// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// CriterionHolder is a world that keeps the Statescript identifiers the graphs hold true for entities: the voice lines whose
// criteria name such an identifier (STUCriteria_Statescript) are drawn for an entity while one holds for it. In a world that is
// none the state is the plain state it was.
type CriterionHolder interface {
	// HoldCriterion says an identifier holds for an entity (on) because the state key is on, or no longer because it ended.
	// An identifier holds for an entity while any state holds it.
	HoldCriterion(entity uint32, identifier uint64, key *runtime.State, on bool)
}

func registerCriteria(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &heldCriterion{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateCriteria)
}

// heldCriterion is STUStatescriptStateCriteria, after commit c6a7e5c6 (nodes/speech.go): an identifier (m_identifier,
// a 0x0D8 Statescript identifier) that holds for the entities of m_targets (this one when it names none) for as long as the state
// is on. It is the state form of the Criteria action, which asks for a line once: the same identifiers are the criteria of voice
// lines (STUCriteria_Statescript), and a line whose criterion names one that no Criteria action raises is drawn while a state
// like this holds it. MEASURED (d36): 30 nodes, none client-only, its fields the Criteria action's identifier and targets and
// nothing else; the bodies' common graph 0x004B holds 0x202F, the mech form's 0x026A and 0x0276 hold 0x191E (the hurt lines of
// every hero's set name it with m_notActive set, which comms.Score reads as "not held"), the team body scripts 0x0CA5 and 0x0D29
// the mode's 0x2841 to 0x2844. HYPOTHESIS (docs/KNOWN-GAPS.md, gap-ported-node-readings): this is what the voice engine reads;
// refuted by a retail line drawn while no state holds its identifier, or not drawn while one does.
type heldCriterion struct {
	runtime.Base
	held []heldOn
}

type heldOn struct {
	entity     uint32
	identifier uint64
}

func (h *heldCriterion) OnEnter() { h.apply() }

func (h *heldCriterion) DependencyChanged() { h.apply() }

// apply holds the identifier for the targets as they are now and lets go of the ones that left.
func (h *heldCriterion) apply() {
	world, ok := h.Inst.Comp.World.(CriterionHolder)
	if !ok || !h.Active {
		return
	}
	var want []heldOn
	if id := assetOf(h.EvalField("m_identifier", true)); id != 0 {
		targets := []uint32{h.Inst.Comp.Entity}
		if cfg := h.Field("m_targets"); cfg != nil {
			targets = entitiesOf(h.EvaluateRef(cfg, true))
		}
		for _, who := range targets {
			want = append(want, heldOn{who, id})
		}
	}
	for _, old := range h.held {
		if !slices.Contains(want, old) {
			world.HoldCriterion(old.entity, old.identifier, h.State, false)
		}
	}
	for _, now := range want {
		if !slices.Contains(h.held, now) {
			world.HoldCriterion(now.entity, now.identifier, h.State, true)
		}
	}
	h.held = want
}

func (h *heldCriterion) OnEnd(finished bool) {
	held := h.held
	h.held = nil
	world, ok := h.Inst.Comp.World.(CriterionHolder)
	if !ok {
		return
	}
	for _, old := range held {
		world.HoldCriterion(old.entity, old.identifier, h.State, false)
	}
}
