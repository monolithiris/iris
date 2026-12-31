// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Possession is a world that can give a player the control or the view of an entity, through component 44 of the player's entity,
// which names the entity the player controls (slot 0), the one it looks through (slot 1) and its primary possessable (slot 2,
// the hero's body unless a control state with possessPrimary names another). A world that is not one leaves the states to do
// nothing.
type Possession interface {
	// Possess gives the player the body's control (control true: STUStatescriptStatePossessControl, slot 0) or its view (STUStatescriptStatePossessView, slot 1).
	// A view leaves the control where it is; its body can be another player's or, in the death camera, the killer's.
	// primary (a control state's possessPrimary) also makes the body the player's primary possessable (slot 2).
	Possess(player, body uint32, control, primary bool)
	// Release takes it back when the state ends: the slot returns to the player's own body unless another state has taken it,
	// and so does slot 2 when the state made the body primary.
	Release(player, body uint32, control bool)
}

// The possession states and their fields. HYPOTHESIS on what the fields mean, from 0x26A n16 and n20, 0x232 n47 and n48 and 0x19EB
// n3, n5 and n43; refuted by a node whose player is no controller.
const (
	possessControlClass = stuname.STUStatescriptStatePossessControl
	possessViewClass    = stuname.STUStatescriptStatePossessView
	possessPlayer       = stuname.M_possessor
	possessControlBody  = stuname.M_possessableToControl
	possessViewBody     = stuname.M_possessableToView
	// possessHides is m_disableClientFacingUpdate of the control state: set where the possessing body must go from view while the control is
	// away, clear where it stays in view. Data (all four nodes of the class): 1 in D.Va's 0x26A n20 (the pilot, who also has
	// her own concealing state 0x26A n137) and Echo's Duplicate 0x19EB n3 (her body, held 0.5 m under the copy by n6, with
	// the Set Invisible n11 on: flags m_firstPersonInvisible and m_thirdPersonInvisible set, as the pilot's 0x26A n1); 0 in Junkrat's RIP-Tire 0x232
	// n48 (he stands in view holding the remote) and in Echo's control of her own body 0x19EB n43. HYPOTHESIS for the
	// meaning: the stock server's control transfer hid the body here, which only bit 9 of its filter word lets the body's
	// own Set Invisible states do; 0x19EB has no concealing state (STUStatescriptStateAIUntargetable) of its
	// own, so without it every client, Echo's too, drew her old body inside the copy. Refuted by a retail capture of a
	// duplicate whose Echo body word lacks bit 9.
	possessHides = stuname.M_disableClientFacingUpdate
	// possessPrimary is m_becomePrimary of the control state (+0xF9): the controlled body becomes the player's primary possessable,
	// slot 2, which STUConfigVarGetPrimaryPossessedEntity reads. Data (all four nodes of the class): 1 in Echo's Duplicate 0x19EB
	// n3 (the copy) and n43 (her own body back), 0 in D.Va's mech 0x26A n20 and Junkrat's RIP-Tire 0x232 n48. D.Va's pilot stays
	// primary in the mech, and her Self-Destruct (0x0B2F n17, message 0x16C to the primary possessed of the mech's controller)
	// ejects her through 0x26A n21; Echo's copy of D.Va is primary in its mech the same way, or the message went to Echo's
	// parked body and the copy never ejected. HYPOTHESIS for the client side: the client reads slot 2 from component 44 as the
	// server sends it (no client read of +0xF9 is indexed: the stock server's field).
	possessPrimary = stuname.M_becomePrimary
)

func registerPossession(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks {
		return &possess{Base: runtime.Base{State: s}, control: true, bodyField: possessControlBody}
	}, possessControlClass)
	r.State(func(s *runtime.State) runtime.Hooks {
		return &possess{Base: runtime.Base{State: s}, bodyField: possessViewBody}
	}, possessViewClass)
}

// possess is a possession state: it gives m_possessor the control or the view of its body from the state's begin to its end. The
// client makes both classes the base state and only follows component 44, so
// the states are the server's alone: begin possesses, end releases. A view tracks its target while the state is active: graph
// 0x1CB changes targets without ending the state. Where a graph ends the possession (0x26A ends the state
// above both by a game message) is the graph's choice; nothing here picks the moment.
type possess struct {
	runtime.Base
	control   bool
	bodyField string
	player    uint32
	body      uint32
	held      bool
	hidden    uint32 // the possessing body this state hides from every viewer (possessHides); 0: none
}

func (p *possess) OnBegin() {
	world, ok := p.Inst.Comp.World.(Possession)
	if !ok {
		return
	}
	p.player = expr.ToEntity(p.EvalField(possessPlayer, false))
	if !expr.ValidEntity(p.player) {
		return
	}
	if !p.control {
		p.updateView(world)
		return
	}
	p.body = expr.ToEntity(p.Evaluate(p.Field(p.bodyField), false))
	if !expr.ValidEntity(p.body) {
		return
	}
	p.held = true
	world.Possess(p.player, p.body, p.control, p.control && data.Float(p.Field(possessPrimary)) != 0)
	p.hide()
}

func (p *possess) DependencyChanged() {
	if world, ok := p.Inst.Comp.World.(Possession); ok && !p.control && expr.ValidEntity(p.player) {
		p.updateView(world)
	}
}

func (p *possess) updateView(world Possession) {
	body := expr.ToEntity(p.Evaluate(p.Field(p.bodyField), true))
	if !expr.ValidEntity(body) {
		if p.held {
			world.Release(p.player, p.body, false)
			p.held = false
		}
		return
	}
	if !p.held || body != p.body {
		p.body, p.held = body, true
		world.Possess(p.player, body, false, false)
	}
}

// hide conceals the body the graph runs on from every viewer while a control state with possessHides hands the control to
// another body.
func (p *possess) hide() {
	own := p.Inst.Comp.Entity
	if !p.control || own == p.body || data.Float(p.Field(possessHides)) == 0 {
		return
	}
	if cw, ok := p.Inst.Comp.World.(ConcealWorld); ok && cw.Conceal(own, ConcealFromAll, p.State, true) {
		p.hidden = own
	}
}

func (p *possess) unhide() {
	if p.hidden == 0 {
		return
	}
	entity := p.hidden
	p.hidden = 0
	p.Inst.Comp.World.(ConcealWorld).Conceal(entity, 0, p.State, false)
}

// Release implements runtime.Releaser: a statescript that runs no more hides nobody.
func (p *possess) Release() { p.unhide() }

func (p *possess) OnEnd(finished bool) {
	p.unhide()
	if !p.held {
		return
	}
	p.held = false
	if world, ok := p.Inst.Comp.World.(Possession); ok {
		world.Release(p.player, p.body, p.control)
	}
}
