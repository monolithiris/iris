// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
)

// A character that moves into another pushes it out of its body on the other's next solve: in the client every character with a
// mover is a capsule in the physics world, an enemy's capsule is an ordinary obstacle to the solver (filter, called by
// the collision move before each solve), and nothing else pushes (character-bodies.md section 1; D.Va's
// Boosters 0x47E have no knockback node: n15 TrackTargets + n16 ModifyHealth only, the shove is this solve). A player's body
// is solved against the bots (obstaclesFor); a training bot is the server's, so the server solves it against the players: a
// bot a player's body overlaps is put on its mover (the flight a push uses) with the players' bodies as its obstacles, and
// the mover's solve moves it out, as the client's solve of a remote character does.

// botObstacles are the players' bodies a training bot's body meets: those standing in the world, not of its soft group (its
// team in a team mode, contacts.Obstacle.Friendly), whose mover collides with characters (the switch +0x14d9 from the mover
// values' character collision, mod 22: a body that passes characters is in no one's way).
func (m *Match) botObstacles(b *bots.Bot) []contacts.Obstacle {
	var out []contacts.Obstacle
	own := m.botPriority[b] // a bot's priority (characterPriority), kept on its flight's mover too
	for _, p := range m.players {
		if !p.hasBody || p.gone || m.combat.IsDead(p) {
			continue
		}
		mv, _ := p.steered()
		if mv == nil || mv.Values().CharacterCollision == 0 || priorityOf(mv) < own {
			continue
		}
		if g := m.guns[b]; g != nil && !g.failed && g.script != nil && m.heldBy(g.script.Comp, p.body) {
			continue
		}
		body := mv.Capsule()
		body.Friendly, body.Entity = m.friendlyBot(p, b), p.body
		if body.Friendly && m.unresolved(p.body, b.Entity) {
			continue
		}
		out = append(out, body)
	}
	return out
}

// botOverlapped reports whether an enemy player's body overlaps the bot's standing body now (the two capsules nearer than
// their radii less the solver's slop): the bot must be solved out of it.
func (m *Match) botOverlapped(b *bots.Bot) bool {
	if b.Dead || len(m.players) == 0 {
		return false
	}
	data, ok := m.deps.Movers.Find(b.Body, m.deps.Log)
	if !ok {
		return false
	}
	own := m.deps.Movers.StandingCapsule(data, b.Position)
	for _, o := range m.botObstacles(b) {
		if !o.Friendly && capsulesOverlap(own, o) {
			return true
		}
	}
	return false
}

// botOnMadePiece reports whether a training bot's body has to go on its mover because of a made piece that carries bodies: one rose
// around its feet (its walk knows no solid and would leave it inside the hull; the mover's solve stands it on the top, as a player's), or
// it stood on one that is no longer under it. A bot is no solver of its own otherwise, so nothing else would bring it down.
func (m *Match) botOnMadePiece(b *bots.Bot) bool {
	if b.Dead || !m.hasMade() || m.deps.Objects == nil {
		return false
	}
	feet := b.Position
	for _, e := range m.made.Entities() {
		if !m.deps.Objects.Carries(e.Definition) {
			continue
		}
		s, ok := m.madeObstacleOf(e)
		if !ok || feet[0] < s.low[0] || feet[0] > s.high[0] || feet[2] < s.low[2] || feet[2] > s.high[2] {
			continue
		}
		from := [3]float64{feet[0], s.high[1] + 0.1, feet[2]}
		d, _, hit := s.body.GroundRay(from, [3]float64{0, -1, 0}, from[1]-feet[1]+0.1, collision.Mover) // the top the mover's probe stands it on (madeGroundRay)
		if !hit {
			continue
		}
		if m.botsOnMade == nil {
			m.botsOnMade = map[*bots.Bot]bool{}
		}
		m.botsOnMade[b] = true
		return from[1]-d > feet[1]+0.02
	}
	if m.botsOnMade[b] {
		delete(m.botsOnMade, b)
		return true
	}
	return false
}

// capsulesOverlap reports whether two upright capsules (A below B, same x and z) are nearer than their radii by more than
// the solver's 5 mm slop.
func capsulesOverlap(a, b contacts.Obstacle) bool {
	dx, dz := float64(a.A[0]-b.A[0]), float64(a.A[2]-b.A[2])
	dy := math.Max(0, math.Max(float64(a.A[1]), float64(b.A[1]))-math.Min(float64(a.B[1]), float64(b.B[1])))
	return math.Sqrt(dx*dx+dy*dy+dz*dz) < float64(a.Radius+b.Radius)-0.005
}
