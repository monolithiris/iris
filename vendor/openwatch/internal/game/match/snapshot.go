// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/entities"
	"openwatch/internal/game/path"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
)

// degrees turns the commands' units, 65536 to a turn, into the degrees the admin surface shows.
func degrees(units float64) float64 { return units * 360 / 65536 }

// placedBodies are the bodies that have a place in the match, for the admin surface's match.snapshot: the heroes of the
// players and the hero bots, the training bots, the pets the heroes made and the map objects that move (the cart, a
// platform, a door that has moved). A player who left or has no body is not among them. It is never nil: the JSON is a
// list.
func (m *Match) placedBodies() []gamehost.SnapshotBody {
	out := []gamehost.SnapshotBody{}
	for _, p := range m.players {
		if p.gone || !p.hasBody {
			continue
		}
		b := gamehost.SnapshotBody{Entity: p.body, Kind: gamehost.BodyPlayer, Name: p.name, Team: p.team, Hero: p.hero.GUID,
			Position: p.mover.Position, Yaw: degrees(float64(p.mover.Yaw)), Pitch: degrees(float64(p.mover.Pitch)), Alive: !m.combat.IsDead(p)}
		if p.bot != nil {
			b.Kind = gamehost.BodyBot
		} else {
			b.Account = p.account
		}
		b.Health = m.poolsNow(p.body)
		out = append(out, b)
	}
	for _, b := range m.bots {
		out = append(out, gamehost.SnapshotBody{Entity: b.Entity, Kind: gamehost.BodyBot, Name: b.Name, Team: b.Team, Hero: b.Hero,
			Position: b.Position, Yaw: degrees(b.Yaw), Alive: !b.Dead, Health: m.poolsNow(b.Entity)})
	}
	if m.made != nil {
		for _, e := range m.made.Entities() {
			if e.Master != 0 && !e.Died() {
				out = append(out, petBody(m, e))
			}
		}
	}
	for _, b := range m.objectCrew.bodies {
		if b.routed || b.movedTick > 0 {
			o := gamehost.SnapshotBody{Entity: b.runner.Entity(), Kind: gamehost.BodyObject, Team: -1,
				Position: b.record.Position, Yaw: degrees(float64(b.record.Yaw)), Alive: true}
			if b.runner.Routed() {
				_, t, _ := b.runner.Pose()
				o.Routed, o.Route, o.Ahead = true, float64(b.runner.Distance()), [3]float64{float64(t[0]), float64(t[1]), float64(t[2])}
			}
			out = append(out, o)
		}
	}
	for i := range m.solids {
		s := &m.solids[i]
		if s.route == nil {
			continue
		}
		// a platform the client moves by its own clock (solid.refresh): where its route has it at the match's time, read without
		// posing the solid
		pos, tangent, distance := s.route.Follow(float64(m.tick)*world.TickSeconds, s.follower.Speed, s.follower.Mode, s.follower.Pause, s.follower.Offset)
		out = append(out, gamehost.SnapshotBody{Entity: s.object.Entity(), Kind: gamehost.BodyObject, Team: -1,
			Position: [3]float64{float64(pos[0]), float64(pos[1]), float64(pos[2])}, Yaw: path.Heading(tangent), Alive: true,
			Routed: true, Route: float64(distance), Ahead: [3]float64{float64(tangent[0]), float64(tangent[1]), float64(tangent[2])}})
	}
	return out
}

func petBody(m *Match, e *entities.Entity) gamehost.SnapshotBody {
	team := -1
	if p := m.masterOf(e.Master); p != nil {
		team = p.team
	}
	return gamehost.SnapshotBody{Entity: e.ID, Kind: gamehost.BodyPet, Team: team, Hero: e.Hero,
		Position: [3]float64{e.Position.X, e.Position.Y, e.Position.Z}, Yaw: e.Yaw * 180 / 3.141592653589793, Alive: true,
		Health: m.poolsNow(e.ID)}
}

// poolsNow is the sum of an entity's pools now (combat.Vitals.Total); nil for an entity combat keeps none for.
func (m *Match) poolsNow(entity uint32) *float64 {
	v := m.combat.Vitals(entity)
	if v == nil {
		return nil
	}
	total := v.Total()
	return &total
}
