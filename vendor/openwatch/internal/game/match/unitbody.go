// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// unitStanceVar is the stance a unit's graphs give its body when its controller is an AI (0xE75 n36 -> n12, 0xE54 n45, 0x1231 n31, 0x14D1
// n12): its death clip is found by it (0xE20 n74). A unit's body a player or a bot has takes it too.
const unitStanceVar = 9956

func setUnitStance(comp *runtime.Component) {
	for _, inst := range comp.Instances() {
		for _, node := range inst.Graph.Nodes {
			if node == nil {
				continue
			}
			if v, ok := expr.Lvalue(node.Fields["m_out_Var"]); ok && v.ID == unitStanceVar && v.Scope == expr.EntityScope {
				inst.RunNode(node, nil)
			}
		}
	}
}

// outlineGraph draws a body's outline on the clients, blue for their team's. A hero's body starts it from heroBodyGraph (n179) and the
// Tutorial's robots list it; a unit's body has it from nowhere, as a mission's is never a player's teammate.
const (
	outlineGraph  = 0x2206
	heroBodyGraph = 0x1CF
)

func (m *Match) outlineUnit(comp *runtime.Component, body uint32) {
	if g := m.deps.Graphs.Graph(outlineGraph); g != nil && comp.Running(heroBodyGraph) == nil && comp.Running(outlineGraph) == nil {
		comp.Launch(runtime.Launch{Graph: g, Sender: body})
	}
}

// unitOthers is othersOf for the body of a unit a bot plays: its graphs read their AI controller's variables (0xE75 n2 and 0xE54 n1 the
// combat stance #9705, 0x1034 n8 the melee's #12299), which is the bot's brain. An Assassin bodyguard's reads none: her AI has her
// teleport to a foe anywhere (0x13C3 n31), away from her charge.
func (m *Match) unitOthers(p *Player) func(uint32) *runtime.Component {
	stays := p.bot.pocket && !p.bot.roams && p.hero.GUID == guidname.HeroAssassin
	return func(entity uint32) *runtime.Component {
		if entity != p.entity || stays {
			return m.othersOf(entity)
		}
		if br := p.bot.brain; br != nil && br.script != nil && !br.script.Retired() {
			return br.script.Comp
		}
		return nil
	}
}
