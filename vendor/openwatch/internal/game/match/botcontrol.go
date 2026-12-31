// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

var _ server.BotController = (*Match)(nil)

// aimedBot is the hero bot under the player's crosshair: the nearest body whose collision capsule the ray from the eye along the
// aim meets, when it is a hero bot and no wall stands before it. After upstream's pull request #79 (Xref's `aimedBot`),
// adapted: the training bots stand as obstacles first, as they do for shots.
func (m *Match) aimedBot(p *Player) *Player {
	if !p.hasBody || m.combat.IsDead(p) {
		return nil
	}
	eye, direction := eyeOf(p), combat.Aim(p.mover.Yaw, p.mover.Pitch)
	best := math.Inf(1)
	var target *Player
	for _, b := range m.players {
		if b == p || !b.hasBody || b.gone || m.combat.IsDead(b) {
			continue
		}
		shape := b.mover.Capsule()
		a, z := combat.Vec{}, combat.Vec{}
		for i := range a {
			a[i], z[i] = float64(shape.A[i]), float64(shape.B[i])
		}
		if d, hit := combat.RayCapsule(eye, direction, a, z, float64(shape.Radius)); hit && d < best {
			best, target = d, b
		}
	}
	if target == nil || target.bot == nil {
		return nil
	}
	for _, b := range m.bots {
		if b.Dead {
			continue
		}
		if data, ok := m.deps.Movers.Find(b.Body, m.deps.Log); ok {
			shape := m.deps.Movers.StandingCapsule(data, b.Position)
			a, z := combat.Vec{}, combat.Vec{}
			for i := range a {
				a[i], z[i] = float64(shape.A[i]), float64(shape.B[i])
			}
			if d, hit := combat.RayCapsule(eye, direction, a, z, float64(shape.Radius)); hit && d < best {
				return nil
			}
		}
	}
	if floor := m.collisionWorld(); floor != nil {
		if _, _, hit := floor.RayHit(eye, direction, best, collision.Shots, nil); hit {
			return nil
		}
	}
	return target
}

// Puppet is not available: a player's input does not steer a hero bot (gap-pr79, KNOWN-GAPS.md).
func (m *Match) Puppet(sp server.Player) (gamehost.Puppeting, error) {
	if p := m.playerOf(sp); p == nil || p.gone || p.bot != nil {
		return gamehost.Puppeting{}, gamehost.ErrNotPlaying
	}
	return gamehost.Puppeting{}, gamehost.ErrNoPuppet
}

// RemoveBot takes away the hero bot under the player's crosshair, by its entity (never by its name: two bots of one hero are
// two bots).
func (m *Match) RemoveBot(sp server.Player) (gamehost.Bot, error) {
	p := m.playerOf(sp)
	if p == nil || p.gone || p.bot != nil {
		return gamehost.Bot{}, gamehost.ErrNotPlaying
	}
	b := m.aimedBot(p)
	if b == nil {
		return gamehost.Bot{}, gamehost.ErrNoBot
	}
	info := b.botInfo()
	m.removeBot(b)
	return info, nil
}
