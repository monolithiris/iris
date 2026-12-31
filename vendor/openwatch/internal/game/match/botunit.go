// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// A unit as a bodyguard fights as its own AI has it move: no unit's graphs step from side to side (DATA, the states of the 14 units'
// controllers). Those that move keep their target between two distances (STUStatescriptStatePathGoal_DistanceEnvelope: the
// Eradicator 10 to 20 m, the Trooper some 15 to 30, the Enforcer 0 to 5); the Heavy Assault, the Sniper and B.O.B. stand. Its charge goes
// first: it does this within its leash alone.
var distanceEnvelopes = map[string]bool{"STUStatescriptStatePathGoal_DistanceEnvelope": true}

const (
	unitBack = 1.0 // metres nearer than its least distance before it steps back
	unitRoom = 2.0 // metres of its leash it keeps when it steps back
)

// standsLikeUnit: a unit bodyguard that shoots; the bombers and the Assassin go to their target.
func standsLikeUnit(p *Player) bool {
	return p.bot.pocket && p.npc() && heroAttacks[p.hero.Name] != attackTouch
}

// unitDistances are the least and the most metres the unit's AI wants between it and its target: its envelopes that are on, and no
// farther than its gun reaches. most is infinite where neither says.
func (br *botBrain) unitDistances() (least, most float64) {
	most = math.Inf(1)
	envelopes := br.engine.StatesOf(distanceEnvelopes)
	strict := func(s nodes.AIState) bool {
		return s.Read != nil && expr.Truthy(s.Read("m_rejectOutsideEnvelope", 0, nil))
	}
	hasStrict := slices.ContainsFunc(envelopes, strict) // a place outside it is refused; outside another it is only liked less
	for _, s := range envelopes {
		if s.Read == nil || hasStrict && !strict(s) {
			continue
		}
		if far := expr.Float(s.Read("m_envelopeMax", 0, nil)); far > 0 {
			most = math.Min(most, far)
		}
		least = math.Max(least, expr.Float(s.Read("m_envelopeMin", 0, nil)))
	}
	if _, reach, ok := br.engine.Engage(); ok && reach > 0 {
		most = math.Min(most, reach)
	}
	if least >= most {
		least = 0
	}
	return least, most
}

// unitTarget is the place of the unit's target; false with none.
func (m *Match) unitTarget(p *Player) ([3]float64, bool) {
	if p.bot.brain == nil || p.bot.brain.target == 0 {
		return [3]float64{}, false
	}
	facts, ok := searchWorld{m}.Facts(p.bot.brain.target)
	return facts.Position, ok
}

// unitStep has the unit stand, or step back from a target nearer than its AI wants; false when it must walk nearer.
func (m *Match) unitStep(p *Player, c *commands.Command) bool {
	to, ok := m.unitTarget(p)
	if !ok {
		return false
	}
	least, most := p.bot.brain.unitDistances()
	at := p.mover.Position
	dist := flat(at, to)
	if dist > most {
		return false
	}
	if dist > 0.1 && dist < least-unitBack {
		dx, dz := (at[0]-to[0])/dist, (at[2]-to[2])/dist
		back := [3]float64{at[0] + dx, at[1], at[2] + dz}
		if o := m.chargeOf(p); (p.bot.roams || o != nil && flat(back, o.mover.Position) < chargeLeash-unitRoom) && m.sideFree(p, dx, dz) {
			sin, cos := math.Sincos(float64(c.Yaw) * 2 * math.Pi / 65536)
			c.Forward, c.Right = walkAxes(dx, dz, sin, cos, 127)
		}
	}
	return true
}

// unitGoal is where a unit too far from its target walks: into its distance, as far as its leash lets it; else beside its charge.
func (m *Match) unitGoal(p *Player, charge [3]float64, arrive float64) ([3]float64, float64) {
	to, ok := m.unitTarget(p)
	if !ok {
		return charge, arrive
	}
	_, most := p.bot.brain.unitDistances()
	if near := most * 0.9; p.bot.roams || flat(to, charge) <= chargeLeash+near {
		return to, near
	}
	return charge, arrive
}
