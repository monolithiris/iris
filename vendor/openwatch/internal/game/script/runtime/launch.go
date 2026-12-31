// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// What a launch does on a component that runs the graph already (client 0x64D2C0, 0x64CD10, 0xBE90C0). A number that is none of these
// is LaunchAnother.
const (
	LaunchKeep     = 0 // nothing: the running instance goes on untouched
	LaunchAnother  = 1 // one more instance beside it
	LaunchHandOver = 2 // the running instance gets the start values and the launch, without a restart
	LaunchRestart  = 3 // the running instance is destroyed and a new one made
)

// MaxMade is how many instances a component may hold before it makes no more, the server's guard against graphs that launch each other
// without end.
const MaxMade = 512

// Launch is a graph to be started on a component: what to do when it runs there already, the variables a new instance starts with,
// the parameters its entries take, the entity whose graph launches it and the entity behind that.
type Launch struct {
	Graph      *graph.Graph
	Policy     int
	Schema     []VarValue
	Params     *Params
	Sender     uint32
	Instigator uint32
	// For is the entity the launch is for when the component is another entity's (0: the component's own): a launch on a
	// player's entity that the server runs on his body's component (the mode's and the objects' Launch, componentOf, when no
	// controller graph runs). The new instance's GetOwner is that entity, as stock's is the target whose statescript runs it:
	// the Workshop's per-player actions (0x1D1E's PlayScript of 0x1D1F on each of its Players) list STUConfigVarGetPrimaryAndCurrentPossessedEntities{GetOwner}, the
	// player entity's component 44, his body (Instance.For).
	For uint32
	// IdleStop makes a new instance stop itself once idle (Instance.IdleStop): a PlayScript action with m_persistIfIdle 0.
	IdleStop bool
	// ServerRun is the launching instance's Instance.ServerRun, passed to a new instance.
	ServerRun bool
	FromAura  bool
}

// FromAura reports whether a server-applied aura started this script.
func (i *Instance) FromAura() bool {
	for i != nil {
		if i.Aura != 0 || i.auraLaunch {
			return true
		}
		if i.Parent != nil {
			i = i.Parent
		} else {
			i = i.Above
		}
	}
	return false
}

// Running is the oldest instance of a graph that has not stopped, nil for none. A for-each's scope shares the graph but is no run of
// it.
func (c *Component) Running(index int) *Instance {
	for _, inst := range c.instances.list() {
		if inst.Graph.Index == index && !inst.Stopped && !inst.Scope {
			return inst
		}
	}
	return nil
}

// full reports whether the component holds MaxMade instances, so that what (in words) is not made. It is said once.
func (c *Component) full(what string) bool {
	if len(c.instances.keys) < MaxMade {
		return false
	}
	c.warn.Once(fmt.Sprintf("full%08X", c.Entity), "entity %08X holds %d instances: no more are made, the first refused is %s", c.Entity, MaxMade, what)
	return true
}

// Launch starts a graph on the component, as its policy says when the graph runs there already, and gives the launch to the entries
// that wait for one. It returns the instance that took the launch, nil when none did.
func (c *Component) Launch(l Launch) *Instance {
	if l.Graph == nil || c.SkipLaunch != nil && c.SkipLaunch(l.Graph.Index) {
		return nil
	}
	inst := c.Running(l.Graph.Index)
	if inst != nil {
		switch l.Policy {
		case LaunchKeep:
			return nil
		case LaunchHandOver:
			for _, v := range l.Schema {
				inst.Write(expr.VarRef{Scope: v.Scope, ID: v.ID}, true, v.Value)
			}
		case LaunchRestart:
			c.Destroy(inst)
			inst = nil
		default:
			inst = nil
		}
	}
	if inst == nil {
		if c.full(fmt.Sprintf("a launch of graph %04X", l.Graph.Index)) {
			return nil
		}
		owner := l.Instigator
		if !expr.ValidEntity(owner) {
			owner = l.Sender
		}
		values := make([]VarValue, 0, len(l.Schema)+1)
		if expr.ValidEntity(owner) { // before the launch's own values, which may name another
			values = append(values, VarValue{Scope: expr.InstanceScope, ID: OwnerVar, Value: expr.Entity{ID: owner}})
		}
		values = append(values, l.Schema...)
		made, err := c.CreateMade(l.Graph, NoID, nil, -1, values, true, MadeByUs)
		if err != nil {
			c.warn.Once("launch"+err.Error(), "a launch of graph %04X on entity %08X: %v", l.Graph.Index, c.Entity, err)
			return nil
		}
		inst = made
		inst.Launched, inst.Instigator, inst.For, inst.From = true, l.Instigator, l.For, l.Sender
		inst.IdleStop, inst.ServerRun = l.IdleStop, l.ServerRun
	}
	inst.auraLaunch = l.FromAura
	c.play(inst, Delivery{Params: l.Params, Sender: l.Sender})
	return inst
}

// StartLaunched begins the instances launched on the component since its last frame that have not run yet (their entries
// and the launch), and the new aura instances (beginNext): a body calls it before its next step. The client creates and starts a launched instance in one go,
// 0xA0F200 -> 0x1B94E90, whose loop takes each queued event of the new instance (+0x2C8, 0xA8-byte entries) and runs it
// through 0x1B91D70 before it returns (0x1B94F80..0x1B94FE8): what the instance begins (a movement action's velocity cap,
// 0xE7D n5) is on the body's mover before its next frame, the frame a knock given with the launch lands on (both start at
// the mover's clock + 1, 0xC32860 and 0xC326E2). The begin is run at that frame's start, 16(F+1): between frames the clock
// stands at the last frame's end, and a begin there would put the instance's timers a millisecond before the frame's own.
// Each body begins its own in its own turn, so the order of the entities' begins stays the frames' order (a made entity's
// launches begin in its frame: Symmetra's exit pad reads its entrance's link, which the entrance's begin writes first).
func (c *Component) StartLaunched() {
	if c.running || !c.ranFrame {
		return
	}
	c.deferRuns = 0
	was := c.Now
	c.Now = max(c.Now, (c.Frame+1)*c.FrameMS)
	for _, inst := range c.instances.list() {
		if (inst.Launched || inst.beginNext) && !inst.Updated && !inst.Stopped && inst.Initialized {
			if got, ok := c.instances.get(inst.ID); ok && got == inst {
				inst.Update()
			}
		}
	}
	for c.runDeferred() {
	}
	c.Now = was
}

// play hands a launch to an instance: its EntryPlayScript entries that run on the server and that it takes (its section's,
// takesEntry) get it at now.
func (c *Component) play(inst *Instance, d Delivery) {
	for _, node := range inst.Graph.Nodes {
		if node.Class == playEntryClass && !node.ClientOnly && inst.takesEntry(node) {
			c.post(inst, node, d)
		}
	}
}

// Stop is StopScript on any instance, root or child, however it was made: every state of it ends with no plug followed and
// nothing more of it runs; a root goes from the component at once, a child stays, stopped, and its SubScript state is
// finished. Stock 0x1b92c30 (called by the StopScript action 0x1b6c8f0 for its own or the named instance) has no test of the
// instance's kind: it clears instance flag 0x400, posts a kind-7 (stop) event for the instance id at the given time (-1 = the
// component's now, +0x1e0) and sets instance flag 0x100. So a mode graph's child that stops itself ends (Elimination 0xD42 at
// 0xD0B pos 98, Yeti Hunter 0x12A9 at 0x112A pos 58: their SubScript states finish and the spawn rooms open), and so does a
// root: the hero root "logic" graph 0x8B6 (launched by 0x10CF n42) stops itself at n11 when its controller is not a bot (n10),
// so a human player's body does not keep running the bot controller.
func (c *Component) Stop(inst *Instance) bool {
	if inst == nil || inst.Stopped {
		return false
	}
	if inst.Parent == nil {
		c.Destroy(inst)
		return true
	}
	inst.Teardown = true
	for _, below := range c.instances.list() {
		if below.Parent == inst {
			c.Destroy(below)
		}
	}
	for _, state := range inst.stateAt { // the stop 0x1B95240 aborts them in m_states index order
		if state != nil {
			state.End(false)
		}
	}
	inst.Stopped = true
	inst.setQueue(nil)
	// the parent's state is told only while it is on and in the begin the child was made in (0x1B95240: +0x44 against the
	// child's +0x30), and only a SubScript (vt+0x10) acts on it (0x1BA1FF0, ChildHolder)
	if parentState := inst.Parent.MadeState(inst.ParentState); parentState != nil && parentState.Active &&
		parentState.Counter == inst.ParentCounter {
		if holder, ok := parentState.H.(ChildHolder); ok {
			holder.ChildStopped(inst)
		}
	}
	return true
}

// ChildHolder is a state that runs a child instance (a SubScript), told of its child's stop: the client's 0x1BA1FF0 lets go of
// the child when it is the one the state holds (+0x1C8) and then finishes the state, unless its node says the state continues
// after its child ends (m_continueStateAfterSubScriptEnds, +0x109).
type ChildHolder interface{ ChildStopped(child *Instance) }
