// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package mover moves a player's body from its commands the way the client's own mover does, on the map's
// collision, so other players see the body where its owner's client has it.
//
// The client never sends its position, and it moves no body but its own, so the server runs the same mover for
// every player. This is the PC client's character mover, one tick per command frame
// (dt = 16 ms), main tick client routine:
//
//  1. the command; the body turns to its yaw, the pitch is held to +-89 degrees (that sets flag
//     0x200000 for good).
//  2. a held crouch button does not crouch again within 0.15 s of standing up.
//  3. the ground probe, at the feet before anything moves: a ray from the capsule's lower sphere
//     centre (feet + pogo + spring offset + radius) down to the feet, or on the ground to step_down below them
//     (more when fast: tan(max slope) * dt * min(|v|, top stance speed) * 1.1). Ground is a hit whose normal is
//     within the max slope (and whose surface has no NOT_GROUND bit). If the centre misses, a disc of
//     ground_circle_rays points round ground_circle_radius is swept along the same segment through the engine's
//     shapes (contacts.SceneSweep); a mesh hit takes the face normal of the nearest triangle, a polytope hit
//     five short rays round it, and the hit's plane is met under the feet. The sweep's point is 1 cm out of the
//     surface, so feet held by the disc stand 1 cm up, as the client's. No ground without gravity.
//  4. transitions: in the air, ground and v.n < 0.004 lands, else the air ticks count up; on
//     the ground, no ground is a fall. The jump button jumps when on the ground without the latch: the vertical
//     speed becomes jump_speed, flags 0x4 | 0x400 | 0x1. The latch clears on the ground once
//     the button is up. The crouch button crouches on the ground if the crouched capsule fits,
//     and standing up again needs the standing capsule to fit.
//  5. the move context: the ground normal (or up), the horizontal velocity, the axes of the yaw
//     (forward (sin yaw, 0, cos yaw), right (-cos yaw, 0, sin yaw)), the throttles s8 / 127.
//  6. the pogo spring: on the ground the feet snap to the ground; the capsule does not follow at
//     once but springs to pogo above the feet (an implicit damped spring, pogo_frequency and pogo_damping;
//     offsets within 1/512 m rest). A second offset starts at the first one's at a crouch or a stand and wears
//     off by as much as the first moves. In float32, as the client.
//  7. velocity: friction (client routine; in the air with the air values, client routine, plus a quadratic drag
//     toward terminal_velocity while falling), acceleration toward the throttles' wish, the
//     speed cap of the direction, gravity -10 * gravity_scale in the air.
//     Behind gravity the entries of the movement actions run (pushes.go).
//  8. the move: on the ground the velocity follows the ground plane at its horizontal speed;
//     the physics engine moves the capsule by (velocity + spring speed) * dt (package contacts: its contacts
//     with the map's shapes, rounds of Gauss-Seidel over their planes and sweeps, all float32); the feet follow
//     the capsule; the velocity loses what goes into the contact planes and stays horizontal on
//     the ground.
//  9. gravity's part of the velocity (state +832, client routine); positions and velocities on the 1/1024 m grid,
//     the spring offsets as 1/32768 steps of their range.
//
// A hero's numbers are those of its body's STUCharacterMoverComponent, read from the install (Movers), and every tick changes them by
// the movement mods the body's statescript has on (client routine, see modded): a sprint adds 0.5 to
// the speed scalar (run speeds x 1.5) and sets the crouch intent to 0. The statescript's turn states, view locks and
// pitch limits act on the view (turn.go), its rewinds and dashes on the place (rewind.go), and its
// STUStatescriptActionMovementMod (a roll, a jet) and the operations and caps of its STUStatescriptStateMovementMod push the
// velocity after gravity (pushes.go); a knockback (Knock, knock.go) is such an entry and a mod of the ground deceleration for the ticks after it; its thrust state (STUStatescriptStateAccelerate) accelerates it before the velocity phase (thrust.go). Not modelled: mods of heroes
// whose statescript the server does not run, abilities that take over the move (the tick's phase hooks), moving platforms. The
// capsule rests 5 mm out of a wall (the engine's contact skin), not touching it.
//
// Besides the pose it keeps what other clients animate the body from, as the client's own mover writes it into a
// movement state: this command's throttles, and the throttles and tick of the last command that
// had any; and for each command frame the state the owner's client predicted (History), field for field as the
// client compares it with the server's.
//
// The mover computes in float64 and rounds to float32 (f32) at fixed steps; each of those roundings is kept.
package mover

import (
	"math"
	"slices"

	"openwatch/internal/game/stu/stuname"
)

const turn = 2 * math.Pi / 65536

// f32 is the float32 nearest to a value, as the client's arithmetic keeps it.
func f32(x float64) float64 { return float64(float32(x)) }

// Constants rounded to float32 as the client has them.
const (
	pitchRadians float32 = 9.58738019e-05
	pitchUnits   float32 = 10430.3779
	twoPi        float32 = 6.28318548
)

// throttleUnit is 1/127 in float32 (dword_7FF78B523B58).
const throttleUnit float32 = 1.0 / 127

// commandThrottle is the throttle the move starts from, of a command's s8: s8 * (1/127) in float32 (0xC3B76A..0xC3B797). The
// state keeps trunc(t * 127) of the throttle the move reads (stateByte), which for 16 values of an unshaped throttle is one
// less in size (9 -> 8, 13 -> 12, ... 104 -> 103).
func commandThrottle(value int) float64 {
	return f32(float64(max(-127, min(127, value))) * float64(throttleUnit))
}

// stateByte is the s8 the movement state keeps of a throttle the move reads (CODE: the move 0xC3D9C0 takes the context's
// throttles, +0x84 forward at 0xC3DA30 and +0x80 right at 0xC3DA6E, times 127.0 (0x26125F4), held to 127 and -127.0
// (0x2614F74) by minss and maxss, and cvttss2si's truncation goes to state +0xD61 and +0xD60 at 0xC3DA68 and 0xC3DA92).
func stateByte(throttle float64) int {
	return int(max(-127, min(127, f32(throttle*127.0))))
}

// The movement state's flags word, as the client's mover sets it; the flags of a body off the ground are the table's
// (mover.flags.in_air, rules.inAir).
const (
	jumpLatch      = 0x1 // set at the take-off, cleared on the ground once the jump button is up
	crouchedFlag   = 0x2
	jumpedFlag     = 0x4 // in the air after a jump, until the landing
	fellFlag       = 0x8 // in the air after walking off
	realJump       = 0x400
	touchingFlag   = 0x20000  // the last move touched something
	notGroundUnder = 0x80000  // the probe met a surface that is not ground
	attachedFlag   = 0x100000 // an Attach modifier wrote the tick's state (0xC47FC6)
	turnHeld       = 0x200000 // a yaw or pitch was ever held to its limits (client routine; never cleared)
)

// Flags the match reads.
const (
	Crouched = crouchedFlag
	Jumped   = jumpedFlag
	Fell     = fellFlag
	Touching = touchingFlag
)

// Movement mod ops and indexes (mover list +0x6E0, 0x38-byte entries): the op on the value of their index
// and the indexes this mover applies (client routine, jump table at RVA 0xC3D920).
const (
	OpAdd = iota
	OpMultiply
	OpSet
	OpMinimum
	OpMaximum
	OpClamp
)

const (
	modSpeed = iota
	modAccelGround
	modAccelAir
	modAccelTouching
	modDecelGround
	modDecelGroundBase
	modDecelGroundSpeed
	modDecelAir
	modDecelAirBase
	modDecelAirSpeed
	modJumpSpeed
	modGravity
	_
	modTerminal
	modTerminalUp
	modGroundAccel
	modGroundDecel
	_
	_
	_
	// JumpIntent and CrouchIntent: the intents the transitions read through the mods of their index.
	JumpIntent   = 20
	CrouchIntent = 21
	modCollision = 22
	timeScaleMod = 27 // the move's step (0xC3D0EF, 0xC3DFF6)
	landLimitMod = 36
	rankMod      = 37 // the collision rank (0xC3CBA0's slot 37, its jump table case 0xC3D158; Mover.Priority)
	stepDownMod  = 38
)

// MoverData is a body definition's STUCharacterMoverComponent, which the client's mover holds from +0x418 on by field offset, and
// the body's eye heights.
type MoverData struct {
	// The capsule, standing and crouched, and the spring under it.
	StandHeight, StandRadius, StandPogo    float64
	CrouchHeight, CrouchRadius, CrouchPogo float64
	PogoFrequency, PogoDamping             float64
	// The ground under the body: the rays around its feet, the steepest slope in degrees and the drop it steps down.
	GroundCircleRadius float64
	GroundCircleRays   int
	MaxSlope, StepDown float64
	// Speeds by direction.
	RunForward, RunBackward, RunStrafe          float64
	CrouchForward, CrouchBackward, CrouchStrafe float64
	// Accelerations, those on the ground times RunForward, in m/s^2.
	AccelGround, AccelAir, AccelAirTouching                         float64
	DecelGroundBase, DecelGroundBaseSpeed, DecelGroundPerSpeed      float64
	DecelAirBase, DecelAirBaseSpeed, DecelAirPerSpeed               float64
	JumpSpeed, GravityScale, GroundGravityAccel, GroundGravityDecel float64
	TerminalVelocity, TerminalVelocityUp                            float64
	CharacterCollision                                              int
	// AIShapeCap is m_constrainMoverCapsuleSizeForAI (table +0xB0, mover +0x4C8, schema default 1) and AIHost whether the definition has component
	// 0x56 (STUAIMovementComponent, the AI mover's: a training bot's): for an AI host whose cap is not 0 the client's recompute
	// 0xC3CBA0 (0xC3D770..0xC3D817) sets the live stance heights to min(mover.ai_shape.height, base) and the radii to
	// min(mover.ai_shape.radius, base) after the mods, so a mod never changes such a body's capsule (capped, Mover.capShape).
	AIShapeCap int
	AIHost     bool
	// Eye and EyeCrouched are the body's eye heights over its feet (STUFirstPersonComponent m_playerCameraStandHeight and
	// m_playerCameraCrouchHeight): where its shots, casts and aim start. A definition with no STUFirstPersonComponent has NoFirstPerson and
	// the client's default eye for both (mover.eye_default, Movers.Data).
	Eye           float64
	EyeCrouched   float64
	NoFirstPerson bool
}

// DefaultData is a hand copy of the install's common character body (the STUCharacterMoverComponent of 17 of its 39 bodies,
// with the first-person component's schema eye): the fixed body of the package's tests, and the base of Movers.Default for the
// fields the data does not settle (see there). It is not a fallback for a definition: Movers.Data answers an error for one
// with no mover component.
func DefaultData() MoverData {
	return MoverData{
		StandHeight: 2.0, StandRadius: 0.5, StandPogo: 0.5, CrouchHeight: 1.25, CrouchRadius: 0.5, CrouchPogo: 0.25,
		GroundCircleRadius: 0.45, GroundCircleRays: 8, PogoFrequency: 10.0, PogoDamping: 1.0, MaxSlope: 45.0,
		StepDown: 0.5, RunForward: 5.5, RunBackward: 4.95, RunStrafe: 5.5, CrouchForward: 3.0, CrouchBackward: 3.0,
		CrouchStrafe: 3.0, AccelGround: 35.0, AccelAir: 3.5, AccelAirTouching: 0.5, DecelGroundBase: 15.0,
		DecelGroundBaseSpeed: 6.2, DecelGroundPerSpeed: 2.0, DecelAirBase: 0.0, DecelAirBaseSpeed: 5.5,
		DecelAirPerSpeed: 0.35, JumpSpeed: 6.0, GravityScale: 1.75, TerminalVelocity: 30.0, CharacterCollision: 1,
		Eye: 1.55, EyeCrouched: 1.15,
	}
}

// loaded is a STUCharacterMoverComponent as the client's loader 0xBBF400 puts it in the mover's block (CODE: from the mover's
// init 0xBC0540 at 0xBC05A9, whose block at +0x258 is then copied to +0x338 and +0x418 by 0xBBCD50 at 0xBC05BC and 0xBC05CF;
// the mover reads its stances at +0x430 = +0x418 + 0x18): each stance's height is raised to fit its capsule, max(height,
// radius * mover.fit_radii + pogo) in float32 (0xBBF40E..0xBBF4C6), so the data's crouch height 1.25 of a 0.5 m radius and
// a 0.25 m pogo is 1.3 in the mover (after LeSqueed's vm-casc-parser commit c6a7e5c6, mover/data.go).
func (r *rules) loaded(d MoverData) MoverData {
	fit := func(height, radius, pogo float64) float64 {
		least := f32(f32(radius*float64(r.fitRadii)) + pogo)
		if height > least { // maxss: the height only when it is over the fit
			return height
		}
		return least
	}
	d.StandHeight = fit(d.StandHeight, d.StandRadius, d.StandPogo)
	d.CrouchHeight = fit(d.CrouchHeight, d.CrouchRadius, d.CrouchPogo)
	return d
}

// quantise is the client's 1/1024 m grid: floor(x * 1024 + 0.5) / 1024.
func quantise(value float64) float64 { return math.Floor(value*1024.0+0.5) * (1.0 / 1024) }

// ModKey names a movement mod of a body's statescript: instance, state and slot.
type ModKey [3]int

// Mod is a movement mod of the mover: index, op and value act on the ticks of command frames Start..End - 1 (End
// nil: until the mod goes; client routine). The mover keeps them sorted by priority, then start,
// and applies them in that order.
type Mod struct {
	Index    int
	Op       int
	Value    float64
	Value2   float64 // OpClamp's upper bound (Value is the lower)
	Start    int
	End      int
	HasEnd   bool
	Priority float64
	Key      ModKey
	// Values is a whole mover component in place of the body's (a MovementMod's component entry; component.go).
	Values *MoverData
	// ServerOnly: the mod's state is server-only, the client never runs it (ModSpec.ServerOnly, EndServerOnlyBefore).
	ServerOnly bool
}

func (m *Mod) acts(frame int) bool { return m.Start <= frame && (!m.HasEnd || frame < m.End) }

func compareMods(a, b *Mod) int {
	switch {
	case a.Priority < b.Priority:
		return -1
	case a.Priority > b.Priority:
		return 1
	case a.Start != b.Start:
		return a.Start - b.Start
	}
	for k := range a.Key {
		if a.Key[k] != b.Key[k] {
			return a.Key[k] - b.Key[k]
		}
	}
	return 0
}

func sortedMods(mods []*Mod) { slices.SortStableFunc(mods, compareMods) }

// applyOp is one mod on a value (client routine = 0xc32ed0): add, multiply, set, min, max, and the clamp (case 5), which
// takes two operands: max(min(value, max(low, high)), low).
func applyOp(op int, value, operand, operand2 float64) float64 {
	switch op {
	case OpAdd:
		return f32(value + operand)
	case OpMultiply:
		return f32(value * operand)
	case OpSet:
		return operand
	case OpMinimum:
		return math.Min(value, operand)
	case OpMaximum:
		return math.Max(value, operand)
	case OpClamp:
		return math.Max(math.Min(value, math.Max(operand, operand2)), operand)
	}
	return value
}

const capTiny = 1.1920929e-05

// moddedSlots is the indexes modded keeps a value of: the scalars 0-9 and the values it starts from. A mod of another index
// is read elsewhere (intent, the time scale, the landing limit, the rank) or by nothing.
const moddedSlots uint64 = 1<<10 - 1 | 1<<modJumpSpeed | 1<<modGravity | 1<<modTerminal | 1<<modTerminalUp | 1<<modGroundAccel |
	1<<modGroundDecel | 1<<modCollision | 1<<stepDownMod

// modded is the values of a tick: the body's own changed by its mods. Each index starts as a
// scalar of 1 (or the value it replaces: jump speed, terminal velocities, ground gravity, character collision);
// the mods act on it in their order; then the speeds, accelerations and decelerations are the body's times their
// scalars, most clamped to 0 or more first, as the client multiplies them.
func (r *rules) modded(d MoverData, mods []*Mod) MoverData {
	if len(mods) == 0 {
		return d
	}
	var slots [stepDownMod + 1]float64 // by index; a mod acts only on one moddedSlots names (arrays: two maps a step cost more)
	for k := 0; k < 10; k++ {
		slots[k] = 1.0
	}
	slots[modJumpSpeed], slots[modGravity] = d.JumpSpeed, 1.0
	slots[modTerminal], slots[modTerminalUp] = d.TerminalVelocity, d.TerminalVelocityUp
	slots[modGroundAccel], slots[modGroundDecel] = d.GroundGravityAccel, d.GroundGravityDecel
	slots[modCollision], slots[stepDownMod] = float64(d.CharacterCollision), 1.0
	for _, mod := range mods {
		if i := mod.Index; i >= 0 && i < len(slots) && moddedSlots&(1<<i) != 0 {
			slots[i] = applyOp(mod.Op, slots[i], mod.Value, mod.Value2)
		}
	}
	var clamp [modDecelAirBase + 1]float64
	for _, k := range [...]int{0, 1, 2, 3, 4, 5, 7, 8} {
		clamp[k] = max(0, slots[k])
	}
	speed := clamp[modSpeed]
	out := d
	out.RunForward = f32(d.RunForward * speed)
	out.RunBackward = f32(d.RunBackward * speed)
	out.RunStrafe = f32(d.RunStrafe * speed)
	out.CrouchForward = f32(d.CrouchForward * speed)
	out.CrouchBackward = f32(d.CrouchBackward * speed)
	out.CrouchStrafe = f32(d.CrouchStrafe * speed)
	out.AccelGround = f32(d.AccelGround * clamp[modAccelGround])
	out.AccelAir = f32(d.AccelAir * clamp[modAccelAir])
	out.AccelAirTouching = f32(d.AccelAirTouching * clamp[modAccelTouching])
	out.DecelGroundBase = f32(f32(clamp[modDecelGroundBase]*clamp[modDecelGround]) * d.DecelGroundBase)
	out.DecelGroundPerSpeed = f32(clamp[modDecelGround] * d.DecelGroundPerSpeed)
	out.DecelGroundBaseSpeed = f32(f32(speed*slots[modDecelGroundSpeed]) * d.DecelGroundBaseSpeed)
	out.DecelAirBase = f32(f32(clamp[modDecelAirBase]*clamp[modDecelAir]) * d.DecelAirBase)
	out.DecelAirPerSpeed = f32(clamp[modDecelAir] * d.DecelAirPerSpeed)
	out.DecelAirBaseSpeed = f32(f32(speed*slots[modDecelAirSpeed]) * d.DecelAirBaseSpeed)
	out.JumpSpeed = max(0, slots[modJumpSpeed])
	out.GravityScale = f32(slots[modGravity] * d.GravityScale)
	out.TerminalVelocity = max(0, slots[modTerminal])
	out.TerminalVelocityUp = max(0, slots[modTerminalUp])
	out.GroundGravityAccel = slots[modGroundAccel]
	out.GroundGravityDecel = slots[modGroundDecel]
	if slots[modCollision] > capTiny {
		out.CharacterCollision = 1
	} else {
		out.CharacterCollision = 0
	}
	out.StepDown = f32(d.StepDown * max(0, slots[stepDownMod]))
	return out
}

// intent is a value the transitions read through the mods of its index: the jump and crouch
// intents (1 with the button, 0 without) and the landing's speed limit.
func intent(mods []*Mod, index int, value float64) float64 {
	for _, mod := range mods {
		if mod.Index == index {
			value = applyOp(mod.Op, value, mod.Value, mod.Value2)
		}
	}
	return value
}

// LandLimitMod is the index of the landing speed limit's mods.
const LandLimitMod = landLimitMod

// AIHostComponent is component 0x56's class (STUAIMovementComponent, the AI mover's; a training bot definition has it, a hero's body
// does not): the entity test 0x182C470 with dl=0x56 in the mover's recompute (0xC3D770) asks for it.
const AIHostComponent = stuname.STUAIMovementComponent

// capped is the end of the client's recompute 0xC3CBA0 for an AI host (0xC3D770..0xC3D817): when the body has component 0x56
// and its AIShapeCap is not 0, the live stance heights are min(mover.ai_shape.height, the base's) and the radii
// min(mover.ai_shape.radius, the base's), in float32; the mods' values of those four are dropped. Any other body keeps values.
func (r *rules) capped(values, base MoverData) MoverData {
	if !base.AIHost || base.AIShapeCap == 0 {
		return values
	}
	values.StandHeight = f32(min(r.aiHeight, base.StandHeight))
	values.StandRadius = f32(min(r.aiRadius, base.StandRadius))
	values.CrouchHeight = f32(min(r.aiHeight, base.CrouchHeight))
	values.CrouchRadius = f32(min(r.aiRadius, base.CrouchRadius))
	return values
}
