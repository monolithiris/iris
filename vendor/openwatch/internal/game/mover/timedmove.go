// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/stu/stuname"
)

// The timed move's controller, the client's mover controller of type 10: a subclass of the ledge
// controller that shares its velocity stage, its deactivation (slot +0x28,
// : the ledge block reset and flag 0x20 off) and its ledge block (+0x110). It is hung by one statescript state class,
// STUStatescriptStateVoxelClimb (TimedMoveStateClass: its slot +0x1b8 returns 10, its configure stores the point m_climbDestinationPos at
// the controller's +0x30 and the time m_climbTime at +0x40). A grappling hook's graph (0x5A n50) begins it when the hook's
// MoveTo has arrived: the body mantles onto the ledge in 0.2 s, and the client's movement record carries flag 0x20 while it does.
//
// CODE (dump 1.74): the factory makes it for type 10; its activation sets flag 0x20 and
// runs the start; its finder (slot +0x98,
//) asks for a path from the body (+0x20) to the point (+0x30) (stored at +0x50, the first point the
// body's) and stores it with the time +0x40 as the duration, the start/end hooks (+0xa0/+0xa8) are empty.
// The path is the navigation's (nav.Grid.MantlePath: the point put on the walkable floor, then a way to it); a failed query
// stores nothing and the stage is not taken.

// TimedMoveStateClass is the statescript state class that hangs the timed move's controller (type 10) on a body.
const TimedMoveStateClass = stuname.STUStatescriptStateVoxelClimb

// HangTimedMove hangs the timed move's controller for the state of this key with its point and time.
// A state seen again only gets its point again (the point expression can follow a moving anchor).
func (m *Mover) HangTimedMove(key [3]int, point [3]float64, seconds float64) {
	m.timedEnding = false
	if m.timedOn && m.timedKey == key {
		m.timedPoint = point
		return
	}
	m.timedOn, m.timedKey, m.timedPoint, m.timedSeconds = true, key, point, f32(seconds)
}

// DropTimedMove takes the controller away when its state has ended; the next step runs its deactivation (the ledge's). A
// controller that has run keeps one more step: the client's state ends in the statescript's update, after the mover's step
// of that frame. MEASURED (Widowmaker's pull ends on Workshop Expanse, game run 2026-11-14 frames 2989, 3958, 5007): the
// anchorless state's record is on one frame (motion_timed.go), yet the client's next predicted move still carries flag 0x20 at
// the path's speed (1.514 m/s), where the server had dropped the controller and the body fell. A block at status 2 is
// dropped at once: MEASURED (Widowmaker's floor pull on Workshop Expanse, matrix run 20261115-113132 frame 1932) a server that
// kept it one more step sent flag 0x20 where the client's record after the one-point path had none.
func (m *Mover) DropTimedMove() {
	if m.timedOn && !m.timedEnding && m.flags&ledgeFlag != 0 && m.ledge.Status == ledgeGrabbing {
		m.timedEnding = true
		return
	}
	if m.timedEnding {
		return // timedStepDone drops it after the step
	}
	m.dropTimed()
}

// timedStepDone ends a controller DropTimedMove kept for this step.
func (m *Mover) timedStepDone() {
	if m.timedEnding {
		m.timedEnding = false
		m.dropTimed()
	}
}

func (m *Mover) dropTimed() {
	m.timedOn, m.timedKey, m.timedPoint, m.timedSeconds = false, [3]int{}, [3]float64{}, 0
}

// TimedMoveHung reports whether the controller hung for the state of this key is the mover's.
func (m *Mover) TimedMoveHung(key [3]int) bool { return m.timedOn && m.timedKey == key }

// timedBegin is the activation: flag 0x20 and the start, once when the controller is hung.
func (m *Mover) timedBegin() {
	if m.flags&ledgeFlag != 0 {
		return
	}
	m.flags |= ledgeFlag
	m.pathStart()
}

// mantlePather is the navigation's path query the finder asks (nav.Grid.MantlePath).
type mantlePather interface {
	MantlePath(from, point [3]float32) ([][3]float32, bool)
}

// timedFind is the controller's finder: the point is put on the navigation's floor and a path joins the body to it
// (nav.Grid.MantlePath), stored with the configured time as its duration. False when the query fails: the client's
// finder stores nothing then and the stage is not taken (the ledge block's status 2), so the body keeps
// its own velocity and gravity. A block already at status 2 (a path done, or a query failed) is answered true at once with
// nothing stored: the stage then takes the step and leaves the velocity (ledgeStage), and no query is asked
// again while the controller is hung.
func (m *Mover) timedFind() bool {
	b := &m.ledge
	if b.Status == ledgeNothing {
		return true
	}
	p, ok := m.nav.(mantlePather)
	if !ok {
		return false
	}
	way, found := p.MantlePath(f32x3(m.Position), f32x3(m.timedPoint))
	if !found {
		return false
	}
	path := make([][3]float64, len(way))
	for i, point := range way {
		path[i] = [3]float64{float64(point[0]), float64(point[1]), float64(point[2])}
	}
	b.Status, b.Path, b.Elapsed = ledgeGrabbing, m.mantleResnap(path), 0
	m.storeDuration(m.timedSeconds)
	return true
}

// mantleResnap is the finder's re-snap of a found path's end for an AI host (: a body with component 0x56,
// STUAIMovementComponent, AIHost; a hero's body has none, so a player's path is the query's alone). Along the path's flat direction (from
// its first point, else from the point before the last) 8 casts go down 2.5 voxel heights (the grid's +0x1a4, nav.VoxelY), the
// first 0.25 m back from the end, each next 0.1 m on; a hit on a walkable surface (its normal's y over
// the slope's cosine) counts, any other hit resets the count, and the point of the last hit that counted is added at the
// path's end, at once after 3 in a row. CODE; not game-checked (no AI host has mantled in a live run).
// shortcut: the cast's start-inside flag (+0x40 bit 0 of the hit, which also resets the count) is not read; a ray from inside a
// solid finds nothing here. Upgrade if an AI host's re-snapped end differs from the client's.
func (m *Mover) mantleResnap(path [][3]float64) [][3]float64 {
	if !m.data.AIHost || len(path) < 2 || m.world == nil {
		return path
	}
	last := path[len(path)-1]
	dir := [3]float64{last[0] - path[0][0], 0, last[2] - path[0][2]}
	if math.Hypot(dir[0], dir[2]) == 0 {
		prev := path[len(path)-2]
		dir = [3]float64{last[0] - prev[0], 0, last[2] - prev[2]}
	}
	h := math.Hypot(dir[0], dir[2])
	if h == 0 {
		return path
	}
	dir = [3]float64{f32(dir[0] / h), 0, f32(dir[2] / h)}
	down := [3]float64{0, -1, 0}
	reach := f32(2.5 * float64(nav.VoxelY))
	at := [3]float64{f32(last[0] - 0.25*dir[0]), last[1], f32(last[2] - 0.25*dir[2])}
	var point [3]float64
	found, row := false, 0
	for range 8 {
		if dist, tri, ok := m.world.RayHit(at, down, reach, m.category, nil); ok {
			if collision.TriangleNormal(tri, down)[1] <= m.slopeCos {
				row = 0
			} else {
				row, found, point = row+1, true, [3]float64{at[0], f32(at[1] - dist), at[2]}
				if row >= 3 {
					break
				}
			}
		}
		at[0], at[2] = f32(at[0]+f32(0.1*dir[0])), f32(at[2]+f32(0.1*dir[2]))
	}
	if !found {
		return path
	}
	return append(path, point)
}

func f32x3(v [3]float64) [3]float32 { return [3]float32{float32(v[0]), float32(v[1]), float32(v[2])} }
