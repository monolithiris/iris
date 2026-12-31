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

// The two classes whose purpose is the engine's book of who did what to whom: the push credit (STUStatescriptActionAddCGLogicCombatEvent) and the effect
// link (STUStatescriptStateAssist). The client builds neither as more than its generic action or plain state, so what they mean is the
// server's. After commit c6a7e5c6 (nodes/pushes.go pushCredit, nodes/effect_links.go).

// PushRecord is what an STUStatescriptActionAddCGLogicCombatEvent action says of a push: who was pushed and by whom, along which direction and by which
// ability.
type PushRecord struct {
	Victim, Instigator uint32
	Direction          expr.Vec3
	// Loadout is the ability (m_loadout) the push belongs to, 0 when the node names none.
	Loadout uint64
	// Source is the entity whose graph ran the action.
	Source uint32
	// Tags are the knock's package's ModifyHealth tags (an explosion's or a damage package's): a fall in the push window is
	// a killing blow with them, as Eliminated tells the killer (Pharah's 0x7B reads Concussive Blast's 0x657 from #7287).
	Tags []uint64
}

// PushWorld is a world that keeps who pushed whom: the engine's credit for a death that follows a push.
type PushWorld interface {
	PushCredit(p PushRecord)
}

// pushCredit is STUStatescriptActionAddCGLogicCombatEvent: the entity m_victimBodyID was pushed by m_attackerBodyID, along m_direction, by the ability m_loadout.
// MEASURED (graph cache d31): 4 uses (0x00F8 n4, 0x096A n91, 0x0D07 n68, 0x1513 n49), each beside the FF3471E9 movement action
// that does the pushing (the mine's blast, the coach gun, the aura-applied handler whose instigator is the message's sender), and
// nothing else reads its values, so it is the credit the engine keeps for "the last enemy that pushed the victim" (kill-feed.md
// 24.4). HYPOTHESIS (gap-graph-damage) for that reading; refuted by a retail environmental kill after such a push credited to nobody. The enum
// m_combatEventType (2 in every use), the scalar m_totalDamage (0) and the flag m_wasCrit (false) are not read. Then m_outPlug.
func pushCredit(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if world, ok := inst.Comp.World.(PushWorld); ok {
		record := PushRecord{
			Victim:     expr.ToEntity(inst.EvalFieldOf(node.Class, node.Fields, "m_victimBodyID", nil, false)),
			Instigator: expr.ToEntity(inst.EvalFieldOf(node.Class, node.Fields, "m_attackerBodyID", nil, false)),
			Source:     inst.Comp.Entity,
		}
		if v, isVec := inst.EvalFieldOf(node.Class, node.Fields, "m_direction", nil, false).(expr.Vec3); isVec {
			record.Direction = v
		}
		if a, isAsset := inst.EvalFieldOf(node.Class, node.Fields, "m_loadout", nil, false).(expr.Asset); isAsset {
			record.Loadout = a.GUID
		}
		if expr.ValidEntity(record.Victim) {
			world.PushCredit(record)
		}
	}
	return noOp(inst, node, caller)
}

// EffectLink is one link of an effect link state as the world is told it.
type EffectLink struct {
	// Source is the entity whose graph holds the state; Credit the entity credited (the graph's own entity when none is named).
	Source, Credit uint32
	// Target is the linked entity.
	Target uint32
	// Kind is m_assistType (1 damage over time, 2 healing, 3 a plain link: HYPOTHESIS, gap-graph-damage), Seconds m_lingerDelay, Tags the ModifyHealth
	// tags m_assistTags names.
	Kind    int
	Seconds float64
	Tags    []uint64
	// Key names the state: the instance, the state and its activation counter.
	Key [3]int
}

// EffectLinkWorld is a world whose engine keeps the links of the effect link states: on is true when a link begins and false
// when its state ends.
type EffectLinkWorld interface {
	EffectLink(link EffectLink, on bool)
}

// effectLink is the effect link (STUStatescriptStateAssist): a state the client builds as its shared plain state (in the node
// factory's table: it has no client code). Its fields are the entities it links (m_targets; the graph's own entity when it names
// none), the entity credited (m_assister), a duration m_lingerDelay in seconds, ModifyHealth tags m_assistTags, a loadout m_loadout and
// a kind m_assistType. MEASURED (graph cache d31): 35 uses in 32 graphs, 19 of kind 2 with no duration (under a ModifyHealth
// state's subgraph plug: 0x11B9 n6, 0x1B2D n4, the credit the sender of the aura's message), 15 of kind 1 (the burning statuses
// 0x0176 n47, 0x0B1F n41, 0x1DBC n49 among them, mostly 3 s, the tag 0x0D80000000002456), one of kind 3 (the status script
// 0x02D1 n1, for its Wait). HYPOTHESIS (gap-graph-damage) for the meaning:
// while the state is on the credited entity is linked to each target, and the world is told at its begin and its end, so that
// the combat can keep it for the duration after (combat.Links).
type effectLink struct {
	runtime.Base
	held []EffectLink
}

func (e *effectLink) OnEnter() {
	world, ok := e.Inst.Comp.World.(EffectLinkWorld)
	if !ok {
		return
	}
	self := e.Inst.Comp.Entity
	credit := self
	if cfg := e.Field("m_assister"); cfg != nil {
		v := expr.ToEntity(e.Evaluate(cfg, false))
		if !expr.ValidEntity(v) {
			return // a credit that names nobody links nobody
		}
		credit = v
	}
	targets := []uint32{self}
	if cfg := e.Field("m_targets"); cfg != nil {
		targets = entitiesOf(e.EvaluateRef(cfg, false))
	}
	link := EffectLink{Source: self, Credit: credit, Kind: data.Int(e.Field("m_assistType")), Key: [3]int{e.Inst.ID, e.Index, e.Counter}}
	if cfg := e.Field("m_lingerDelay"); cfg != nil {
		link.Seconds = expr.Float(e.Evaluate(cfg, false))
	}
	for _, tag := range data.Lst(e.Field("m_assistTags")) {
		if id := data.GUID(data.Obj(data.Obj(tag)["m_modifyHealthTag"])["m_identifier"]); id != 0 {
			link.Tags = append(link.Tags, id)
		}
	}
	e.held = e.held[:0]
	for _, target := range targets {
		l := link
		l.Target = target
		e.held = append(e.held, l)
		world.EffectLink(l, true)
	}
}

func (e *effectLink) OnEnd(bool) {
	held := slices.Clone(e.held)
	e.held = nil
	if world, ok := e.Inst.Comp.World.(EffectLinkWorld); ok {
		for _, l := range held {
			world.EffectLink(l, false)
		}
	}
}

// displaced is STUStatescriptActionSetKnockerback {m_target, m_knockerback, m_loadout}: besides the order it gives (orders.go), the entity m_target
// was moved by the entity m_knockerback with its ability m_loadout, the credit of a fall after it. It runs first in the
// graphs a displacing ability launches on what it moves (Rising Uppercut's 0E7D, Rocket Punch's 0D07, a hook's, a shield
// bash's, a charge's), each with m_target owner() and m_knockerback the launcher. INFERRED (glorp-doom's nodes.displaced, not
// game-checked): the moved body keeps its displacer, as the retail game credits a fall to the last push. A node whose
// target is what the ability makes (a projectile) records a push on an entity no world kill reads.
func displaced(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if world, ok := inst.Comp.World.(PushWorld); ok {
		record := PushRecord{
			Victim:     expr.ToEntity(inst.EvalFieldOf(node.Class, node.Fields, "m_target", nil, false)),
			Instigator: expr.ToEntity(inst.EvalFieldOf(node.Class, node.Fields, "m_knockerback", nil, false)),
			Source:     inst.Comp.Entity,
		}
		if a, isAsset := inst.EvalFieldOf(node.Class, node.Fields, "m_loadout", nil, false).(expr.Asset); isAsset {
			record.Loadout = a.GUID
		}
		if expr.ValidEntity(record.Victim) && expr.ValidEntity(record.Instigator) && record.Victim != record.Instigator {
			world.PushCredit(record)
		}
	}
	return order(inst, node, caller)
}

func registerCredits(r *runtime.Registry) {
	r.Handler(pushCredit, "STUStatescriptActionAddCGLogicCombatEvent")
	r.Handler(displaced, displacedClass)
	r.State(func(s *runtime.State) runtime.Hooks { return &effectLink{Base: runtime.Base{State: s}} }, "STUStatescriptStateAssist")
}
