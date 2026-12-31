// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// registerMovement registers the states that read the movement of an entity or hang a controller or modifier on its mover.
func registerMovement(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &trackMovement{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateTrackMovement)
	r.State(func(s *runtime.State) runtime.Hooks { return &wallState{Base: runtime.Base{State: s}} }, mover.ClimbStateClass)
	r.State(func(s *runtime.State) runtime.Hooks { return &ledgeState{Base: runtime.Base{State: s}} }, mover.LedgeStateClass)
	r.State(func(s *runtime.State) runtime.Hooks { return &rollState{Base: runtime.Base{State: s}} }, mover.RollStateClass)
}

// rollState is the state that hangs the roll on the body's mover while it is on (mover.RollStateClass, mover/roll.go). The
// client's class (vtable 0x266F998) is the modifier states' base with the modifier's class (+0x1C0, 0xD2F980) and its
// configure (+0x1C8, 0xD2F990): it writes no variable, and the match hands its fields to the mover (driver BodyScript.Roll).
// Its update (slot 14, 0xD2F650) reads the entity's movement state (vt+0x60 -> vt+0x260): with the roll flag 0x400000 set and
// the block's hit frame (+0xD4 +0x14) equal to the clock (0x1B71860) it follows m_onCharacterBounce (+0x128) when the hit met another
// character (block +0x19), else m_onBounce (+0x120), through 0x1B73FA0.
type rollState struct {
	runtime.Base
	followed int // the frame whose hit was followed, so a frame's later ticks do not follow it again
}

func (r *rollState) OnEnter() {
	r.followed = -1
	r.Ticks()
}

func (r *rollState) Tick() {
	world, ok := r.Inst.Comp.World.(MovementWorld)
	if !ok || !r.Active || r.followed == r.Inst.Comp.Frame {
		return
	}
	m, ok := world.MovementOf(r.Inst.Comp.Entity)
	if !ok || !m.RollHit {
		return
	}
	r.followed = r.Inst.Comp.Frame
	if m.RollHitOther {
		r.Inst.Follow(r.Node, "m_onCharacterBounce", r.State)
	} else {
		r.Inst.Follow(r.Node, "m_onBounce", r.State)
	}
}

// StateOutputs are the output fields of the controller states, by class: the variables they name are the state's own to write. Every
// client writes them with its own copy of the state, so the driver keeps them out of the owner frames.
var StateOutputs = map[string][]string{
	mover.ClimbStateClass: WallOutputs[:],
	mover.LedgeStateClass: LedgeOutputs[:],
}

// Movement is what the movement states read of an entity's movement at the command frame that runs now.
type Movement struct {
	Flags    int        // the movement state's flags word
	AirTicks int        // its count of ticks in the air, 0 at a take-off
	Velocity [3]float64 // m/s, y up
	// Forward and Right are the throttle bytes.
	Forward, Right int
	// Climb is the status of the wall climb's block, ClimbHung whether the climb modifier hangs on the mover. The
	// block's wall normal and side byte go with it (the wall state writes them to its outputs, wallstate.go). ClimbEntry
	// is the block's entry identifier (+0x18, the client's reader 0xc61250 writes it after the three ticks): bit 12.
	Climb       int
	ClimbHung   bool
	ClimbEntry  uint32
	ClimbNormal [3]float64
	ClimbSide   int
	// Ledge says the ledge block is grabbing (status 1). LedgeEdge is the edge point the block keeps, LedgeYaw the yaw that faces the
	// wall and LedgeHeight how far the edge is over the first point of the path, not below 0.
	Ledge       bool
	LedgeEdge   [3]float64
	LedgeYaw    float64
	LedgeHeight float64
	// LedgeStatus is the ledge block's status (the u16 at +0x0E of block +0x110) while flag 0x20 is set, 0 otherwise: the
	// timed move's update ends its state on 2 (motion_timed.go).
	LedgeStatus int
	// Lift is how far the body's position stands over its feet (the mover's BodyLift: the stance's pogo plus the spring's
	// travel), when HasLift: what STUConfigVarGetEntityBasePosition adds to the feet (driver.BodyWorld, the client's Mover_BodyPosition 0xC371D0).
	Lift    float64
	HasLift bool
	// RollHit says the roll's block recorded a hit in the move of the frame being run (block +0x14 equals it), RollHitOther
	// that the hit met another character's body (block +0x19): the roll state follows its hit plugs on it (rollState.Tick).
	RollHit, RollHitOther bool
}

// MovementWorld is a world with movers: the movement of an entity, false for one it has no mover of. In a world that is none the states
// that read it leave their variables alone.
type MovementWorld interface {
	MovementOf(entity uint32) (Movement, bool)
}

// TrackedMovementWorld is a world that also knows the movement state TrackMovement reads, where that is not the state
// after the frame's step. The client's 0xd3d420 reads the movement through 0x7947e0, the NEWEST entry of the mover's state
// ring (component +0x18, ring +0x420: index +0xdc10, count +0xdc14, 0x370-byte entries), which only 0xc5b640 appends, from
// the mover's per-frame record 0x805970 (copy of the live state +0xD40, time = frame * tick) after the frame's step: the
// statescript frame f runs while the newest entry is step f-1. TrackMovement is the only graph reader of 0x7947e0.
type TrackedMovementWorld interface {
	TrackedMovementOf(entity uint32) (Movement, bool)
}

// The bits of the word TrackMovement keeps, in the client's order: it is sent, and the client compares it with its own.
const (
	bitInAir = iota
	bitOnGround
	bitAscending
	bitDescending
	bitMoving
	bitThrottling
	bitCrouching
	bitLedgeClimbing
	bitWallMoving
	bitOnSlippery
	_ // bit 10, the knockback frame (+20 not 0xFFFFFFFF): always clear (Word)
	bitJumping
	bitWallEntity // the climb block's entry identifier (+0x18) is set: 0xd3d96a tests dword [block+0x18]
)

// movementOutputs are the node's output fields by the bit each takes (the field of bit i is at +0xF0 + 8i of the node, client
// registration 0x1593960). Bit 12, the climb block's entry, has no output here.
var movementOutputs = [...]string{
	stuname.M_out_IsInAir, stuname.M_out_IsOnGround, stuname.M_out_IsAscending, stuname.M_out_IsDescending, stuname.M_out_IsMoving, stuname.M_out_IsThrottling,
	stuname.M_out_IsCrouching, stuname.M_out_IsLedgeClimbing, stuname.M_out_IsWallMoving, stuname.M_out_IsOnSlippery, stuname.M_out_IsKnockedBack, stuname.M_out_IsJumping,
}

// What the client's 0xd3d420 tests the movement state against.
const (
	flagsOffGround  = 0x80000C
	flagCrouched    = 0x2
	flagJumped      = 0x4
	flagNotWalkable = 0x80000 // on ground that cannot be walked on

	climbFound  = 2 // the climb block's first status on a wall
	climbCorner = 5 // its last one

	verticalSpeedMin = 1.1920928955078125e-05 // float at 0x25FB054, its negative at 0x265A118
	speedSquaredMin  = 1.1920928955078125e-06 // float at 0x2656988
)

// trackMovement is STUStatescriptStateTrackMovement (client vtable 0x266ED08: enter 0xD2D000, update 0xD2D050, exit 0xD2CF90): it
// packs the movement of an entity into a word of bits (Movement.Word), writes each bit that changed to the variable its output field
// names, and follows a plug when the entity leaves the ground or lands. The word starts at 0, so the enter writes only the bits that
// are set, the exit writes nothing, and the word is the payload of the owner frame. Bit 7 is the ledge's (set while a grab is
// under way: the client's 0xd3d420 tests the block's status, the u16 at +0x0e, for 1). Bit 10 is a knockback frame on the state (the state's +20 is not 0xFFFFFFFF and not in the future; no knockback of the server's writes one, mover/knock.go). Bit 12 is the climb block's entry identifier (dword +0x18) being set
// while the block is hung (0xd3d965..0xd3d972; no output of the heroes' graphs is this bit, only the word carries it).
type trackMovement struct {
	runtime.Base
	word  int
	frame int                   // the command frame of the last update
	items []runtime.PayloadItem // PayloadItems' last answer
}

func (t *trackMovement) OnEnter() {
	t.word = 0
	t.Ticks()
	t.update()
}

func (t *trackMovement) OnEnd(finished bool) { t.word = 0 }

func (t *trackMovement) Tick() {
	if t.frame != t.Inst.Comp.Frame {
		t.update()
	}
}

func (t *trackMovement) Payload() runtime.Payload { return runtime.Payload{"value": t.word} }

// PayloadItems is Payload as a list, the one list while the word stays (Ability.PayloadItems).
func (t *trackMovement) PayloadItems() []runtime.PayloadItem {
	if t.items == nil || t.items[0].Value != t.word {
		t.items = []runtime.PayloadItem{{Name: "value", Value: t.word}}
	}
	return t.items
}

// update reads the movement once for the command frame.
func (t *trackMovement) update() {
	t.frame = t.Inst.Comp.Frame
	entity := t.Inst.Comp.Entity
	if cfg := t.Field("m_entity"); cfg != nil {
		entity = expr.ToEntity(t.Evaluate(cfg, false))
	}
	world, ok := t.Inst.Comp.World.(MovementWorld)
	if !ok || entity == 0 {
		return
	}
	facts, ok := world.MovementOf(entity)
	if tracked, has := world.(TrackedMovementWorld); has {
		facts, ok = tracked.TrackedMovementOf(entity)
	}
	if !ok {
		return
	}
	was, now := t.word, facts.Word()
	t.word = now
	on := func(word, bit int) bool { return word>>bit&1 != 0 }
	for bit, name := range movementOutputs {
		if on(was, bit) == on(now, bit) {
			continue
		}
		if target, ok := expr.Lvalue(t.Field(name)); ok {
			t.Inst.Write(target, true, on(now, bit))
		}
	}
	// no tick in the air with the entity off the ground before and after: it touched down and took off within the frame
	wasOff, isOff := on(was, bitInAir), on(now, bitInAir)
	hopped := wasOff && isOff && facts.AirTicks == 0
	if t.Active && (wasOff && !isOff || hopped) {
		t.Inst.Follow(t.Node, stuname.M_onAirToGroundPlug, t.State)
	}
	if t.Active && (!wasOff && isOff || hopped) { // what the landing started can have ended the state
		t.Inst.Follow(t.Node, stuname.M_onGroundToAirPlug, t.State)
	}
}

// Word packs the facts into the state's bits as the client's 0xd3d420 does. It computes in float32, so every product and sum is
// rounded, in its order.
func (m Movement) Word() int {
	word := 0
	set := func(bit int, on bool) {
		if on {
			word |= 1 << bit
		}
	}
	x, y, z := expr.F32(m.Velocity[0]), expr.F32(m.Velocity[1]), expr.F32(m.Velocity[2])
	speedSquared := expr.F32(expr.F32(expr.F32(y*y)+expr.F32(x*x)) + expr.F32(z*z))
	offGround := m.Flags&flagsOffGround != 0
	set(bitInAir, offGround)
	set(bitOnGround, !offGround)
	set(bitAscending, y > verticalSpeedMin)
	set(bitDescending, y < -verticalSpeedMin)
	set(bitMoving, speedSquared > speedSquaredMin)
	set(bitThrottling, m.Forward != 0 || m.Right != 0)
	set(bitCrouching, m.Flags&flagCrouched != 0)
	set(bitLedgeClimbing, m.Ledge)
	set(bitWallMoving, m.ClimbHung && m.Climb >= climbFound && m.Climb <= climbCorner)
	set(bitOnSlippery, m.Flags&flagNotWalkable != 0)
	// Bit 10 says the state has a knockback frame (+20, not 0xFFFFFFFF); a knockback of the server's sets none: the client's
	// receiver writes the frame only in a branch no caller takes (mover/knock.go), so the bit stays clear.
	set(bitJumping, m.Flags&flagJumped != 0)
	set(bitWallEntity, m.ClimbHung && m.ClimbEntry != 0)
	return word
}
