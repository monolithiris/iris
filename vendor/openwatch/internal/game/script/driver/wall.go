// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"sync"

	"openwatch/internal/game/barred"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// ControllerState is a state that is on and whose class hangs a mover controller. Key is its instance, its index and its
// activation: the client reads the node once, as the state begins (wall 0xd29ee0, called from 0xd307d0; ledge 0xd28ce0),
// so the fields are read when Key changes.
type ControllerState struct {
	Key   [3]int
	state *runtime.State
}

// ActiveState is the first state of a class that is on in any of the body's graphs. The class alone decides (slot +0x1b8
// of its vtable gives the controller's type), never the hero or the graph. A state never entered does not exist yet, so it
// is not on.
func (b *BodyScript) ActiveState(class string) (ControllerState, bool) {
	for _, state := range b.Comp.StatesOf(class) {
		if state.Active {
			return ControllerState{Key: [3]int{state.Inst.ID, state.Index, state.Counter}, state: state}, true
		}
	}
	return ControllerState{}, false
}

// Wall is the wall state that is on; false when the mover has no wall controller hung.
func (b *BodyScript) Wall() (ControllerState, bool) { return b.ActiveState(mover.ClimbStateClass) }

// Ledge is the ledge state that is on, as Wall.
func (b *BodyScript) Ledge() (ControllerState, bool) { return b.ActiveState(mover.LedgeStateClass) }

// FreeFlight reports whether a free-flight state (mover.FlightStateClass) is on in the body's script: the mover flies the body
// along its aim while it is (mover.StartFlight). MEASURED (d31 graph cache): 6 nodes, in 0x006E, 0x047E, 0x10DA, 0x1BB6, 0x1E41
// and 0x2EF8, none client-only. After LeSqueed's vm-casc-parser commit c6a7e5c6 (driver/body.go FreeFlight).
// It also answers the state's rate (mover.FlightRateField; the class's configure 0xd2d280 writes it to the modifier's +0x18,
// 1.0 when the node has no such field).
func (b *BodyScript) FreeFlight() (float64, bool) {
	state, on := b.ActiveState(mover.FlightStateClass)
	if !on {
		return 0, false
	}
	f := state.state.Node.Fields
	if f[mover.FlightRateField] == nil {
		return 1, true
	}
	return state.number(f, mover.FlightRateField), true
}

// TopDown reports whether a top-down view state (mover.TopDownStateClass) is on in the body's script: the mover runs the client's
// modifier class 13 while it is (mover.StartTopDown with TopDownFields).
func (b *BodyScript) TopDown() bool {
	_, on := b.ActiveState(mover.TopDownStateClass)
	return on
}

// DamageAreaEntry is the map's damage areas for the mover's class 13 (mover.UseDamageAreas); nil on a map without them.
func (b *BodyScript) DamageAreaEntry() barred.Areas { return b.World.barredAreas() }

// BarredHeight is the map record's height for the mover's class 13 (mover.UseDamageAreas): barred.Height on a map that gives none.
func (b *BodyScript) BarredHeight() float64 { return b.World.barredHeight() }

// TopDownFields are the first top-down view state's fields as its configure (slot 57, 0xD2CDA0) reads them, each
// evaluated through the VM: m_useLowestResultInsteadOfHighest (a bool, false when absent), m_maxColumnHeight (0 when absent) and m_minimumYValue (-100000 when
// absent). No state on: the defaults.
func (b *BodyScript) TopDownFields() mover.TopDownFields {
	out := mover.TopDownFields{Floor: mover.TopDownNoFloor}
	state, on := b.ActiveState(mover.TopDownStateClass)
	if !on {
		return out
	}
	f := state.state.Node.Fields
	if f[stuname.M_useLowestResultInsteadOfHighest] != nil {
		out.Below = expr.Truthy(state.state.Evaluate(f[stuname.M_useLowestResultInsteadOfHighest], false))
	}
	out.Height = state.number(f, stuname.M_maxColumnHeight)
	if raw := f[stuname.M_minimumYValue]; raw != nil {
		if v := state.state.Evaluate(raw, false); v != nil { // an unset variable (11069 is null on the server) keeps the default (0xD2CF02)
			out.Floor = expr.Float(v)
		}
	}
	return out
}

// TimedMove is the first timed-move state that is on (mover.TimedMoveStateClass) in a body the match's mover moves, with
// its point (m_climbDestinationPos, read again every tick) and its time (m_climbTime), the fields the client's configure 0xd29370 reads.
// A point that is no vector hangs nothing.
func (b *BodyScript) TimedMove() ([3]int, [3]float64, float64, bool) {
	if !b.World.MoverMoves {
		return [3]int{}, [3]float64{}, 0, false
	}
	state, on := b.ActiveState(mover.TimedMoveStateClass)
	if !on {
		return [3]int{}, [3]float64{}, 0, false
	}
	f := state.state.Node.Fields
	if f[stuname.M_climbDestinationPos] == nil {
		return [3]int{}, [3]float64{}, 0, false
	}
	point, ok := state.state.Evaluate(f[stuname.M_climbDestinationPos], true).(expr.Vec3)
	if !ok {
		return [3]int{}, [3]float64{}, 0, false
	}
	return state.Key, [3]float64{point.X, point.Y, point.Z}, state.number(f, stuname.M_climbTime), true
}

// Climbing reports whether the wall controller is hung on the body.
func (b *BodyScript) Climbing() bool {
	_, on := b.Wall()
	return on
}

// number is a field's value now as a number, 0 for a field that is absent.
func (w ControllerState) number(fields data.Object, name string) float64 {
	if fields[name] == nil {
		return 0
	}
	return expr.Float(w.state.Evaluate(fields[name], false))
}

// vector is a field's value now as a vector, zeros for anything else.
func (w ControllerState) vector(fields data.Object, name string) [3]float64 {
	if fields[name] == nil {
		return [3]float64{}
	}
	v, _ := w.state.Evaluate(fields[name], false).(expr.Vec3)
	return [3]float64{v.X, v.Y, v.Z}
}

// defaultReturnDist is the client's distance for a wall state that names none (m_restrictedSurfacePositionDistance), m.
const defaultReturnDist = 1000

// ClimbFields are the wall state's fields evaluated now. Expressions may read the owner's variables, as
// m_engageWhileOnGround and an entry's m_canEngageWhileMovingBackwards do. mover.ClimbConfigFrom drops an entry without
// an identifier.
//
// Not read: m_lookawayFromWallRateDegrees, m_angleOnWallDegrees and m_lookawayFromWallAngleDegrees (presentation, 0 in
// every node of this build), and the outputs m_out_SurfaceNormal, m_out_WallSide and m_out_Status (nodes.WallOutputs).
func (w ControllerState) ClimbFields() mover.ClimbFields {
	f := w.state.Node.Fields
	out := mover.ClimbFields{
		WallAngle:      w.number(f, stuname.M_minSlopeDegrees),
		ReachNear:      w.number(f, stuname.M_findWallDistance),
		ReachFar:       w.number(f, stuname.M_stayOnWallDistance),
		MinSpeed:       w.number(f, stuname.M_minSpeedToWallMove),
		AwayAngle:      w.number(f, stuname.M_requiredThrottleToSurfaceAngleDegrees),
		SearchGrounded: w.number(f, stuname.M_engageWhileOnGround) != 0,
		AntiReturn:     w.number(f, stuname.M_restrictSurfaceNormal) != 0,
		FirstAlong:     w.number(f, stuname.M_useVelocityForSearch) != 0,
		TowardWall:     w.number(f, stuname.M_regularMovement) != 0,
		LastNormal:     w.vector(f, stuname.M_restrictedSurfaceNormal),
		LastPos:        w.vector(f, stuname.M_restrictedSurfacePosition),
		ReturnDist:     defaultReturnDist,
		ReturnAngle:    w.number(f, stuname.M_restrictedSurfaceNormalYawToleranceDegrees),
	}
	if f[stuname.M_restrictedSurfacePositionDistance] != nil {
		out.ReturnDist = w.number(f, stuname.M_restrictedSurfacePositionDistance)
	}
	for _, item := range data.Lst(f[stuname.M_profiles]) {
		p, ok := item.(data.Object) // a STUWallMoveProfile
		if !ok {
			continue
		}
		out.Entries = append(out.Entries, mover.ClimbEntryFields{
			ID:          uint32(data.GUID(data.Obj(p[stuname.M_profileId])["m_identifier"])),
			Angle:       w.number(p, stuname.M_maxAngleToWallDegrees),
			ExtraAngle:  w.number(p, stuname.M_wallAngleHysteresisDegrees),
			Direction:   w.vector(p, stuname.M_forceMovementDir),
			LaneXZ:      w.number(p, stuname.M_scaleHorizontalSpeed),
			LaneY:       w.number(p, stuname.M_scaleVerticalSpeed),
			FoundTime:   w.number(p, stuname.M_preAttachTime),
			StartTime:   w.number(p, stuname.M_preAccelTime),
			MinUpSpeed:  w.number(p, stuname.M_onAttachHeightBoost),
			Duration:    w.number(p, stuname.M_maxTimeOnWall),
			FadeAfter:   w.number(p, stuname.M_startGravityTime),
			SlowAfter:   w.number(p, stuname.M_startDecayTime),
			SlowTime:    w.number(p, stuname.M_decayTimeWhenStopped),
			NeedsInput:  w.number(p, stuname.M_cancelOnThrottleOff) != 0,
			NoGate:      w.number(p, stuname.M_canEngageWhileMovingBackwards) != 0,
			Along:       w.number(p, stuname.M_maintainHorizontalWallDirection) != 0,
			Held:        w.number(p, stuname.M_useStrongWallPull) != 0,
			CornerReach: w.number(p, stuname.M_externalTurnCheckRadius),
			CornerTurn:  w.number(p, stuname.M_externalTurnMaxAngle),
		})
	}
	return out
}

// stateOutputs are the variables the body's controller states write themselves (nodes.StateOutputs): the instance variables
// by graph, and the body's entity variables, gathered when it had that many instances.
type stateOutputs struct {
	byGraph   map[*graph.Graph]map[int]bool
	entity    map[int]bool
	instances int
}

// stateEntityOutput reports whether a controller state of some graph of the body writes the entity variable. The client's
// own state writes and compares it every frame (0xd29a50, 0xd288e0), so the server's value stays here.
func (b *BodyScript) stateEntityOutput(id int) bool {
	instances := b.Comp.Instances()
	if b.stateOut.entity == nil || b.stateOut.instances != len(instances) {
		b.stateOut.entity, b.stateOut.instances = map[int]bool{}, len(instances)
		for _, inst := range instances {
			for _, target := range stateTargets(inst.Graph) {
				if target.Scope == expr.EntityScope {
					b.stateOut.entity[target.ID] = true
				}
			}
		}
	}
	return b.stateOut.entity[id]
}

// stateOutputsOf is the same for the instance variables of a graph, never nil.
func (b *BodyScript) stateOutputsOf(g *graph.Graph) map[int]bool {
	if out, ok := b.stateOut.byGraph[g]; ok {
		return out
	}
	out := map[int]bool{}
	for _, target := range stateTargets(g) {
		if target.Scope == expr.InstanceScope {
			out[target.ID] = true
		}
	}
	if b.stateOut.byGraph == nil {
		b.stateOut.byGraph = map[*graph.Graph]map[int]bool{}
	}
	b.stateOut.byGraph[g] = out
	return out
}

var stateTargetsOf sync.Map // *graph.Graph -> []expr.VarRef

// stateTargets are the variables the output fields of the graph's controller states name, worked out once for every body: a new body's
// first capture asks for each of its graphs.
func stateTargets(g *graph.Graph) []expr.VarRef {
	if got, ok := stateTargetsOf.Load(g); ok {
		return got.([]expr.VarRef)
	}
	var found []expr.VarRef
	for _, node := range g.Nodes {
		for _, name := range nodes.StateOutputs[node.Class] {
			if target, ok := expr.Lvalue(node.Field(name)); ok {
				found = append(found, target)
			}
		}
	}
	stateTargetsOf.Store(g, found)
	return found
}

// Roll is the first state of the roll's class that is on (mover.RollStateClass), with the fields its configure copies into
// the modifier as the graph gives them now (0xD2F990: five floats and a byte, mover/roll.go), and its key; nil when none is on.
// The configure runs on the hung modifier again, so the fields are read every tick; the key says when the mover activates it.
func (b *BodyScript) Roll() (*mover.RollConfig, [3]int) {
	state, on := b.ActiveState(mover.RollStateClass)
	if !on {
		return nil, [3]int{}
	}
	f := state.state.Node.Fields
	float := func(name string) float64 { return expr.F32(state.number(f, name)) }
	glide := f[stuname.M_maintainSpeedOnDeflect] != nil && expr.Truthy(state.state.Evaluate(f[stuname.M_maintainSpeedOnDeflect], false))
	return &mover.RollConfig{
		BounceFlat: float(stuname.M_horizontalRestitution), BounceUp: float(stuname.M_verticalRestitution), GlanceDeg: float(stuname.M_maxAngleForBounce),
		MinSpeed: float(stuname.M_minSpeedForBounce), SpeedKept: float(stuname.M_minBounceExitSpeedRatio), Glide: glide,
	}, state.Key
}

// Rope is the first state of the rope's class that is on (mover.RopeStateClass), with the fields its configure writes into the
// modifier as the graph gives them now (0xD34AA0, mover/rope.go), and its key; nil when none is on. The fields are read every
// tick, but the client configures the modifier at the state's begin and when a variable it read changes (slot 25, 0xD317A0),
// so the mover places the anchor again only when the point or the entity changed (placeAnchor); the key says when the mover
// activates it. The first state, not the
// last begun (after LeSqueed's vm-casc-parser commit c6a7e5c6, driver/mover_modifiers.go took the last): the client's list step
// 0xC3C9D0 activates the first entry in the list's order that acts while the flag is clear and leaves it hung while a later one
// acts, so the rope is the earliest hung of those on. The data has one node of the class (graph 0x14E4 pos 47), so one state is
// on at most in a body's instance of it.
func (b *BodyScript) Rope() (*mover.RopeConfig, [3]int) {
	state, on := b.ActiveState(mover.RopeStateClass)
	if !on {
		return nil, [3]int{}
	}
	f := state.state.Node.Fields
	float := func(name string) float64 { return expr.F32(state.number(f, name)) }
	value := func(name string) expr.Value {
		if f[name] == nil {
			return nil
		}
		return state.state.Evaluate(f[name], false)
	}
	vector := func(name string) [3]float64 {
		v, _ := value(name).(expr.Vec3)
		return [3]float64{expr.F32(v.X), expr.F32(v.Y), expr.F32(v.Z)}
	}
	cfg := &mover.RopeConfig{
		Point: vector(stuname.M_destinationPos), Offset: vector(stuname.M_sourceOffset),
		StartLength: float(stuname.M_distance), BreakTime: float(stuname.M_stuckTimeout), MinLength: float(stuname.M_autoRetractMin),
		MaxLength: float(stuname.M_autoRetractMax), Reel: expr.Truthy(value(stuname.M_autoRetract)), Rate: float(stuname.M_lineSpeed),
		LiftSpeed: float(stuname.M_minimumUpSpeedToFall),
	}
	if e := expr.ToEntity(value("m_destinationEntity")); expr.ValidEntity(e) {
		cfg.Entity = e
	}
	return cfg, state.Key
}

// SetPosition is the first set-position state that is on (mover.SetPositionStateClass) in a body the match's mover moves, with
// the fields its configure (slot 57, 0xD2BCE0) reads: m_position, read again every tick, and m_updateVel (false when absent). A
// point that is no vector hangs nothing: the client takes its default point (0x5651350 on the console build) where the server
// has no value to give, and the server would put the body at the world's origin for a value it cannot answer.
func (b *BodyScript) SetPosition() (mover.SetPositionFields, bool) {
	if !b.World.MoverMoves {
		return mover.SetPositionFields{}, false
	}
	state, on := b.ActiveState(mover.SetPositionStateClass)
	if !on {
		return mover.SetPositionFields{}, false
	}
	f := state.state.Node.Fields
	if f["m_position"] == nil {
		return mover.SetPositionFields{}, false
	}
	point, ok := state.state.Evaluate(f["m_position"], true).(expr.Vec3)
	if !ok {
		return mover.SetPositionFields{}, false
	}
	update := f["m_updateVel"] != nil && expr.Truthy(state.state.Evaluate(f["m_updateVel"], false))
	return mover.SetPositionFields{At: [3]float64{point.X, point.Y, point.Z}, UpdateVel: update}, true
}
