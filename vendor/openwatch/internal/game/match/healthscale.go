// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroes"
	"openwatch/internal/game/pools"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/rulesets"
	"openwatch/internal/game/stu/stuname"
)

// codeValueClasses are the states that hand the engine code values (nodes/codevalues.go).
var codeValueClasses = map[string]bool{stuname.STUStatescriptStateForCodeSynced: true, stuname.STUStatescriptStateForCodeUnsynced: true, stuname.STUStatescriptStateForProbe: true}

// rulesContext answers a graph's entity variables with the ruleset values of the hero (a key with a value for the hero is a
// variable that names itself, driver.BodyWorld.EntityVar) and nothing else.
type rulesContext struct {
	expr.BaseContext
	rules      *rulesets.Table
	hero, mode uint64
}

func (c rulesContext) Var(scope, id int) expr.Value {
	if scope != expr.EntityScope {
		return nil
	}
	return c.rules.Default(id, c.hero, c.mode)
}

func (c rulesContext) Ruleset(key int) expr.Value { return c.rules.Default(key, c.hero, c.mode) }

// codeValueOf is the value graph g's code value states hand the engine under identifier, evaluated against the rules of the
// hero; false when no state of g hands it.
func codeValueOf(g *graph.Graph, identifier uint64, ctx expr.Context) (expr.Value, bool) {
	if g == nil {
		return nil, false
	}
	for _, n := range g.Nodes {
		if !codeValueClasses[n.Class] {
			continue
		}
		for _, item := range data.Lst(n.Fields["m_values"]) {
			entry, ok := item.(data.Object)
			if ok && data.GUID(entry["m_identifier"]) == identifier {
				return expr.Evaluate(entry["m_value"], ctx), true
			}
		}
	}
	return nil, false
}

// healthScale is the health scale of the player's body: 0033's guidname.IdentifierHealthScaleCode under the player's rules (rulesFor); 1 with
// no data or a value that is no positive number.
func (m *Match) healthScale(p *Player) float64 {
	if m.deps.Graphs == nil {
		return 1
	}
	rules := m.rulesFor(p)
	if rules == nil {
		return 1
	}
	ctx := rulesContext{BaseContext: expr.BaseContext{N: m.deps.Names}, rules: rules, hero: p.hero.GUID, mode: m.maps.ModeGUID}
	v, ok := codeValueOf(m.deps.Graphs.Graph(pools.BodyGraph), guidname.IdentifierHealthScaleCode, ctx)
	if !ok || v == nil {
		return 1
	}
	if s := expr.Float(v); s > 0 {
		return s
	}
	return 1
}

// healthScaleOf is the health scale of an entity: a hero body's from its player's rules, and a made entity's, the body its player drives (D.Va's
// mech) among them, its master's. A made entity that runs 0033 and is no hero's body has the scale 0033 hands for it: 1, as no rule sets
// its 0x2537 (Torbjörn's turret); so has a unit without 0033 (Player.pools). False for an entity no player has. INFERRED for a driven body: its 0033 reads the 0x2537 of the team's
// m_allHeroBodyVars, as the player's own body does.
func (m *Match) healthScaleOf(entity uint32) (expr.Value, bool) {
	if p := m.playerByEntity(entity); p != nil {
		if _, own := m.deps.Pools.Hero(p.hero.GUID); !own && p.hero.NPC {
			return 1.0, true
		}
		return m.healthScale(p), true
	}
	e := m.made.Get(entity)
	if e == nil {
		return nil, false
	}
	for _, p := range m.players {
		if p.entity != e.Master {
			continue
		}
		if comp := e.Component(); comp != nil && comp.Running(pools.BodyGraph) != nil && m.madeBodyHero(e.Definition) == 0 {
			return 1.0, true
		}
		return m.healthScale(p), true
	}
	return nil, false
}

// HealthScaleOf implements entities.HealthScaleHost.
func (h madeHost) HealthScaleOf(entity uint32) (expr.Value, bool) { return h.m.healthScaleOf(entity) }

// scaledPools are the pools times the scale.
func scaledPools(b heroes.Pools, scale float64) heroes.Pools {
	if scale == 1 {
		return b
	}
	return heroes.Pools{b[0] * scale, b[1] * scale, b[2] * scale}
}
