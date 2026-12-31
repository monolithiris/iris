// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// Body graph actions run inside a command's script update. Deferring their
// respawn avoids retiring that component while it is executing an action.
type bodySpawns struct {
	bodyRespawns []nodes.RespawnRequest
	revived      []revivedBody // this tick's resurrections in a mission that replaced the body (revivedComponent)
}

// revivedBody is a mission player's body that a resurrection replaced, and the player whose new body stands for it until the
// tick's end (revivedComponent).
type revivedBody struct {
	p         *Player
	old, body uint32
}

// revivedComponent is the statescript of the new body that stands for an old body a mission's resurrection replaced in this
// tick, nil for any other entity. Retail resurrects the body that died (Respawn with m_isResurrection), so what the graph does
// after its Respawn action acts on the living body: the team body scripts play 0x0EC6 on their owner next (0x0F45 n5 -> n4 ->
// n48, 0x0D29 n6 -> n5 -> n58, 0x194F n5 -> n4 -> n48), a PhaseOut under a 2.25 s Wait and a 1.5 s MovementMod of speed 0. The
// server makes a new body for a mission's revive (controllerRespawn), while that graph's actions still run on the old one and
// name it; a launch on it reached no statescript and the revived player could be hurt at once. Every graph that names the old
// body in that tick gets the new one (componentOf), an enemy graph that still holds the corpse's id too: in retail the old
// body is the living body, so that graph's ApplyStatus or PlayScript lands on it there as well.
func (m *Match) revivedComponent(entity uint32) *runtime.Component {
	for _, r := range m.revived {
		if r.old == entity && !r.p.gone && r.p.body == r.body && r.p.bodyScript != nil {
			return r.p.bodyScript.Comp
		}
	}
	return nil
}

// forwardRevived gives the new body of a mission's resurrection every game message the replaced body's statescript is sent
// from now on. Retail resurrects the body that died, and the graph that ran the Respawn goes on to tell that body: a dead
// player's own body script answers Mercy's Resurrect (0x00CA n22 -> n25 sends 0x686 to him; the n20 Respawn way is for
// STUConfigVarIsGameModeLegacy, false on this client) with its Respawn and then 0x67 and 0x6B to itself (0x0C8E n3 ->
// n4 -> n12 -> n13 -> n14; the team body scripts 0x0D29 n10 -> n13 -> n14 -> n15, 0x0F45 and 0x194F n9 -> n12 -> n13 -> n14), on
// which his 0x01C7 n34 -> n32 plays 0x00CB, a PhaseOut under a 2.25 s Wait. The server makes a new body for a mission's revive
// (controllerRespawn), so those messages reached the old statescript, released and run no more, and the revived player could be
// hurt at once.
func (m *Match) forwardRevived(old *driver.BodyScript, p *Player) {
	if old == nil || p.bodyScript == nil || old == p.bodyScript {
		return
	}
	body, script := p.body, p.bodyScript
	old.Comp.Mirror = func(uint64) *runtime.Component {
		if p.gone || p.body != body || p.bodyScript != script {
			return nil
		}
		return script.Comp
	}
}

func (m *Match) queueBodyRespawn(r nodes.RespawnRequest) {
	r.Targets = slices.Clone(r.Targets)
	m.bodyRespawns = append(m.bodyRespawns, r)
}

func (m *Match) applyBodyRespawns() {
	requests := m.bodyRespawns
	m.bodyRespawns = nil
	for _, request := range requests {
		for _, target := range request.Targets {
			if p := m.bodyOwner(target); p != nil && !p.gone && p.hasBody && m.combat.IsDead(p) {
				m.controllerRespawn(p, request)
				continue
			}
			if target == request.Controller {
				m.applyBotRespawn(target, request)
			}
		}
	}
}

func (m *Match) applyBotRespawn(target uint32, request nodes.RespawnRequest) {
	for _, b := range m.bots {
		if b.Entity != target || !b.Dead {
			continue
		}
		if request.InPlace {
			m.combat.RespawnBot(b, &b.Position, &b.Yaw)
			return
		}
		var position *[3]float64
		if request.HasPosition {
			position = &[3]float64{request.Position.X, request.Position.Y, request.Position.Z}
		} else if place, ok := m.entityPlace(request.Point); ok {
			position = &place
		}
		var yaw *float64
		if request.HasYaw {
			units := float64(wrapYaw(int(math.RoundToEven(request.Yaw * 65536 / 360))))
			yaw = &units
		}
		m.combat.RespawnBot(b, position, yaw)
		return
	}
}

type retainedBodyVar struct {
	graph  int
	target expr.VarRef
	value  expr.Value
}

// Keep a live pet's body variable and the values set with it. For example, 0x1571 n70
// stores the entrance and n114 marks it active. The new body needs both to cancel it.
func (m *Match) retainPetState(p *Player, old uint32) []retainedBodyVar {
	if p.bodyScript == nil || m.made.Len() == 0 {
		return nil
	}
	var kept []retainedBodyVar
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph == nil || inst.Stopped || inst.Scope {
			continue
		}
		for _, node := range inst.Graph.Nodes {
			if node.Class != "STUStatescriptActionSpawnPet" {
				continue
			}
			target, ok := expr.Lvalue(node.Field("m_outSpawnedPet"))
			if !ok || target.Scope != expr.EntityScope {
				continue
			}
			v := inst.Comp.EntityVar(target.ID, false)
			if v == nil {
				continue
			}
			pet := m.made.Get(expr.ToEntity(v.Base()))
			if pet == nil || pet.Master != p.entity || pet.Maker != old || pet.Died() || pet.Gone() {
				continue
			}
			kept = append(kept, retainedBodyVar{inst.Graph.Index, target, v.Base()})
			for _, link := range node.Links("m_outPlug") {
				set := inst.Graph.Node(link.Pos)
				if set == nil || set.Class != "STUStatescriptActionSetVar" {
					continue
				}
				if ref, ok := expr.Lvalue(set.Field("m_out_Var")); ok {
					if val := inst.FindVar(ref.Scope, ref.ID, false); val != nil && val.Base() != nil {
						kept = append(kept, retainedBodyVar{inst.Graph.Index, ref, val.Base()})
					}
				}
			}
		}
	}
	return kept
}

func (m *Match) retainRevivedState(p *Player) []retainedBodyVar {
	if m.waves == nil || p.bodyScript == nil {
		return nil
	}
	c := p.bodyScript.Comp
	// An in-place resurrection makes the original pawn alive before its graph
	// continues. Process those conditions before replacing its network identity.
	// 0x1DE is the engine's dead flag (combat.deadVar), shared by all body graphs.
	c.Set(0x1DE, false)
	for _, inst := range c.Instances() {
		inst.Update()
	}
	var kept []retainedBodyVar
	for _, binding := range m.waves.host.RespawnVars {
		if inst := c.Running(binding.Graph); inst != nil {
			if v := inst.FindVar(expr.InstanceScope, binding.ID, false); v != nil {
				kept = append(kept, retainedBodyVar{binding.Graph, expr.VarRef{Scope: expr.InstanceScope, ID: binding.ID}, v.Value()})
			}
		}
	}
	return kept
}

func restoreBodyState(p *Player, kept []retainedBodyVar) {
	if p.bodyScript == nil {
		return
	}
	for _, value := range kept {
		if inst := p.bodyScript.Comp.Running(value.graph); inst != nil {
			inst.Write(value.target, true, value.value)
		}
	}
}
