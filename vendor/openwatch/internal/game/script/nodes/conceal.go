// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// ConcealWorld is a world that can hide an entity from the viewers of other teams. In a world that is none the state is a plain
// one.
type ConcealWorld interface {
	// Conceal begins (on) or ends the hold of the state key on the entity: while any state holds it, no entity outside team sees
	// it. False when the world cannot do it: it sends no body word for the entity, or the entity is not on the team given.
	Conceal(entity uint32, team int, key *runtime.State, on bool) bool
}

// ConcealFromAll is the team a ConcealWorld is told by a state that names none: the entity is hidden from every viewer.
const ConcealFromAll = -2

// The concealing state and its fields. The team is a number: a stealth gives its owner's (config var 65ABFCCC), two mode graphs a
// constant. The client has no code for the class (its factory answers the node class F08E1453 with the base state, whose enter
// and exit are empty), so what is seen of it has to come from the server, in the entity's filter word: with bit 8 set the
// client's hidden-from test 0xc1db30 (asked by the pass that hides models, 0x7ee5b0) lets the entity's
// STUStatescriptStateInvisible states count for a viewer that is not allied and to whom the entity is not revealed.
const (
	concealClass = stuname.STUStatescriptStateAIUntargetable
	concealWho   = stuname.M_untargetableEntity
	concealTeam  = stuname.M_allowTargetableByTeam
)

func registerConceal(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &concealState{Base: runtime.Base{State: s}} }, concealClass)
}

// concealState hides one entity for as long as it is on. Which entity is read once,
// at the enter, as a StateInvincible's is. The form that names no team (m_allowTargetableByTeam is absent in 35 of the class's 39 nodes:
// D.Va's pilot 0x26A n137 while she rides, the shared death and respawn script) hides it from every viewer: bit 9 of the word,
// which the client's hidden-from test reads so (0xc1db30). With it the pilot's Set Invisible states take effect and her third
// person model goes from the mech's first-person view (run dv1).
type concealState struct {
	runtime.Base
	held uint32 // the entity this activation hides; 0: none
}

var _ runtime.Releaser = (*concealState)(nil)

// OnEnter lets go first, so that an enter with no end before it leaves no second entity hidden.
func (c *concealState) OnEnter() {
	c.letGo()
	world, ok := c.Inst.Comp.World.(ConcealWorld)
	if !ok {
		return
	}
	team := ConcealFromAll
	if f := c.Field(concealTeam); f != nil {
		team = expr.ToInt(c.Evaluate(f, false), -1)
	}
	entity := c.Inst.Comp.Entity
	if c.Field(concealWho) != nil {
		entity = expr.ToEntity(c.EvalField(concealWho, false))
	}
	if !expr.ValidEntity(entity) {
		return
	}
	if world.Conceal(entity, team, c.State, true) {
		c.held = entity
	}
}

func (c *concealState) OnEnd(finished bool) { c.letGo() }

// Release implements runtime.Releaser: the script is gone with its body, and hides nobody any more.
func (c *concealState) Release() { c.letGo() }

// letGo ends the hold, if there is one.
func (c *concealState) letGo() {
	entity := c.held
	if entity == 0 {
		return
	}
	c.held = 0
	if world, ok := c.Inst.Comp.World.(ConcealWorld); ok {
		world.Conceal(entity, 0, c.State, false)
	}
}
