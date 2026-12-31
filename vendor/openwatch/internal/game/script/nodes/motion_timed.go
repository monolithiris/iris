// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The timed moves and the blink effect, after commit 02f3128c (nodes/motion.go timedMove,
// timedTeleport, blinkEffect).

func registerTimedMoves(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &timedMove{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateVoxelClimb)
	r.State(func(s *runtime.State) runtime.Hooks { return &timedTeleport{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateTeleportOverDuration)
	r.State(func(s *runtime.State) runtime.Hooks { return &blinkEffect{Base: runtime.Base{State: s}} }, blinkClass)
}

// blinkClass is STUStatescriptStateBlinkEffect. The state is on from the start of the body's graph; each blink raises its input
// plug m_executePlug. Stock takes the movement frame from component 28 +0x28.
// Its remote update plays from the transform at the frame before that stamp.
const blinkClass = "STUStatescriptStateBlinkEffect"

type blinkEffect struct {
	runtime.Base
	frame int
}

// PlugEnter records the movement frame of a blink.
func (b *blinkEffect) PlugEnter(inputPath string) bool {
	if inputPath == stuname.M_executePlug {
		b.frame = b.Inst.Comp.Frame
		return true
	}
	return b.Base.PlugEnter(inputPath)
}

// Payload carries the last blink's frame to observers. Zero means no blink.
func (b *blinkEffect) Payload() runtime.Payload {
	if b.frame == 0 {
		return runtime.Payload{}
	}
	return runtime.Payload{"value": b.frame}
}

// timedMove is STUStatescriptStateVoxelClimb, a mover-controller state (the client's family STUStatescriptStateMovementModObject; this one configures the mover's
// controller of type 10): the body goes to the point m_climbDestinationPos (an expression: the position of a bone of an entity,
// else a point) in m_climbTime seconds, and m_onFinishedPlug follows when the controller is done (which fires the plug
// at 100%). The point is read again at every update, so a moving anchor is followed, and each step covers the share of the way
// that the step is of the time left: the body is at the point when the time is out.
//
// Evidence (vm's): CODE the controller's configuration reads exactly these two fields (float at +240 into the controller's +64,
// the position into its +48) and its poll finishes the state; MEASURED a grappling hook's graph (0x5A n50) begins it when the
// hook's MoveTo has arrived, with 0.2 s and the hook's anchor; HYPOTHESIS for "the mover moves the body to the point in that
// time": the controller's own step is the mover's, not read.
//
// Where the match's mover carries the body (MoverCarries), the update finishes the state
// when the body's movement state has flag 0x20 and its ledge block (+0x110) is at status 2 (the u16 +0x0E: the controller's
// path done, or no path found): CODE,. A one-point path (a hook caught on the floor) is done in the first
// step, so the state is on one frame and off the next (MEASURED, the 2026-10-13 19:05 session hooks at 6784, 7627 and 8533,
// once read as "an anchor with no entity ends at once"); a path onto a ledge runs its time first (live wl0 run 20261115-101725:
// the client's records kept flag 0x20 at the path's velocity after the server, ending the state at its next update, had dropped
// the controller).
type timedMove struct {
	runtime.Base
	last, until int
	anchorless  bool // the anchor names no entity: a point of the map (a world without the mover: over at once)
}

// noEntityAnchor reports whether the anchor expression's configuration has an entity variable (m_climbDestinationPos's first config var,
// m_entity) that names no entity now: the hook caught the map itself. An anchor with no entity variable is a plain point.
func (m *timedMove) noEntityAnchor() bool {
	vars, _ := data.Obj(m.Field(stuname.M_climbDestinationPos))["m_configVars"].(data.List)
	if len(vars) == 0 {
		return false
	}
	cfg := data.Obj(vars[0])["m_entity"]
	if cfg == nil {
		return false
	}
	return !expr.ValidEntity(expr.ToEntity(m.Evaluate(cfg, false)))
}

// The movement state's flag of the ledge block and the block's status the timed move's update ends on.
const (
	timedLedgeFlag = 0x20
	timedPathDone  = 2
)

func (m *timedMove) OnEnter() {
	m.last = m.Now()
	m.anchorless = m.noEntityAnchor()
	m.until = m.last + secondsToMS(m.EvalField(stuname.M_climbTime, true))
	m.Ticks()
}

func (m *timedMove) Tick() {
	now := m.Now()
	dt := now - m.last
	if dt <= 0 {
		return
	}
	if carrier, ok := m.Inst.Comp.World.(interface{ MoverCarries() bool }); ok && carrier.MoverCarries() {
		if mw, ok := m.Inst.Comp.World.(MovementWorld); ok {
			if facts, known := mw.MovementOf(m.Inst.Comp.Entity); known && facts.Flags&timedLedgeFlag != 0 && facts.LedgeStatus == timedPathDone {
				m.RequestFinish(0)
			}
		}
		m.last = now
		return
	}
	if m.anchorless {
		m.RequestFinish(0)
		return
	}
	left := m.until - m.last
	m.last = now
	world := m.Inst.Comp.World
	dest, isPoint := m.EvalField(stuname.M_climbDestinationPos, true).(expr.Vec3)
	if !isPoint {
		m.RequestFinish(0)
		return
	}
	here := world.Position(m.Inst.Comp.Entity)
	way := math.Sqrt((dest.X-here.X)*(dest.X-here.X) + (dest.Y-here.Y)*(dest.Y-here.Y) + (dest.Z-here.Z)*(dest.Z-here.Z))
	step := way
	if left > dt {
		step = way * float64(dt) / float64(left)
	}
	if world.MoveToward(dest, step) || now >= m.until {
		m.RequestFinish(0)
	}
}

// timedTeleport is STUStatescriptStateTeleportOverDuration: the state form of TeleportTo (STUStatescriptActionTeleportTo), which a translocator ability (0xC19) and a
// displacement ability (0x1408) use. CODE: its fields are the action's,
// m_target, the destination m_locationWS, the yaw m_worldYawDegrees and the facing m_worldPitchDegrees, and a motion spec (m_clientPath) of one of
// two classes that only shape the path: STUStatescriptStateTeleportOverDuration_ClientPath_SplitBlend (two control points, times m_splitProgressRatio1/m_splitProgressRatio2 -> +0x344/+0x348) and
// STUStatescriptStateTeleportOverDuration_ClientPath_Blend (height m_midHeightOffset), which the client lerps (factor (now - start) / (end - start)) and applies
// to the pose of the local view's entity. The length of the move is m_duration for either spec, not a spec field: CODE the
// begin calls, which evaluates the config's +0x110 (m_duration, table+0x110) through and stores
// max(one-frame floor, value) in +0x1f4; the begin's due (+0x278/+0x368, timer 3) is now + +0x1f4 whatever the spec. DATA:
// Sombra's 0xC19 n18 and n131 both name #8349 (set 0.4 by n25), the same var n75's Wait times out on; 0x1408 n180 gives
// 0.7 with a STUStatescriptStateTeleportOverDuration_ClientPath_Blend. (Until wh2 the server read m_splitProgressRatio1 and took STUStatescriptStateTeleportOverDuration_ClientPath_Blend for a snap: Sombra's short
// translocate, which takes n131, was placed at the press while the client moved her over 0.4 s.) A timer (param 3,
// ) ends the state, which follows m_onFinishedPlug. The sync codec "two_vectors+s64" carries the
// due time and the two points the client lerps between.
//
// Here the destination is taken when the state begins, the entity is put there at once (timer param 1, see Timer)
// through the world's Placer, and the state finishes; one that is ended before that does not move it. The out variable
// m_duration and the yaw fields are not read (the action does not read them either).
//
// The payload is what the client's writer sends from its own state: the due time (+0x278, the block field), the
// bit +0x1fb, a 1, the destination +0x1d0 and the path start +0x1c0 (see Payload). CODE: +0x1d0 is the place the client puts the
// entity and the destination getter evaluates
// m_locationWS into it; +0x1c0 is zeroed by the constructor and the begin and only set to the
// destination (+0x310 offset) once the move is done, so it is 0 while the state is on; +0x1fb has no writer but
// the reader, 0 on the client's own state. The reader keeps its own vectors unless ours differ by
// more than its threshold, and the mirror shifts its path by the difference and ends the glide at the later
// of our due time and half its length (timer 3), so the due time and destination must be the server's real ones.
// HYPOTHESIS: the destination is the value at the begin (the client's getter evaluates it at its query; Sombra's beacon
// does not move during the 0.5 s).
type timedTeleport struct {
	runtime.Base
	due     int
	dest    expr.Vec3
	from    expr.Vec3 // the moved entity's place at the begin: the path's start (+0x1c0)
	hasDest bool
}

func (t *timedTeleport) OnEnter() {
	ms := 0
	if cfg := t.Field(stuname.M_duration_2B98273A); cfg != nil {
		ms = max(0, secondsToMS(t.Evaluate(cfg, false)))
	}
	t.due = t.Now() + ms
	t.from = t.Inst.Comp.World.Position(t.moved())
	if destination := t.Field(stuname.M_locationWS); destination != nil {
		t.dest, t.hasDest = placeOf(t.Inst, t.Evaluate(destination, false)), true
	}
	if ms == 0 {
		t.arrive()
		return
	}
	t.TimerAt(0, 1, false)
	t.TimerAt(ms, 3, false)
}

// Timer is slot 18: param 1, which the begin posts at now, puts the entity at the destination
// , so the entity is there from the begin and only
// the local view's pose glides to it; param 3, the due time, only finishes the state.
func (t *timedTeleport) Timer(param int) {
	switch param {
	case 1:
		t.place()
	case 3:
		t.RequestFinish(0)
	}
}

// moved is the entity the state moves: m_target, else the instance's own.
func (t *timedTeleport) moved() uint32 {
	if cfg := t.Field("m_target"); cfg != nil {
		return expr.ToEntity(t.Evaluate(cfg, false))
	}
	return t.Inst.Comp.Entity
}

func (t *timedTeleport) arrive() {
	t.place()
	t.RequestFinish(0)
}

func (t *timedTeleport) place() {
	entity := t.moved()
	if !expr.ValidEntity(entity) || !t.hasDest {
		return
	}
	if own, ok := t.Inst.Comp.World.(OwnPlacer); ok && !t.Node.ServerOnly {
		own.PlaceOwn(entity, t.dest)
		return
	}
	if world, ok := t.Inst.Comp.World.(Placer); ok {
		world.Teleport(entity, t.dest)
	}
}

// OwnPlacer is a world that puts its own body where a state the owner's client runs placed it before the body's next step,
// leaving the script's view of the body where the step left it for the rest of the frame. LIVE 2026-11-18
// Sombra_translocate_back: a server that placed her at once had the begin frame's raycasts (C19 n43/n44/n49) read the
// beacon's place while her client's read the place it walked to (a visible rollback of #5054/#8526/#1261); placed before the
// next step, the rollback is gone. Her client's records never move her themselves (begin + 1 and the due both left one
// flagged move_mismatch: the server's correction moves her mover, and the drawn view glides), so the place goes out at
// begin + 1, under the glide, not at the due, which would leave her end effects at the old place (the Recall lesson).
type OwnPlacer interface {
	PlaceOwn(entity uint32, to expr.Vec3) bool
}

// Payload is the due time, the bit +0x1fb (0), the 1 and the two points: the destination, then the path's start (wh2).
// CODE the path getter: mode 3 returns +0x1d0; modes 0 (linear with the arc height +0x340) and 2 (024CE7CA's
// control points) lerp from +0x1c0 to +0x1d0 + +0x310. The client's own begin zeroes +0x1c0 and only
// sets it to the destination once the move is done with no server record, so the start comes from
// this record. MEASURED with 0 here (wh2 run 20261101-123542): the
// client drew Sombra's 0.4 s arc from the map origin.
func (t *timedTeleport) Payload() runtime.Payload {
	return runtime.Payload{"due": t.due, "a": 0, "b": 1, "dest": t.dest, "from": t.from}
}
