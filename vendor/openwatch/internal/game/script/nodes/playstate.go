// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"fmt"
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// STUStatescriptStatePlayScript is the PlayScript action (launch.go) as a state: it plays a script (m_script, or
// m_graphWithOverridesHandle, a graph with schema values) with m_params on m_targets. 60 nodes of 41 graphs use it, among them
// Lucioball's mode controller 0xFC3 pos 42 (it launches the spawn manager 0x1012), the coalescence graph 0x1007 pos 22 and 23
// (effects on each tracked target), the payload 0x1225 and scripts of the bodies. The for-each of the end sequence
// (endsequence.go) plays by the same code.
//
// The client's own class is not a stub: its begin clears +0x298 (the script it last
// launched) and +0x2a0 (the handle of that launch, -1); slot 28 evaluates m_graphWithOverridesHandle (+0xf8) and, when it differs
// from +0x298, releases the old handle and launches the new script; its end releases the handle at
// +0x2a0, so the play stops when the state ends (the server does this; the live session where an effect outlasted the beam
// is not explained by this class). Slot 18 counts the live entries of the list +0x1c8 (count
// +0x1d0) and, when none is left, tests m_continueStateAfterChildrenStop (+0x108) and finishes the state; slots 52 and 53
// follow m_onAbortPlug (+0x120) and m_onAllStoppedPlug (+0x128). Child completion is observed below: with m_continueStateAfterChildrenStop true
// timer 1 follows m_onAllStoppedPlug, otherwise it requests the state's normal finish. The update's graph change also releases the old
// plays before launching the new graph (D4C15C..D4C1D7). The externally invoked slot-52/53 callbacks remain unmodelled.
// HYPOTHESIS: the state plays with the policy "another instance" (the state has no policy field; the for-each's body does the
// same, and no graph begins the state twice while it is on). While it is on it follows its targets as ApplyAura (auras.go)
// follows its list: an entity that joins m_targets gets the script, one that leaves has its play destroyed. The data needs
// it: Symmetra's entrance 0x157D n42 plays the teleport 0x15F5 on m_targets #375, the list its TrackTargets n1 keeps of the
// allies within 1.5 m, and the state begins with n1, before any ally steps on the pad; read once, nobody stepping on later was
// ever teleported (lv8). The coalescence 0x1007 n22/n23 play on the targets she tracks the same way.
// Not modelled: an m_graphWithOverridesHandle that is a variable of the parent's schema (0x19C7 pos 93, 0x1CA3, 0x1CEE, 0x1CF2 and
// 0x1D06: it has no value here, so nothing plays); m_onAllStoppedPlug beyond the above (four small graphs link it to a StopScript;
// HYPOTHESIS that it fires at the end of the played script, refuted by a graph that needs it earlier); m_persistent and
// m_continueStateAfterChildrenStop are 0 in all 60.
const playStateClass = stuname.STUStatescriptStatePlayScript

func registerPlayState(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &playState{Base: runtime.Base{State: s}} }, playStateClass)
}

// playState plays its script when it begins, in a world that runs launches (as the action does) or, in a for-each
// element's scope, in a world that knows its entities (the end of a match's steps on the mode entity, endsequence.go, which
// launches on its own entity only), and destroys what it made when it ends. A node the server does not run (client-only) is not begun at all.
type playState struct {
	runtime.Base
	made    []launched
	follows bool // it runs in a world that launches, so it follows m_targets while on
	// refreshing / again: a launch can change a variable the targets read and call DependencyChanged back while refresh runs;
	// the nested call only asks for another pass, so no launch is made twice and none is dropped from made (s151b).
	refreshing, again  bool
	completionNotified bool
	graphIndex         int
}

var _ runtime.Releaser = (*playState)(nil)

// Release implements runtime.Releaser: the state's entity goes while the state is on (Immortality Field 0x29A9 shot down:
// it dies and goes with 1762 n14 on), so what it plays on the other entities goes with it, as the client's end of the state
// releases its launch handle. Without it the field's 0x1763 (its StateUnkillable floor and effects) stayed on a
// teammate until his body went (s151: an enemy Bastion held at 30 of 300 for three minutes).
func (p *playState) Release() {
	releasePlay(p.made)
	p.made, p.follows = nil, false
}

// OnBegin ends what an earlier activation still plays before it plays anew.
func (p *playState) OnBegin() {
	releasePlay(p.made)
	p.made, p.follows = nil, false
	p.completionNotified = false
	p.graphIndex = graph.NoGraph
	if _, ok := p.Inst.Comp.World.(Launcher); ok {
		p.follows = true
		p.refresh()
	} else if p.Inst.Scope && knowsEntities(p.Inst) {
		p.made = playOn(p.Inst, p.Node, func(cfg any) expr.Value { return p.Inst.Evaluate(cfg, nil) })
	}
	p.Ticks()
}

// DependencyChanged re-reads the selected graph and its targets.
func (p *playState) DependencyChanged() {
	if p.follows {
		p.refresh()
	}
}

// EndPlug: the class's slot 53 follows m_onAllStoppedPlug (node +0x128) at a finish, its slot 52
// m_onAbortPlug (+0x120) at an abort; the class has no m_onFinishedPlug.
func (p *playState) EndPlug(finished bool) string {
	if finished {
		return "m_onAllStoppedPlug"
	}
	return "m_onAbortPlug"
}

func (p *playState) OnEnd(finished bool) {
	releasePlay(p.made)
	p.made, p.follows = nil, false
	p.completionNotified = false
}

// Tick models the native completion notification after a launched child ends.
// An empty target list that has not launched anything is still waiting for its
// first target; it is not a completed launch. Completion is notified once until
// another child is launched.
func (p *playState) Tick() {
	p.Base.Tick() // native-dependent fields re-check; variable writes notify directly
	if p.completionNotified || len(p.made) == 0 {
		return
	}
	for _, child := range p.made {
		if child.comp.Instance(child.inst.ID) == child.inst && !child.inst.Stopped {
			return
		}
	}
	p.completionNotified = true
	if expr.Truthy(p.Evaluate(p.Field("m_continueStateAfterChildrenStop"), false)) {
		p.Inst.Follow(p.Node, "m_onAllStoppedPlug", p.State)
	} else {
		p.RequestFinish(0)
	}
}

// refresh plays the script on each entity that joined m_targets and destroys the play on each that left; a play that ended
// by itself on an entity still in the list is not made again.
func (p *playState) refresh() {
	if p.refreshing {
		p.again = true
		return
	}
	p.refreshing = true
	defer func() { p.refreshing = false }()
	for pass := 0; pass < 8; pass++ {
		p.again = false
		p.refreshOnce()
		if !p.again || !p.follows {
			return
		}
	}
}

func (p *playState) refreshOnce() {
	index, schema, valid := launchGraphIn(p.Node, func(cfg any) expr.Value { return p.Evaluate(cfg, true) })
	if !valid {
		index = graph.NoGraph
	}
	if index != p.graphIndex {
		releasePlay(p.made)
		p.made = nil
		p.graphIndex = index
		p.completionNotified = false
	}
	if !valid {
		return
	}
	wanted := entitiesOf(p.EvalFieldRef("m_targets", true))
	kept := p.made[:0:0]
	for _, m := range p.made {
		if slices.Contains(wanted, m.entity) {
			kept = append(kept, m)
		} else {
			releasePlay([]launched{m})
		}
	}
	var joined []uint32
	for _, id := range wanted {
		if !slices.ContainsFunc(kept, func(m launched) bool { return m.entity == id }) && !slices.Contains(joined, id) {
			joined = append(joined, id)
		}
	}
	p.made = kept
	if len(joined) > 0 {
		got := playTargetsWithGraph(p.Inst, p.Node, func(cfg any) expr.Value { return p.Inst.Evaluate(cfg, nil) }, joined, index, schema)
		if !p.follows { // the state ended or was released during the launch: what it just made goes too
			releasePlay(got)
			return
		}
		p.made = append(p.made, got...)
		if len(got) > 0 {
			p.completionNotified = false
		}
	}
}

// launched is an instance a play made on an entity, on the component that runs it.
type launched struct {
	entity uint32
	comp   *runtime.Component
	inst   *runtime.Instance
}

// playOn plays a node's script with its parameters on each of its targets, sent by this instance's entity. The fields are read by
// evaluate, because a for-each reads them in the scope of its element.
func playOn(inst *runtime.Instance, node *graph.Node, evaluate func(cfg any) expr.Value) []launched {
	return playTargets(inst, node, evaluate, entitiesOf(inst.EvalFieldOf(node.Class, node.Fields, "m_targets", nil, true)))
}

// playTargets launches the script a play node names on each of the targets, as playOn.
func playTargets(inst *runtime.Instance, node *graph.Node, evaluate func(cfg any) expr.Value, targets []uint32) []launched {
	index, schema, ok := launchGraphIn(node, evaluate)
	if !ok {
		return nil
	}
	return playTargetsWithGraph(inst, node, evaluate, targets, index, schema)
}

func playTargetsWithGraph(inst *runtime.Instance, node *graph.Node, evaluate func(cfg any) expr.Value, targets []uint32, index int, schema []runtime.VarValue) []launched {
	g := inst.Comp.Graphs().Graph(index)
	if g == nil {
		inst.Comp.Warn().Once(fmt.Sprintf("play%d", index), "PlayScript graph %04X is not in the data", index)
		runtime.CensusLackedGraph(node.Class, index)
		return nil
	}
	l := runtime.Launch{
		Graph: g, Policy: runtime.LaunchAnother, Schema: schema, Params: messageParamsIn(node, evaluate),
		Sender: inst.Comp.Entity, Instigator: instigatorOf(inst, node),
		FromAura: inst.FromAura(),
	}
	var made []launched
	for _, target := range targets {
		comp := componentOn(inst, target)
		if comp == nil {
			inst.Comp.Warn().Once(fmt.Sprintf("playon%04X", index), "PlayScript of graph %04X on %08X, which runs no statescript here",
				index, target)
			continue
		}
		if made1 := comp.Launch(launchFor(l, target, comp)); made1 != nil {
			made = append(made, launched{entity: target, comp: comp, inst: made1})
		}
	}
	return made
}

// releasePlay destroys the instances a play made that still exist: one can have ended, and its id be another's, since.
func releasePlay(made []launched) {
	for _, m := range made {
		if m.comp.Instance(m.inst.ID) == m.inst {
			m.comp.Destroy(m.inst)
		}
	}
}

// componentOn is the component a play on an entity runs on: the world's (Launcher), else the instance's own for its own entity.
func componentOn(inst *runtime.Instance, entity uint32) *runtime.Component {
	if l, ok := inst.Comp.World.(Launcher); ok {
		return l.LaunchOn(entity)
	}
	if entity == inst.Comp.Entity {
		return inst.Comp
	}
	return nil
}
