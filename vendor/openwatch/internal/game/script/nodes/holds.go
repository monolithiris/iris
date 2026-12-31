// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// InvincibleWorld is a world whose engine refuses damage to the entities its StateInvincible states name while they are
// on. In a world that is none the state is the plain state it was.
type InvincibleWorld interface {
	// SetInvincible begins (on) or ends the hold of the state key; the entity takes no damage while at least one hold is left.
	SetInvincible(entity uint32, key *runtime.State, on bool)
}

// UnkillableWorld is a world whose engine keeps the entities its StateUnkillable states name from dying while they are on.
type UnkillableWorld interface {
	// SetUnkillable begins (on) or ends the hold of the state key; the entity cannot die while at least one hold is left.
	SetUnkillable(entity uint32, key *runtime.State, on bool)
}

func registerHolds(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks {
		return &holdState{Base: runtime.Base{State: s}, tell: func(w runtime.World, entity uint32, on bool, key *runtime.State) {
			if world, ok := w.(InvincibleWorld); ok {
				world.SetInvincible(entity, key, on)
			}
		}}
	}, stuname.STUStatescriptStateInvincible)
	r.State(func(s *runtime.State) runtime.Hooks {
		return &holdState{Base: runtime.Base{State: s}, tell: func(w runtime.World, entity uint32, on bool, key *runtime.State) {
			if world, ok := w.(UnkillableWorld); ok {
				world.SetUnkillable(entity, key, on)
			}
		}}
	}, stuname.STUStatescriptStateUnkillable)
}

// holdState is StateInvincible (no damage is taken) and StateUnkillable (health may run out without a death). The client's
// factory gives the base state for both, so they are the server's to apply (combat/holds.go). In the data the 34 Invincible
// states of 29 graphs all name m_target (33 by STUConfigVarGetOwner, 1 by a variable), and of the 10 Unkillable states of 9
// graphs 9 do. m_source and three flags of Unkillable are not read: their meaning is unknown (KNOWN-GAPS, gap-graph-damage).
type holdState struct {
	runtime.Base
	tell func(w runtime.World, entity uint32, on bool, key *runtime.State)
	held uint32 // the entity this activation holds; 0: none
}

var _ runtime.Releaser = (*holdState)(nil)

// OnEnter takes the hold on m_target, the owner when the node names none. The target is not read again while the state is on.
func (h *holdState) OnEnter() {
	h.letGo()
	entity := h.Inst.Comp.Entity
	if h.Field("m_target") != nil {
		entity = expr.ToEntity(h.EvalField("m_target", false))
	}
	if !expr.ValidEntity(entity) {
		return
	}
	h.held = entity
	h.tell(h.Inst.Comp.World, entity, true, h.State)
}

func (h *holdState) OnEnd(finished bool) { h.letGo() }

// Release implements runtime.Releaser: the held entity can outlive the script that holds it.
func (h *holdState) Release() { h.letGo() }

// letGo ends the hold, if there is one.
func (h *holdState) letGo() {
	entity := h.held
	if entity == 0 {
		return
	}
	h.held = 0
	h.tell(h.Inst.Comp.World, entity, false, h.State)
}
