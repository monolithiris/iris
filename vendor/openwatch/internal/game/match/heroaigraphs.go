// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
)

type heroModeGraphs struct {
	point uint32
	slot  string
	roots []*runtime.Instance
}

type heroControlNavigation struct {
	madeHost
	p *Player
}

type heroEscortNavigation struct {
	madeHost
	p *Player
}

func (m *Match) heroAINavigation(p *Player) driver.AINavigation {
	host := madeHost{m}
	if p.bot.fill && !p.npc() && m.waves == nil && !m.maps.FreeForAll && m.modeFromGraph() {
		switch m.maps.ModeGUID {
		case guidname.ModeControl:
			return heroControlNavigation{host, p}
		case guidname.ModeEscort, guidname.ModeHybrid:
			return heroEscortNavigation{host, p}
		}
	}
	return host
}

func (h heroEscortNavigation) SquadPayload(controller uint32) (uint32, bool) {
	m := h.m
	if controller != h.p.entity || !m.controlReleased() || m.objects == nil {
		return 0, false
	}
	if defend, ok := m.sideTeam(gamehost.SideDefend); !ok || h.p.team != defend {
		return 0, false
	}
	for _, cart := range m.objects.Runners {
		if cart.Gone || !cart.Routed() || cart.Comp.Running(0x1225) == nil {
			continue
		}
		// 0x1225 UID 199 holds #699 after activation. UID 608 gives the cart's entity while it is held.
		if active := cart.Comp.EntityVar(699, false); active != nil && expr.Truthy(active.Value()) {
			return cart.Entity(), true
		}
	}
	return 0, false
}

func (h heroControlNavigation) ControlObjective(controller uint32) (driver.AIControlObjective, bool) {
	m := h.m
	if controller != h.p.entity || !m.controlReleased() || m.objects == nil {
		return driver.AIControlObjective{}, false
	}
	point, ok := m.modeRoundPoint()
	if !ok {
		return driver.AIControlObjective{}, false
	}
	r := m.objects.Runner(point)
	if r == nil || r.Gone || r.SwitchedOff() {
		return driver.AIControlObjective{}, false
	}
	center := r.Position
	if len(r.Area) > 0 {
		center = r.Area[0].Centre
	}
	const (
		owner     = 0x1332 // 0xEC2 n164-n166: team that holds the round point
		capTeam   = 0x62   // 0x0E8E: team currently capturing
		contested = 0x2690 // 0x0E8E n34
		capturing = 0x2694 // 0x0E8E n39
	)
	team := expr.ToInt(m.modeVar(owner), -1)
	attacking := expr.ToInt(r.Var(capTeam), -1)
	underAttack := expr.Truthy(r.Var(contested)) || expr.Truthy(r.Var(capturing)) && attacking >= 0 && attacking != team
	return driver.AIControlObjective{Point: point, Center: vec3Of(center), Team: team, UnderAttack: underAttack}, true
}

func (h heroControlNavigation) OnControlPoint(point, body uint32) bool {
	r := h.m.objects.Runner(point)
	at, _, ok := h.Stand(body)
	return ok && r != nil && r.Inside([3]float64{at.X, at.Y, at.Z})
}

func (m *Match) syncHeroModeGraphs(p *Player, br *botBrain) {
	if !p.bot.fill || p.npc() || m.waves != nil || m.maps.FreeForAll {
		return
	}
	var point uint32
	slot := ""
	if host, ok := br.script.World.AI.Navigation.(heroControlNavigation); ok {
		if objective, active := host.ControlObjective(p.entity); active {
			point = objective.Point
			// 0x0456 n6 compares its team's number with the point owner's number.
			slot = "m_attackControlBehaviors"
			if objective.Team == p.team {
				slot = "m_defendControlBehaviors"
			}
		}
	} else if m.maps.ModeGUID == guidname.ModeSkirmish && m.modeFromGraph() && m.controlReleased() {
		slot = "m_skirmishBehaviors"
	}
	state := &br.modeGraphs
	if state.point == point && state.slot == slot {
		return
	}
	comp := br.script.Comp
	for _, inst := range state.roots {
		comp.Stop(inst)
	}
	*state = heroModeGraphs{point: point, slot: slot}
	if slot == "" {
		return
	}
	graphs, globals := m.deps.Graphs.AIBehaviorGraphs(m.heroAIDefinition(p), slot)
	for _, value := range runtime.SchemaValues(globals, comp.Warn(), comp.Names(), nil) {
		comp.Set(value.ID, value.Value)
	}
	for _, entry := range graphs {
		g := m.deps.Graphs.Graph(entry.Graph)
		if g == nil || comp.Running(entry.Graph) != nil {
			continue
		}
		if inst := comp.Launch(runtime.Launch{
			Graph: g, Schema: entities.Overrides(entry, comp.Warn(), comp.Names()), Sender: p.entity, ServerRun: true,
		}); inst != nil {
			state.roots = append(state.roots, inst)
		}
	}
}
