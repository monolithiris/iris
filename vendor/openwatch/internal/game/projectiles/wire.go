// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package projectiles is the predicted projectiles: what the server sends so that the owner's own Helix Rocket and
// Biotic Field canister live, explode and leave their field (addresses are the PC client's, build 104319).
//
// The lease:
// - The owner's client shoots a projectile volley itself only under a lease on its body: component 90 (MECPredictor,
// accessor: word 1 bit 26), field m_leaseBlocks,
// an array of LeaseBlock {u64 definition, u32 start, u32 stop, u32 startEntityID, u8 perFrame} (type
// ). The allocator takes the first block of the projectile's definition with start
// <= f < stop for command frame f and gives the id 0xA0000000 | startEntityID + (f - start) * perFrame (one more
// per further projectile of that frame). No block, no projectile. On the wire the array is an aligned u32 count
// and 21 bytes per block.
// - Each body gets its own id range per definition (slot, definition), so no two bodies ever share an id, and ids
// move on with the frame, so a new body never repeats a recent one (the client ignores a destroyed id for 30 s).
//
// Confirmation:
// - The predicted projectile stays only if the server confirms it: a create record of the same id sets its component
// 91 +28 = 1 and changes nothing else (a create for an id the client does not have yet makes an unflown entity at
// the record's place, and the client's own shot of that id is then refused). So the creates go out only once the
// client has acknowledged the first owner frame that reported the volley, and only lease(f), the press frame the
// client fired it in (confirmFrames: a create of the owner frame's lease(K) as well made a second copy whenever K != f).
//
// The release:
// - The client holds a networked rocket's explosion back for the server (072C, 1C86:
// m_delayCollisionEffectsBasedOnLatency). A ch2 projectile state for a frame ahead of the rocket's, alive, with an
// impact count, in the same entity block as the destroy, makes the destructor play it at the client's own impact
// point. So the server destroys a rocket a little after it would hit (combat flies it) with that state.
//
// This file is the wire side: records and frames. projectiles.go is the server's bookkeeping.
package projectiles

import (
	"math"
	"sort"

	"openwatch/internal/bits"
	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

const (
	// NoBaseline is the state's baseline frame: none, a blank state.
	NoBaseline = 0xFFFFFFFF
	// ReleaseAhead is the release's frame, far past the rocket's own, in frames.
	ReleaseAhead = 4096
)

// ReleasePos is where a count above the client's would play one more explosion.
var ReleasePos = [3]float64{0, -1000, 0}

// writeCount is 1 + 4 bits, 01 + 8 bits, 00 + 32 bits: the client's coder with the widths {4, 8},
// which sign-extends a 4- or 8-bit value whose top bit is set, so those widths hold 0..7 and 0..127.
func writeCount(out *bits.Writer, value uint32) {
	switch {
	case value < 8:
		out.Bit(true)
		out.Bits(uint64(value), 4)
	case value < 128:
		out.Bit(false)
		out.Bit(true)
		out.Bits(uint64(value), 8)
	default:
		out.Bit(false)
		out.Bit(false)
		out.Bits(uint64(value), 32)
	}
}

// StateRecord is a projectile state record against a blank baseline: alive (+4 = 0), no +260, the
// position (+16), then every optional part the blank baseline's, but the impact count (+256).
func StateRecord(out *bits.Writer, position [3]float64, count uint32) {
	out.Bit(false) // +4: alive
	out.Bit(false) // no +260
	for _, v := range position {
		out.F32(float32(v))
	}
	out.Bit(false) // velocity: the baseline's
	out.Bit(false) // +88
	out.Bit(false) // list +96
	out.Bit(false) // list +176
	out.Bit(false) // list +208
	out.Bit(true)  // the impact count
	writeCount(out, count)
	out.Bit(false) // hits +264
	out.Bit(false) // S
	out.Bit(false) // +368 / +372
	out.Bit(false) // +432
	out.Bit(false) // +436
	out.Bit(false) // no tail
}

// TurnRecord is an alive projectile state with its position and the velocity written out (the optional part after the
// position, the bit the blank baseline leaves unset): what a deflection sends so the client's copy flies on the new way. The
// rest is StateRecord's (no impact count worth anything: 0).
func TurnRecord(out *bits.Writer, position, velocity [3]float64) {
	out.Bit(false) // +4: alive
	out.Bit(false) // no +260
	for _, v := range position {
		out.F32(float32(v))
	}
	out.Bit(true) // velocity follows
	for _, v := range velocity {
		out.F32(float32(v))
	}
	out.Bit(false) // +88
	out.Bit(false) // list +96
	out.Bit(false) // list +176
	out.Bit(false) // list +208
	out.Bit(false) // no impact count
	out.Bit(false) // hits +264
	out.Bit(false) // S
	out.Bit(false) // +368 / +372
	out.Bit(false) // +432
	out.Bit(false) // +436
	out.Bit(false) // no tail
}

// Stuck is the stick block of a projectile state (the record's tail, reader called from the record reader
// ; the same flight-state fields Projectile_AttachAtHit fills on the client's own copy):
// Until is the frame it lets go at (+0x180: AttachAtHit sets the frame plus the block's stay in frames), Carrier the body it
// sticks to (+0x188, 0: a wall) and Offset where it sits in that body's frame (+0x190; AttachAtHit turns the hit point by
// the body's inverse transform, the hit's +0x58).
//
// Direction is the stuck direction (+0x1A0): AttachAtHit stores the hit's normal (hit +0x10) there, turned by the
// rotation of the hit's world-to-entity transform (hit +0x58) on an entity, the world normal on a wall (
// written). Zero sends the baseline's (the client then holds a zero direction).
//
// Sticks is the stick count (+0x17C), the server's sticks of the projectile so far. The client's state apply runs the
// copy's stick handler only when a stuck state's count is above the copy's own
// ; the handler is what lets m_stickingKillsEffectComponent stop the copy's
// flight effect. Sent at the baseline's 0, a copy that did not stick by itself was held
// stuck with its flight sound on: Hanzo's arrow (0x020B, launch effect 0x24D) went on whistling in a body or a barrier for the
// 5 s of its stick (user report, 2026-11-22). A copy that stuck by itself has the count already and runs nothing twice.
type Stuck struct {
	Sticks    uint32
	Until     uint32
	Carrier   uint32
	Offset    [3]float64
	Direction [3]float64
	// Struck is the state's list +176, the bodies named (HoldsHits).
	Struck []uint32
}

// PackDirection is a unit direction as the client's two 16-bit angles (the packer SpawnAim's turn goes through;
// unpacked by): the yaw atan2(x, z) in 65536/2pi steps and the pitch asin(y) in 65536/pi steps (pi/2 past
// |y| = 0.9998455), each rounded half away from zero, offset by 0x8000 and clamped to 0..0xFFFF.
func PackDirection(d [3]float64) (yaw, pitch uint16) {
	x, y, z := float32(d[0]), float32(d[1]), float32(d[2])
	var a, p float64
	if x != 0 || z != 0 {
		a = float64(float32(math.Atan2(float64(x), float64(z))))
	}
	switch {
	case y > float32(0.9998455):
		p = float64(float32(math.Pi / 2))
	case y < float32(-0.9998455):
		p = float64(float32(-math.Pi / 2))
	default:
		p = float64(clientmath.Asinf(y))
	}
	short := func(angle float64, steps float32) uint16 {
		v := float32(angle) * steps
		if v >= 0 {
			v += 0.5
		} else {
			v -= 0.5
		}
		return uint16(min(0xFFFF, max(0, int(v)+0x8000)))
	}
	return short(a, 10430.378), short(p, 20860.756)
}

// StuckRecord is an alive projectile state that holds the copy where it stuck: its position, a zero velocity, the
// optional parts the blank baseline's, then the tail: the stick count (+0x17C, coder: writeCount; 0 the
// baseline's), stuck (+0x178 = 1), the let-go frame (1 + 32 bits; 0 + 16 bits is the short form), +0x184 the baseline's,
// the carrier when there is one, +0x18C the
// baseline's, the offset (1 + three floats), the stuck direction +0x1A0 (1, a payload byte, two u16 angles) when there is one.
func StuckRecord(out *bits.Writer, position [3]float64, st Stuck) {
	out.Bit(false) // +4: alive
	out.Bit(false) // no +260
	for _, v := range position {
		out.F32(float32(v))
	}
	out.Bit(true) // velocity follows: none, it is held
	for range 3 {
		out.F32(0)
	}
	out.Bit(false)              // +88
	out.Bit(false)              // list +96
	writeStruck(out, st.Struck) // list +176: a copy that holds its own hit on a body plays it only for a state naming the body
	out.Bit(false)              // list +208
	out.Bit(false)              // no impact count
	out.Bit(false)              // hits +264
	out.Bit(false)              // S
	out.Bit(false)              // +368 / +372
	out.Bit(false)              // +432
	out.Bit(false)              // +436
	out.Bit(true)               // the tail: the stick block
	out.Bit(st.Sticks > 0)      // +0x17C: the stick count (Stuck.Sticks)
	if st.Sticks > 0 {
		writeCount(out, st.Sticks)
	}
	out.Bit(true) // +0x178: stuck
	out.Bit(true) // +0x180 follows
	out.Bit(true) // in 32 bits
	out.Bits(uint64(st.Until), 32)
	out.Bit(false) // +0x184: the baseline's
	out.Bit(st.Carrier != 0)
	if st.Carrier != 0 {
		out.Bit(true) // an id, not the null one
		out.Bits(uint64(st.Carrier>>29&3), 2)
		out.VarB(uint64(st.Carrier & 0x1FFFFFFF))
	}
	out.Bit(false) // +0x18C: the baseline's
	out.Bit(true)  // +0x190 follows
	out.Bit(true)  // written out (0: zero)
	for _, v := range st.Offset {
		out.F32(float32(v))
	}
	if st.Direction == ([3]float64{}) {
		out.Bit(false) // +0x1A0: the baseline's
		return
	}
	// +0x1A0: its bit, then the reader turns into a byte view at the next byte of the
	// payload and reads two u16: the yaw, then the pitch (PackDirection); the
	// bit reader goes on at the byte after them.
	out.Bit(true)
	out.AlignLater()
	yaw, pitch := PackDirection(st.Direction)
	out.Bits(uint64(yaw), 16)
	out.Bits(uint64(pitch), 16)
}

// Stick is ch2 after its channel bit: no shot records, one alive projectile state for frame with StuckRecord.
func Stick(frame uint32, position [3]float64, st Stuck) *bits.Writer {
	out := &bits.Writer{}
	out.Bit(false) // no events
	out.Bit(true)  // a projectile state
	out.VarB(NoBaseline)
	out.VarB(uint64(frame + 1))
	StuckRecord(out, position, st)
	return out
}

// Turn is ch2 after its channel bit: no shot records, one alive projectile state for frame with TurnRecord.
func Turn(frame uint32, position, velocity [3]float64) *bits.Writer {
	out := &bits.Writer{}
	out.Bit(false) // no events
	out.Bit(true)  // a projectile state
	out.VarB(NoBaseline)
	out.VarB(uint64(frame + 1))
	TurnRecord(out, position, velocity)
	return out
}

// FinishedRecord is a finished projectile state against a blank baseline (reader, a state whose +4 bit is
// set): the finished bit, the +260 bit (0), the two bits only a finished state reads (what they mean is not known: see
// FinishFlags), the position of where it ended, then no velocity (only an alive state has one), the impacts (+88) and the
// bodies it struck (list +176, writeStruck), nothing else optional but the impact count (+256, 0: none). The client stops
// its copy there and plays its impact. The bytes come from the reader, with no capture to compare them to.
//
// A listed body the copy did not strike itself gets only its hit effect;
// its impact, the contact set's sound for the struck material among it, plays when the state's impacts (+88), with one
// more for a finish on no body, exceed those the copy has played, as the
// copy's own hit on a body plays both (Projectile_OnEntityImpact). So a state that names a body counts its impact.
func FinishedRecord(out *bits.Writer, position [3]float64, count uint32, flags [2]bool, struck []uint32) {
	out.Bit(true)  // +4: finished
	out.Bit(false) // no +260
	out.Bit(flags[0])
	out.Bit(flags[1])
	for _, v := range position {
		out.F32(float32(v))
	}
	out.Bit(len(struck) > 0) // +88: the impacts
	if len(struck) > 0 {
		writeCount(out, 1)
	}
	out.Bit(false) // list +96
	writeStruck(out, struck)
	out.Bit(false) // list +208
	out.Bit(count > 0)
	if count > 0 {
		writeCount(out, count)
	}
	out.Bit(false) // hits +264
	out.Bit(false) // S
	out.Bit(false) // +368 / +372
	out.Bit(false) // +432
	out.Bit(false) // +436
	out.Bit(false) // no tail
}

// writeStruck is a projectile state's list +176, the bodies it struck: its changed bit, then 1 and each entity id behind
// a 1, as its type's low two bits (id >> 29 & 3) and the rest as a VarB, then 0; an empty list its changed bit 0. A
// networked copy holds the hits it finds itself until a state comes, and plays one only for an id in this list, a fresh
// hit for a listed id it did not find: an empty list plays none.
func writeStruck(out *bits.Writer, struck []uint32) {
	if len(struck) == 0 {
		out.Bit(false)
		return
	}
	out.Bit(true)
	out.Bit(true)
	for _, id := range struck {
		out.Bit(true)
		out.Bits(uint64(id>>29&3), 2)
		out.VarB(uint64(id & 0x1FFFFFFF))
	}
	out.Bit(false)
}

// Finish is ch2 after its channel bit: no shot records, one finished projectile state for frame at position, with the
// impact count when it holds an explosion (the release) or struck something (a server shot), and the bodies it struck.
func Finish(frame uint32, position [3]float64, count uint32, flags [2]bool, struck []uint32) *bits.Writer {
	out := &bits.Writer{}
	out.Bit(false) // no events
	out.Bit(true)  // a projectile state
	out.VarB(NoBaseline)
	out.VarB(uint64(frame + 1))
	FinishedRecord(out, position, count, flags, struck)
	return out
}

// Release is ch2 after its channel bit: no shot records, one projectile state for frame from no baseline.
func Release(frame uint32, count uint32) *bits.Writer {
	out := &bits.Writer{}
	out.Bit(false) // no events
	out.Bit(true)  // a projectile state
	out.VarB(NoBaseline)
	out.VarB(uint64(frame + 1)) // the frame is baseline + this (u32)
	StateRecord(out, ReleasePos, count)
	return out
}

// KeepRotation is movement state +0 bit 24: the block's own rotation, not the parent's.
const KeepRotation = 0x01000000

// ParentedMovement is a create's movement-state block that puts the entity at its parent (world.WriteMovement's layout
// for a state at the origin with no motion, frame CreateBase - 1, then the parent part: a bit, the parent's id +0x360
// and the mode +0x364, 0 = the parent's scene-node matrix; reader).
func ParentedMovement(out *bits.Writer, parent uint32, flags uint32) {
	out.Bit(true) // +0: four optional bytes, low first
	for k := 0; k < 4; k++ {
		b := byte(flags >> (8 * k))
		out.Bit(b != 0)
		if b != 0 {
			out.Bits(uint64(b), 8)
		}
	}
	out.Bit(false) // +4
	out.Bit(true)  // +8: one frame back from the create's base
	out.Bit(true)
	out.Bits(1, 4)
	out.Bit(false)           // +12
	out.Bit(false)           // pitch
	out.Bits(0, 4)           // +16, +20, +24, +28
	out.Bit(false)           // +36: the state's own frame
	out.Bit(false)           // +40
	out.Bits(0, 2)           // throttles
	out.Bits(0, 3)           // Euler angles
	for i := 0; i < 3; i++ { // the position, (0, 0, 0) from the parent
		out.Bit(true)
		out.Bits(0, 2)
		out.Bit(true)
		out.Bits(0, 24)
	}
	out.Bit(false) // no velocity
	out.Bits(0, 9) // nine optional parts
	out.Bit(true)  // a parent
	out.Bits(uint64(parent), 32)
	out.Bits(0, 32)
	out.Bits(0, 3) // +52, +60, +56
	out.Bit(false) // +384
	out.Bit(false) // +832
}

// CreateAt is where an id the client did not shoot becomes an unflown entity.
var CreateAt = [3]float64{0, -1000, 0}

// Skinned is a shooter whose hero wears a skin theme (match.Player).
type Skinned interface {
	SkinTheme() (theme uint32, golden bool)
}

// skinOf is the shooter's skin theme, none for one that wears none.
func skinOf(p Player) (uint32, bool) {
	if s, ok := p.(Skinned); ok {
		return s.SkinTheme()
	}
	return 0, false
}

// ConfirmRecord is a plain create of the projectile's definition: for an id the client shot it only confirms it. It
// names the shooter's skin theme as a body's create does (flags 0x01|0x40: the client's create reader reads the
// skin into the spawn descriptor for every entity, entities.Entity.Create): a projectile of a skinned hero is drawn in
// the skin (main's TestHerMadeEntitiesAndShotsAreCreatedInHerSkin).
func ConfirmRecord(definition uint64, theme uint32, golden bool) func(origin int) (*world.Record, error) {
	return func(origin int) (*world.Record, error) {
		o := world.DefaultCreate()
		o.SkinTheme, o.GoldenSkin = theme, golden
		o.Position = [3]float32{float32(CreateAt[0]), float32(CreateAt[1]), float32(CreateAt[2])}
		return world.Create(origin, definition, nil, o)
	}
}

// FieldCreate is 03DC.003's create: with the movement block that names its parent (the owner's canister), else placed
// at where. A parent of 0 with hasParent false means no parent. It carries components (FieldComponents: the pet's team word
// and master), which the client reads to give the field its team (its ring's ally or enemy colour).
func FieldCreate(parent uint32, hasParent bool, where, up [3]float64, components world.Components) func(origin int) (*world.Record, error) {
	return func(origin int) (*world.Record, error) {
		if !hasParent {
			o := world.DefaultCreate()
			o.Position = [3]float32{float32(where[0]), float32(where[1]), float32(where[2])}
			o.Rotation = upRotation(up)
			// The place goes in a movement block too, as a made entity's does (entities.Entity.Create, after
			// commit c6a7e5c6): 03DC holds a movement component, which places it, and a create with the transform
			// alone leaves it at the map's origin. Seen in a run of the game (2026-11-12, two clients): the field showed on its
			// shooter's client (his create, parented to his canister, has a movement block) and nowhere on the other's, 5 m
			// away and looking at it, nor in any reel; his Helix Rocket and his spray showed on both.
			q := o.Rotation
			yaw, tilt, roll := world.EulerUnits([4]float64{float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])})
			o.Movement = &world.Movement{Position: where, Yaw: yaw, Tilt: tilt, Roll: roll}
			o.FrameBack = 1 // as the parented form's: one frame back from the create's base
			return world.Create(origin, guidname.EntityField, components, o)
		}
		out := world.NewRecord(origin)
		out.Bit(false)
		out.GUIDIndex(guidname.EntityField)
		out.Bits(world.WithTransform|world.WithScale|world.WithMovement, 8)
		for _, v := range [...]float32{0, 0, 0, 0, 0, 0, 1, 1, 1, 1} { // position, rotation, scale
			out.F32(v)
		}
		ParentedMovement(&out.Writer, parent, KeepRotation)
		if err := world.WriteComponents(out, components); err != nil {
			return nil, err
		}
		return out, out.Err()
	}
}

// fieldStates are 0258's remote states on: st2 Effect 0B06 (the ring), st3 CosmeticEntity 068A (the canister on the
// ground), st5 DataFlowMapping 011E (until 4.5 s); st8 SendGameMessage and st9 Effect (under a switch) stay off.
var fieldStates = []struct {
	index   int
	class   string
	payload statescript.Payload
}{
	{2, stuname.STUStatescriptStateEffect, statescript.Payload{"counter": 1}},
	{3, "STUStatescriptStateCosmeticEntity", statescript.Payload{}},
	{5, "STUStatescriptStateDataFlowMapping", statescript.Payload{}},
}

// FieldFrame is 0258's H = 0 full frame as instance 1 (the client builds it itself from 03DC's initial graphs and the
// frame adopts it): the ring, the canister on the ground and, until it fades, st5.
func FieldFrame(encoder *statescript.Encoder, graphs *graph.Store, faded bool) (*bits.Writer, error) {
	g := graphs.Graph(FieldGraph)
	item := statescript.NewInstanceWire(1, g, nil)
	for _, s := range fieldStates {
		if faded && s.index == 5 {
			continue
		}
		payload := statescript.Payload{}
		for k, v := range s.payload {
			payload[k] = v
		}
		item.States[s.index] = statescript.StateWire{Class: s.class, Active: true, Payload: payload}
	}
	return encoder.RemoteFullFrame([]*statescript.InstanceWire{item}, nil, statescript.Graphs{1: g})
}

//
// A SHOTS_AND_PROJECTILES volley's projectile on the other clients is a server entity that a shot record starts (the
// PC reader): the record goes in ch2 of the shooter's entity block (events bit, then per event a bit,
// the frame (the first a var_b, then steps), the record; a 0 bit; then no projectile state). The record: the shot
// counter, a spread bit, form 2 (bit 0): instance w16, state w16, the activation counter (6 bits), the volley counter
// (a 1 bit for 1), a w16; the origin (3 raw f32, world), yaw16 and pitch16,
// and the projectile ids (bit, w16 count, the first id, then steps). The client starts the projectile only while it
// holds the shooter's volley record of that key: entity, instance id, state index and volley counter (key
// ; the volley's begin takes the instance's id +0x18 and the state's +0x70, the m_states
// index the state constructor stores). Unverified: the other client holds that record from the volley
// state the H = 0 frames begin.

const (
	yaw16   = 32768 / math.Pi // 10430.378: radians to the record's units
	pitch16 = 65536 / math.Pi // 20860.756
)

// writeW16 is: 0 + 4 bits, 10 + 8, 11 + 16.
func writeW16(out *bits.Writer, value uint32) {
	value &= 0xFFFF
	switch {
	case value < 16:
		out.Bit(false)
		out.Bits(uint64(value), 4)
	case value < 256:
		out.Bit(true)
		out.Bit(false)
		out.Bits(uint64(value), 8)
	default:
		out.Bit(true)
		out.Bit(true)
		out.Bits(uint64(value), 16)
	}
}

// writeCounter is: 0 + 4 bits, 1 + 8 bits (below 0xFF), 1 + 0xFF + 32 bits.
func writeCounter(out *bits.Writer, value uint32) {
	switch {
	case value < 16:
		out.Bit(false)
		out.Bits(uint64(value), 4)
	case value < 0xFF:
		out.Bit(true)
		out.Bits(uint64(value), 8)
	default:
		out.Bit(true)
		out.Bits(0xFF, 8)
		out.Bits(uint64(value), 32)
	}
}

// writeEntity is: 2 type bits, then 0 + 8 bits, 1 + 16 bits (below 0xFFFF), 1 + 0xFFFF + 32 bits.
func writeEntity(out *bits.Writer, entity uint32) {
	out.Bits(uint64(entity>>29)&3, 2)
	value := entity & 0x1FFFFFFF
	switch {
	case value < 256:
		out.Bit(false)
		out.Bits(uint64(value), 8)
	case value < 0xFFFF:
		out.Bit(true)
		out.Bits(uint64(value), 16)
	default:
		out.Bit(true)
		out.Bits(0xFFFF, 16)
		out.Bits(uint64(value), 32)
	}
}

// Direction16 is a unit direction as the record's (yaw16, pitch16): angles rounded half away from zero, value ^
// 0x8000; the pitch is up-positive (reads back (sin a cos b, sin b, cos a cos b)).
func Direction16(direction [3]float64) (uint32, uint32) {
	x, y, z := direction[0], direction[1], direction[2]
	yaw := 0.0
	if x != 0 || z != 0 {
		yaw = math.Atan2(x, z) * yaw16
	}
	pitch := math.Asin(max(-1, min(1, y))) * pitch16
	var out [2]uint32
	for i, value := range [2]float64{yaw, pitch} {
		half := 0.5
		if value < 0 {
			half = -0.5
		}
		number := int(value + half)
		number = max(-0x8000, min(0x7FFF, number))
		out[i] = (uint32(number) & 0xFFFF) ^ 0x8000
	}
	return out[0], out[1]
}

// ShotRecord is one shot of a volley as the other clients' record has it.
type ShotRecord struct {
	Frame      int        // the shot's command frame
	Instance   int        // the volley's instance
	State      int        // its m_states index (unverified: the client's state +104)
	Activation int        // the volley state's activation counter (6 bits)
	Origin     [3]float64 // world position
	Direction  [3]float64 // unit direction
	IDs        []uint32   // the projectile entities it starts
	Shot       uint32
	Volleys    int
	// Cone is the shot's spread in radians. The reader takes a presence bit, then 32 bits into the record's +0x08 (0
	// without the bit), and the other clients' spawner lays the shot's projectiles with it as the job's cone (+0xD4,
	//), with the seed (+0x2A4) and shot count (+0x270) of their own volley state. 0 sends no bit: those
	// clients lay the shot along its aim.
	Cone float32
}

// WriteShot writes one record after its frame.
func WriteShot(out *bits.Writer, s ShotRecord) {
	writeCounter(out, s.Shot)
	out.Bit(s.Cone != 0)
	if s.Cone != 0 {
		out.Bits(uint64(math.Float32bits(s.Cone)), 32)
	}
	out.Bit(false) // form 2
	writeW16(out, uint32(s.Instance))
	writeW16(out, uint32(s.State))
	out.Bits(uint64(s.Activation&63), 6)
	if s.Volleys == 1 {
		out.Bit(true)
	} else {
		out.Bit(false)
		writeW16(out, uint32(s.Volleys))
	}
	writeW16(out, 0)
	for _, v := range s.Origin {
		out.F32(float32(v))
	}
	yaw, pitch := Direction16(s.Direction)
	out.Bits(uint64(yaw), 16)
	out.Bits(uint64(pitch), 16)
	if len(s.IDs) == 0 {
		out.Bit(false)
		return
	}
	out.Bit(true)
	writeW16(out, uint32(len(s.IDs)))
	writeEntity(out, s.IDs[0])
	for i := 1; i < len(s.IDs); i++ {
		step := int64(s.IDs[i]) - int64(s.IDs[i-1])
		if step == 1 {
			out.Bit(true)
		} else {
			out.Bit(false)
			out.Bit(step < 0)
			if step < 0 {
				step = -step
			}
			writeCounter(out, uint32(step))
		}
	}
}

// ShotEvents is ch2 after its channel bit in the shooter's entity block: the shot records in frame order, then no
// projectile state.
func ShotEvents(shots []ShotRecord) *bits.Writer {
	out := &bits.Writer{}
	out.Bit(true) // events
	sorted := append([]ShotRecord(nil), shots...)
	sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].Frame < sorted[b].Frame })
	last, have := 0, false
	for _, s := range sorted {
		out.Bit(true)
		if !have {
			out.VarB(uint64(uint32(s.Frame)))
		} else {
			step := s.Frame - last
			switch {
			case step < 16:
				out.Bit(false)
				out.Bits(uint64(step), 4)
			case step < 256:
				out.Bit(true)
				out.Bit(false)
				out.Bits(uint64(step), 8)
			default:
				out.Bit(true)
				out.Bit(true)
				out.Bits(uint64(uint32(step)), 32)
			}
		}
		WriteShot(out, s)
		last, have = s.Frame, true
	}
	out.Bit(false) // the end of the events
	out.Bit(false) // no projectile state
	return out
}

// upRotation is the rotation (x y z w) that turns the entity's up (0, 1, 0) onto up by the shortest arc: a placed entity whose
// landing spec orients it to the hit normal (m_orientToHitNormal) stands on a slope. Zero (or straight up) is upright, and a
// normal straight down turns it over about x.
func upRotation(up [3]float64) [4]float32 {
	l := math.Sqrt(up[0]*up[0] + up[1]*up[1] + up[2]*up[2])
	if l == 0 {
		return [4]float32{0, 0, 0, 1}
	}
	x, y, z := up[0]/l, up[1]/l, up[2]/l
	if y < -1+1e-9 {
		return [4]float32{1, 0, 0, 0}
	}
	// (0,1,0) x n = (z, 0, -x); w = 1 + (0,1,0).n, normalised
	q := [4]float64{z, 0, -x, 1 + y}
	n := math.Sqrt(q[0]*q[0] + q[2]*q[2] + q[3]*q[3])
	return [4]float32{float32(q[0] / n), 0, float32(q[2] / n), float32(q[3] / n)}
}
