// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"path/filepath"
	"runtime"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/world"
	"openwatch/internal/vec"
)

// The mover's numbers that the client-constants table does not hold (its rules are the table's: config.go). repeat is the
// server's (how long a gap in the commands it fills); the others are the float32 constants of the client's math, at the
// addresses given.
const (
	repeat              = 32 // missing command frames run with the last command; as many again without its keys
	tinyF               = 1.1920929e-07
	epsilonSq           = 1.1754943508222875e-36 // the client's "is it zero" for squared lengths
	springSteps         = 32768
	degree      float32 = 0.0174532924 // xmmword_7FF78B51FC98
)

// Snapshot is the body's movement state after the tick of a command frame, as the owner's client predicts it.
type Snapshot struct {
	Frame    int
	Position [3]float64
	Velocity [3]float64
	Yaw      int
	Pitch    int
	Flags    int
	AirTicks int
	Gravity  float64
	// Throttles are this command's (right, forward) as the state keeps them.
	Throttles [2]int
	// InputFrame is the command frame of the last command with throttles (HasInput false: never).
	InputFrame     int
	HasInput       bool
	InputThrottles [2]int
	// CrouchEnd is the command frame the body last stood up in (state +40); HasCrouchEnd false: never.
	CrouchEnd    int
	HasCrouchEnd bool
	// Spring are the two spring offsets as 1/32768 steps of their range (state +52, +56).
	Spring      [2]int
	SpringSpeed float64 // state +60
	Fall        float64 // the up part of state +832
	// Climb is the wall climb's block while the climb modifier is hung (flag 0x80 in Flags), nil otherwise.
	Climb *world.ClimbBlock
	// Ledge is the ledge climb's block while the ledge controller is there (flag 0x20 in Flags), nil otherwise.
	Ledge *world.LedgeBlock
	// Pull is a MoveTo's block while the pull is hung (flag 0x10 in Flags), nil otherwise.
	Pull *world.PullBlock
	// Rolling is the roll's block while the roll is hung (world.RollFlag in the record), nil otherwise.
	Rolling *world.RollBlock
	// Rope is the rope's block while the rope is hung (world.RopeFlag in the record), nil otherwise.
	Rope *world.RopeBlock
	// SteerRate is a turn state's rate while one steers the body (state +208, radians per second; Steering in Flags), 0
	// otherwise.
	SteerRate float64
	// Parent is the entity the body stands on and is carried by (0: none), with the place and velocity in its frame.
	Parent        uint32
	ParentSub     uint32
	Local         [3]float64
	LocalVelocity [3]float64
	// Break is the state's break counter (+12, world.Movement.Break): Discontinue raises it.
	Break int
	// NearBody: another character's body was within nearBody of this one after the frame (nearCharacter). The client posed it
	// from records a few millimetres from the server's pose, so the two solves of the contact can differ (correction.OwnRecord).
	NearBody bool
	// Unsure: the owner's client may have stepped this frame either of two ways, so no record of it goes (correction.record).
	// Set by the match on the frame before an Attach's hold begins (Mover.Unsure).
	Unsure bool
}

// Mover moves one player's body.
type Mover struct {
	// SlidePlanes are the planes the last statescript move (Slide) met: what held a Guardian Angel the client flew (logged).
	SlidePlanes []contacts.Plane
	r           *rules // the version's numbers (config.go), the Movers' that made it
	data        MoverData
	values      MoverData // the data changed by the mods of the tick being run
	base        MoverData // the body's values of this tick: its own, or the mover component that is on (component.go)

	// Position is the feet.
	Position [3]float64
	// OnMap is false while the body walks on a flat floor at the start height, until Use gives the map.
	OnMap    bool
	world    *collision.World
	nav      floorWalker // the map's navigation (the blink's fallback; nil: none)
	category int         // the query category: the team's proxy bit
	// eyeOffset is the offset a statescript state gives the body's eye height (STUStatescriptStateOverrideCharacterHeight, the client's member +0xD30 of the
	// component it writes: nodes/mover_params.go), 0 while none does.
	eyeOffset float64
	// inputPush is the Push states' push for its frame (SetInputPush, inputpush.go).
	inputPush    InputPush
	hasInputPush bool

	Velocity [3]float64
	Yaw      int
	Pitch    int // the aim pitch (state +66), held to +-89 degrees
	flags    int
	AirTicks int
	// KeepCutPull keeps a held MoveTo flight's velocity when its state is cut while it still flies toward another entity, in place
	// of the graph's exit caps (m_enforceEndSpeedOnAbort): the older OW1 hook "slingshot". Not 1.74, so the owner's client
	// may disagree and snap. On unless the switch bodyscript.EnvKeepCutPull is off (since 2026-11-30), set by the match each tick.
	KeepCutPull bool
	// StopOnLostGround stops a held MoveTo flight whose destination stood on a breakable prop when it was hung once no ground
	// is under it (pullGroundLost), so the state takes its abort; set by the match each tick (bodyscript.EnvFlightLostGround).
	StopOnLostGround bool

	spring      float64 // the capsule's offset above its rest (pogo) height over the feet (state +44)
	spring2     float64 // a second offset: the first's at a crouch or stand, wearing off (state +48)
	springSteps [2]int  // both as 1/32768 steps of their range (state +52, +56)
	springSpeed float64
	fall        float64 // the speed gravity gave since the take-off (state +832, up only: see fallAfter)
	landed      bool    // landed this tick (mover +0x14DD)
	fellOut     bool    // the last move took the feet out of the map (FellOut)
	stoodY      float64 // the height of the feet at the last tick it stood in
	drop        float64 // the farthest it came down from one standing tick to the next, until TakeDrop
	hasStood    bool    // it has stood since it was put where it is: stoodY counts
	// outOfWorld is where the body first stood in or under one of the map's out-of-world solids (collision.Solid) since the last
	// TakeOutOfWorld, and that solid. through is the solid its feet were in last (wentThrough) since it stood or was relocated.
	outOfWorldAt             [3]float64
	outOfWorldSolid, through collision.Solid
	outOfWorld, wentThrough  bool

	crouchEnd, inputTick, inputFrame          int
	hasCrouchEnd, hasInputTick, hasInputFrame bool
	throttles, inputThrottles                 [2]int
	last                                      commands.Command
	hasLast                                   bool

	mods      map[ModKey]*Mod // the statescript's movement mods
	unstepped bool            // the controls were away since the last step (Unstepped)
	// components are the statescript's whole mover components in place of the body's (component.go).
	components map[ModKey]*Mod
	// pushes are the entries the movement actions hung; statePushes the operations of the movement states that are on, by
	// id (pushes.go).
	pushes      []VelocityEntry
	statePushes map[[4]int]*VelocityEntry
	// pushSeen is each held operation's values after the script's last pushLag frames, the oldest first (pushes.go).
	pushSeen map[[4]int][]VelocityEntry
	// thrusts are the thrust states that are on (thrust.go).
	thrusts map[[3]int]*Thrust
	// keepNotGround holds the flag notGroundUnder in the air (KeepNotGround).
	keepNotGround bool
	// knocks are the pushes given since the last tick, knockCount the pushes taken, which keys their mods (knock.go).
	knocks     []knockEntry
	knockCount int
	// knockedUntil is the command frame the newest push's ground-deceleration mod ends at (beginKnock), 0 before any.
	knockedUntil int
	// serverPushedUntil is the frame after the last one the server moved the body with what no client runs (ServerPushedUntil),
	// 0 before any.
	serverPushedUntil int

	// Walls are the normals of the walls the last move touched.
	Walls [][3]float64

	// abilities are the body's movement abilities in order (ability.go).
	abilities []Ability
	// Climb is the wall controller's configuration, which HangWall takes from the state's fields (wallclimb.go).
	Climb ClimbConfig
	// climb is the movement state's wall climb block while the climb modifier is hung (flag 0x80 in flags);
	// wallNormal, wallPoint and wallGap the modifier's ground of the last search and its gap to the body, onWall
	// whether that search found a wall this tick.
	climb                 world.ClimbBlock
	wallNormal, wallPoint [3]float64
	wallGap               float64
	onWall                bool
	// met is the face the ground probe's ray met at its last run (metFound: it met one), ground or not (Underfoot).
	met      collision.Ground
	metFound bool
	// ledgeOn is set by HangLedge and DropLedge: a state of the ledge's class is on, so its controller is there. ledgeKey is the
	// state ledgeConfig was read from.
	ledgeOn     bool
	ledgeConfig LedgeConfig
	ledgeKey    [3]int
	// timedOn is set by HangTimedMove and DropTimedMove: a state of the timed move's class is on (timedmove.go).
	timedOn      bool
	timedKey     [3]int
	timedPoint   [3]float64
	timedSeconds float64
	timedEnding  bool // its state has ended; the controller runs this step yet (DropTimedMove)
	// ledge is the movement state's ledge block while flag 0x20 is in flags (ledge.go).
	ledge world.LedgeBlock
	// Climbing is set by HangWall and DropWall: a wall state is on, so the wall controller is there.
	Climbing bool
	// wallKey is the state HangWall read Climb from; wallHung says it read one.
	wallKey  [3]int
	wallHung bool
	// NoViewControls leaves the view's controllers out (turn.go): the yaw and pitch are always the command's, held to
	// +-89 degrees only.
	NoViewControls bool
	view           view
	kit            kit
	speedScale     float64
	knockScale     float64 // the mods' scalar of index 0x1A of the last tick, 0 or more (1 with none: knock.go)
	timeScale      float64 // the move's time scale: the mods' scalar of index 27, 0 to rules.timeScale (1 with none)
	history        []Snapshot
	historyRoom    []Snapshot // the room history moves on in, empty (keepSnapshot)
	peekHistory    []Snapshot // the room fallPeek's steps write their copy of history in
	delayRead      bool       // a step read its command's StepDelay (carrierLead): fallPeek's keys and free then step apart
	brk            int        // the break counter (Discontinue)
	// peekRoom is the checkpoint fallPeek fills (nil while a peek holds it), groundRoom the list groundShapes leaves a team's
	// bodies out in.
	peekRoom   *Checkpoint
	groundRoom []*contacts.StaticShape
	// peek is what the steps of a fall's look-ahead in a pureWorld leave out (fallPeek); its zero value leaves out nothing.
	peek peekSteps
	// discAround is what of the map stands round the ground disc's last sweeps (discGround). A look-ahead and the steps after it
	// share it: it holds the map alone, wherever the body is.
	discAround *contacts.Around
	// pull is the held flight of a MoveTo that holds the body (pull.go), quantaUS the command frame's length in microseconds
	// that its tick runs by.
	pull     pullSlot
	quantaUS int
	// roll is the roll modifier while a state of RollStateClass hangs it (roll.go), nil while none does.
	roll *rollSlot
	// ropes is the rope modifier's list and the rope while a state of RopeStateClass hangs it (rope.go); frames are the entities'
	// frames its anchor is kept in (SetEntityFrames).
	ropes  ropeSlot
	frames EntityFrames
	// pureWorld reports whether the world's answers to a ray only read, no made entity's script evaluating one (SetPureWorld);
	// nil: not known, and every ask is made.
	pureWorld func() bool
	// heldFrom and heldAt are the first and the last frame of the newest Attach hold (HeldOn).
	heldFrom, heldAt int
	// Corrected is the newest frame whose state went to the owner (package correction); HasCorrected false: none.
	Corrected    int
	HasCorrected bool
	// These flags describe the last record sent to the owner, even if a newer state was skipped.
	CorrectedSteering, CorrectedPull bool

	body *contacts.CharacterBody // the physics engine's body, made when first needed

	slope, slopeCos, slopeTan, slopeCos32 float64
	springLow, springHigh                 float64
	obstacles                             []contacts.Obstacle // the other characters (SetObstacles)
	priority                              int16               // the character priority (+0x14C4, SetPriority)
	rank                                  int16               // the mod 37 rank
	solvePriority                         int16               // the physics body's priority word: the last set

	objects   Objects             // the map's objects (SetObjects); nil: none
	near      []contacts.Obstacle // those of the last ask: within nearReach of nearAt (meet)
	nearAt    [3]float64
	nearReach float64
	both      []contacts.Obstacle // near and obstacles in one list, made again at each use (bodiesToMeet)

	carrier         Carrier // the objects that carry heroes (parent.go)
	parentSub       uint32  // the node of the parent the body stands on
	parent          uint32  // the entity whose frame the place below is in; 0: the world
	parentWant      uint32  // the parent the probe has found for parentWanted ticks running, not yet taken
	parentWantSub   uint32
	parentWanted    int
	relinkNow       bool             // a statescript move's reparent: no detach wait (scriptMoved)
	stepGround      collision.Ground // the ground record of the step's own probe, before the move (reparent)
	stepGroundOK    bool
	stepProbed      bool // the step's ground phase probed this tick: reparent takes stepGround
	groundReplaced  bool // a modifier's ground phase (+0x40: the flight's, class 13's) took the tick's: no change of parent (reparent)
	relinked        bool // the step's change of parent took the velocity before the move, for relinkedTo (relinkVelocity)
	relinkedTo      uint32
	relinkedSub     uint32
	local           [3]float64 // the body's place in the parent's frame
	localVelocity   [3]float64
	placed          [3]float64 // where the parent's frame holds the body at the tick's start (carry)
	carryShift      [3]float64 // how far the parent took the body since the last tick, swept by the tick's move (carry, move)
	carrierVelocity [3]float64 // how fast the carrier took the body over the match's last ticks: the body keeps it when it leaves
	velocityOf      uint32     // the parent that velocity is of
	carriedTick     int        // the match's tick of the last carry
	offGrid         [3]float64 // the place the last move left before the grid (move, reparent)
	// inherit is how much of a carrier's speed the body takes over (SetInherit); nil: all of it.
	inherit func(entity uint32) float64
	// carrierAt is where the clients pose the carriers at a time (SetCarrierAt); lead is how far the carrier the last step's probe
	// named takes the body over a step (carrierLead), where the next probe starts from, when leadOn.
	carrierAt CarrierAt
	lead      [3]float64
	leadOn    bool
}

// New makes a mover of the body data with its feet at position. world nil: a flat floor at the start height until Use gives
// the map.
func (ms *Movers) New(position [3]float64, yaw int, world *collision.World, data MoverData, category int) *Mover {
	m := &Mover{r: ms.rules, data: ms.rules.loaded(data), mods: map[ModKey]*Mod{}, components: map[ModKey]*Mod{}, category: category, Yaw: yaw, OnMap: world != nil, speedScale: 1, knockScale: 1, timeScale: 1}
	m.values, m.base = m.r.capped(m.data, m.data), m.data
	for k := range position {
		m.Position[k] = quantise(position[k])
	}
	m.world = world
	if world == nil {
		m.world = collision.FlatWorld(m.Position[1], 5000)
	}
	m.limits()
	return m
}

// limits sets what the data's slope and stances give.
func (m *Mover) limits() {
	d := m.data
	m.slope = min(max(d.MaxSlope*(math.Pi/180), 0), float64(m.r.slopeLimit))
	m.slopeCos = math.Cos(m.slope)
	m.slopeTan = math.Tan(m.slope)
	// The probe's own float32 cosine: the disc's ground test.
	m.slopeCos32 = f32(math.Cos(math.Max(math.Min(f32(d.MaxSlope*float64(degree)), float64(m.r.slopeLimit)), 0)))
	// The spring offset's range from the heights
	// of the block as loaded (rules.loaded).
	lowest := math.Max(d.StandHeight+d.StandPogo, d.CrouchHeight+d.CrouchPogo)
	m.springLow = f32(-lowest)
	m.springHigh = f32(2.0 * d.StepDown)
}

// RestSteps is the spring offsets' steps for a body at rest (offset 0) with these mover values: the steps count from the
// bottom of the range (-(stand height + pogo), the heights as the client's mover loads them: rules.loaded), so a state that
// leaves them at 0 puts the capsule that far below the feet. A body that is not simulated here (a training bot) has to send them.
func (ms *Movers) RestSteps(d MoverData) int {
	d = ms.rules.loaded(d)
	lowest := math.Max(d.StandHeight+d.StandPogo, d.CrouchHeight+d.CrouchPogo)
	low := f32(-lowest)
	span := f32(f32(2.0*d.StepDown) - low)
	if span <= tinyF {
		return 0
	}
	fraction := min(1.0, max(0.0, f32(f32(0-low)*f32(1.0/span))))
	return int(math.Floor(f32(fraction*springSteps+0.5))) & 0xFFFF
}

// Data is the body's own mover values.
func (m *Mover) Data() MoverData { return m.data }

// SetEyeOffset sets the offset a statescript state gives the body's eye height (metres; 0: none).
func (m *Mover) SetEyeOffset(offset float64) { m.eyeOffset = offset }

// EyeOffset is the offset a statescript state gives the body's eye height.
func (m *Mover) EyeOffset() float64 { return m.eyeOffset }

// EyeHeight is how far over the feet the body's eye is, as the client's eye height gives it (CODE): the
// first-person component's eye, +0x1C, or its crouched eye, +0x20, when flag 2 of the movement state it is given is set
// , plus the state's +0x2C, which is the spring's offset of the capsule over its rest
// (state +44, spring), plus the offset +0xD30 a statescript state gives it, in float32, times the entity's
// scale. Its callers are the eye point (the
// statescript's eye position, through the evaluator), which passes the movement state the entity's state history
// gives for the frame, and the remote aim, which passes the remote's state or its
// copy by: the struct whose +0x18 is the gravity scale, +0x28 the crouch's end, +0x2C and +0x30 the two spring
// offsets, +0x34 and +0x38 their steps, +0x3C their speed and +0x42 the pitch, as the mover keeps it. A body with no
// first-person component has the caller's default, both callers' 1.55
// (mover.eye_default, held in Eye), plus the offset: no crouched eye and no spring.
func (m *Mover) EyeHeight() float64 { return m.eyeHeight(m.Crouched(), m.spring) }

func (m *Mover) eyeHeight(crouched bool, spring float64) float64 {
	if m.data.NoFirstPerson {
		return f32(m.data.Eye + m.eyeOffset)
	}
	eye := m.data.Eye
	if crouched {
		eye = m.data.EyeCrouched
	}
	return f32(f32(eye+spring) + m.eyeOffset)
}

// EyeHeightOf is EyeHeight for a state of the body's history blended by share towards the one after it: the older state's crouch and
// both states' springs (CODE 0xC64F50: flags copied, +0x2C linear). In the step of a crouch the two do not match, as on the client.
func (m *Mover) EyeHeightOf(older, newer *Snapshot, share float64) float64 {
	from, to := m.SpringOffsets(older.Spring)[0], m.SpringOffsets(newer.Spring)[0]
	return m.eyeHeight(older.Flags&crouchedFlag != 0, f32(from+(to-from)*share))
}

// Resync puts the feet at position as Relocate does but keeps the speed and the fall the body is in (where it last stood and
// the drop so far): a correction of the body to a pose recorded live (the playtest replay, s148), which is no move of the game.
// Relocate's rest and new fall start made the replay's Meteor Strike land alive on the Practice Range's slab where the live
// body died (fell 21.8 m), and its top-down steering start again from rest.
func (m *Mover) Resync(position [3]float64) {
	v, stoodY, stood, drop, through := m.Velocity, m.stoodY, m.hasStood, m.drop, m.wentThrough
	m.Relocate(position)
	m.Velocity, m.stoodY, m.hasStood, m.drop, m.wentThrough = v, stoodY, stood, drop, through
}

// Values are the mover values of the last tick (the data changed by the mods then on).
func (m *Mover) Values() MoverData { return m.values }

// World is the collision the body walks on.
func (m *Mover) World() *collision.World { return m.world }

// Relocate puts the feet where the statescript moved the body (a dash) and the speed starts from rest. The physics body
// is teleported there with the capsule it has: the
// client resizes its body only at a stance change, a set state whose crouch bit or scale differs
// and a scale change, never when the mover values change (rewrites +0x430
// +0x444 each tick and calls none of them), so a body that took a smaller form keeps its old capsule here as there, after
// commit 26e10af7. A body that has a parent keeps it (scriptMoved).
func (m *Mover) Relocate(position [3]float64) {
	if eventlog.On && m.Velocity != ([3]float64{}) {
		_, file, line, _ := runtime.Caller(1)
		eventlog.Logf("mover relocate from=%.3f,%.3f,%.3f to=%.3f,%.3f,%.3f v=%.3f,%.3f,%.3f by=%s:%d", m.Position[0], m.Position[1],
			m.Position[2], position[0], position[1], position[2], m.Velocity[0], m.Velocity[1], m.Velocity[2], filepath.Base(file), line)
	}
	for k := range position {
		m.Position[k] = quantise(position[k])
	}
	m.Velocity = [3]float64{}
	m.fellOut = false
	m.hasStood, m.drop = false, 0 // the next tick it stands in is the new height to fall from
	m.wentThrough = false
	m.ledgeReset()
	if m.body != nil {
		m.body.Teleport(contacts.V3{float32(m.Position[0]), float32(f32(m.Position[1] + m.lift())), float32(m.Position[2])})
	}
	m.scriptMoved()
}

// Slide moves the body by displacement through the physics engine's character move, as a step of its own does but with
// no gravity, spring or ground snap (a statescript's MoveTo: a dash). The capsule is stopped by the map as the
// client's own body is, so a wall, a corner or a slope acts on a dash as it acts on a walk. It returns the new feet
// and whether the body got less than the whole way. The speed starts from rest, as after Relocate.
func (m *Mover) Slide(displacement [3]float64) ([3]float64, bool) {
	want := vec.Length(displacement)
	got := m.sweep(displacement) // a statescript's move (the dash) passes through the other characters, as the client's does
	if eventlog.On && m.Velocity != ([3]float64{}) {
		_, file, line, _ := runtime.Caller(1)
		eventlog.Logf("mover slide by=%.3f,%.3f,%.3f v=%.3f,%.3f,%.3f from=%s:%d", displacement[0], displacement[1], displacement[2],
			m.Velocity[0], m.Velocity[1], m.Velocity[2], filepath.Base(file), line)
	}
	m.Velocity = [3]float64{}
	m.scriptMoved()
	return m.Position, got < want-slideShort
}

// slideShort is how much shorter than asked a Slide may be before it counts as stopped (the engine's 5 mm slop).
const slideShort = 0.01

// Use takes another hero's values (a hero switch; data nil: none), or the map's collision once it is loaded
// (world nil: none).
func (m *Mover) Use(data *MoverData, world *collision.World) {
	if data != nil && m.r.loaded(*data) != m.data {
		m.data = m.r.loaded(*data) // a new body's block is loaded as the init loads it (rules.loaded)
		m.values, m.base = m.r.capped(m.data, m.data), m.data
		m.limits()
		m.body = nil
	}
	if world != nil && world != m.world {
		m.world = world
		m.OnMap = true
		m.body = nil
	}
}

// ModSpec is a movement mod the statescript has on.
type ModSpec struct {
	Index    int
	Op       int
	Value    float64
	Value2   float64 // OpClamp's upper bound (Value is the lower)
	Priority float64
	// Values is a whole mover component in place of the body's (Movers.ComponentValues); Index and Op are then unused.
	Values *MoverData
	// ServerOnly marks a mod of a server-only state (the node's server_only): the client never runs it (EndServerOnlyBefore).
	ServerOnly bool
}

// TrackMods follows the statescript's movement mods after it ran command frame frame: a mod that came on acts
// from the next frame on, one that went off acts up to this frame. The client starts a mod at the statescript's
// frame + 1 and ends it at the frame + 1 it went off in (
// ). A server-only mod (ModSpec.ServerOnly) ends the same way: the mover's tick of the frame it went off in ran
// before the statescript of that frame, and in the frame a hold of the body ends with it the tick is run again without it
// (EndServerOnlyBefore, match restepAtHoldEnd).
func (m *Mover) TrackMods(active map[ModKey]ModSpec, frame int) {
	for key, spec := range active {
		list := m.mods
		if spec.Values != nil {
			list = m.components
		}
		mod := list[key]
		if mod == nil || mod.HasEnd {
			list[key] = &Mod{Index: spec.Index, Op: spec.Op, Value: spec.Value, Value2: spec.Value2, Start: frame + 1, Priority: spec.Priority, Key: key,
				Values: spec.Values, ServerOnly: spec.ServerOnly}
		} else {
			mod.Value, mod.Value2, mod.Priority, mod.Values, mod.ServerOnly = spec.Value, spec.Value2, spec.Priority, spec.Values, spec.ServerOnly
		}
	}
	for _, list := range [2]map[ModKey]*Mod{m.mods, m.components} {
		for key, mod := range list {
			if _, on := active[key]; !on && !mod.HasEnd {
				mod.End, mod.HasEnd = frame+1, true
			} else if mod.HasEnd && mod.End <= frame {
				delete(list, key) // the mover's next tick is frame + 1
			}
		}
	}
}

// UncollidedFrom is the first frame the newest mod that turns the body's character collision off acts in, false when none is on.
func (m *Mover) UncollidedFrom() (int, bool) {
	from, off := 0, false
	for _, mod := range m.mods {
		if mod.Index == modCollision && mod.Value == 0 && !mod.HasEnd {
			from, off = max(from, mod.Start), true
		}
	}
	return from, off && m.values.CharacterCollision == 0
}

// ModsAre reports whether TrackMods and TrackStatePushes with these specs would leave what acts from the next frame as it is:
// the same mods on with the same values, and the same state operations on (a refreshed one with the same values). A caller
// that let an end go on an undecided apply frame corrects the owner only when they differ (driver.BodyScript.TakeEndUndecided),
// after commit 9dc94f71 (mover.ModsAre).
func (m *Mover) ModsAre(active map[ModKey]ModSpec, pushes []StatePush) bool {
	on := 0
	for _, list := range [2]map[ModKey]*Mod{m.mods, m.components} {
		for key, mod := range list {
			if mod.HasEnd {
				continue
			}
			on++
			spec, ok := active[key]
			if !ok || spec.Index != mod.Index || spec.Op != mod.Op || spec.Value != mod.Value || spec.Value2 != mod.Value2 || spec.Priority != mod.Priority ||
				spec.Values != mod.Values || spec.ServerOnly != mod.ServerOnly {
				return false
			}
		}
	}
	if on != len(active) {
		return false
	}
	held := 0
	for _, e := range m.statePushes {
		if e.End == openEnd {
			held++
		}
	}
	if held != len(pushes) {
		return false
	}
	for _, s := range pushes {
		e := m.statePushes[s.Entry.ID]
		if e == nil || e.End != openEnd {
			return false
		}
		want := s.Entry
		want.Start, want.End = e.Start, e.End
		if want != *e {
			return false
		}
	}
	return true
}

// ActiveMods are the movement mods now in the list, for the research log.
func (m *Mover) ActiveMods() []Mod {
	out := make([]*Mod, 0, len(m.mods))
	for _, mod := range m.mods {
		out = append(out, mod)
	}
	sortedMods(out)
	list := make([]Mod, len(out))
	for i, mod := range out {
		list[i] = *mod
	}
	return list
}

// Flags is the movement state's flags word.
func (m *Mover) Flags() int { return m.flags }

// KeepNotGround holds the flag of a surface under the body that is not ground (0x80000, TrackMovement's IsOnSlippery) for the
// graphs (GraphFlags) while the body is in the air, until it stands on ground or a thrust moves it: a stall hop's air is still
// the stall spot's (match/stalljump.go).
func (m *Mover) KeepNotGround() { m.keepNotGround = true }

// GraphFlags is Flags as the graphs' TrackMovement reads it: with the flag of a surface that is not ground held (KeepNotGround).
// Flags, which the movement record sends, keeps the client's own: the client's step clears the flag in the air, so a held flag
// there was a desync on every frame of a stall hop (autotest 2026-11-24, Eichenwalde's clip roof: 116 of 120 rows).
func (m *Mover) GraphFlags() int {
	if m.keepNotGround {
		return m.flags | notGroundUnder
	}
	return m.flags
}

// Crouched reports whether the body is crouched.
func (m *Mover) Crouched() bool { return m.flags&crouchedFlag != 0 }

// Airborne reports whether the body is in the air.
func (m *Mover) Airborne() bool { return m.flags&m.r.inAir != 0 }

// Fell reports a body in the air that did not jump off: the fall flag without the take-off's latch (the client's animation reads flags&9 == 8).
func (m *Mover) Fell() bool { return m.flags&(jumpLatch|fellFlag) == fellFlag }

// Underfoot is the face the ground probe's ray met under the feet at its last run, a surface that is not ground among them (its
// category mask and surface bits are the collision chunk's); false when it met none, after commit
// c0369669.
func (m *Mover) Underfoot() (collision.Ground, bool) { return m.met, m.metFound }

// GravityScale is the gravity scale of the last tick.
func (m *Mover) GravityScale() float64 { return m.values.GravityScale }

// SpeedScale is the speed scale of the last tick: the mods' scalar of index 0 (1 with none), at least 0.
func (m *Mover) SpeedScale() float64 { return m.speedScale }

// SpeedScaleAt is the speed scale the tick of command frame frame would take (beginTick) without running it: the scalar of
// index 0 of the mods that act in that frame, in their order (1 with none), at least 0. A body moved by another than the
// mover (a made body's own drive) runs at its speeds times it, as the mover's modded values are.
func (m *Mover) SpeedScaleAt(frame int) float64 {
	var active []*Mod
	for _, mod := range m.mods {
		if mod.acts(frame) {
			active = append(active, mod)
		}
	}
	sortedMods(active)
	return max(0, intent(active, modSpeed, 1))
}

// Priority is the body's character priority, which a Set a priority
// action gives (nodes.CharacterPriorityClass). The physics solve skips another character whose priority is below the body's,
// so the match leaves those out of the body's obstacles (match.obstaclesFor).
//
// Two writers set the word the solve compares, each through: SetPriority
// and the mods' recompute, which rounds slot 37 half away from zero to a short
// at +0x4C4 and hands that on when it changed in the recompute. So a rank mod (the
// slam's 0B27 n166: 100 for 0.6 s) lifts the body over every character for its time and, when it ends, sets the word back to 0
// whatever an earlier SetPriority gave; the body's create also takes the rank. Priority is that word.
func (m *Mover) Priority() int16 { return m.solvePriority }

// SetPriority sets the character priority, and the physics body's word with it.
func (m *Mover) SetPriority(p int16) { m.priority, m.solvePriority = p, p }

// Rank is the mod 37 rank of the last recompute (+0x4C4).
func (m *Mover) Rank() int16 { return m.rank }

// setRank is the recompute's rank write and its hand-on to the physics body when it changed.
func (m *Mover) setRank(active []*Mod) {
	if r := rankOf(active); r != m.rank {
		m.rank, m.solvePriority = r, r
	}
}

// rankOf is slot 37 of these mods rounded as rounds it: in float32 plus 0.5 when at least 0 and
// minus 0.5 otherwise, then.
func rankOf(active []*Mod) int16 {
	v := float32(intent(active, rankMod, 0))
	if v >= 0 {
		v += 0.5
	} else {
		v -= 0.5
	}
	return int16(int32(v))
}

// WalkSpeed is the metres a second the body covers at its full walk now.
func (m *Mover) WalkSpeed() float64 { return m.topSpeed() * m.speedScale }

// KnockScale is the knockback scale of the last tick: the mods' scalar of index 0x1A (1 with none), at least 0 (knock.go).
func (m *Mover) KnockScale() float64 { return m.knockScale }

// SpeedScaleOf is the speed scale these statescript mods give a body no mover runs for now (a standing training bot): the
// mods of index modSpeed in the mover's order applied to 1, at least 0, as beginTick does (the client mover's +0x4D8).
func SpeedScaleOf(active map[ModKey]ModSpec) float64 {
	var mods []*Mod
	for key, spec := range active {
		if spec.Values == nil && spec.Index == modSpeed {
			mods = append(mods, &Mod{Index: spec.Index, Op: spec.Op, Value: spec.Value, Priority: spec.Priority, Key: key})
		}
	}
	sortedMods(mods)
	return max(0, intent(mods, modSpeed, 1))
}

// WalkScaleOf is the share of its run speed these statescript mods leave a walk no mover runs (a training bot's): the speed scale
// (SpeedScaleOf), none when they take its forward intent to 0 (Mei's freeze 0x224E).
func WalkScaleOf(active map[ModKey]ModSpec) float64 {
	var mods []*Mod
	for key, spec := range active {
		if spec.Values == nil && spec.Index == forwardIntent {
			mods = append(mods, &Mod{Index: spec.Index, Op: spec.Op, Value: spec.Value, Priority: spec.Priority, Key: key})
		}
	}
	sortedMods(mods)
	if intent(mods, forwardIntent, 1) <= 0 {
		return 0
	}
	return SpeedScaleOf(active)
}

// KnockScaleOf is the knockback scale these statescript mods give a body no mover runs for now (a standing training bot):
// the mods of index 0x1A in the mover's order applied to 1, at least 0, as beginTick does.
func KnockScaleOf(active map[ModKey]ModSpec) float64 {
	var mods []*Mod
	for key, spec := range active {
		if spec.Values == nil && spec.Index == knockScaleMod {
			mods = append(mods, &Mod{Index: spec.Index, Op: spec.Op, Value: spec.Value, Priority: spec.Priority, Key: key})
		}
	}
	sortedMods(mods)
	return max(0, intent(mods, knockScaleMod, 1))
}

// FellOut reports whether the last move took the feet more than the abyss under the map's lowest geometry. The mover holds the
// body there and the match kills it. A rule of the server alone: the client has nothing like it.
func (m *Mover) FellOut() bool { return m.fellOut }

// TakeDrop is the farthest the body came down since the last call, from one place it stood at to the next, so that the top of a jump
// does not count; it starts again. Match.stepKillVolumes asks once a tick for the fall out of bounds, since the commands can give the
// mover several ticks in one of the match. A body put elsewhere starts afresh (a respawn has a new mover, a teleport and Recall
// relocate).
func (m *Mover) TakeDrop() float64 {
	drop := m.drop
	m.drop = 0
	return drop
}

// outOfWorldDepth is how far under the top of an out-of-world solid a body that went through it is out of the world, in the air too,
// metres. Ours: on the maps measured (review of #770) the map's own kill comes at most 17.1 m under it, but the bottom of Nepal's
// Sanctum and Shrine and of Necropolis lies up to 236 m deeper, past the time a push counts, and a body can rest on a slope it cannot
// stand on (Oasis' University).
const outOfWorldDepth = 18

// TakeOutOfWorld is where the body first stood in one of the map's out-of-world solids, or under one it fell through, or was
// outOfWorldDepth under that one, over the ticks since the last call, and that solid, false when it did not; it starts again. The match kills the body
// (Match.stepKillVolumes).
func (m *Mover) TakeOutOfWorld() ([3]float64, collision.Solid, bool) {
	out := m.outOfWorld
	m.outOfWorld = false
	return m.outOfWorldAt, m.outOfWorldSolid, out
}

// noteOutOfWorld keeps the first place since the last TakeOutOfWorld where the body stands in an out-of-world solid, or under one
// it went through, or is outOfWorldDepth under that one. A body that falls, flies or climbs through a solid goes on: the solids stop the spectator's camera alone
// (docs/MAP-OBJECTS.md, "Kill volumes").
func (m *Mover) noteOutOfWorld() {
	if m.outOfWorld {
		return
	}
	if solid, in := m.world.OutOfWorld(m.Position); in {
		m.through, m.wentThrough = solid, true
	}
	deep := m.wentThrough && m.Position[1] < m.through.Max[1]-outOfWorldDepth
	if !m.wentThrough || !deep && (m.Airborne() || m.ClimbAttached()) {
		return
	}
	m.wentThrough = false
	if deep || m.through.Covers(m.Position) {
		m.outOfWorldAt, m.outOfWorldSolid, m.outOfWorld = m.Position, m.through, true
	}
}

// noteStanding keeps the height the body stands at, and how far it came down since it stood last (TakeDrop).
func (m *Mover) noteStanding() {
	if m.Airborne() {
		return
	}
	if m.hasStood {
		m.drop = max(m.drop, m.stoodY-m.Position[1])
	}
	m.stoodY, m.hasStood = m.Position[1], true
}

// Landed reports whether the body landed this tick.
func (m *Mover) Landed() bool { return m.landed }

// Throttles are this command's (right, forward) as the state keeps them.
func (m *Mover) Throttles() [2]int { return m.throttles }

// Spring are the two spring offsets as 1/32768 steps of their range.
func (m *Mover) Spring() [2]int { return m.springSteps }

// SpringSpeed is the spring offsets' speed (state +60).
func (m *Mover) SpringSpeed() float64 { return m.springSpeed }

// ShownVelocity is the velocity the other clients are sent for the body: Velocity, but on a step the body made blocked (a wall or a
// body in the way: it went less than blockedShare of where its level velocity carries it over the frames since the snapshot
// before) the level part is the step it made. The mover keeps its own velocity, which its owner's prediction matches; the
// others animate and carry the body on from the record's, and a body pushed into a wall at 10-14 m/s that moved 0.1 m a frame
// ran on the spot and slid back (netsmooth round 40, the bench's Assassin). frame is seconds a frame.
func (m *Mover) ShownVelocity(frame float64) [3]float64 {
	v := m.Velocity
	n := len(m.history)
	if n < 2 || frame <= 0 {
		return v
	}
	before := m.history[n-2]
	frames := m.history[n-1].Frame - before.Frame
	if frames <= 0 {
		return v
	}
	seconds := float64(frames) * frame
	dx, dz := (m.Position[0]-before.Position[0])/seconds, (m.Position[2]-before.Position[2])/seconds
	level, moved := math.Hypot(v[0], v[2]), math.Hypot(dx, dz)
	if level < blockedSpeed || moved >= blockedShare*level {
		return v
	}
	return [3]float64{f32(dx), v[1], f32(dz)}
}

// A step is blocked when the body went less than blockedShare of its level velocity's way, at blockedSpeed m/s or more.
const (
	blockedShare = 0.75
	blockedSpeed = 1.0
)

// SetInputFrame stamps frame as the last command frame with throttles, the throttles kept: a new body's client stamps the
// pick's frame (LIVE 2026-11-18 matrix batch: 173 of 175 own-record rows at a pick S + 1..2 had the client's +0x24 = S and
// the server's none).
func (m *Mover) SetInputFrame(frame int) { m.inputFrame, m.hasInputFrame = frame, true }

// Unsure marks the snapshot of command frame frame, when it is the last one, as Unsure.
func (m *Mover) Unsure(frame int) {
	if n := len(m.history); n > 0 && m.history[n-1].Frame == frame {
		m.history[n-1].Unsure = true
	}
}

// History is the snapshots of the last command frames, oldest first.
func (m *Mover) History() []Snapshot { return m.history }

// Snapshot is the state after command frame frame.
func (m *Mover) Snapshot(frame int) Snapshot {
	return Snapshot{
		Frame: frame, Position: m.Position, Velocity: m.Velocity, Yaw: m.Yaw, Pitch: m.Pitch, Flags: m.flags,
		AirTicks: m.AirTicks, Gravity: m.values.GravityScale, Throttles: m.throttles,
		InputFrame: m.inputFrame, HasInput: m.hasInputFrame, InputThrottles: m.inputThrottles,
		CrouchEnd: m.crouchEnd, HasCrouchEnd: m.hasCrouchEnd, Spring: m.springSteps, SpringSpeed: m.springSpeed, Fall: m.fall,
		Climb: m.ClimbBlock(), Ledge: m.LedgeBlock(), Pull: m.PullRecord(), Rolling: m.RollRecord(), Rope: m.RopeRecord(), SteerRate: m.steerRateNow(),
		Parent: m.parent, ParentSub: m.parentSub, Local: m.local, LocalVelocity: m.localVelocity, Break: m.brk,
		NearBody: m.nearCharacter(),
	}
}

// nearBody is how close another character's capsule comes for the state to be NearBody: the client's pose of a standing body is
// some millimetres from the server's (bots_seen.go, MEASURED 0.50 cm), of a walking one up to a tick of its walk, and both bodies
// move (LIVE 2026-11-07: at 0.1 m a head-on bump with a walking unit still went out, the server's a frame before the client's).
const nearBody = 0.3

// nearCharacter reports whether another character's body (an obstacle with no shape of the map) is within nearBody of this one.
// A body whose character collision is off meets no character (bodiesToMeet), so no contact of it can differ from its client's.
// LIVE 2026-11-14: D.Va's pilot, collision off in her riding branch, stood inside the mech the controls waited to go to; her
// records were held back for it, and her client kept a state that met the mech (287-1105 touch-flag rows a matrix row).
func (m *Mover) nearCharacter() bool {
	if len(m.obstacles) == 0 || m.values.CharacterCollision == 0 {
		return false
	}
	own := m.Capsule()
	for _, o := range m.obstacles {
		if o.Shape != nil || m.outranks(o) {
			continue
		}
		dx, dz := float64(own.A[0]-o.A[0]), float64(own.A[2]-o.A[2])
		dy := math.Max(0, math.Max(float64(own.A[1]), float64(o.A[1]))-math.Min(float64(own.B[1]), float64(o.B[1])))
		if math.Sqrt(dx*dx+dy*dy+dz*dz)-float64(own.Radius+o.Radius) < nearBody {
			return true
		}
	}
	return false
}

// Break is the body's break counter: the number of discontinuous moves (Discontinue) since the mover was made.
func (m *Mover) Break() int { return m.brk }

// Discontinue raises the break counter, from the state of the frame now run on (its newest snapshot): the body was put
// somewhere its client's prediction cannot reach (a TeleportTo), and a state of another break counter is taken by the owner's
// client as it is, without running its later commands again and without fading the difference in (reading of the
// client's reconcile, docs game/systems/client-prediction.md section 7: "another epoch is put as it is, nothing
// re-simulated (a snap)"; the client's own reader / is junk code). MEASURED the need in 's
// session 2026-10-15 23:02: a teleport with the counter left at 0 slid the owner's camera to the destination (the
// re-simulated correction's fading error). After commit c6a7e5c6 (mover/mover.go).
func (m *Mover) Discontinue() {
	m.brk++
	if n := len(m.history); n > 0 {
		m.history[n-1].Break = m.brk
	}
}

// steerRateNow is the turn's rate while a turn state steers the body, 0 otherwise.
func (m *Mover) steerRateNow() float64 {
	if m.view.steering {
		return m.view.rate
	}
	return 0
}

// InputTick is the server tick of the last command that had throttles; false before the first.
func (m *Mover) InputTick() (int, bool) { return m.inputTick, m.hasInputTick }

// InputThrottles are the throttles of the last command that had any.
func (m *Mover) InputThrottles() [2]int { return m.inputThrottles }

// AddFlags sets movement-state flags (such as Fell, for a body that starts in the air).
func (m *Mover) AddFlags(flags int) { m.flags |= flags }

// StandAt moves the flat floor of a mover that has no map yet to the height y (from main: a made body with no floor stands on the
// plane it is put on, entities.Config.Floor nil); a mover on the map keeps its map.
func (m *Mover) StandAt(y float64) {
	if !m.OnMap {
		m.world = collision.FlatWorld(quantise(y), 5000)
		m.body = nil // its physics body is made again on the new floor
	}
}
