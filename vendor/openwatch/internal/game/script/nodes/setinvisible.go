// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

const (
	// setInvisibleClass is the Set Invisible state (STUStatescriptStateInvisible; the queue's title "Deployable settings" is wrong). Its effect on the
	// clients is two passes. The state's own update hides the model of an entity that is not inside the
	// state's radius of the local view entity on every client that runs the state, whatever the body's word says. The view-list pass
	// , which shows or hides the local player's own bodies every frame, takes its show and first-person flags from the
	// hidden-from walk (viewer = the entity itself), which reads the states only when bit 8 or 9 of the word is set, and only
	// bit 9 for the entity's own client (bit 8 spares an ally, and a body is its own ally).
	setInvisibleClass = stuname.STUStatescriptStateInvisible
	// setInvisibleFirstPerson is m_firstPersonInvisible (+0xe8 instance +0x1ed). CODE: its getter is called by alone,
	// and 's AND of it into its caller's byte is never read again, so the flag does something only through
	// , which counts the states only with bit 8 or 9 of the word. INFERRED: a server-run state that sets it is one whose body
	// carries bit 9 while it is on (concealment from every viewer). Data: in D.Va's 0x26A n1, 0x0B2F n44 and 0x0252 n2 the graph also
	// holds a concealing state with no team (bit 9); the Meteor Strike states 0x0C51 n21/n32 and the Duplicate's 0x19EB n11 hold none.
	setInvisibleFirstPerson = stuname.M_firstPersonInvisible
)

func registerSetInvisible(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &setInvisible{Base: runtime.Base{State: s}} }, setInvisibleClass)
}

// setInvisible is setInvisibleClass on the server: while on, a state with setInvisibleFirstPerson tells its world it hides its own entity from
// every viewer (ConcealFromAll), so its clients' hidden-from walk counts it. The rest of the state (radius, off, list) is the client's
// own walk and the server's hidden-from answer (match.invisibleTo); a client-only node is never the server's. A setInvisibleFirstPerson
// that reads the viewer (expr.ReadsViewer: the spawn walls 0x00F6 n13, 0x0D73 n6, 0x0FA8 n6 read the local view's team) is each
// client's: ANDs every client's own answer into its outputs, so the server's answer, which stands for
// one client at most, never sets the bit that makes every client count the state.
type setInvisible struct {
	runtime.Base
	held uint32 // the entity this activation hides; 0: none
}

var _ runtime.Releaser = (*setInvisible)(nil)

func (s *setInvisible) OnEnter() {
	s.letGo()
	if s.Node == nil || s.Node.ClientOnly {
		return
	}
	f := s.Field(setInvisibleFirstPerson)
	if f == nil || expr.ReadsViewer(f) {
		return
	}
	world, ok := s.Inst.Comp.World.(ConcealWorld)
	if !ok {
		return
	}
	entity := s.Inst.Comp.Entity
	team := ConcealFromAll
	if !expr.Truthy(s.Evaluate(f, false)) {
		// Fade (0F7C n32) hides the model but spares allies. The nameplate graph (0D24 n71..77)
		// needs bit 8 for IsEntityInvisible to count the state on an enemy's client.
		if !expr.Truthy(s.EvalField(stuname.M_hideModel, false)) || !expr.Truthy(s.EvalField("m_visibleToAllies", false)) {
			return
		}
		value, _ := s.Inst.Context(nil).Fact(expr.TeamClass, entity, nil)
		team = expr.ToInt(value, -1)
		if team < 0 {
			return
		}
	}
	if expr.ValidEntity(entity) && world.Conceal(entity, team, s.State, true) {
		s.held = entity
	}
}

func (s *setInvisible) OnEnd(bool) { s.letGo() }

// Release implements runtime.Releaser: a statescript that runs no more hides nobody.
func (s *setInvisible) Release() { s.letGo() }

func (s *setInvisible) letGo() {
	if s.held == 0 {
		return
	}
	entity := s.held
	s.held = 0
	s.Inst.Comp.World.(ConcealWorld).Conceal(entity, 0, s.State, false)
}
