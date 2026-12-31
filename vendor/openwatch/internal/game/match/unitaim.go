// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/world"
)

// unitAimFar is how far ahead a unit with no target aims, in metres.
const unitAimFar = 40.0

// unitAim are the aim points of a bot that plays a unit (world.Movement.Aim), as a made unit has them (madeAimPoints): one for each
// entry of its AI's fire control, from the hard point the entry names (aimFrom) to what the body aims at. Its controller goes to the clients
// as the unit's AI (npcControllerCreate), and they take the gun's aim of such a body from these points alone: with none, its
// tracers flew the way it faced when it was made (live 2026-12-29). None for any other body.
func (m *Match) unitAim(p *Player) world.AimPoints {
	if !p.npc() || m.deps.Graphs == nil {
		return world.AimPoints{}
	}
	controller, ok := m.aiControllerDefinition(p.ownBodyGUID())
	if !ok {
		return world.AimPoints{}
	}
	points := entities.FireControlPoints(m.deps.Graphs.EntityOf(controller))
	if len(points) == 0 {
		return world.AimPoints{}
	}
	eye, way, far := eyeOf(p), combat.Aim(p.mover.Yaw, p.mover.Pitch), unitAimFar
	w := searchWorld{m}
	if br := p.bot.brain; br != nil && br.target != 0 {
		if facts, known := w.Facts(br.target); known {
			far = math.Max(1, unitDist(eye, facts.Position))
		}
	}
	at := [3]float64{eye[0] + way[0]*far, eye[1] + way[1]*far, eye[2] + way[2]*far}
	aim := make([][3]float64, len(points))
	for i, point := range points {
		from := m.aimFrom(p.body, point, eye)
		d := [3]float64{at[0] - from[0], at[1] - from[1], at[2] - from[2]}
		long := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
		if long < 0.5 { // the aim stands in the gun itself
			d, long = [3]float64{way[0], way[1], way[2]}, 1
		}
		aim[i] = [3]float64{d[0] / long, d[1] / long, d[2] / long}
	}
	return world.NewAimPoints(aim)
}
