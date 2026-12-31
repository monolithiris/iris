// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

func registerPerTarget(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &perTarget{Base: runtime.Base{State: s}} }, "STUStatescriptStateForEachTarget")
	r.State(func(s *runtime.State) runtime.Hooks { return &repeatSections{Base: runtime.Base{State: s}} }, "STUStatescriptStateForEachIndex")
}

// perTarget is the per-target state: its plug
// m_doByProxyPlug runs once for every entity m_targets lists, in that entity's context.
//
// What the client does (verified in client behavior image: the state's update, the entries it adds and
// drops, the child it makes, its begin, its events):
// - the targets are evaluated at every update; an entity that joined the list gets a
// new instance of the same graph on its own statescript component, with the number of the plug (m_proxyUniqueID) as its
// number, and one that left the list has its instance stopped. The graph's entries numbered like the plug belong to that
// instance (runtime/section.go): the computer's 0x1213 entry is in the section of its per-target state;
// - in that instance the state begins and follows m_doByProxyPlug;
// the instance has its own variables, the owner variables and the "context entity" are the target's;
// - the per-target entries are removed all at once when the state goes.
//
// m_persistent is read when an entry is made and kept with it (entry byte +0x24), and handed with the entry's child when the
// entry is dropped: the drop takes the state off the child's holder list (+0x328/+0x330) and,
// only with the flag false and no holder left, stops the child (skipped while the child has flag 0x104, and with
// its flag 0x8 only when its +0x140 answers yes or its bit 19 is set, not modelled). With the flag true the child outlives
// the entry and ends by its own StopScript: Create HUD Text 0x1D8A's n10 aborts itself in its begin (its m_onBeginPlug
// links its m_abortPlug) with the flag on, and its section-31 child keeps the text until 0xE36 / 0xE35 reach it (n2 / n4 ->
// n20 -> n3 StopScript). m_shareable, m_out_Index and
// m_out_ShareCount (a variable that takes the child's counter) are null in every graph of the data and are not modelled.
//
// HYPOTHESIS (not read where it is followed, the client takes it from the server's events: event 1 follows the plug at
// +0xE8, event 2 the per-target plug at +0xF0): m_allDonePlug fires when the state has no target: at its begin when the list is
// empty, later when the targets that were there are gone. Read from its 3 users in the data, all of which abort the state
// with it: 0x2FBE n22 (owner's #2171) is begun only once the list is set (n20 tests it, n21 waits for it to change), and Echo's
// Duplicate 0x19EB n48/n152 run over a list (vars 490/491) set once just before, empty when the copy made nothing to remove:
// with the old rule (only after a target) those stayed on for good.
type perTarget struct {
	runtime.Base
	held []heldTarget
	had  bool // the list had an entity at the last sync, or the state has just begun
	own  bool // the state is in an instance numbered like its plug: it follows the plug there and makes no children
	// allStaged is +0x1F4 (every child reached its stage once); stagedEvent the event 1 it posted and the update follows
	allStaged, stagedEvent bool
}

// heldTarget is an entity the state runs its plug for: the instance made on its component.
type heldTarget struct {
	entity uint32
	comp   *runtime.Component
	inst   *runtime.Instance
	index  int  // the number of entries the state had when this one was made (the entry's u16 at +32)
	flag   bool // m_persistent when the entry was made (the entry's byte at +36)
	staged bool // its child is at its stage (STUStatescriptStateProxyDone, the entry's byte at +0x25)
}

// childStaged is (the holder interface's vt+0x18): the entry of the child takes the stage's flag and, the first time
// every entry is at its stage (+0x1F4), the state posts its event 1, which its next update follows (m_allDonePlug).
func (p *perTarget) childStaged(child *runtime.Instance, at bool) {
	if p.allStaged {
		return
	}
	all := len(p.held) > 0
	for i := range p.held {
		if p.held[i].inst == child {
			p.held[i].staged = at
		}
		all = all && p.held[i].staged
	}
	if all {
		p.allStaged, p.stagedEvent = true, true
	}
}

// OnBegin is the client's begin: in an instance whose number is not 0 and is the plug's it follows the plug in that
// instance (ownSectionBegin), and its update and events then make nothing (both test the same numbers);
// in any other instance it makes the children of its targets.
func (p *perTarget) OnBegin() {
	p.held, p.had = nil, true // an empty list at the begin fires m_allDonePlug as a list that emptied does
	p.allStaged, p.stagedEvent = false, false
	p.Ticks()
	if p.own = ownSectionBegin(p.State); p.own {
		return
	}
	p.sync()
}

// ownSectionBegin is the ForEach family's begin in an instance whose number is not 0 and is the plug's: it follows
// m_doByProxyPlug there and clears the state's flag 0x4000, so the state follows none of its base plugs
// (State.FollowNoBasePlugs). It reports whether the state is in its own section.
func ownSectionBegin(s *runtime.State) bool {
	section := runtime.SectionOfPlug(s.Field("m_doByProxyPlug"))
	if section == 0 || s.Inst.Section != section {
		return false
	}
	s.Inst.Follow(s.Node, "m_doByProxyPlug", nil)
	s.FollowNoBasePlugs()
	return true
}

func (p *perTarget) Tick() {
	if p.stagedEvent && p.Active {
		p.stagedEvent = false
		p.Inst.Follow(p.Node, "m_allDonePlug", p.State)
		if !p.Active {
			return
		}
	}
	p.sync()
}
func (p *perTarget) DependencyChanged() { p.sync() }

var _ runtime.Releaser = (*perTarget)(nil)

// Release implements runtime.Releaser: a statescript that runs no more (its entity went with the state on) drops every
// entry, busy or not, so no child stays on another entity (s151, the play state's same case).
func (p *perTarget) Release() {
	held := p.held
	p.held = nil
	for _, h := range held {
		h.drop()
	}
}

// OnEnd drops every entry, except when the graph aborts the state from its own begin (its m_onBeginPlug links its
// m_abortPlug, as repeatSections): then the state only launches its children, and a child that is busy (Instance.Busy) keeps running
// on its own. Every one of the 71 such states is a Workshop action graph's (Create HUD Text 0x1D8A n10, Create Effect 0x1CE8
// n13, Create Icon 0x1AB1 n5, Set Status 0x1C4B...): Create HUD Text's child holds the text (its pulser n50 starts the client's
// presenters n5 -> n23, which read only the child's own variables), so dropping it at the abort left the text on no client
// (live 2026-11-09: no HUD at all). A child with nothing on is dropped, as before; runtime.SweepIdleSections drops a kept
// one once its states end.
func (p *perTarget) OnEnd(finished bool) {
	held := p.held
	p.held = nil
	keep := abortsItselfOnBegin(p.Node)
	for _, h := range held {
		if keep && h.inst != nil && h.inst.Held() && h.inst.Busy() {
			h.inst.Orphan()
			continue
		}
		h.drop()
	}
}

// drop is for the entry: the child is stopped only when the entry's m_persistent was false (its one holder is gone).
func (h heldTarget) drop() {
	if h.inst != nil && !h.flag && h.inst.Held() {
		h.comp.Destroy(h.inst)
	}
}

// componentOf is the statescript component of a target, the state's own for its own entity.
func (p *perTarget) componentOf(target uint32) *runtime.Component {
	if launcher, ok := p.Inst.Comp.World.(Launcher); ok {
		if comp := launcher.LaunchOn(target); comp != nil {
			return comp
		}
	}
	if target == p.Inst.Comp.Entity {
		return p.Inst.Comp
	}
	return nil
}

// sync makes the entries follow the targets: one that is gone loses its instance, one that came gets one that runs the plug.
func (p *perTarget) sync() {
	if !p.Active || p.own {
		return
	}
	targets := entitiesOf(p.EvalFieldRef("m_targets", true))
	kept := p.held[:0:0]
	for _, h := range p.held {
		if slices.Contains(targets, h.entity) {
			kept = append(kept, h)
		} else {
			h.drop()
		}
	}
	p.held = kept
	for _, target := range targets {
		if slices.ContainsFunc(p.held, func(h heldTarget) bool { return h.entity == target }) {
			continue
		}
		comp := p.componentOf(target)
		if comp == nil {
			p.Inst.Warn(p.Node).Once("pertarget", "per-target state: %08X runs no statescript here", target)
			continue
		}
		child, err := comp.CreateSection(p.Inst.Graph, runtime.SectionOfPlug(p.Field("m_doByProxyPlug")), p.Inst.Instigator, p.Inst)
		if err != nil {
			p.Inst.Warn(p.Node).Once("pertarget"+err.Error(), "per-target state: %v", err)
			continue
		}
		child.Told = true // Payload names it
		// Without its section, the client starts the whole graph on the target.
		if child.Section != 0 && p.Node.IsNetworked() && !abortsItselfOnBegin(p.Node) {
			child.IndexProxy = p.State
		}
		if target != comp.Entity {
			child.For = target // a player's entity whose statescript is his body's here: the child is still the entity's
		}
		p.held = append(p.held, heldTarget{entity: target, comp: comp, inst: child, index: len(p.held), flag: p.flagNow()})
		child.Follow(p.Node, "m_doByProxyPlug", nil)
		if !p.Active {
			return
		}
	}
	if len(targets) > 0 {
		p.had = true
	} else if p.had {
		p.had = false
		p.Inst.Follow(p.Node, "m_allDonePlug", p.State)
	}
}

// flagNow is m_persistent as the client reads it when it makes an entry.
func (p *perTarget) flagNow() bool {
	field := p.Field("m_persistent")
	return field != nil && expr.Truthy(p.Evaluate(field, true))
}

// Payload is the entity list the client's state keeps and the server sends with it (its writer, the
// codec "hits"): per entry the target value, the target's entity, the number of the instance the entry made on the
// target's component, the entry's index, m_persistent and a set bit; then a trailing bit that is false.
func (p *perTarget) Payload() runtime.Payload {
	hits := make([]any, 0, len(p.held))
	for _, h := range p.held {
		if h.inst == nil {
			continue
		}
		hits = append(hits, []any{expr.Entity{ID: h.entity}, int(h.entity), h.inst.ID, h.index, h.flag, true})
	}
	return runtime.Payload{"hits": hits, "flag": false}
}

// The counted per-index state (STUStatescriptStateForEachIndex, a subclass of STUStatescriptStateForEach like the per-target STUStatescriptStateForEachTarget and the for-each
// STUStatescriptStateForEachValue). The client's class shares the family's begin (: the state files itself with its component and, when
// the instance's number is its plug's, follows the plug) and its mirror; it has no update of its
// own (slot 0x148 is the shared stub), so the engine decides what runs. The field the per-target state reads its targets from
// (offset 264) is here m_count, an integer: MEASURED in the graphs as the constants 1 and 2 and as count(list) (the opcode
// 18 on a variable, 0xF75 n42), and the plug's section is then read with the variable m_out_Index, which the child's states
// read beside that list (0xF75 n43: "list[index]").
//
// The state makes one section of its graph for each of the first N indexes, follows the plug in it with m_out_Index set
// to the index, and keeps the sections as N moves; they all go when the state ends, except when the graph aborts the state
// from its own begin (its m_onBeginPlug links its m_abortPlug, 0xEDD n77 Repair Pack): such a state only launches its
// sections, which copy what they need from parent1 at once (n73) and stop themselves (n72 StopScript after n23 PlayScript
// heals the target); dropping them at the abort would end every pack in the tick it is thrown. m_persistent (1 in every use) is the
// per-target state's refresh flag and changes nothing on the server; m_allDonePlug (the plug the per-target state follows when
// its targets are gone) is followed when N falls to 0 after it was above.
type repeatSections struct {
	runtime.Base
	held []*runtime.Instance
	had  bool
	own  bool // in its own section: the family's begin followed the plug there (ownSectionBegin), and it makes no sections
	// persistent is m_persistent as the last sync evaluated it, for Payload: a snapshot reads payloads on helper threads
	// (OW174_PARALLEL_SNAPSHOT), where the VM may not run
	persistent bool
}

func (p *repeatSections) OnBegin() {
	p.held, p.had = nil, false
	if p.own = ownSectionBegin(p.State); p.own {
		return
	}
	p.Ticks()
	p.sync()
}

func (p *repeatSections) Tick() { p.sync() }

func (p *repeatSections) DependencyChanged() { p.sync() }

func (p *repeatSections) OnEnd(finished bool) {
	held := p.held
	p.held = nil
	if abortsItselfOnBegin(p.Node) {
		return
	}
	for _, inst := range held {
		if inst.Held() {
			p.Inst.Comp.Destroy(inst)
		}
	}
}

// count is how many sections the state keeps now: its integer, 0 for one that is not a number.
func (p *repeatSections) count() int {
	cfg := p.Field("m_count")
	if cfg == nil {
		return 0
	}
	v := p.Evaluate(cfg, true)
	if !number(v) {
		return 0
	}
	return max(expr.Int(v), 0)
}

func (p *repeatSections) sync() {
	if !p.Active || p.own {
		return
	}
	p.persistent = expr.Truthy(p.Evaluate(p.Field("m_persistent"), false))
	n := p.count()
	for len(p.held) > n {
		last := p.held[len(p.held)-1]
		p.held = p.held[:len(p.held)-1]
		if last.Held() {
			p.Inst.Comp.Destroy(last)
		}
	}
	for len(p.held) < n {
		child, err := p.Inst.Comp.CreateSection(p.Inst.Graph, runtime.SectionOfPlug(p.Field("m_doByProxyPlug")), p.Inst.Instigator, p.Inst)
		if err != nil {
			p.Inst.Warn(p.Node).Once("repeat"+err.Error(), "counted per-index state: %v", err)
			return
		}
		index := len(p.held)
		p.held = append(p.held, child)
		if child.Section != 0 && p.Node.IsNetworked() {
			child.Told = true
			child.IndexProxy = p.State
			// a client never runs a state that ends in its begin, so it never makes this child itself: unsent, the Repair
			// Pack's flight (0xEDD n17 ChaseVar, n15 CosmeticEntity) was on no client
			child.Unheld = abortsItselfOnBegin(p.Node)
		}
		if target, ok := expr.Lvalue(p.Field("m_out_Index")); ok {
			child.Write(target, true, index)
		}
		child.Follow(p.Node, "m_doByProxyPlug", nil)
		if !p.Active {
			return
		}
	}
	if n > 0 {
		p.had = true
	} else if p.had {
		p.had = false
		p.Inst.Follow(p.Node, "m_allDonePlug", p.State)
	}
}

// Payload names each indexed child on the state's entity.
func (p *repeatSections) Payload() runtime.Payload {
	hits := make([]any, 0, len(p.held))
	for index, child := range p.held {
		if child.IndexProxy != nil && child.Held() {
			hits = append(hits, []any{index, int(child.Comp.Entity), child.ID, index, p.persistent, true})
		}
	}
	return runtime.Payload{"hits": hits, "flag": false}
}

// abortsItselfOnBegin reports whether a state's begin plug links its own abort plug (m_abortPlug): the state ends in the tick it
// begins and only launches what it makes.
func abortsItselfOnBegin(n *graph.Node) bool {
	if n == nil {
		return false
	}
	for _, link := range graph.LinksOf(data.Obj(n.Fields["m_onBeginPlug"])) {
		if link.Pos == n.Pos && link.Input == "m_abortPlug" {
			return true
		}
	}
	return false
}
