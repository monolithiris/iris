// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerMotion(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &moveTo{Base: runtime.Base{State: s}} }, "STUStatescriptStateMoveTo")
	r.State(func(s *runtime.State) runtime.Hooks { return &chaseVar{Base: runtime.Base{State: s}, cur: 0.0} }, "STUStatescriptStateChaseVar")
	r.Handler(dash, dashClass)
	r.Handler(movementAction, movementActionClass)
}

// BodyMover is a world whose mover walks the body's dashes and rewinds; each reports whether the world took it.
type BodyMover interface {
	Dash(b Blink) bool
	Rewind(at expr.Vec3, length float64) bool
}

// dashClass is the dash action (a blink).
const dashClass = stuname.STUStatescriptActionBlink

// Blink is the dash action's configuration as the client's controller of it holds it (after commit
// c6a7e5c6 internal/game/script/nodes/motion.go): the evaluator evaluates the record's config vars at +0x90..+0xD0 in
// order into the controller's floats +0x20..+0x40, read by the blink search by their use
// (mover/blink.go): m_distance the distance (cfg +0), m_pathingPreference the navigation fallback's divisor (+4), m_throttleThreshold the input's
// dead zone, m_ground_MaxRise and
// m_ground_MaxDrop the lift and the drop on the ground (+0xC, +0x10), m_air_MaxRise and m_air_MaxDrop the lift and the drop in the air
// (+0x18, +0x1C; the first is an int config var, evaluated as a float like the rest). m_ground_ObstacleHeight (+0x14) and m_air_ObstacleHeight (+0x40)
// are not read by the search. The override point m_overrideDstPos (+0xD8, the body's BlinkOverridePos) goes to the controller's +0x50
// when it evaluates to a vector: the body is put there instead. m_overrideDstFacingInDegrees (+0xE0, to +0x60 with the
// flag +0x65) is not modelled (gap-blink-navigation). Two nodes have the class (graphs 0x24 pos 3, 0x992 pos 6).
type Blink struct {
	Distance, Fallback, DeadZone             float64
	LiftGround, DropGround, LiftAir, DropAir float64
	Override                                 *[3]float64
}

// dash hands the body's dash to a world whose mover walks it, then follows m_outPlug. A world that takes no dash leaves it
// to the client, as before it was modelled.
func dash(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	mover, ok := inst.Comp.World.(BodyMover)
	taken := false
	if ok {
		number := func(field string) float64 { return expr.F32(expr.Float(inst.Evaluate(node.Field(field), nil))) }
		b := Blink{
			Distance: number(stuname.M_distance), Fallback: number(stuname.M_pathingPreference), DeadZone: number(stuname.M_throttleThreshold),
			LiftGround: number(stuname.M_ground_MaxRise), DropGround: number(stuname.M_ground_MaxDrop),
			LiftAir: number(stuname.M_air_MaxRise), DropAir: number(stuname.M_air_MaxDrop),
		}
		if v, ok := inst.EvalFieldOf(node.Class, node.Fields, stuname.M_overrideDstPos, nil, false).(expr.Vec3); ok {
			b.Override = &[3]float64{v.X, v.Y, v.Z}
		}
		taken = (b.Distance > 0 || b.Override != nil) && mover.Dash(b)
	}
	if !taken {
		inst.Comp.Warn().Once(dashClass, "node class %s has no model: it only follows m_outPlug", dashClass)
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// moveTo flies the body toward m_destinationPos at m_speed metres per second (a dash; a flight to an ally). The client's modifier re-aims at the destination every step and moves the body through
// the contact solver, so walls deflect it and it slides along them toward the point; it ends arrived when it lands
// on the point, and stopped (the abort plug) after m_stuckTimeout seconds in which the body moved less than m_stuckRadius
// metres from its last progress point (a dash: 0.5 m and 0.1 s, so a dash aimed through a gap works its way around
// the wall as the live game does). On a world whose mover flies flights the mover does, as the client's modifier
// (heldflight.go); on one without (a bot's) the world is told (World.MoveToward) and the driver gives the new
// position to the mover.
type moveTo struct {
	runtime.Base
	last int
	// progress is the last point the flight made progress from and stuck the milliseconds without progress since.
	progress expr.Vec3
	stuck    int
	// A MoveTo with no speed but a duration (m_fixedDuration: a step back) takes its
	// target once, at the start, and covers the way in that time (unverified reading).
	fixed  bool
	target expr.Vec3
	speed  float64
	until  int
	// held is the flight of the MoveTo, which the body's mover flies on a world that holds flights (heldflight.go).
	held heldMove
}

func (m *moveTo) OnEnter() {
	if m.enterHeld() {
		return
	}
	m.last = m.Now()
	m.fixed = false
	m.progress, m.stuck = m.Inst.Comp.World.Position(m.Inst.Comp.Entity), 0
	if speed := expr.Float(m.EvalField("m_speed", true)); speed <= 0 {
		duration := expr.Float(m.EvalField(stuname.M_fixedDuration, true))
		target, isVec := m.destination()
		if isVec && duration > 0 {
			here := m.Inst.Comp.World.Position(m.Inst.Comp.Entity)
			way := math.Sqrt((target.X-here.X)*(target.X-here.X) + (target.Y-here.Y)*(target.Y-here.Y) + (target.Z-here.Z)*(target.Z-here.Z))
			m.fixed, m.target, m.speed = true, target, way/duration
			m.until = m.Now() + secondsToMS(duration)
		}
	}
	m.Ticks()
}

// destination is the world point the MoveTo goes to on a world without held flights: m_destinationPos put through the matrix of
// m_destinationEntity where the node names one, as the client's modifier puts it; the
// hook's pull (0x1C9 n0) gives a point in the hooker's space. False when the node gives no point.
func (m *moveTo) destination() (expr.Vec3, bool) {
	point, isVec := m.EvalField(stuname.M_destinationPos, true).(expr.Vec3)
	if !isVec {
		return expr.Vec3{}, false
	}
	if frame, framed := m.destinationFrame(); framed {
		point = frame.ToWorld(point)
	}
	return point, true
}

func (m *moveTo) Tick() {
	dt := m.Now() - m.last
	if dt <= 0 {
		return
	}
	m.last = m.Now()
	if m.held.on {
		m.heldUpdate()
		return
	}
	if m.fixed {
		if m.Inst.Comp.World.MoveToward(m.target, m.speed*float64(dt)*0.001) || m.Now() >= m.until {
			m.RequestFinish(0)
		}
		return
	}
	target, isVec := m.destination()
	speed := expr.Float(m.EvalField("m_speed", true))
	if !isVec || speed <= 0.0 {
		m.RequestFinish(0)
		return
	}
	if m.Inst.Comp.World.MoveToward(target, speed*float64(dt)*0.001) {
		m.RequestFinish(0)
		return
	}
	here := m.Inst.Comp.World.Position(m.Inst.Comp.Entity)
	need := m.floatField(stuname.M_stuckRadius, defaultProgress)
	if math.Hypot(math.Hypot(here.X-m.progress.X, here.Y-m.progress.Y), here.Z-m.progress.Z) >= need {
		m.progress, m.stuck = here, 0
		return
	}
	m.stuck += dt
	if m.stuck >= secondsToMS(m.floatField(stuname.M_stuckTimeout, defaultStuck)) {
		m.Request(runtime.Abort, 0) // stopped
	}
}

// The client's defaults for a MoveTo's progress distance (m) and stuck time (s) when the node leaves them out.
const (
	defaultProgress = 1.0
	defaultStuck    = 0.3
)

// floatField is a numeric field of the node, or fallback when it is not there.
func (m *moveTo) floatField(name string, fallback float64) float64 {
	if m.Field(name) == nil {
		return fallback
	}
	if value := expr.Float(m.Evaluate(m.Field(name), true)); value > 0 {
		return value
	}
	return fallback
}

// chaseVar moves m_out_Var toward m_destination, linked to the variable while active and written into it at the end. It
// arrives on a timer (param 0) set at its begin: after m_fixedDuration seconds (truncated to the ms), else after
// R(|destination - start| / rate * 1000) ms at the rate m_rate (1 when absent; never at or below 1.19e-5). A float
// chase whose destination and rate are constants, and one with a duration, stand where their start, destination and
// time put them. Any other is stepped once a command frame, at the frame's last ms (16 ms; in the frame it began, the ms from
// its begin to the frame's last ms: 15 for a begin at the first ms, 9 for one at ms 6), toward the destination and at
// the rate as they are then; it has no timer when it stays (m_stateRemainsActiveAfterDestinationIsReached) or begins at its destination, nor does a vector
// chase, and then arrives when a step reaches its destination; a stepped chase's timer is kept off the owner frame's
// list, a standing one's is on it. At its arrival the variable takes the destination and the state finishes, unless it
// stays. A chase toward a bone (m_destinationBone, of the entity m_destinationObject names, else the state's own) is stepped
// toward the bone's place in the world while the world gives it (NodeLocator; HYPOTHESIS: the client's chase takes the bone's
// current place as its destination at each step and arrives when a step reaches it, as it does for any vector destination; the
// two chases of the install that name a bone are the hook's rope returning to the hand, graphs 0x5A n3 and 0x14E4 n2, which
// never arrived before and held the whole ability on); a chase toward an object with no bone, or toward a bone the world
// cannot place, is not modelled: it stands at its start. m_optionalInitialValue is its start (else the variable's value), m_onVarInterrupt what a write by others does (0: the chase lets
// the variable go, 1: it goes on from the written value), m_varResetsToInitialValueOnStateReentry starts it again at a re-entry.
type chaseVar struct {
	runtime.Base
	cur         expr.Value // a float64 or a Vec3
	start, dest expr.Value
	rate        float64
	begun       int
	ticked      bool
	timed       bool   // it has its arrival timer
	held        bool   // toward an object, or a bone the world cannot place
	bone        uint64 // the bone it chases (0: none)
	durationMS  int
	hasDuration bool
	reached     bool
	last        int
	v           *runtime.Var
	interrupted bool
	items, join []runtime.PayloadItem // PayloadItems' and JoinItems' last answers
	told        runtime.Payload       // what observers are told of it: its begin (RemotePayload)
	toldBegun   int                   // the begin it tells of
	// quiet is the value its watchers last heard of a timed chase a read moved first (OutputRead): its next Tick tells them
	// the change from it, which the read alone would have swallowed.
	quiet expr.Value
}

func chaseValue(v expr.Value) expr.Value {
	if vec, ok := v.(expr.Vec3); ok {
		return vec
	}
	return expr.Float(v)
}

// constantField reports whether a field is absent or a literal number.
func constantField(cfg any) bool {
	o, ok := cfg.(data.Object)
	if !ok {
		return cfg == nil
	}
	class := data.Str(o["$"])
	return class == "STUConfigVarFloat" || class == "STUConfigVarInt"
}

// chaseTimed reports whether a chase without a duration (and with no object or bone) gets an arrival timer.
func chaseTimed(rate float64, rateCfg, destCfg any) bool {
	return rate > expr.Epsilon && constantField(rateCfg) && constantField(destCfg)
}

func (c *chaseVar) stays() bool {
	return data.Truthy(c.Field(stuname.M_stateRemainsActiveAfterDestinationIsReached))
}

func (c *chaseVar) OnEnter() { c.begin(nil) }

// begin is the stock setup: from m_optionalInitialValue (else the variable's value), or, after a write by others with
// m_onVarInterrupt = 1 (from; its dl = 1), from the written value, which skips m_optionalInitialValue.
func (c *chaseVar) begin(from expr.Value) {
	c.quiet = nil
	target, hasTarget := expr.Lvalue(c.Field("m_out_Var"))
	var value expr.Value
	if from != nil {
		value = from
	} else if initial := c.Field(stuname.M_optionalInitialValue); initial != nil {
		value = c.Evaluate(initial, false)
	} else if hasTarget {
		// read as a graph reads it: a chase bound to it steps to now first
		value = c.Inst.FindVar(target.Scope, target.ID, true).Read()
	}
	c.start = chaseValue(value)
	c.cur = c.start
	c.reached, c.interrupted = false, false
	c.begun, c.last = c.Now(), c.Now()
	c.held = c.Field("m_destinationBone") != nil || c.Field("m_destinationObject") != nil
	if c.bone = c.boneOf(); c.bone != 0 {
		_, placed := c.boneAt()
		c.held = !placed
	}
	c.dest = c.destination()
	c.hasDuration, c.timed = false, false
	_, vector := c.start.(expr.Vec3)
	if _, ok := c.dest.(expr.Vec3); ok {
		vector = true
	}
	arrival, arrives := 0, false
	switch duration := c.Field(stuname.M_fixedDuration); {
	case c.held:
	case data.Truthy(duration):
		c.durationMS = int(math.Trunc(expr.F32(expr.F32(expr.Float(c.Evaluate(duration, false))) * 1000)))
		c.hasDuration = true
		// decides the timer the same way with a duration: only a chase whose rate and destination are
		// constants (and no bone) is timed, at the duration; any other is stepped, each step
		// moving the share step/remaining of the way to the destination as it is then.
		c.rate = c.rateNow()
		c.ticked = c.bone != 0 || !chaseTimed(c.rate, c.Field(stuname.M_rate), c.Field("m_destination"))
		if !c.ticked {
			arrival, arrives = c.durationMS, true
		}
	default:
		c.rate = c.rateNow()
		// : a chase without a duration gets its arrival timer only when its rate is above 1.19e-5 and its rate
		// and destination are absent or STUConfigVarFloat/Int; any other is stepped each frame with no timer (tick,
		// step). A vector chase is always stepped here (a vector start toward a constant number is not modelled).
		c.ticked = vector || !chaseTimed(c.rate, c.Field(stuname.M_rate), c.Field("m_destination"))
		if ms, ok := c.arrivalMS(); ok && !c.ticked {
			arrival, arrives = ms, true
		}
	}
	if hasTarget {
		v := c.Inst.FindVar(target.Scope, target.ID, true)
		before := v.Value()
		v.SetBase(c.cur)
		c.v = c.Link(target, 0, 0.0, true, false)
		c.Inst.Changed(v, before)
	}
	if arrives {
		c.timed = true
		c.TimerAt(max(0, arrival), 0, c.ticked)
	}
	c.Ticks()
}

// arrivalMS is the ms from the begin to the arrival at the rate; false when the rate is not above 1.19e-5.
func (c *chaseVar) arrivalMS() (int, bool) {
	if !(c.rate > expr.Epsilon) {
		return 0, false
	}
	s, d := expr.Float(c.start), expr.Float(c.dest)
	return expr.RoundHalfAway(expr.F32(expr.F32(math.Abs(expr.F32(d-s))/c.rate) * 1000)), true
}

// Reentry is (vt+0x68): with m_varResetsToInitialValueOnStateReentry (node+0x14D) set and a variable in m_out_Var (node+0x120; its hash is
// m_out_Var, which the parsed graphs name m_out_Var, so a test of the hash never held) it lets the variable's link go without
// baking and runs the setup again, without the end: a chase whose link a write let go (m_onVarInterrupt = 0) is
// linked again (Baptiste's 0x1932 n21 at each burst's n80 write and begin).
func (c *chaseVar) Reentry() {
	if !data.Truthy(c.Field(stuname.M_varResetsToInitialValueOnStateReentry)) || c.Field("m_out_Var") == nil {
		return
	}
	c.Inst.CancelWhere(func(e *runtime.Event) bool { return e.State == c.State && e.Kind == runtime.Timer })
	if c.v != nil {
		link := c.v
		c.v = nil
		c.Unlink(link, false)
	}
	c.OnEnter()
}

// NodeLocator is a world that places a node (a bone or a hard point, by its whole id) of an entity's model in the world
// (driver.BodyWorld.ModelNodeInWorld).
type NodeLocator interface {
	ModelNodeInWorld(entity uint32, node uint64) (expr.Vec3, bool)
}

// boneOf is the bone the chase names, 0 for none.
func (c *chaseVar) boneOf() uint64 {
	cfg := c.Field("m_destinationBone")
	if cfg == nil {
		return 0
	}
	return literalGUID(c.State, cfg, "m_bone")
}

// boneAt is where the bone is now: on the entity m_destinationObject names (the entity config var, the owner by default, which
// is what the two chases of the install hold in it), else the state's own.
func (c *chaseVar) boneAt() (expr.Vec3, bool) {
	locator, ok := c.Inst.Comp.World.(NodeLocator)
	if !ok || c.bone == 0 {
		return expr.Vec3{}, false
	}
	entity := c.Inst.Comp.Entity
	if cfg := c.Field("m_destinationObject"); cfg != nil {
		entity = expr.ToEntity(c.Evaluate(cfg, false))
	}
	return locator.ModelNodeInWorld(entity, c.bone)
}

func (c *chaseVar) destination() expr.Value {
	if c.bone != 0 && !c.held {
		if at, ok := c.boneAt(); ok {
			return at
		}
	}
	return chaseValue(c.EvalField("m_destination", false))
}

func (c *chaseVar) rateNow() float64 {
	if c.Field(stuname.M_rate) == nil {
		return 1.0
	}
	return expr.F32(expr.Float(c.EvalField(stuname.M_rate, false)))
}

func asVec(v expr.Value) expr.Vec3 {
	if vec, ok := v.(expr.Vec3); ok {
		return vec
	}
	return expr.Vec3{X: v.(float64)}
}

// pointAt is where a chase that is not stepped stands at a time.
func (c *chaseVar) pointAt(now int) expr.Value {
	elapsed := now - c.begun
	if elapsed <= 0 {
		return c.start
	}
	if c.hasDuration {
		if c.durationMS <= elapsed {
			return c.dest
		}
		share := expr.F32(1.0 - (float64(c.durationMS)-float64(elapsed))/float64(c.durationMS))
		return lerpValue(c.start, c.dest, share)
	}
	if !(c.rate > 0) {
		return c.start
	}
	value, _ := clientToward(c.start, c.dest, expr.F32(expr.F32(float64(elapsed)*ms())*c.rate))
	return value
}

// stepMS is the ms a stepped chase moves at now: at a frame's last ms, the ms since its last step (+0x250), so 16, or less in
// the frame it began or after a read stepped it. The client's tick steps now - last, and the begin sets
// last to the component clock (+0x1E0), which the clock stepper stops at every due event: a chase begun at ms 6
// by a timer steps 9 ms at the frame's last ms, a float as a vector (Echo's Flight cap chase n43: her first step is 0.57 of
// a frame), and one begun at the first ms 15.
func (c *chaseVar) stepMS() int {
	comp := c.Inst.Comp
	if c.Now() != comp.Frame*comp.FrameMS+comp.FrameMS-1 {
		return 0
	}
	return c.Now() - c.last
}

func (c *chaseVar) Tick() {
	if c.reached || c.held {
		c.last = c.Now()
		return
	}
	if c.ticked {
		c.advance(c.stepMS())
		return
	}
	var before expr.Value
	if c.v != nil {
		before = c.v.Value()
	}
	if c.quiet != nil {
		before, c.quiet = c.quiet, nil
	}
	c.cur = c.pointAt(c.Now())
	c.last = c.Now()
	if c.v != nil {
		c.Inst.Changed(c.v, before)
	}
}

// OutputRead is a graph's read of the variable: the client's getter steps an on (+0x274), stepped (+0x270 clear)
// chase to now before it answers, so a read between two frame ends sees the ms since the last step:
// Doomfist's Seismic Slam copies its chase #10472 into its damage #476 (0B27 n88) at ms 0, a ms past the frame end's step
// (the client's 49.1 against the server's 49.0, slam-time 20261111).
// A timed chase (+0x270 set) answers its point at now, not its last tick's.
func (c *chaseVar) OutputRead(int) {
	if !c.Active || c.reached || c.held {
		return
	}
	if c.ticked {
		c.advance(c.Now() - c.last)
	} else {
		// a read before the Tick of the same ms moved the value, so Changed saw none and a watcher of it never heard the
		// chase move: the round clock #1303 (0xF4A n141), which n19's held message reads every update, left n244's ceil
		// #7974 at its start and the announcer's 60, 30 and 10 s lines (n240) unsaid (live 2026-12-03: 3 of them in 41 rounds)
		if c.quiet == nil && c.v != nil {
			c.quiet = c.v.Value()
		}
		c.cur = c.pointAt(c.Now())
	}
}

// advance steps a stepped chase over step ms, to now.
func (c *chaseVar) advance(step int) {
	if step <= 0 {
		return
	}
	var before expr.Value
	if c.v != nil {
		before = c.v.Value()
	}
	arrived := c.stepBy(step)
	c.last = c.Now()
	if arrived {
		c.reached = true
		c.TimerAt(0, 3, true)
		c.RequestFinish(0)
	}
	// after the finish is queued: see Timer
	if c.v != nil {
		c.Inst.Changed(c.v, before)
	}
}

// stepBy is one step of a stepped chase over step ms, toward the destination and at the rate as they are
// now; it reports an arrival that finishes the state.
func (c *chaseVar) stepBy(step int) bool {
	c.dest, c.rate = c.destination(), c.rateNow()
	if c.hasDuration {
		// : remaining > step moves the share 1 - (remaining - step) / remaining (doubles, then a
		// float) and takes the step off the remaining; else the arrival (a staying chase stays on the destination).
		if c.durationMS > step {
			share := expr.F32(1.0 - (float64(c.durationMS)-float64(step))/float64(c.durationMS))
			c.cur = lerpValue(c.cur, c.dest, share)
			c.durationMS -= step
			return false
		}
		c.cur, c.durationMS = c.dest, 0
		return !c.stays()
	}
	if !(c.rate > 0) {
		return false
	}
	// : the rate (+0x128, 1 by default) above 0 steps the value (+0x240) by the straight step
	// over the ms since +0x250, a float as the vector (x, 0, 0, 0): its float32 order and its arrival within
	// step + 1.1920929e-05 for floats and vectors alike; the moved value goes back to +0x240 and +0x250 to now.
	var arrived bool
	c.cur, arrived = clientToward(c.cur, c.dest, expr.F32(expr.F32(float64(step)*ms())*c.rate))
	return arrived && !c.timed && !c.stays()
}

// Timer 0 is the arrival: the variable takes the destination and the state finishes, unless it stays.
//
// The finish is queued before the variable's watchers hear of the arrival. CODE: the timer and the tick
// write the value into the state's property block inside a guard (the instance's vt+408 and
// vt+416), and the arrival posts timer 3 and the finish inside it; the variable takes the block's value
// at the guard's end, so a BooleanSwitch on it re-checks after the finish ran. Genji's
// Dragonblade 0x317 n6 (#215 to 0) finishes into n82 (the sheathe) before n5 (#215 > 0) ends its subgraph.
func (c *chaseVar) Timer(param int) {
	switch param {
	case chaseLetGo:
		if c.v != nil {
			c.interrupted = true
			c.Unlink(c.v, false)
			c.v = nil
		}
		return
	case chaseRestart:
		if c.v != nil {
			c.restartFrom(chaseValue(c.v.Base()))
		}
		return
	}
	if param != 0 {
		return
	}
	var before expr.Value
	if c.v != nil {
		before = c.v.Value()
	}
	c.cur, c.last = c.dest, c.Now()
	if !c.stays() || !c.ticked {
		c.reached = true
		if !c.stays() {
			c.RequestFinish(0)
		}
	}
	if c.v != nil {
		c.Inst.Changed(c.v, before)
	}
}

func isVec(v expr.Value) bool {
	_, ok := v.(expr.Vec3)
	return ok
}

func lerpValue(cur, dest expr.Value, share float64) expr.Value {
	if isVec(cur) || isVec(dest) {
		a, b := asVec(cur), asVec(dest)
		f := func(x, y float64) float64 { return expr.F32(expr.F32(expr.F32(y-x)*share) + x) }
		return expr.Vec3{X: f(a.X, b.X), Y: f(a.Y, b.Y), Z: f(a.Z, b.Z)}
	}
	c, d := cur.(float64), dest.(float64)
	return expr.F32(expr.F32(expr.F32(d-c)*share) + c)
}

// minLengthSq is 0x03C80000 (1.1754944e-36), the least squared way the client's step normalises.
var minLengthSq = float64(math.Float32frombits(0x03C80000))

// clientToward is the client's straight step (its m_sphericalInterpolation-clear branch, for a float as the vector
// (x, 0, 0, 0)), in its float32 order: d = dest - cur, s = (dy*dy + dx*dx) + dz*dz; r = rsqrt(s) and n = (3 - r*r*s) * (r*0.5)
// (one Newton step), the direction d*n and the length n*s (-1 when s < 1.1754944e-36); it moves step*(d*n) + cur while the
// length is above step + 1.1920929e-05, else it arrives at dest. Both the standing read (step = rate x the ms since
// the begin) and the frame step call it. HYPOTHESIS: r is the float32 of 1/sqrt(s) in place of the hardware
// estimate rsqrtps; after the Newton step the two agree on the live rows (Wrecking Ball 0x1514's 299 of 301 reads).
func clientToward(cur, dest expr.Value, step float64) (expr.Value, bool) {
	vector := isVec(cur) || isVec(dest)
	a, b := asVec(cur), asVec(dest)
	d := expr.Vec3{X: expr.F32(b.X - a.X), Y: expr.F32(b.Y - a.Y), Z: expr.F32(b.Z - a.Z)}
	s := expr.F32(expr.F32(expr.F32(d.Y*d.Y)+expr.F32(d.X*d.X)) + expr.F32(d.Z*d.Z))
	length := -1.0
	if s >= minLengthSq {
		r := expr.F32(1 / math.Sqrt(s))
		n := expr.F32(expr.F32(3-expr.F32(expr.F32(r*r)*s)) * expr.F32(r*0.5))
		d = expr.Vec3{X: expr.F32(d.X * n), Y: expr.F32(d.Y * n), Z: expr.F32(d.Z * n)}
		length = expr.F32(n * s)
	}
	if !(length > expr.F32(step+expr.Epsilon)) {
		if vector {
			return b, true
		}
		return dest, true
	}
	moved := expr.Vec3{X: expr.F32(expr.F32(step*d.X) + a.X), Y: expr.F32(expr.F32(step*d.Y) + a.Y), Z: expr.F32(expr.F32(step*d.Z) + a.Z)}
	if !vector {
		return moved.X, false
	}
	return moved, false
}

// VarWritten is a write by others to the chased variable. does not let go or restart there: while the chase is
// on (+0x274) and the write hit its own variable, it posts a timer at now, param 1 for m_onVarInterrupt 0 and param 2
// for 1, which the timer handler runs from the queue (param 1: unlink without the bake, param 2: the
// restart). What ends the chase before that event runs unbinds with no bake (the +0x271 mark, below), and a state
// begun after the write (queued behind the event) finds it let go. MEASURED (volleyprobe, autotest
// bursts 2026-11-19): Tracer's volley 0x16 n12 publishes #231 (written n16 active274=1), its subgraph's n26 -> n49 -> n48
// ends the chase n41 afterwards and the bake finds no link: the client's base stays the volley's start
// spread; Orisa's n76, ended by the volley's onBegin SetVar n58 in the begin itself, bakes the volley's output
// (TestAChaseEndBakesTheValueTheVariableReads).
func (c *chaseVar) VarWritten(v *runtime.Var) {
	if v != c.v {
		return
	}
	param := chaseLetGo
	if c.writeMode() == 1 {
		param = chaseRestart
	} else if c.writeMode() != 0 {
		return
	}
	// The write marks the chase let go at once. An end that runs before the
	// timer reads the mark and unbinds with no bake, so the write stays. Meteor Strike's fire
	// transition (0xC51 n31 -> n23 -> n22 #215 = 0) queues n31's abort ahead of the timer: with a bake, #215 kept the
	// countdown and its HUD timer (n176) stayed on.
	c.interrupted = true
	// a write from outside the component's frame (the server's own code: no graph of the client's runs it) would wait for the
	// next frame's drain, a frame the stock component never has; it takes effect at once
	if !c.Inst.Comp.InFrame() {
		c.Timer(param)
		return
	}
	c.TimerAt(0, param, true)
}

// The timer params of a write by others.
const (
	chaseLetGo   = 1
	chaseRestart = 2
)

func (c *chaseVar) writeMode() int {
	if raw := c.Field("m_onVarInterrupt"); raw != nil {
		return data.Int(raw)
	}
	return 0
}

// Restart implements runtime.Restarter: the chase goes on from the value written, whatever m_onVarInterrupt says, and the field
// keeps its value for the next write.
func (c *chaseVar) Restart(v *runtime.Var) { c.restartFrom(chaseValue(v.Base())) }

// restartFrom goes on from a value written by others as stock timer param 2 does: the variable's link is let go
// without baking and the whole setup runs again from the written value: the duration
// again in full, the destination and rate as they are now, the arrival timer cancelled and decided again (cancels
// param 0 through first).
func (c *chaseVar) restartFrom(value expr.Value) {
	c.Inst.CancelWhere(func(e *runtime.Event) bool {
		return e.State == c.State && e.Kind == runtime.Timer && e.Param == 0
	})
	if c.v != nil {
		link := c.v
		c.v = nil
		c.Unlink(link, false)
	}
	c.begin(value)
}

func (c *chaseVar) OnEnd(finished bool) {
	if c.v != nil {
		if !c.ticked && !c.reached {
			c.cur = c.pointAt(c.Now())
		}
		// A stepped chase that ends between frame steps is stepped first over the ms since its last step (+0x250, set to the
		// component clock +0x1E0 by its begin and by every step), so the variable takes the value at the
		// end's clock. MEASURED: D.Va's mech Boost 0x2CC n104 (var 87 toward 0 at 50/s) ending at 16F+0/+4/+13 baked 1/5/14 ms
		// of drain (0.05/0.25/0.70) lower on the client than the server's last frame step (s140, playtest 20261108-live_7cc6ed57,
		// all 26 rows). HYPOTHESIS for the path: a read of the variable at the end's clock through the value read,
		// which steps the chase to now while its active flag +0x274 is set; OnEnd clears +0x274 before
		// its bake, so the bake itself does not step.
		if c.ticked && !c.reached && !c.held && !c.interrupted && c.Now() > c.last {
			c.stepBy(c.Now() - c.last)
			c.last = c.Now()
		}
		v := c.v
		c.v = nil
		c.Unlink(v, !c.interrupted)
	}
}

func (c *chaseVar) Output(slot int) expr.Value { return c.cur }

// RemotePayload implements runtime.RemotePayloader: a stepped chase with no bone is told once, as it began. The client runs its own
// copy from there, and its variable goes bound to that copy (observers' varFilter); told its value every frame, its reader
// restarted the chase at each packet and it moved only at the packets, Dragonstrike's
// dragons (0132 n31 -> #432) visibly not smooth (hd1). One that arrived is told once more. One toward a bone is the server's: only it
// knows the bone. A timed chase (constant rate and destination, chaseTimed) is told once too, marked timed: its copy moves by its
// arrival time (+0x270, which the H = 0 reader sets from the payload's last-time bit, the value read then
// answering start + way(now - last) as pointAt does), so the payload carries its begin as last, relative to the frame's end
// (statescript remoteFields). Without that bit the copy is left neither timed nor on the step list and stands at its start:
// Zenyatta's #350 and #351 (0x0164 n29, n48: toward the constant 100 at the default rate) were held at 0 that way (s69, playtest
// 20261108-0926), and timed chases were then sent as their value every tick (2.4 of 12.3 MB of the remote deltas of a fight, and
// each kept its body's chunk in every frame, #487). A stepped copy (+0x270 clear, on the component's step list) keeps stepping:
// Torbjorn's #639 (1688 n28, rate 1/#1218) and the tutorial's capture #9866 (0E8E n20/n36).
func (c *chaseVar) RemotePayload() (runtime.Payload, bool) {
	if c.held || c.bone != 0 && !c.reached || !c.ticked && !c.timed {
		return nil, false
	}
	switch {
	case c.told == nil || c.toldBegun != c.begun:
		c.told = runtime.Payload{"cur": c.start, "reached": false, "remaining": c.remaining(), "last": c.begun}
		if !c.ticked {
			c.told["timed"] = true
		}
	case c.reached && c.told["reached"] != true:
		c.told = runtime.Payload{"cur": c.cur, "reached": true, "remaining": c.remaining(), "last": c.last}
	}
	c.toldBegun = c.begun
	return c.told, true
}

// JoinItems is the chase as it stands, for a client that was not there at its begin. A timed one that stands is told as at its
// begin: its copy goes from its start and begin time, as the server's. Any other gives no last, which only a timed one's frame carries
// (statescript remoteFields): the time now made a chase that had arrived a changed state in every tick's snapshot, and each such state
// has its run of the snapshot copied (observers shareRuns).
func (c *chaseVar) JoinItems() []runtime.PayloadItem {
	i := c.join
	if c.standing() {
		if left, has := c.remainingMS(); len(i) != 5 || !sameChaseValue(i[0].Value, c.start) || i[1].Value != c.begun || !sameRemaining(i[3].Value, left, has) {
			c.join = []runtime.PayloadItem{{Name: "cur", Value: c.start}, {Name: "last", Value: c.begun}, {Name: "reached", Value: false}, {Name: "remaining", Value: c.remaining()}, {Name: "timed", Value: true}}
		}
		return c.join
	}
	left := c.durationMS
	if !c.ticked {
		left = max(0, c.durationMS-(c.Now()-c.begun))
	}
	if len(i) != 3 || !sameChaseValue(i[0].Value, c.cur) || !sameRemaining(i[2].Value, left, c.hasDuration) {
		c.join = []runtime.PayloadItem{{Name: "cur", Value: c.cur}, {Name: "reached", Value: false}, {Name: "remaining"}}
		if c.hasDuration {
			c.join[2].Value = left
		}
	}
	return c.join
}

// sameChaseValue reports whether a kept value is exactly v, a float64 or a Vec3, by its bits (sameBits); false for any other.
func sameChaseValue(kept any, v expr.Value) bool {
	switch x := v.(type) {
	case float64:
		_, ok := kept.(float64)
		return ok && sameBits(kept, x)
	case expr.Vec3:
		k, ok := kept.(expr.Vec3)
		return ok && sameBits(k.X, x.X) && sameBits(k.Y, x.Y) && sameBits(k.Z, x.Z)
	}
	return false
}

// sameRemaining reports whether a kept remaining time is ms, or none.
func sameRemaining(kept any, ms int, has bool) bool {
	if !has {
		return kept == nil
	}
	return kept == ms
}

func (c *chaseVar) Payload() runtime.Payload {
	cur, last := c.wire()
	return runtime.Payload{"cur": cur, "reached": c.reached, "remaining": c.remaining(), "last": last}
}

// standing reports a chase that stands where its start, destination and time put them (its arrival timer, not stepped) and has
// not arrived.
func (c *chaseVar) standing() bool { return c.timed && !c.ticked && !c.reached && !c.held }

// wire is the value and time the payload carries. Stock's writer writes the state's +0x240 and the ms since +0x250,
// which the reader puts back as the copy's start and its time; for a standing chase those are the setup's start and
// begin clock, and its reads go from
// them. A payload of the value now and its time made the copy go on from there (cur + way(now - last)), off the server's
// start + way(now - begun) by a float32 ulp both ways (Wrecking Ball 0x1514 n64/n84, playtest 20261108-live_7cc6ed57).
func (c *chaseVar) wire() (expr.Value, int) {
	if c.standing() {
		return c.start, c.begun
	}
	return c.cur, c.last
}

func (c *chaseVar) remaining() any {
	if ms, has := c.remainingMS(); has {
		return ms
	}
	return nil
}

func (c *chaseVar) remainingMS() (ms int, has bool) {
	if c.hasDuration && (c.ticked || c.standing()) {
		return c.durationMS, true // a standing chase's +0x258 stays the whole duration
	} else if c.hasDuration {
		return max(0, c.durationMS-(c.last-c.begun)), true
	}
	return 0, false
}

// PayloadItems is Payload as the list sorted by name (runtime.PayloadItemsOf), made with no map, and the one list while its values
// stay (Ability.PayloadItems).
func (c *chaseVar) PayloadItems() []runtime.PayloadItem {
	cur, last := c.wire()
	left, has := c.remainingMS()
	if i := c.items; i == nil || !sameChaseValue(i[0].Value, cur) || i[1].Value != last || i[2].Value != c.reached || !sameRemaining(i[3].Value, left, has) {
		c.items = []runtime.PayloadItem{{Name: "cur", Value: cur}, {Name: "last", Value: last}, {Name: "reached", Value: c.reached}, {Name: "remaining", Value: c.remaining()}}
	}
	return c.items
}
