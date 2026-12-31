// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/contacts"
)

// The wall test's trial move (STUStatescriptStateTrackSlamming, nodes/wallprobe.go): how far a move of the body ahead gets, as the client's
// works it out for the state's tick. After commit c6a7e5c6 (mover/wallahead.go), whose three
// rays in a cone the client refutes: the class casts no ray, it runs the mover.
//
// CODE,
// - the way: the node's m_traceDir evaluated as a vector, its default the body's
// facing, (0,0,1) turned by the transform's quaternion; flattened (y = 0) and normalised with the
// refined rsqrtps, (0,1,0) when its square is under 2^-126 squared;
// - the reach: max(mover.wall_test.reach_min, the reach the tick passes);
// - a query for the mover's trial run: its velocity of every step (+0x00) or, with m_velocityBased set, its
// velocity of the first step only (+0x10) is the way times the reach; its time (+0x34) is
// mover.wall_test.time, its steps (+0x38) the node's m_iterations (the tick's default 4), the gravity scale (+0x30) m_gravityScale
// (default 1), and the flags +0x3D, +0x3E, +0x3F are !m_disableGroundDecel, !m_disableAirDecel and m_enableCharacterCollision;
// - copies the mover's state, runs the steps of time/steps each and puts it back: in each step it
// sets the velocity of every step when it is not zero, runs the
// character move and keeps the step's position, velocity and contact planes;
// - without m_velocityBased the answer is (end - start) flattened, over the reach, dotted with the way (
//); with it the first step's velocity clipped by the last step's planes, normalised when it
// is longer than the reach times mover.wall_test.slide_min (0 otherwise), flattened and normalised again unless its up part
// is at least mover.wall_test.steep, dotted with the way; either clamped to [-1, 1].
//
// HYPOTHESIS (gap-wall-test): the trial is the engine's character move of the body's capsule from where it stands, each step's
// displacement the velocity times the step's time, as a slide: no ground phase (the ground probe and its plane), no step up or
// snap, no gravity (the default way's velocity is set
// again after it in every step, the slide's runs one step, which skips it) and no lift off. Refuted by a recorded charge
// into a step, a slope or a ledge whose client-side answer differs from this one's.

// WallTrial is a wall test's query of the mover.
type WallTrial struct {
	// Direction is the node's way ahead as it evaluated it (HasDirection false: the node gives none, the body's facing is the
	// way).
	Direction    [3]float64
	HasDirection bool
	// Reach is how far the trial moves the body (metres); Steps how many steps it runs (at least 1).
	Reach float64
	Steps int
	// Slide is m_velocityBased: the answer is the way the body would slide on, not how far it got.
	Slide bool
	// NoBodies leaves the other bodies out: an AI's charge is after the body ahead of it, which is no wall to it (0x1408's own track takes
	// it at 2 m). INFERRED: with it in, the trial's reach met the target and ended the charge short of its grab.
	NoBodies bool
}

// WallProgress runs the trial and gives the dot of what it found with the way, in [-1, 1]: 1 when nothing stood in the way, less
// the more a wall did. False when the body has no map to move in.
func (m *Mover) WallProgress(t WallTrial) (float64, bool) {
	if m.world == nil || m.world.Engine() == nil {
		return 1, false
	}
	way := t.Direction
	if !t.HasDirection {
		yaw := float64(m.Yaw) * turn
		way = [3]float64{f32(math.Sin(yaw)), 0, f32(math.Cos(yaw))}
	}
	way = wallFlat(way, [3]float64{0, 1, 0})
	reach := f32(math.Max(m.r.wall.reachMin, t.Reach))
	steps := max(1, t.Steps)
	step := f32(m.r.wall.time / float64(steps))
	push := [3]float64{f32(way[0] * reach), f32(way[1] * reach), f32(way[2] * reach)}

	radius, segment := m.capsule(m.Crouched())
	body := contacts.NewCharacterBody(float32(radius), float32(f32(segment+radius)), m.world.Engine(), m.category)
	lift := m.lift()
	start := contacts.V3{float32(m.Position[0]), float32(f32(m.Position[1] + lift)), float32(m.Position[2])}
	body.Teleport(start)
	// Dynamic map objects come from the mover's obstacle set. NoBodies
	// filters character capsules from the trial. Keep the live mover's
	// nearby-object cache paired with the live mover's physics body.
	near, nearAt, nearReach := m.near, m.nearAt, m.nearReach
	m.meet(reach)
	if t.NoBodies {
		body.SetObstacles(m.objectsToMeet())
	} else {
		body.SetObstacles(m.bodiesToMeet())
	}
	m.near, m.nearAt, m.nearReach = near, nearAt, nearReach
	velocity := push
	var planes []contacts.Plane
	for i := 0; i < steps; i++ {
		if !t.Slide {
			velocity = push // the velocity of every step
		}
		d := contacts.V3{float32(f32(velocity[0] * step)), float32(f32(velocity[1] * step)), float32(f32(velocity[2] * step))}
		result := body.Move(d, step, m.r.rounds, true)
		planes = result.Planes
		v := contacts.ClipVelocity(contacts.V3Of(velocity[0], velocity[1], velocity[2]), planes)
		velocity = wide(v)
	}
	var along [3]float64
	if t.Slide {
		along = m.slideWay(wide(contacts.ClipVelocity(contacts.V3Of(push[0], push[1], push[2]), planes)), reach)
	} else {
		end := body.Position()
		moved := [3]float64{f32(float64(end[0]) - float64(start[0])), 0, f32(float64(end[2]) - float64(start[2]))}
		along = [3]float64{f32(moved[0] / reach), 0, f32(moved[2] / reach)}
	}
	dot := f32(f32(f32(along[0]*way[0])+f32(along[1]*way[1])) + f32(along[2]*way[2]))
	return math.Max(math.Min(dot, 1), -1), true
}

// slideWay is the slide's answer before its dot: the clipped velocity normalised when it is longer than the reach times
// mover.wall_test.slide_min (zero otherwise), then flattened and normalised again unless its up part is at least
// mover.wall_test.steep.
func (m *Mover) slideWay(v [3]float64, reach float64) [3]float64 {
	floor := f32(reach * m.r.wall.slideMin)
	if f32(f32(f32(v[0]*v[0])+f32(v[1]*v[1]))+f32(v[2]*v[2])) <= f32(floor*floor) {
		return [3]float64{}
	}
	v = wallUnit(v, [3]float64{})
	if math.Abs(v[1]) >= m.r.wall.steep {
		return v
	}
	return wallFlat(v, [3]float64{})
}

// wallFlat is v with its up part dropped, normalised (the refined rsqrtps), or otherwise when its square is too small to.
func wallFlat(v, otherwise [3]float64) [3]float64 {
	return wallUnit([3]float64{v[0], 0, v[2]}, otherwise)
}

// wallUnit is v normalised by the refined rsqrtps, or otherwise when its square is too small to (or the length came out negative).
func wallUnit(v, otherwise [3]float64) [3]float64 {
	sq := f32(f32(f32(v[0]*v[0])+f32(v[1]*v[1])) + f32(v[2]*v[2]))
	if sq < epsilonSq {
		return otherwise
	}
	k := inverseLength(sq)
	return [3]float64{f32(v[0] * k), f32(v[1] * k), f32(v[2] * k)}
}
