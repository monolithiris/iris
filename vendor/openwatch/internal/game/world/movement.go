// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package world

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	mathbits "math/bits"
	"sync"

	"openwatch/internal/bits"
	"openwatch/internal/game/contacts"
)

// PositionUnits: movement states hold positions and velocities on a 1/1024 m grid.
const PositionUnits = 1024

const (
	// NoInput is the input frame of a body that never had movement input: the reference state's value.
	NoInput = 0xFFFFFFFF
	// CreateBase is the frame a create's movement state counts back from.
	CreateBase = 0xFFFFFFFF
)

// Movement is one movement state. Yaw and Pitch are the commands' s16 angle units.
//
// Another client animates a body from more than its pose (its 3P animation, client routine): the flags
// (crouched, in the air, dead), Throttles = this frame's (right, forward) as s8, InputFrame = the frame of the
// last command that had throttles with InputThrottles its throttles (nil: this state's own frame, right for a
// body that moves now; NoInput: never; the record's own frame goes as nil, and the client then takes the
// throttles for InputThrottles), AirTicks = ticks since the take-off and Gravity = the gravity scale its air
// animation uses. The zero values are the reference state's.
//
// The owner's client compares the state of its own body with the one it predicted for that frame (correction),
// so that one also has Frame (its command frame; nil: the packet frame), CrouchFrame (+40, the frame it last
// stood up in; nil: never), Spring (+52, +56: the two spring offsets as steps of 1/32768 of their range),
// SpringSpeed (+60) and Fall (the up part of +832).
type Movement struct {
	// the pointers first, so the collector reads a record no further than the last of them: the reels hold every body's records of
	// their window (reel.kept)
	InputFrame  *int
	Frame       *int
	CrouchFrame *int
	// Climb is the wall climb's block (state +0xF0), present with flag 0x80 in Flags: the fourth optional
	// sub-structure. nil: none.
	Climb *ClimbBlock
	// Ledge is the ledge controller's block (state +0x110), present with flag 0x20 in Flags: the sixth optional
	// sub-structure. nil: none, and the flag is left out.
	Ledge *LedgeBlock
	// Pull is a MoveTo's held-flight block (state +0xA0, mover/pull.go), present with PulledFlag in Flags: the first optional
	// sub-structure. nil: none, and the flag is left out.
	Pull *PullBlock
	// Rolling is the roll's block (state +0xD4, mover/roll.go), present with RollFlag in Flags: the third optional
	// sub-structure. nil: none, and the flag is left out.
	Rolling *RollBlock
	// Rope is the rope's block (state +0xC0, mover/rope.go), present with RopeFlag in Flags: the second optional sub-structure.
	// nil: none, and the flag is left out.
	Rope *RopeBlock
	// Parent is the entity the state is held by, its place and yaw local to it (nil: world space).
	Parent *Parent

	Position   [3]float64
	Yaw, Pitch int
	// Tilt and Roll are the other two of the state's three angles (units of 1/65536 turn, as Yaw): the turn about the x axis and
	// about z, the way the client builds the orientation of an object it draws from a movement record (client client routine and
	// client routine: row matrix with m[2][1] = -sin(tilt), m[0][1] = sin(roll) cos(tilt), m[2][0] = cos(tilt) sin(yaw)).
	Tilt, Roll int
	// Scale is the state's +28 (reference 1.0; 0 leaves it at that): the scale the client draws the entity at, read as a delta at
	// 1/1024 by the same reader as the gravity scale (+24). From main (world/movement.go, measured live there 2026-10-21: the
	// tutorial's spawn door, map scale 0.625, was drawn at about scale 1 with the reference value and fits its frame with 0.625).
	Scale          float64
	Velocity       [3]float64
	Flags          uint32
	Throttles      [2]int
	InputThrottles [2]int
	AirTicks       int
	Gravity        float64
	Spring         [2]int
	SpringSpeed    float64
	Fall           float64
	// Break is +12, the break counter: a change of it tells the client the body's place is discontinuous (a teleport),
	// so that it restarts the body's position history there (the re-create bench's break variant; 0 otherwise).
	Break int
	// SteerRate is a turn state's rate (state +208, radians per second), present with flag 0x40 in Flags while a turn
	// state steers the body: the fifth optional sub-structure, written when its float's bits are not 0.
	SteerRate float64
	// Aim are the aim points (state +0x140, count +0x148, 16-byte elements), present with AimFlag in Flags: the seventh
	// optional sub-structure, one world direction (y up) for each entry of the fire control (component 70) of the entity's AI
	// controller. Count 0: none, and the flag is left out.
	Aim AimPoints
	// Pose is the animation state's aim parameters (state +0x180), read after the spring's (0xc5f680 -> 0xc5fd10). Present false: none.
	Pose AimPose
	// Biped is a biped body's animation state (state +0x180) when Pose has none: the block its biped updater takes. Present false: none.
	Biped BipedPose
}

// BipedPose is what a body's biped updater (STUAnimParamUpdater_Biped3P, factory 0x6666D0 by the type 0x2D662B8, vtable 0x26126C0)
// takes from a movement state: its writer 0xC12C10 and reader 0xC12620 from offset 98 of the animation state, after the header word
// and flag byte 0xBCEB90 reads and the character block 0xC0C230 reads (93 bytes from 5, all zero here). The client's rewind of a
// body (0xBCED50, slot 7 0xC12C00) poses it from this block, the drawn body only when its b0 is set, which here it never is.
// Phase is the stride phase of both trackers (bytes 107 and 108: +0x114 and +0x128 of the rewind's copy, 0xC0D550 and 0xC0D3C0,
// parameters 0x1AD and 0x2C1). Category is the low word of the updater's +0x30 (bytes 101 and 102; 0xC0EB10 sets it to 0x15
// while the body moves on the ground and 0x06 while it stands). Stopping is b2: within the set's stop time after the last input
// (0xC12C10 against +0xD8). Input and Ground are the sub-state's bits 0 and 1 (0xC0C560, 0xC0C110): a pair of ticks each (+4 the
// last with input, +8 the last without, 0xC10A70; +12 the last in the air, +16 the last on the ground, 0xC0EB10), of which the
// bit says the one that is now, which the reader sets to the record's tick; Ticks are the others. The rest goes as the updater's
// reset (b4 set, the turn spring 1, every other value 0); the aim variant (STUAnimParamUpdater_Biped_NPC, vtable 0x2612618) is in no set of 1.74.
type BipedPose struct {
	Present       bool
	Phase         float32
	Category      uint16
	Stopping      bool
	Input, Ground bool
	Ticks         [2]uint32
}

// bipedSub is the offset of the biped updater's sub-state in the animation state: after its 14 bytes from 98 (no optional vector).
const bipedSub = poseYaw + 14

// Block is the animation state's 256 bytes with the biped block.
func (b BipedPose) Block() (block [0x100]byte) {
	block[poseHeader] = 1
	flags := byte(0x10) // b4: the turn spring's offset (+0x10C) is 0
	if b.Stopping {
		flags |= 0x04
	}
	phase := unormByte(b.Phase)
	copy(block[poseYaw:], []byte{flags, poseByte(0), poseByte(0), byte(b.Category), byte(b.Category >> 8), 0, 0, poseByte(0),
		unormByte(0), phase, phase, unormByte(1), poseByte(0), unormByte(0)})
	var sub byte
	if b.Input {
		sub |= 1
	}
	if b.Ground {
		sub |= 2
	}
	block[bipedSub] = sub
	binary.LittleEndian.PutUint32(block[bipedSub+1:], b.Ticks[0])
	binary.LittleEndian.PutUint32(block[bipedSub+5:], b.Ticks[1])
	return block
}

// BipedOf is the biped block's pose back from the animation state's bytes (Block's inverse, the phase as StridePhase has it).
func BipedOf(block [0x100]byte) BipedPose {
	return BipedPose{Present: true, Phase: unormValue(block[poseYaw+9]), Category: binary.LittleEndian.Uint16(block[poseYaw+3:]),
		Stopping: block[poseYaw]&0x04 != 0, Input: block[bipedSub]&1 != 0, Ground: block[bipedSub]&2 != 0,
		Ticks: [2]uint32{binary.LittleEndian.Uint32(block[bipedSub+1:]), binary.LittleEndian.Uint32(block[bipedSub+5:])}}
}

// StridePhase is a stride phase as the client has it after the byte the record carries.
func StridePhase(phase float64) float32 { return unormValue(unormByte(float32(phase))) }

// unormByte is a value in [0, 1] as the stream's unorm8 writer 0x17795A0 makes it: (x - 0.5) * 254 + 128.5, truncated.
func unormByte(x float32) byte {
	x = max(min(x, 1), 0)
	return byte(int32(float32(float32(x-0.5)*254) + 128.5))
}

// unormValue is the unorm8 reader 0x1779130: (b - 128) * (1/254) + 0.5, in float32.
func unormValue(b byte) float32 {
	return float32(float32(float32(b)-128)*float32(0.003937007859349251)) + 0.5
}

// AimPose is what the stock client's aim parameter updater of a pawn (a blend set's m_animParamUpdater STUAnimParamUpdater_Turret: Torbjorn's
// turret and eight more sets) takes from a movement state, and the only source of the parameters it answers (its getter
// 0xc15ba0): Yaw is parameter 0x88 over pi, Pitch parameter 0x89 over -pi/2 (the aim grid's drivers scale them by -1/pi and
// -2/pi, set 0x996), both in [-1, 1], and Dead parameter 0x8A (the category 0x028...04; the selectors of 0x996's aim items take
// a plain clip for it instead of the grid: client shots of run 20261102-065546, so a pawn that shoots must not say it).
type AimPose struct {
	Present bool
	// Alias, not 0, sends the first animation layer instead of the aim: its alias's low word (parameter 0x1F, GUID type 0x0C8) and Phase,
	// 0..1 (parameter 0x2E): 0xC0C230's first fields, read by 0xC0CD30. See Match.madeLayer.
	Alias      uint32
	Phase      float32
	Yaw, Pitch float32
	Dead       bool
}

// MaxAimPoints is how many aim points a state carries at most here: the fire controls of the install's controllers list one
// or two entries (Torbjorn's turret's 012B two); the client's count is an integer (0xc61b60).
const MaxAimPoints = 4

// AimPoints are a state's aim points (an array, so that a Movement stays comparable): the first Count of Points.
type AimPoints struct {
	Count  int
	Points [MaxAimPoints][3]float64
}

// Slice is the points as a slice (nil for none).
func (a AimPoints) Slice() [][3]float64 {
	if a.Count == 0 {
		return nil
	}
	return a.Points[:a.Count]
}

// NewAimPoints holds the first MaxAimPoints of the points.
func NewAimPoints(points [][3]float64) AimPoints {
	var a AimPoints
	a.Count = copy(a.Points[:], points)
	return a
}

// RollBlock is the movement state's roll block (+0xD4, while the client's mover modifier class 15 is hung): the five values of
// the roll's configuration at +0x0..+0x10 (floats on the 1/1024 grid), the command frame of the last hit (+0x14) and the bytes
// glide (+0x18), other (+0x19, the hit met another character) and armed (+0x1A).
type RollBlock struct {
	Values              [5]float64
	Frame               uint32
	Glide, Other, Armed bool
}

// RollFlag is the movement state's flag of the roll (mover.flags.roll; the modifier's flag getter 0xC43F70, set by its
// activation 0xC43DF0): the client keeps the block at +0xD4 only while it is set, and its prediction of a rolling body sets it,
// so WriteMovement sets it exactly where a block is given (a record without it differs from the prediction in every frame).
const RollFlag = 0x400000

// RopeFlag is the movement state's flag of the rope (mover.flags.rope; set by the activation 0xC43DA0, cleared by the
// deactivation 0xC43A20): the owner's prediction keeps it while the rope is hung, so WriteMovement sets it exactly where a block
// is given (without it the record differs at +0x0 on every tick of a grapple, the w103 desync csv's 180 client-only rows).
const RopeFlag = 0x1000

// RopeBlock is the movement state's rope block (+0xC0): the status (+0x0, 1 held, 2 broken), the length (+0x4), the frames past
// the length plus the slack (+0x8, read as 16 bits) and the rate the last reel took (+0xC).
type RopeBlock struct {
	Status       uint8
	Length, Rate float64
	Frames       uint16
}

// ropePart writes the rope block as the client reads it (slot 1 0xc5ccd0 -> 0xc60dc0): present; against no base; the status
// as an optional byte; the length (+4) and the rate (+0xC) on the 1/1024 grid against 0 (0xc66e30 with its flag 1); the frames
// (+8) as an optional 16 bits.
func ropePart(out *bits.Writer, b *RopeBlock) {
	out.Bit(true)
	out.Bit(true)
	out.Bit(b.Status != 0)
	if b.Status != 0 {
		out.Bits(uint64(b.Status), 8)
	}
	gridFloat(out, b.Length, PositionUnits)
	gridFloat(out, b.Rate, PositionUnits)
	out.Bit(b.Frames != 0)
	if b.Frames != 0 {
		out.Bits(uint64(b.Frames), 16)
	}
}

// Parent is a held state's parent: the entity and the key of the place it is held at.
type Parent struct{ Entity, Key uint32 }

// ClimbBlock is the movement state's wall climb block (+0xF0; mover/wallclimb.go keeps it): the wall's normal, the
// tick the status began on, the activation's tick, the last tick the input pointed away from the wall, the entry's
// identifier, the status (1 searching, 2 found, 3 starting, 4 and 5 climbing, 6 ended) and the side.
type ClimbBlock struct {
	Normal                          [3]float64
	StatusTick, StartTick, AwayTick uint32
	Entry                           uint32
	Status, Side                    uint8
}

// LedgeBlock is the movement state's ledge block (+0x110; mover/ledge.go keeps it).
type LedgeBlock struct {
	Status   uint16       // 0 after a reset, 1 while a path is followed, 2 when the last probe found nothing
	Edge     [3]float64   // the point on the wall's edge
	Yaw      float64      // faces the edge
	Path     [][3]float64 // the points of the way up
	Duration float64      // of the whole path
	Elapsed  float64      // of it so far
	Speed    float64      // along it
}

// The movement state's flags of the climb's block (the fourth optional sub-structure) and the ledge's (the sixth). The client looks for a
// block where its flag stands, so WriteMovement sets each exactly where the block is given.
const (
	ClimbFlag = 0x80
	LedgeFlag = 0x20
)

// AimFlag is the movement state's flag that announces the aim points (the seventh optional sub-structure, state +0x140):
// CODE (the C++ server's docs/ training-bots.md 15.2 items 2-3, the client's weapon aim system 0xb37150 reads the array only with the
// flag set; the reader 0xc5f680 -> 0xc5c4f0 -> 0xc5fbf0, its order checked in the dump's disassembly 2026-11-01). WriteMovement
// sets it exactly where points are given.
const AimFlag = 0x40000

// PulledFlag is the movement state's flag of a MoveTo's held flight (mover/pull.go), which announces its block (the first optional
// sub-structure, reader 0xc5c720 -> 0xc602f0; the C++ server's docs/ movement-abilities.md "StateMoveTo"). WriteMovement sets it exactly
// where a block is given: the owner's prediction keeps the flag for the whole flight (activation 0xC43CC0 sets it, deactivation
// 0xC439B0 clears it), so a record without it differs at +0x0 in the compare 0xC63E00 on every tick of a pull.
const PulledFlag = 0x10

// PullBlock is the pull's block (state +0xA0): the last place the pull made progress from (+0x00, three floats), the steps since
// without progress (+0x10, read as 16 bits) and the status (+0x14, read as a byte).
type PullBlock struct {
	Progress [3]float64
	Count    uint16
	Status   uint8
}

// pullPart writes the pull block as the client reads it (0xc5c720 -> 0xc602f0): present; against no base; the status as a byte
// against 0 (0xc6036b, 8 bits); the progress point (0xc61ce0: a bit for any part, then per part a bit and the raw float,
// 0xc61ef0, against the zero vector 0x3241710); the count against 0 (0xc603f5, 16 bits).
func pullPart(out *bits.Writer, b *PullBlock) {
	out.Bit(true)
	out.Bit(true)
	if b.Status != 0 {
		out.Bit(true)
		out.Bits(uint64(b.Status), 8)
	} else {
		out.Bit(false)
	}
	var raw [3]uint32
	any := false
	for k, v := range b.Progress {
		raw[k] = math.Float32bits(float32(v))
		any = any || raw[k] != 0
	}
	out.Bit(any)
	if any {
		for _, r := range raw {
			out.Bit(r != 0)
			if r != 0 {
				out.F32(math.Float32frombits(r))
			}
		}
	}
	if b.Count != 0 {
		out.Bit(true)
		out.Bits(uint64(b.Count), 16)
	} else {
		out.Bit(false)
	}
}

// climbPart writes the block (the client's reader 0xc5ce90 -> 0xc61250): present; against no base; the status and the
// side as bytes against 0; the three ticks as signed differences from the reference tick (widths 4, 10, then 32 bits);
// the entry against 0 (widths 3, 10); the normal as a grouped vector on the 1/1024 grid.
func climbPart(out *bits.Writer, b *ClimbBlock, reference uint32) {
	out.Bit(true)
	out.Bit(true)
	for _, v := range [2]uint8{b.Status, b.Side} {
		if v != 0 {
			out.Bit(true)
			out.Bits(uint64(v), 8)
		} else {
			out.Bit(false)
		}
	}
	for _, t := range [3]uint32{b.StatusTick, b.StartTick, b.AwayTick} {
		if d := int64(int32(t - reference)); d != 0 {
			delta(out, d, 4, 10)
		} else {
			out.Bit(false)
		}
	}
	if b.Entry != 0 {
		delta(out, int64(int32(b.Entry)), 3, 10)
	} else {
		out.Bit(false)
	}
	var lanes [3]int64
	any := false
	for i, axis := range b.Normal {
		lanes[i] = round(axis * PositionUnits)
		any = any || lanes[i] != 0
	}
	if !any {
		out.Bit(false)
		return
	}
	out.Bit(true)
	for _, k := range lanes {
		if k != 0 {
			delta(out, k, 8, 10, 24)
		} else {
			out.Bit(false)
		}
	}
}

// Frame returns a pointer for the optional frame fields of Movement.
func FramePtr(frame int) *int { return &frame }

// round rounds halves to the even number.
func round(x float64) int64 { return int64(math.RoundToEven(x)) }

// selector writes a present value at the width that a unary selector picks: 1 = the first width, 01 the second,
// 001 the third.
func selector(out *bits.Writer, value int64, widthIndex, width int) {
	out.Bit(true)
	for i := 0; i < widthIndex; i++ {
		out.Bit(false)
	}
	out.Bit(true)
	out.Bits(uint64(value)&(1<<width-1), width)
}

// delta writes a present signed value at the smallest of the field's widths it fits, else in 32 bits after a 0
// for every width. The client sign-extends the short forms.
func delta(out *bits.Writer, value int64, widths ...int) {
	out.Bit(true)
	for _, width := range widths {
		if -(1<<(width-1)) <= value && value < 1<<(width-1) {
			out.Bit(true)
			out.Bits(uint64(value)&(1<<width-1), width)
			return
		}
		out.Bit(false)
	}
	out.Bits(uint64(value)&0xFFFFFFFF, 32)
}

// throttle writes an s8 throttle: 1 and its byte, or 0 for the reference state's 0.
func throttle(out *bits.Writer, value int) {
	if value != 0 {
		out.Bit(true)
		out.Bits(uint64(value)&0xFF, 8)
	} else {
		out.Bit(false)
	}
}

var errNeedFrame = errors.New("world: a state with an input frame needs the record's frame")

// inputFrame is +36 as the record carries it: nil for the record's own frame (+8, frame; nil if not known).
func inputFrame(state *Movement, frame *uint32) (*uint32, error) {
	if state.InputFrame == nil {
		return nil, nil
	}
	if frame == nil {
		return nil, errNeedFrame
	}
	value := uint32(*state.InputFrame)
	if value == *frame {
		return nil, nil
	}
	return &value, nil
}

// inputFields is +16 to +40 (client routine to client routine) of a record whose command frame (+8) is frame.
// Their reference values: +16 = 0, +20 = +40 = 0xFFFFFFFF, +24 = 0.0, +28 = 1.0, +32 to +35 = 0, +36 = 0xFFFFFFFF.
func inputFields(out *bits.Writer, state *Movement, frame *uint32) error {
	if state.AirTicks != 0 {
		delta(out, int64(state.AirTicks), 4, 10) // +16 the ticks in the air
	} else {
		out.Bit(false)
	}
	// +20, the mover's knockback frame +0xD54, is always the reference's 0xFFFFFFFF: the server's knockbacks write none, as the
	// client's receiver does in the branch its caller takes (mover/knock.go).
	out.Bit(false)
	if gravity := round(state.Gravity * PositionUnits); gravity != 0 {
		delta(out, gravity, 8, 10, 24) // +24 the gravity scale, at 1/1024
	} else {
		out.Bit(false)
	}
	if v := round((state.Scale - 1) * PositionUnits); state.Scale != 0 && v != 0 {
		delta(out, v, 8, 10, 24) // +28 the scale, at 1/1024 from its reference 1.0 (from main)
	} else {
		out.Bit(false)
	}
	// +36, the frame of the last command with throttles: a 0 bit makes it the record's frame (+8); else 1 and 0
	// keep the reference's "never", 1 1 0 and 32 bits set it. The client reads +34 and +35 only when +36 is not
	// +8, else it copies +32 and +33: so the record's own frame always goes as the 0 bit,
	// without +34/+35 (written, they were read as the next fields, which led to crashes).
	input, err := inputFrame(state, frame)
	if err != nil {
		return err
	}
	switch {
	case input == nil:
		out.Bit(false)
	case *input == NoInput:
		out.Bit(true)
		out.Bit(false)
	default:
		out.Bit(true)
		out.Bit(true)
		out.Bit(false)
		out.Bits(uint64(*input), 32)
	}
	if state.CrouchFrame == nil {
		out.Bit(false) // +40: the reference's "never"
	} else {
		out.Bit(true) // +40, the frame it last stood up in: 1 0 and 32 bits
		out.Bit(false)
		out.Bits(uint64(uint32(*state.CrouchFrame)), 32)
	}
	for _, t := range state.Throttles { // +32 right, +33 forward
		throttle(out, t)
	}
	if input != nil {
		for _, t := range state.InputThrottles { // +34, +35: the throttles of command +36
			throttle(out, t)
		}
	}
	return nil
}

// steps writes a spring offset (+52, +56; client routine): the reference's steps (0) plus a signed delta.
func steps(out *bits.Writer, n int) {
	if n != 0 {
		delta(out, int64(n), 8, 12, 17)
	} else {
		out.Bit(false)
	}
}

// WriteMovement writes the movement-state block. Its frame is frameBack frames before the base (client routine:
// the packet frame on ch3, CreateBase on the create path; nil base: not known); 0 is the base itself.
func WriteMovement(out *bits.Writer, state *Movement, frameBack int, base *uint32) error {
	var frame *uint32
	if base != nil {
		f := *base - uint32(frameBack)
		frame = &f
	}
	flagBytes(out, recordFlags(state))
	out.Bit(false) // +4: positions and velocity at 1/1024 m
	commandFrame(out, frameBack)
	breakCounter(out, state.Break)
	if pitch := uint64(state.Pitch) & 0xFFFF; pitch != 0 {
		selector(out, int64(pitch), 2, 16) // +66 the aim pitch; widths 8, 10, 16
	} else {
		out.Bit(false)
	}
	if err := inputFields(out, state, frame); err != nil {
		return err
	}
	for _, angle := range [3]uint64{uint64(state.Yaw) & 0xFFFF, uint64(state.Tilt) & 0xFFFF, uint64(state.Roll) & 0xFFFF} { // Euler yaw, pitch, roll; widths 8, 10, 16
		if angle != 0 {
			selector(out, int64(angle), 2, 16)
		} else {
			out.Bit(false)
		}
	}
	for _, axis := range state.Position { // always three; widths 8, 10, 24
		selector(out, round(axis*PositionUnits), 2, 24)
	}
	velocity(out, state.Velocity)
	subStructures(out, state, base)
	parent(out, state.Parent)
	steps(out, state.Spring[0]) // +52
	if speed := round(state.SpringSpeed * PositionUnits); speed != 0 {
		delta(out, speed, 8, 10, 24) // +60 the spring speed, at 1/1024
	} else {
		out.Bit(false)
	}
	steps(out, state.Spring[1]) // +56
	animPart(out, state, nil)   // +384
	fall(out, state.Fall)
	return out.Err()
}

// recordFlags are the flags a record of the state carries: its blocks' flags are set exactly where it has the block.
func recordFlags(state *Movement) uint32 {
	flags := state.Flags &^ (ClimbFlag | LedgeFlag | PulledFlag | RollFlag | RopeFlag | AimFlag)
	if state.Aim.Count > 0 {
		flags |= AimFlag
	}
	if state.Rope != nil {
		flags |= RopeFlag
	}
	if state.Rolling != nil {
		flags |= RollFlag
	}
	if state.Climb != nil {
		flags |= ClimbFlag
	}
	if state.Ledge != nil {
		flags |= LedgeFlag
	}
	if state.Pull != nil {
		flags |= PulledFlag
	}
	return flags
}

// flagBytes writes the flags: four optional bytes, low first, behind one presence bit.
func flagBytes(out *bits.Writer, flags uint32) {
	if flags == 0 {
		out.Bit(false)
		return
	}
	out.Bit(true)
	for k := 0; k < 4; k++ { // four optional bytes, low first
		b := byte(flags >> (8 * k))
		out.Bit(b != 0)
		if b != 0 {
			out.Bits(uint64(b), 8)
		}
	}
}

// commandFrame writes +8, the command frame as frameBack frames before the base.
func commandFrame(out *bits.Writer, frameBack int) {
	if frameBack == 0 {
		out.Bit(false) // +8: the command frame is the base
		return
	}
	out.Bit(true)
	framesBack(out, frameBack)
}

// framesBack writes a frame as how far before the base it is, at the smallest of the widths 4 and 10, else in 32 bits (0xc66d00
// after its presence bit, which a record's reference frame does not have).
func framesBack(out *bits.Writer, frameBack int) {
	switch {
	case frameBack >= 0 && frameBack < 16:
		out.Bit(true)
		out.Bits(uint64(frameBack), 4)
	case frameBack >= 16 && frameBack < 1024:
		out.Bit(false) // not the 4-bit width: the 10-bit one
		out.Bit(true)
		out.Bits(uint64(frameBack), 10)
	default:
		out.Bits(0, 2) // no width picked: 32 bits follow
		out.Bits(uint64(uint32(frameBack)), 32)
	}
}

// breakCounter writes +12: 1, 1 and a signed byte, else 1, 0 and 32 bits; 0 for the reference's 0.
func breakCounter(out *bits.Writer, b int) {
	if b == 0 {
		out.Bit(false) // +12
		return
	}
	out.Bit(true)
	if -128 <= b && b <= 127 {
		out.Bit(true)
		out.Bits(uint64(b)&0xFF, 8)
	} else {
		out.Bit(false)
		out.Bits(uint64(uint32(b)), 32)
	}
}

// velocity writes the velocity on the 1/1024 grid: one bit for none, else each axis that is not 0.
func velocity(out *bits.Writer, v [3]float64) {
	var grid [3]int64
	moving := false
	for i, axis := range v {
		grid[i] = round(axis * PositionUnits)
		moving = moving || grid[i] != 0
	}
	if !moving {
		out.Bit(false)
		return
	}
	out.Bit(true)
	for _, axis := range grid {
		if axis != 0 {
			selector(out, axis, 2, 24)
		} else {
			out.Bit(false)
		}
	}
}

// subStructures writes the nine optional sub-structures in the client's order: the third, the roll's block (0xc5cdb0 at +0xD4), the fourth, the climb's block, the fifth, a
// turn state's rate, the sixth, the ledge's block, and the others; what the state does not have is a 0 bit. The client's reader 0xc5f680
// calls the climb's 0xc5ce90, the rate's 0xc5cbf0 (+208) and the ledge's 0xc5c800 in that order.
func subStructures(out *bits.Writer, state *Movement, base *uint32) {
	for i := 0; i < 9; i++ {
		switch {
		case i == 0 && state.Pull != nil:
			pullPart(out, state.Pull)
		case i == 1 && state.Rope != nil:
			ropePart(out, state.Rope)
		case i == 2 && state.Rolling != nil:
			rollPart(out, state.Rolling)
		case i == 3 && state.Climb != nil:
			reference := uint32(0)
			if base != nil {
				reference = *base
			}
			climbPart(out, state.Climb, reference)
		case i == 4 && math.Float32bits(float32(state.SteerRate)) != 0:
			out.Bits(0xF, 4) // present, then the rate's raw float
			out.F32(float32(state.SteerRate))
		case i == 5 && state.Ledge != nil:
			ledgePart(out, state.Ledge)
		case i == 6 && state.Aim.Count > 0:
			aimPart(out, state.Aim.Slice())
		default:
			out.Bit(false)
		}
	}
}

// poseBytes are the offsets in the animation state's 0x100 bytes (+0x180) of what the client reads when the updater takes them
// (0xbceb90): a word that must not be 0, a byte of one flag from offset 4, then the character's block it keeps only on a biped
// (0xc0c230 reads 93 bytes from offset 5), then the updater's three (0xc158b0). Read back in the client (poseprobe): 98 and on.
const (
	poseHeader = 0
	poseLayer  = 6
	poseYaw    = 98
)

// posePart writes the animation state as the client reads it (0xc5fd10: a presence bit, the base's bytes, a changed bit, then
// 0x1778e80 over its 16 runs of 16 bytes: a bit per 4 runs, 0x1778610 per run: a bit, a bit per word, a bit and 8 bits per byte;
// what no bit marks stays the base's). Only the bytes the client uses here are marked: the rest stays 0 in every state we send.
// The updater's numbers are 0xc158b0's: byte = value*127 + 128.
func posePart(out *bits.Writer, p AimPose) {
	if !p.Present {
		out.Bit(false)
		return
	}
	out.Bit(true)
	out.Bit(true)
	var marked markedBytes
	if p.Alias != 0 {
		// 0xC0C230 reads from offset 5: a byte of three flags, then the layers (0xC93x0: a u32, a u16, then 0xC9000: (u16-32768)/65534+0.5).
		phase := uint16(math.Round(float64(p.Phase-0.5)*65534) + 32768)
		marked.mark(poseHeader, 1)
		for i := range 4 {
			marked.mark(poseLayer+i, byte(p.Alias>>(8*i)))
		}
		marked.mark(poseLayer+6, byte(phase))
		marked.mark(poseLayer+7, byte(phase>>8))
	} else {
		dead := byte(128)
		if p.Dead {
			dead = 255
		}
		marked.mark(poseHeader, 1)
		marked.mark(poseYaw, poseByte(p.Yaw))
		marked.mark(poseYaw+1, poseByte(p.Pitch))
		marked.mark(poseYaw+2, dead)
	}
	maskBytes(out, &marked)
}

// animPart writes the animation state: a turret's or layer's (posePart, only whole), a biped's against the reference's bytes (the
// reference state's are zeros), else none.
func animPart(out *bits.Writer, state, base *Movement) {
	switch {
	case state.Pose.Present:
		posePart(out, state.Pose)
	case state.Biped.Present:
		block := state.Biped.Block()
		var reference [0x100]byte
		if base != nil {
			reference = base.Biped.Block()
		}
		out.Bit(true)
		out.Bit(block != reference) // 0: the reference's bytes
		if block != reference {
			marked := markedBytes{vals: block}
			for w := 0; w < len(block); w += 8 { // a word at a time: most of a pose's bytes are the reference's
				diff := binary.LittleEndian.Uint64(block[w:]) ^ binary.LittleEndian.Uint64(reference[w:])
				for diff != 0 {
					at := mathbits.TrailingZeros64(diff) / 8
					k := w + at
					marked.set[k>>6] |= 1 << (k & 63)
					diff &^= 0xFF << (at * 8)
				}
			}
			maskBytes(out, &marked)
		}
	default:
		out.Bit(false)
	}
}

// markedBytes is which of the 256 bytes of an animation state a record carries (set, a bit per byte) and their values.
type markedBytes struct {
	set  [4]uint64
	vals [0x100]byte
}

func (m *markedBytes) mark(k int, b byte) {
	m.set[k>>6] |= 1 << (k & 63)
	m.vals[k] = b
}

// has reports whether a byte of from..from+n is marked; n is 1, 4, 16 or 64 and from a multiple of it, so the bits are in one word.
func (m *markedBytes) has(from, n int) bool {
	word := m.set[from>>6] >> (from & 63)
	if n < 64 {
		word &= 1<<n - 1
	}
	return word != 0
}

// maskBytes writes the bytes marked says as 0x1778e80 reads them over the 256: a bit per 64 bytes, then per 16 (0x1778610) a bit, a bit
// per word, a bit and 8 bits per byte; what no bit marks stays the reference's.
func maskBytes(out *bits.Writer, marked *markedBytes) {
	// the bits go into acc, the first in its lowest bit as out takes them, and out in runs: a pose of many bytes was hundreds
	// of one-bit writes, most of a reel cut's movement parts (2026-12-19)
	var acc uint64
	n := 0
	put := func(v uint64, count int) {
		if n+count > 64 {
			out.Bits(acc, n)
			acc, n = 0, 0
		}
		acc |= v << n
		n += count
	}
	bit := func(on bool) uint64 {
		if on {
			return 1
		}
		return 0
	}
	for group := 0; group < 0x100; group += 0x40 {
		put(bit(marked.has(group, 0x40)), 1)
		if !marked.has(group, 0x40) {
			continue
		}
		for run := group; run < group+0x40; run += 0x10 {
			put(bit(marked.has(run, 0x10)), 1)
			if !marked.has(run, 0x10) {
				continue
			}
			for word := run; word < run+0x10; word += 4 {
				put(bit(marked.has(word, 4)), 1)
				if !marked.has(word, 4) {
					continue
				}
				for k := word; k < word+4; k++ {
					if marked.has(k, 1) {
						put(1|uint64(marked.vals[k])<<1, 9)
					} else {
						put(0, 1)
					}
				}
			}
		}
	}
	out.Bits(acc, n)
}

// PoseValue is a pose value as the client has it after the byte the record carries (poseByte; the inverse servertest's
// decoder reads, (byte - 128) / 127).
func PoseValue(v float32) float32 { return (float32(poseByte(v)) - 128) / 127 }

// poseByte is a value in [-1, 1] as the updater's byte.
func poseByte(v float32) byte {
	v = max(min(v, 1), -1)
	return byte(int(v*127 + 128.5))
}

// aimPart writes the aim points as the client reads them (0xc5c4f0: a presence bit, then a bit that drops the base, so the
// elements compare with zeros; 0xc5fbf0: the count as 0xc61b60 reads an integer against the base's count (breakCounter's form),
// each element's direction as 0xc61ce0 reads three floats (a group bit, then per float a bit and its 32 raw bits), then each
// element's fourth word as 0xc61b60 (0: one bit)). CODE (the call order in the dump: 0xc5fc2f count, 0xc5fc8e per vector,
// 0xc5fcce per word); the element layout is the C++ server's docs/ training-bots.md 15.2 item 3.
func aimPart(out *bits.Writer, aim [][3]float64) {
	out.Bit(true)
	out.Bit(true)
	breakCounter(out, len(aim))
	for _, d := range aim {
		var raw [3]uint32
		any := false
		for i, v := range d {
			raw[i] = math.Float32bits(float32(v))
			any = any || raw[i] != 0
		}
		out.Bit(any)
		if !any {
			continue
		}
		for _, r := range raw {
			out.Bit(r != 0)
			if r != 0 {
				out.Bits(uint64(r), 32)
			}
		}
	}
	for range aim {
		out.Bit(false)
	}
}

// rollPart writes the roll block as the client reads it (0xc5cdb0 -> 0xc60f30): present; against no base; the five floats on
// the 1/1024 grid against 0 (0xc66e30 with its flag 1); the frame as a signed difference from 0 (absent for 0, widths 4 and 10
// of the table 0x2d17d40, else 32 bits; 0xc61014..0xc61127); the bytes +0x18, +0x19 and +0x1A as one bit each.
func rollPart(out *bits.Writer, b *RollBlock) {
	out.Bit(true)
	out.Bit(true)
	for _, v := range b.Values {
		gridFloat(out, v, PositionUnits)
	}
	if b.Frame != 0 {
		delta(out, int64(int32(b.Frame)), 4, 10)
	} else {
		out.Bit(false)
	}
	out.Bit(b.Glide)
	out.Bit(b.Other)
	out.Bit(b.Armed)
}

// gridFloat writes a value as its number of steps of 1/scale against a base of 0 (0xc67260, whose grid is 1/256 with its flag argument 0
// and 1/1024 otherwise): a 0 bit for none.
func gridFloat(out *bits.Writer, v, scale float64) {
	if n := round(v * scale); n != 0 {
		delta(out, n, 8, 10, 24)
	} else {
		out.Bit(false)
	}
}

// ledgeUnits is the grid of the ledge block's numbers: 1/256.
const ledgeUnits = 256

// ledgePart writes the ledge block as the client reads it (0xc5c800): present; against no base; the status as an optional byte; the three
// times and speeds on the 1/256 grid (0xc66e30 with its flag 0); the integer at +0x0c, always 0 here (0xc61b60); the edge as a group on the
// same grid (0xc673d0); the yaw raw (0xc61860); the number of points, then each point as raw floats (0xc61ce0, 0xc61ef0).
func ledgePart(out *bits.Writer, b *LedgeBlock) {
	out.Bit(true)
	out.Bit(true)
	out.Bit(b.Status != 0)
	if b.Status != 0 {
		out.Bits(uint64(b.Status)&0xFF, 8)
	}
	for _, v := range [3]float64{b.Duration, b.Elapsed, b.Speed} {
		gridFloat(out, v, ledgeUnits)
	}
	out.Bit(false) // +0x0c
	edge := false
	for _, v := range b.Edge {
		edge = edge || round(v*ledgeUnits) != 0
	}
	out.Bit(edge)
	if edge {
		for _, v := range b.Edge {
			gridFloat(out, v, ledgeUnits)
		}
	}
	out.Bit(b.Yaw != 0)
	if b.Yaw != 0 {
		out.Bit(true)
		out.F32(float32(b.Yaw))
	}
	out.Bit(len(b.Path) != 0)
	if len(b.Path) != 0 {
		out.Bit(true)
		out.Bits(uint64(len(b.Path))&0xFF, 8)
	}
	for _, p := range b.Path {
		out.Bit(true)
		for _, v := range p {
			out.Bit(true)
			out.F32(float32(v))
		}
	}
}

// parent writes the parent block: 0 for world space, else 1, the entity and the key.
func parent(out *bits.Writer, p *Parent) {
	if p == nil {
		out.Bit(false) // no parent: world space
		return
	}
	out.Bit(true)
	out.Bits(uint64(p.Entity), 32)
	out.Bits(uint64(p.Key), 32)
}

// fall writes +832: three optional raw floats, gravity's part of the velocity.
func fall(out *bits.Writer, value float64) {
	if value == 0 {
		out.Bit(false)
		return
	}
	out.Bit(true)
	out.Bit(false)
	out.Bit(true)
	out.F32(float32(value))
	out.Bit(false)
}

// recordScratch are the streams MovementRecord writes the movement into before it knows its length.
var recordScratch = sync.Pool{New: func() any { return new(bits.Writer) }}

// MovementRecord is a ch3 record: 12 bits of length (counting themselves), a 0 bit, the movement state at the
// packet frame tick, or at the state's own frame (which must not be after the packet frame). A negative tick
// means it is not known.
func MovementRecord(state *Movement, tick *uint32) (*bits.Writer, error) {
	return AppendMovementRecord(&bits.Writer{}, state, tick)
}

// AppendMovementRecord writes the same ch3 record directly into out.
func AppendMovementRecord(out *bits.Writer, state *Movement, tick *uint32) (*bits.Writer, error) {
	frameBack := 0
	if state.Frame != nil && tick != nil {
		frameBack = int(*tick) - *state.Frame
		if frameBack < 0 {
			return nil, fmt.Errorf("world: a state of frame %d cannot go in packet frame %d", *state.Frame, *tick)
		}
	}
	body := recordScratch.Get().(*bits.Writer)
	defer recordScratch.Put(body)
	body.Reset()
	body.Bit(false)
	if err := WriteMovement(body, state, frameBack, tick); err != nil {
		return nil, err
	}
	return lengthPrefixed(out, body)
}

// lengthPrefixed is a ch3 record's body behind its 12 bits of length, which count themselves.
func lengthPrefixed(out, body *bits.Writer) (*bits.Writer, error) {
	if out.Len() == 0 { // a stream of the record alone; a payload grows by doubling, not to the bit at each record
		out.Reserve(12 + body.Len())
	}
	out.Bits(uint64(12+body.Len()), 12)
	out.Append(body)
	return out, out.Err()
}

// PlainMovement reports whether a state can be either side of a record against another state: it has only what each frame of a
// body that walks, jumps and aims changes, at the packet frame, its biped block too. The rest goes whole (MovementRecord).
func PlainMovement(s *Movement) bool {
	return s.Frame == nil && s.CrouchFrame == nil && s.Fall == 0 && s.SteerRate == 0 && !s.Pose.Present && s.Aim.Count == 0 &&
		s.Climb == nil && s.Ledge == nil && s.Pull == nil && s.Rolling == nil && s.Rope == nil && s.Parent == nil
}

// GoesAgainst reports whether state can go as a record against base. A change of the break counter goes whole: it tells the client
// the body's place is discontinuous. A map object's scale stays what it was. A biped block goes against the reference's bytes, so
// both or neither have one.
func GoesAgainst(state, base *Movement) bool {
	return PlainMovement(state) && PlainMovement(base) && state.Break == base.Break && state.Scale == base.Scale &&
		state.Biped.Present == base.Biped.Present
}

// MovementRecordAgainst is a ch3 record of the state at packet frame tick, written against base, the state of the entity's record of
// frame baseFrame (GoesAgainst must hold). The client looks that record up in the entity's ring and drops this one, silently, when
// it does not have it (0x7ca130): so base must be a record it is known to have.
func MovementRecordAgainst(state, base *Movement, baseFrame, tick uint32) (*bits.Writer, error) {
	return appendMovementRecordAgainst(&bits.Writer{}, state, base, baseFrame, tick)
}

func appendMovementRecordAgainst(out *bits.Writer, state, base *Movement, baseFrame, tick uint32) (*bits.Writer, error) {
	body := recordScratch.Get().(*bits.Writer)
	defer recordScratch.Put(body)
	body.Reset()
	body.Bit(true)
	framesBack(body, int(tick-baseFrame))
	if err := writeMovementAgainst(body, state, base, baseFrame, tick); err != nil {
		return nil, err
	}
	return lengthPrefixed(out, body)
}

// writeMovementAgainst writes the movement-state block against a reference (the reader 0xc5f680 given it): every field is one 0 bit
// when it is the reference's, else its difference from it at the field's widths, but for the flags (XOR, 0xc619b0) and the
// throttles (the value itself, 0xc61c50), and the biped block (its bytes against the reference's, animPart). The parts PlainMovement
// leaves out are the reference's by a 0 bit.
func writeMovementAgainst(out *bits.Writer, state, base *Movement, baseFrame, frame uint32) error {
	flagBytes(out, recordFlags(state)^recordFlags(base))
	out.Bit(false) // +4: positions and velocity at 1/1024 m
	out.Bit(false) // +8: the command frame is the packet frame
	out.Bit(false) // +12: the break counter
	word(out, state.Pitch, base.Pitch)
	differs(out, int64(state.AirTicks-base.AirTicks), 4, 10) // +16
	out.Bit(false)                                           // +20
	differs(out, gridDifference(state.Gravity, base.Gravity), 8, 10, 24)
	out.Bit(false) // +28
	input, err := inputFrame(state, &frame)
	if err != nil {
		return err
	}
	baseInput, err := inputFrame(base, &baseFrame) // nil: +36 of the reference is its own frame, its +34, +35 its +32, +33
	if err != nil {
		return err
	}
	kept := baseFrame
	baseThrottles := base.Throttles
	if baseInput != nil {
		kept = *baseInput
		baseThrottles = base.InputThrottles
	}
	switch { // +36 (0xc61e50): 0 is the record's own frame, 1 0 the reference's, 1 1 0 and 32 bits any other
	case input == nil:
		out.Bit(false)
	case *input == kept:
		out.Bit(true)
		out.Bit(false)
	default:
		out.Bit(true)
		out.Bit(true)
		out.Bit(false)
		out.Bits(uint64(*input), 32)
	}
	out.Bit(false) // +40
	for i, t := range state.Throttles {
		throttleAgainst(out, t, base.Throttles[i])
	}
	if input != nil {
		for i, t := range state.InputThrottles {
			throttleAgainst(out, t, baseThrottles[i])
		}
	}
	word(out, state.Yaw, base.Yaw)
	word(out, state.Tilt, base.Tilt)
	word(out, state.Roll, base.Roll)
	for i := range state.Position {
		differs(out, gridDifference(state.Position[i], base.Position[i]), 8, 10, 24)
	}
	var moved [3]int64
	for i := range moved {
		moved[i] = gridDifference(state.Velocity[i], base.Velocity[i])
	}
	out.Bit(moved != [3]int64{}) // a 0 is the reference's velocity
	if moved != [3]int64{} {
		for _, d := range moved {
			differs(out, d, 8, 10, 24)
		}
	}
	for range 9 { // the optional sub-structures
		out.Bit(false)
	}
	out.Bit(false) // the parent
	differs(out, int64(state.Spring[0]-base.Spring[0]), 8, 12, 17)
	differs(out, gridDifference(state.SpringSpeed, base.SpringSpeed), 8, 10, 24)
	differs(out, int64(state.Spring[1]-base.Spring[1]), 8, 12, 17)
	animPart(out, state, base) // the animation state
	out.Bit(false)             // +832
	return out.Err()
}

// differs writes a difference from the reference: one 0 bit for none.
func differs(out *bits.Writer, d int64, widths ...int) {
	if d == 0 {
		out.Bit(false)
		return
	}
	delta(out, d, widths...)
}

// word writes an angle against the reference's, the short way round.
func word(out *bits.Writer, value, reference int) {
	differs(out, int64(int16(uint16(value)-uint16(reference))), 8, 10, 16)
}

// gridDifference is how many steps of the 1/1024 grid a value is from the reference.
func gridDifference(value, reference float64) int64 {
	return round(value*PositionUnits) - round(reference*PositionUnits)
}

// throttleAgainst writes a throttle against the reference's: 0 for the same, else 1 and the value's byte.
func throttleAgainst(out *bits.Writer, value, reference int) {
	if value == reference {
		out.Bit(false)
		return
	}
	out.Bit(true)
	out.Bits(uint64(value)&0xFF, 8)
}

// Turn is the quaternion (x y z w) the client keeps for an entity's turn from this record: the record's reader 0xC5FF00 turns
// the three angles (yaw, tilt, roll) into radians (times 0x38C90FDB, 2 pi / 65536), builds their matrix (0x69E980: Ry(yaw)
// Rx(tilt) Rz(roll) as rows) and keeps it as a quaternion (0x184BAA0, normalised by 0x5F3AA0 with rsqrtps and one Newton step).
// After glorp-doom's world.Movement.Turn, on the CPU's own estimate (contacts.RsqrtEstimate) where it read a Zen table.
// shortcut: sinf and cosf (0x2501350, 0x2500E50) are taken as rounded right; they gave Dorado's cart's bits (glorp-doom check 21).
// Upgrade if a record's angles give other bits.
func (m *Movement) Turn() [4]float32 {
	unit := math.Float32frombits(0x38C90FDB)
	radians := func(units int) float32 { return float32(float32(int16(units)) * unit) }
	sincos := func(units int) (float32, float32) {
		s, c := math.Sincos(float64(radians(units)))
		return float32(s), float32(c)
	}
	sa, ca := sincos(m.Yaw)
	sb, cb := sincos(m.Tilt)
	sc, cc := sincos(m.Roll)
	// 0x69E980
	r0 := [3]float32{float32(float32(sc*sb)*sa) + float32(cc*ca), float32(sc * cb), float32(float32(sc*sb)*ca) - float32(cc*sa)}
	r1 := [3]float32{float32(float32(cc*sb)*sa) - float32(sc*ca), float32(cc * cb), float32(float32(cc*sb)*ca) + float32(sc*sa)}
	r2 := [3]float32{float32(cb * sa), -sb, float32(cb * ca)}
	// 0x184BAA0: four times the quaternion, by the largest of the trace and the diagonal
	var q [4]float32
	trace := float32(float32(float32(r1[1]+r0[0])+r2[2]) + 1)
	switch {
	case trace >= 1:
		q = [4]float32{r1[2] - r2[1], r2[0] - r0[2], r0[1] - r1[0], trace}
	case r0[0] > r1[1] && r0[0] > r2[2]:
		q = [4]float32{float32(float32(r0[0]-r1[1])-r2[2]) + 1, r1[0] + r0[1], r0[2] + r2[0], r1[2] - r2[1]}
	case r1[1] > r2[2]:
		q = [4]float32{r1[0] + r0[1], float32(float32(r1[1]-r2[2])-r0[0]) + 1, r2[1] + r1[2], r2[0] - r0[2]}
	default:
		q = [4]float32{r0[2] + r2[0], r2[1] + r1[2], float32(float32(r2[2]-r0[0])-r1[1]) + 1, r0[1] - r1[0]}
	}
	// 0x5F3AA0 (haddps twice, then rsqrtps refined once: (3 - r r n) (0.5 r))
	n := float32(float32(q[0]*q[0])+float32(q[1]*q[1])) + float32(float32(q[2]*q[2])+float32(q[3]*q[3]))
	if float32(float32(float32(q[0]*q[0])+float32(q[1]*q[1]))+float32(q[2]*q[2]))+float32(q[3]*q[3]) < math.Float32frombits(0x03C80000) {
		return [4]float32{0, 0, 0, 1}
	}
	e := contacts.RsqrtEstimate(n)
	k := float32(float32(3-float32(float32(e*e)*n)) * float32(0.5*e))
	for i := range q {
		q[i] = float32(k * q[i])
	}
	return q
}

// Rows is the matrix the client keeps for an entity it places from this record, the one its finder turns a point of the
// entity's frame into the world with and makes a found point local by (the type 1 component's rows +0x60..+0x9F, read by
// 0xC61FD0 at 0xC625D5 for an entity with no parent; 0xC37E00 makes p = ((y row1 + x row0) + z row2) + row3 of them). Rows
// 0..2 are its turn (Turn, made back into a matrix by the SSE builder at 0x68BFC6), row 3 its place on the 1/1024 grid. After
// glorp-doom's world.Movement.Rows. MEASURED there (check 21 run 2026-11-02 23:00, CARTWATCH): all twelve dwords of rows 0..2 of
// Dorado's cart (yaw 16621, tilt -4, roll 0), the fourth lanes too. INFERRED: the writer of the matrix is that builder (not
// traced).
func (m *Movement) Rows() [4][4]float32 {
	q := m.Turn()
	// 0x68BFC6, lane by lane: t = 2q
	x, y, z, w := q[0], q[1], q[2], q[3]
	tx, ty, tz := x+x, y+y, z+z
	var place [3]float64
	for i, axis := range m.Position {
		place[i] = float64(round(axis*PositionUnits)) / PositionUnits
	}
	return [4][4]float32{
		{float32(-float32(y*ty)-float32(z*tz)) + 1, float32(x*ty) + float32(w*tz), float32(x*tz) - float32(w*ty), float32(y*tz) - float32(w*tx)},
		{float32(x*ty) - float32(w*tz), float32(-float32(x*tx)-float32(z*tz)) + 1, float32(y*tz) + float32(w*tx), float32(x*ty) - float32(z*tz)},
		{float32(x*tz) + float32(w*ty), float32(y*tz) - float32(w*tx), float32(-float32(x*tx)-float32(y*ty)) + 1, float32(x*tx) - float32(y*ty)},
		{float32(place[0]), float32(place[1]), float32(place[2]), 0},
	}
}
