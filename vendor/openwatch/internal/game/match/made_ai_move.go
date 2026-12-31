// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/expr"
)

// madeAIMoveCommand connects authored AI move requests to the shared navigation
// and character mover. Goal selection and arrival distance remain the graph's.
func (m *Match) madeAIMoveCommand(e *entities.Entity, c commands.Command) commands.Command {
	if m.made == nil || e == nil || e.Mover() == nil || m.pawnDriven(e) {
		return c
	}
	in, controlled := m.made.MovementIntent(e.ID)
	if controlled && in.Move { // path goals say where a move ends; a place the move names (PathConstraint_TowardTarget) only which way it heads
		held := m.madeGoals[e.ID]
		goal := m.madeGoalPoint(e, in, held)
		if goal != nil {
			in.Target, in.HasTarget = expr.Vec3{X: goal.point[0], Y: goal.point[1], Z: goal.point[2]}, goal.ok
		}
		m.made.MovementHeading(e.ID, in.Target, in.HasTarget)
		if goal != nil && !goal.ok && goal != held {
			// Report each failed search once. The graph can request a new path (0x1158 n2).
			m.made.MovementPathFailed(e.ID)
		}
	}
	if !controlled || !in.Move || !in.HasTarget {
		delete(m.madeAIWalks, e.ID)
		return c
	}
	at := e.Mover().Position
	goal := [3]float64{in.Target.X, in.Target.Y, in.Target.Z}
	// Arrival is measured along the floor (a walkable voxel's point stands over the body's feet) and within the step its body takes this
	// update at full walk: a smaller radius is overstepped each frame and the pawn walks to and fro over its goal for ever.
	arrive := authoredArriveRadius(in.Arrive, e.Mover().WalkSpeed())
	if reachedAuthoredGoal(at, goal, arrive) {
		m.made.MovementArrived(e.ID)
		delete(m.madeAIWalks, e.ID)
		return c
	}
	if m.madeAIWalks == nil {
		m.madeAIWalks = map[uint32]*botDrive{}
	}
	d := m.madeAIWalks[e.ID]
	if d == nil {
		id := e.ID
		d = &botDrive{keepWay: true, rules: func() *nav.Rules {
			engine, _, _ := m.made.AIOf(id)
			return m.aiRules(engine, m.made.MovementAspects(id)...)
		}, pastObstacles: func() bool {
			engine, _, ok := m.made.AIOf(id)
			return ok && engine.IgnoresStaticObstacles()
		}}
		m.madeAIWalks[e.ID] = d
	}
	to := d.toward(m, at, goal, m.tick)
	m.tellWalk(e.ID, d)
	if d.waiting {
		return c
	}
	dx, dz := to[0]-at[0], to[2]-at[2]
	length := math.Hypot(dx, dz)
	if length == 0 {
		return c
	}
	if d.reachedPartialWaypoint(at, to, goal, arrive, sameFloor(at, to)) {
		return c // A partial route ends short of its target. Wait for the next search.
	}
	if h := m.madeHeads[e.ID]; h == nil {
		c.Yaw = wayYaw(dx, dz) // it faces the way it walks: no facing request's place is modelled (the face states file theirs)
	} else {
		h.walk, h.walkTick = math.Atan2(dx, dz), m.tick // its head turns that way at its rates (turnMadeHeads)
	}
	velocity := m.mutatedWay(e, d, goal, [2]float64{dx / length, dz / length}, length) // a share of its speed: a push against the way slows it
	if velocity == ([2]float64{}) {
		return c
	}
	yawUnits := c.Yaw
	if mv := e.Mover(); mv.SteeringAt(int(c.Frame)) {
		// The Steer state reads the lateral input against the current body
		// facing. The command yaw may already point at the desired heading.
		yawUnits = mv.Yaw
	}
	yaw := float64(yawUnits) * 2 * math.Pi / 65536
	throttle := 127 * math.Min(1, math.Hypot(velocity[0], velocity[1]))
	c.Forward, c.Right = walkAxes(velocity[0], velocity[1], math.Sin(yaw), math.Cos(yaw), throttle)
	return c
}

// tellWalk tells the pawn's AI how its walk went, by the client's move events: a stuck walk along a found
// way is 4 (m_onPathFollowFailed), a search with no way 1 (m_onPathFindFailed), a search with one 2 (m_onPathFound). When they
// are raised is the server walker's (driver.AIEngine). A way found is also the end of the way the walk follows
// (driver.AIEngine.WayFound).
func (m *Match) tellWalk(pawn uint32, d *botDrive) {
	t := d.takeTold()
	if t.stuck {
		m.made.MovementFollowFailed(pawn)
	}
	switch {
	case t.notFound:
		m.made.MovementPathFailed(pawn)
	case t.found:
		m.made.MovementPathFound(pawn)
		if end, ok := d.wayEnd(); ok {
			m.made.MovementWayFound(pawn, end)
		}
	}
}
