// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"slices"

	"openwatch/internal/game/contacts"
)

func (m *Mover) pogo(crouched bool) float64 {
	if crouched {
		return m.base.CrouchPogo
	}
	return m.base.StandPogo
}

func (m *Mover) pogoNow() float64 { return m.pogo(m.Crouched()) }

// capsule is the radius and the segment between the sphere centres of a stance, float32 as the client sets the
// shape: r = max(0.02, radius), segment = max(0.1 r, height -
// (pogo + 2 radius)).
func (m *Mover) capsule(crouched bool) (float64, float64) {
	d := m.base
	radius, height, pogo := f32(d.StandRadius), f32(d.StandHeight), f32(d.StandPogo)
	if crouched {
		radius, height, pogo = f32(d.CrouchRadius), f32(d.CrouchHeight), f32(d.CrouchPogo)
	}
	r := radius
	if radius < float64(m.r.shapeSmall) {
		r = float64(m.r.shapeSmall)
	}
	rest := f32(height - f32(pogo+f32(radius+radius)))
	part := f32(r * float64(m.r.segmentPart))
	if part > rest {
		return r, part
	}
	return r, rest
}

// lift is the capsule's lowest point above the feet: pogo * min(scale, 1) + the spring offset (float32).
func (m *Mover) lift() float64 { return f32(f32(m.pogoNow()) + m.spring) }

// BodyLift is how far the body's position stands over its feet along its up axis: the client's Mover_BodyOffset (:
// the up row times the stance's pogo, +0x438 standing or +0x444 crouched, times min(scale, 1), plus the spring's travel),
// which Mover_BodyPosition adds to the movement place. It is lift: the capsule's lowest point.
func (m *Mover) BodyLift() float64 { return m.lift() }

// SetObstacles gives the other characters this body meets on its next ticks (see contacts.Obstacle).
func (m *Mover) SetObstacles(list []contacts.Obstacle) {
	m.obstacles = append(m.obstacles[:0], list...)
}

// Objects are the map's objects that stand now (a spawn gate, a shut door, the cart), as the mover asks for them: the shapes
// whose boxes come within reach of a place on every axis, as obstacles. A map has hundreds, so a body is given the ones its
// move can meet and not the rest.
type Objects func(at [3]float64, reach float64) []contacts.Obstacle

// SetObjects gives the mover the map's objects; nil: none stand.
func (m *Mover) SetObjects(objects Objects) {
	m.objects = objects
	if objects == nil {
		m.near, m.nearReach = nil, 0
	}
}

const (
	// objectsNear is the reach a tick asks the map's objects with, round the feet.
	objectsNear = 6.0
	// objectsTouch is how far from its feet a body that stays where it is tests the objects, at most: its capsule's top (the
	// tallest body's 2.5 m with the spring's metre over it), the ground probe's disc half a metre under the feet, and the wall
	// climb's cast into the wall (a body of 0.5 m radius: 3.1 m from its centre, the radius and twice the radius and the entry's
	// 0.8 m). What a tick asked for beyond that is the room its moves have.
	objectsTouch = 4.0
)

// meet makes the objects the mover has those that a move of at most length metres from where the body stands can meet, and
// reports whether it had to ask the map again (the engine's body then needs its obstacles set again).
//
// The objects it has are those within nearReach of nearAt, so they hold every shape within objectsTouch of a path of that length
// from here when, on each axis, the way from nearAt to here, the length and objectsTouch come to no more than nearReach. A tick's
// own step and a statescript's step are a few decimetres and the tick's objects do; a dash of 7.5 m in one tick, a rewind to
// where the body was three seconds ago and a fall or a launch at any speed ask for their own reach. Given only the objects
// within 6 m of where the tick began, a dash passed a gate that stood 6.5 m ahead.
func (m *Mover) meet(length float64) bool {
	if !m.pastNear(length) {
		return false
	}
	m.ask(objectsNear + length)
	return true
}

// pastNear reports whether a move of length metres from where the body stands can touch an object the mover has not asked for (meet).
func (m *Mover) pastNear(length float64) bool {
	if m.objects == nil {
		return false
	}
	room := m.nearReach - objectsTouch - length
	for k, at := range m.Position {
		if math.Abs(at-m.nearAt[k]) > room {
			return true
		}
	}
	return false
}

// ask takes the map's objects within reach of the feet.
func (m *Mover) ask(reach float64) {
	m.near, m.nearAt, m.nearReach = m.objects(m.Position, reach), m.Position, reach
}

// bodiesToMeet are what stops the body now: the map's objects, and the other characters unless a mod turns the character
// collision off (a dash passes through them, but not through map objects).
func (m *Mover) bodiesToMeet() []contacts.Obstacle {
	if m.values.CharacterCollision == 0 {
		return m.objectsToMeet()
	}
	met := m.obstacles
	if slices.ContainsFunc(met, m.outranks) {
		met = slices.DeleteFunc(slices.Clone(met), m.outranks)
	}
	switch {
	case len(m.near) == 0:
		return met
	case len(met) == 0:
		return m.near
	}
	m.both = append(append(m.both[:0], m.near...), met...) // the objects first, as the engine's body has always been given them
	return m.both
}

// outranks reports whether this body skips its contact with the obstacle: a character's body (no map shape) whose priority word
// is below this one's.
func (m *Mover) outranks(o contacts.Obstacle) bool {
	return o.Shape == nil && o.Priority < m.Priority()
}

// Meets reports whether this body's solve meets the obstacle now (not outranked by it).
func (m *Mover) Meets(o contacts.Obstacle) bool { return !m.outranks(o) }

// objectsToMeet are the map objects among the obstacles (a spawn gate, a door): a dash passes through the other characters but
// not through them.
func (m *Mover) objectsToMeet() []contacts.Obstacle {
	out := m.near[:len(m.near):len(m.near)]
	for _, o := range m.obstacles {
		if o.Shape != nil {
			out = append(out, o)
		}
	}
	return out
}

// obstacleShapes are the other characters' bodies the ground probe sweeps against (a body stands on another's head).
func (m *Mover) obstacleShapes() []*contacts.StaticShape {
	if m.body == nil {
		return nil
	}
	return m.body.Obstacles()
}

// groundShapes are the obstacle shapes the ground probe's ray and disc meet: obstacleShapes less the bodies of this body's own
// soft group (Friendly: its team, in a team mode). CODE: the probe builds its own query filter, category 8 / 0x10 /
// 0x18 by the team index +0x14C0 and include 0x1081, plus the other team's bit (0x1091 for team 0, 0x1089 for team 1, 0x1099
// otherwise) only while the character collision +0x14D9 is on, and the pair test
// wants each side's category in the other's include: its own team's bodies are never in it, so it never stands on a
// team mate. Their contacts still hold the two apart (CharacterBody, soft). A body with the collision off has no characters among
// its obstacles at all (bodiesToMeet).
//
// The probe has no priority test: its query gets the filter's three words (category,
// include, group +0x234:) and the probe's shape, never the body's priority word, so it meets the characters
// the solve outranks too: a slamming body (rank 100) still stands on an enemy's head.
func (m *Mover) groundShapes() []*contacts.StaticShape {
	all := m.obstacleShapes()
	if m.values.CharacterCollision != 0 && slices.ContainsFunc(m.obstacles, m.outranks) {
		all = contacts.AppendObstacleShapes(nil, append(slices.Clone(m.near), m.obstacles...))
	}
	for i, s := range all {
		if s.Friendly {
			out := append(m.groundRoom[:0], all[:i]...) // the mover's room: each caller is done with the list before it asks again
			for _, t := range all[i+1:] {
				if !t.Friendly {
					out = append(out, t)
				}
			}
			m.groundRoom = out
			return out
		}
	}
	return all
}

// Capsule is where this mover's body is as an obstacle for another: its capsule's segment and radius (a body that stands at
// rest has its lowest point its pogo height above the feet).
func (m *Mover) Capsule() contacts.Obstacle { return m.CapsuleAt(m.Position) }

// CapsuleAt is Capsule with the feet at another place: where another body's client poses this one for its step (the 1/256 m
// sample of its records, match.sampleRing). The client builds the proxy from the posed feet (
// then the capsule's own offsets in float32), so the segment is made there, not moved there from the server's place.
func (m *Mover) CapsuleAt(feet [3]float64) contacts.Obstacle {
	radius, segment := m.capsule(m.Crouched())
	r, top := float32(radius), float32(f32(segment+radius))
	lift := float32(f32(m.pogoNow()) + m.spring)
	x, y, z := float32(feet[0]), float32(feet[1])+lift, float32(feet[2])
	return contacts.Obstacle{A: contacts.V3{x, y + r, z}, B: contacts.V3{x, y + top, z}, Radius: r, Mask: m.r.categories, // both teams' characters (mover.body.categories)
		Priority: m.Priority()}
}

// StandingCapsule is the obstacle a body of these mover values makes standing at rest on feet (a training bot's).
func (ms *Movers) StandingCapsule(d MoverData, feet [3]float64) contacts.Obstacle {
	m := Mover{r: ms.rules, data: d, base: d, Position: feet} // base: the capsule's values (capsule reads m.base; without it every bot was a 2 cm sphere)
	return m.Capsule()
}

// engineBody is the physics engine's body of this mover, made at the feet + the lift when first needed.
func (m *Mover) engineBody() *contacts.CharacterBody {
	if m.body == nil {
		radius, segment := m.capsule(m.Crouched())
		m.body = contacts.NewCharacterBody(float32(radius), float32(f32(segment+radius)), m.world.Engine(), m.category)
		m.body.Teleport(contacts.V3{float32(m.Position[0]), float32(f32(m.Position[1] + m.lift())), float32(m.Position[2])})
	}
	return m.body
}

// RoundBudget is the engine body's adaptive round budget (mover +0x14E4), 0 before the body exists.
func (m *Mover) RoundBudget() int {
	if m.body == nil {
		return 0
	}
	return m.body.Budget
}
