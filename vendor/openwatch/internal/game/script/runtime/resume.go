// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"cmp"
	"slices"

	"openwatch/internal/game/script/expr"
)

// Resume puts a component made again from the same graphs (a script that failed past its contained panics, remade on its entity)
// in the states the old one was in: the client runs the same graphs on the entity and is sent the new component's full frame, so
// a remade component that started again at its graphs' entries left the client and the server in states the game had left long
// before (a player's controller back at 0xC90's entry after the hero select was over: its next pick made no body, s104).
//
// Each old instance is paired with the new one of the same graph and place (a root by its graph, in order; a child by its parent
// and the parent's SubScript state), its variables are written back, its entries that the new one queued are dropped, and the
// states that were on begin again in the order they began (State.Begun) with their start, their counter and their own begin
// (a SubScript makes its child, a timer is posted, a link is put on its variable), but no plug of theirs is followed and no
// exclusive state is ended: what those did then (an action's message, a write, a state begun) is in what the old component
// holds. Its transitions are tried once every state is back. An old root the new component did not make (a PlayScript launch)
// is made again. It is the runtime's restore of a running component, not a rule of the game; its counterpart is the client's
// full frame, which carries the instances, the states that are on and the variables. It returns the states begun again.
func (c *Component) Resume(old *Component) int {
	if old == nil {
		return 0
	}
	var restored []*State
	used := map[*Instance]bool{}
	for _, was := range old.Instances() {
		if was.Parent != nil || was.Scope || was.Stopped || was.Section != 0 || was.Graph == nil {
			continue
		}
		var now *Instance
		for _, inst := range c.Instances() {
			if inst.Parent == nil && !used[inst] && inst.Graph != nil && inst.Graph.Index == was.Graph.Index {
				now = inst
				break
			}
		}
		if now == nil {
			made, err := c.CreateMade(was.Graph, NoID, nil, -1, nil, true, was.Made)
			if err != nil {
				continue
			}
			made.Launched, made.Aura, made.Instigator, made.From = was.Launched, was.Aura, was.Instigator, was.From
			now = made
		}
		used[now] = true
		restored = c.resumeInstance(now, was, old, restored)
	}
	for _, s := range restored {
		if s.Active {
			s.TryComplete()
		}
	}
	return len(restored)
}

// resumeInstance gives now what was had (Resume): its variables, its states that were on, and so its children.
func (c *Component) resumeInstance(now, was *Instance, old *Component, restored []*State) []*State {
	now.setQueue(slices.DeleteFunc(now.queue, func(e *Event) bool { return e.Kind == Entry }))
	now.Start, now.Initialized, now.Updated = was.Start, was.Initialized, was.Updated
	now.auraLaunch = was.auraLaunch
	for _, v := range was.Vars() {
		if v.ID == OwnerVar && !was.OwnerWritten() {
			continue
		}
		if value := v.Base(); value != nil {
			now.FindVar(expr.InstanceScope, v.ID, true).SetBase(value)
		}
	}
	var on []*State
	for _, s := range was.States() {
		if s.Active {
			on = append(on, s)
		}
	}
	slices.SortFunc(on, func(a, b *State) int { return cmp.Compare(a.Begun, b.Begun) })
	for _, s := range on {
		state := now.State(s.Index)
		if state == nil || state.Active {
			continue
		}
		state.Counter = (s.Counter - 1) & 0xFFFF
		state.resumeBegin(c.Now - s.Start)
		if !state.Active {
			continue
		}
		restored = append(restored, state)
		for _, child := range old.Instances() {
			if child.Parent != was || child.ParentState != s.Index || child.Graph == nil {
				continue
			}
			for _, made := range c.Instances() {
				if made.Parent == now && made.ParentState == s.Index && made.Graph != nil && made.Graph.Index == child.Graph.Index {
					restored = c.resumeInstance(made, child, old, restored)
					break
				}
			}
		}
	}
	return restored
}

// resumeBegin is Begin for Resume: the state's own begin with its start backdated, no plug followed (what a link would begin
// is not begun: the old component's states say what is on), no exclusive state ended and no transition tried yet.
func (s *State) resumeBegin(backdate int) {
	s.Inst.Comp.gen++
	defer s.Inst.Comp.pushWriter(s.Inst, s.Node)()
	s.Counter = (s.Counter + 1) & 0xFFFF
	s.flagsChanged, s.flagsCheck, s.taken = false, false, false
	s.Active = true
	s.Inst.StateChanges += 2
	s.Start = s.Now() - backdate
	s.Begun = s.Inst.Comp.nextBegin()
	s.Inst.Comp.noteBegin(s)
	s.TickedAt, s.HasTicked = s.Now(), true
	if s.Inst.Comp.Trace != nil {
		s.Inst.Comp.Trace("i" + itoa(s.Inst.ID) + " t" + itoa(s.Now()) + " resume n" + itoa(s.Node.Pos) + " " + s.Node.Class)
	}
	was := s.Inst.replaying
	s.Inst.replaying = true
	defer func() { s.Inst.replaying = was }()
	s.H.OnBegin()
	s.H.OnEnter()
}
