// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/contacts"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// The roll, as the client's mover modifier class 15 runs it (after commit c6a7e5c6
// internal/game/mover/roll.go; read again in the client). The state that hangs it is RollStateClass (the role modifier.reel):
// the client's node class answers class 15 and its configure copies
// six fields into the modifier: the config vars at node +0xF8, +0xF0, +0x100, +0x108 and +0x110 (m_horizontalRestitution, m_verticalRestitution,
// m_maxAngleForBounce, m_minSpeedForBounce, m_minBounceExitSpeedRatio, by the schema's offsets) as floats to +24, +28, +32, +36 and +40, and +0x118
// (m_maintainSpeedOnDeflect) as a byte to +44. The class's modifier has its activation at +0x20
// (: flag mover.flags.roll, and the block at state +0xD4: the five values, a frame at +0x14, the byte at +0x18, the
// bytes +0x19 and +0x1A), its deactivation at +0x28, its flag at +0x30 and no velocity phase: the
// roll's speeds are its form's movement mods. Its two steps are in the move: before it it keeps the velocity
// the move starts with (modifier +0x30); after it it bounces the body off a wall it ran into (rollContact),
// and it returns 0 on every path, so it never asks for a second move. In the data one node has the class (graph 0x1203 pos
// 174: 0.3, 1, 30, 5, the expression 0.5 and true). The step's grid puts the block's five floats on the grid of 1/1024
// while the flag 0x400000 is set, after the move, so from the tick after the activation the
// contact step bounces on 0.2998046875 for 0.3. Sent: Snapshot.Rolling (RollRecord) goes as the record's third optional
// sub-structure with world.RollFlag, as the owner's client predicts the state.

// RollStateClass is the class of the state that hangs the roll on the body's mover while it is on (the role modifier.reel of
// data/statescript_roles_174.json).
const RollStateClass = stuname.STUStatescriptStateNewWallBounce

// RollConfig is the roll's configuration from the state's fields (the five values and the glide byte of the block).
type RollConfig struct {
	BounceFlat float64 // m_horizontalRestitution (block +0): the horizontal part of a bounce gains (this + 1) (BounceUp + 1) times the change
	BounceUp   float64 // m_verticalRestitution (block +4): the vertical part gains (this + 1)^2 times the change
	GlanceDeg  float64 // m_maxAngleForBounce (block +8): a hit further than this many degrees off head-on glances
	MinSpeed   float64 // m_minSpeedForBounce (block +12): a hit slower than this does nothing
	SpeedKept  float64 // m_minBounceExitSpeedRatio (block +16): the share of the speed a bounce keeps
	Glide      bool    // m_maintainSpeedOnDeflect (block +24): a glancing hit keeps the speed along the new direction
}

// RollBlock is the movement state's roll block (+0xD4) while the roll is hung.
type RollBlock struct {
	RollConfig
	Frame uint32 // +0x14: the command frame of the last hit
	Other bool   // +0x19: the last hit met another character's body as well
	Armed bool   // +0x1A: a hit is recorded (Frame, Other) only after a move that met no wall
}

// rollRules are the roll's numbers: the up part under which a contact's normal is a wall, and the least change of the velocity
// of a hit (float32, as the client compares them).
type rollRules struct{ wallNormalY, changeMin float64 }

// rollSlot is the hung modifier: its block, the activation it was hung by and the velocity the move started with.
type rollSlot struct {
	key    [3]int
	block  RollBlock
	before [3]float64
}

// SetRoll hangs the roll (cfg not nil) or takes it away; key names the state's activation. A roll that is hung keeps its
// block; a new one (no roll, or another key) is activated (: the block from the configuration, the frame 0, the hit not
// recorded and armed). The configure that runs again on a hung roll writes the modifier (+24..+44), which only the activation
// copies into the block, and the contact step reads the block (state +0xD4: +0xC, +8, +0, +4
// and +0x10, the byte +0x18), so the block keeps the activation's values as the step's grid
// left them (onGrid; where the configure wrote the block again every tick, off the grid).
func (m *Mover) SetRoll(cfg *RollConfig, key [3]int) {
	if cfg == nil {
		m.roll = nil // : the flag goes
		return
	}
	if m.roll == nil || m.roll.key != key {
		m.roll = &rollSlot{key: key, block: RollBlock{RollConfig: *cfg, Armed: true}}
	}
}

// Roll is the roll's block while it is hung.
func (m *Mover) Roll() (RollBlock, bool) {
	if m.roll == nil {
		return RollBlock{}, false
	}
	return m.roll.block, true
}

// RollRecord is the roll's block as the movement record carries it (world.RollBlock, state +0xD4), nil while no roll is hung.
func (m *Mover) RollRecord() *world.RollBlock {
	if m.roll == nil {
		return nil
	}
	b := m.roll.block
	return &world.RollBlock{
		Values: [5]float64{b.BounceFlat, b.BounceUp, b.GlanceDeg, b.MinSpeed, b.SpeedKept},
		Frame:  b.Frame, Glide: b.Glide, Other: b.Other, Armed: b.Armed,
	}
}

// rollBeforeMove is the step before the move: the velocity the move starts with.
func (m *Mover) rollBeforeMove() {
	if m.roll != nil {
		m.roll.before = vector32(m.Velocity)
	}
}

// rollContact is the step after the move on the velocity the move left (after, before the step puts it on the
// grid): when one of the move's contacts is a wall (a normal whose up part is under mover.roll.wall_normal_y) and the move
// changed the velocity by at least mover.roll.change_min, in a direction n that points less up than that, the hit is judged on
// the speed s and direction u the move started with: slower than MinSpeed, or not into the change (cos = -u.n clamped to
// [0, 1] no more than 1.2e-7), it does nothing. A hit within GlanceDeg of head-on (cos > cos GlanceDeg) bounces, unless one of
// the contacts is another character's body (the plane's byte +29, contacts.Plane.Character; a map object's shape is
// bounced off as a wall): the velocity becomes the direction of before + ((BounceFlat+1)(BounceUp+1) dx, (BounceUp+1)^2 dy,
// (BounceFlat+1)(BounceUp+1) dz) (d the change) at s SpeedKept. A glancing hit keeps the direction the move left and, with
// Glide, the speed s. A move with no wall arms the record of the next hit (Frame, Other). It answers the velocity and whether
// it set it.
func (m *Mover) rollContact(planes []contacts.Plane, after [3]float64) ([3]float64, bool) {
	r := m.roll
	if r == nil {
		return after, false
	}
	b := &r.block
	wall, other := false, false
	for _, p := range planes {
		wall = wall || float64(p.Normal[1]) < m.r.roll.wallNormalY
		other = other || p.Character
	}
	if !wall {
		b.Armed = true
		return after, false
	}
	before := r.before
	change := vector32([3]float64{after[0] - before[0], after[1] - before[1], after[2] - before[2]})
	n, size := unitOf(change, [3]float64{})
	if !(size >= m.r.roll.changeMin) {
		return after, false
	}
	u, speed := unitOf(before, n) // a start of no length: speed -1, never a hit
	cos := f32(-f32(f32(f32(u[1]*n[1])+f32(u[0]*n[0])) + f32(u[2]*n[2])))
	cos = math.Max(math.Min(cos, 1), 0)
	if !(n[1] < m.r.roll.wallNormalY) || speed < b.MinSpeed || !(cos > tinyF) {
		return after, false
	}
	out := after
	switch {
	case cos <= f32(math.Cos(f32(b.GlanceDeg*float64(degree)))):
		if b.Glide {
			dir, _ := unitOf(after, n)
			out = scale32(dir, speed)
		}
	case !other:
		flat := f32(b.BounceFlat + 1)
		up := f32(b.BounceUp + 1)
		bounced := vector32([3]float64{
			f32(f32(flat*change[0])*up) + before[0],
			f32(f32(up*change[1])*up) + before[1],
			f32(f32(flat*change[2])*up) + before[2],
		})
		dir, _ := unitOf(bounced, n)
		out = scale32(dir, f32(speed*b.SpeedKept))
	}
	if b.Armed {
		if m.hasLast {
			b.Frame = m.last.Frame
		}
		b.Other = other
		b.Armed = false
	}
	return out, true
}

// unitOf is a vector made unit as the mover does it (rsqrtps and one Newton step) with its length; a vector of no length,
// or one the estimate makes negative, is the fallback with length -1.
func unitOf(v, fallback [3]float64) ([3]float64, float64) {
	squared := f32(f32(f32(v[1]*v[1])+f32(v[0]*v[0])) + f32(v[2]*v[2]))
	if squared < epsilonSq {
		return fallback, -1
	}
	k := inverseLength(squared)
	length := f32(k * squared)
	if length < 0 {
		return fallback, -1
	}
	return scale32(v, k), length
}
