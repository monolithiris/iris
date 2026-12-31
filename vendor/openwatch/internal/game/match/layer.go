// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/path"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// The objects' layer: the shapes of the map's objects that stop what the map's own collision does (a body, a shot, a ray of a
// graph, a wall-climb search, the ground probe), kept per match over the map. The map's collision is shared by every match of the
// map and cannot change; the objects come and go (a wall, a door), move (the cart) and are the match's own, so they are an
// overlay of the world the match hands out (collision.World.WithOverlay): every query of the world sees them, and the character's
// contacts get the shapes of the ones near the body as obstacles.

// solid is an object that stops bodies and shots with its model's shapes. The model's own masks decide whom it stops (a spawn wall
// only the team it belongs to, a door everyone and the shots, a prop what the client's engine makes it).
type solid struct {
	// low and high are the box around its shapes now, which the rays test before the shapes. They come first, with runner, route,
	// idle and the flags, which every scan of the solids reads (solid.fixed, solid.standing): a solid takes 2 KB, and these share
	// its first two cache lines.
	low, high [3]float64

	// runner runs the object's graphs (a wall, a door, the cart); nil for a static object that only stands. It decides when the
	// object is out of the way (mapobjs.Runner.SwitchedOff) and where a moving one has got to.
	runner *mapobjs.Runner

	// route and follower: a platform the client moves along a path by its own clock (the server follows it from the same data).
	route *path.Route

	idle *idleLoop // the idle animation the client loops on its hull bones; nil for an object that holds its mean pose

	// prop: it is a breakable prop with its first bit in the map's field; broken: it is gone from the world.
	prop, broken bool
	unscened     bool // a prop none of whose shapes is of the scene category (contacts.StaticShape.Unscened)

	// carries: the client makes the object the parent of a hero that stands on it (mapobjs.Table.Carries: the carry marker and one of
	// the components the client's ground rule asks for, moving or not), and the mover keeps the hero's place in the object's frame.
	carries bool

	object   mapobjs.Object
	shapes   []props.Shape
	follower mapobjs.Follower
	bit      int

	stamp     float64 // the clock refresh last ran at
	stamped   bool
	rotation  props.Quat // the object's turn now
	at        [3]float64 // where the shapes below were built
	turn      float64    // the yaw they were built with, in degrees
	tilt      float64    // and the pitch of the route there (solid.tilted), in degrees
	obstacles []contacts.Obstacle
	geoms     []contacts.Geometry       // geometries in the object's frame, built on demand and cleared when the shapes change
	frames    map[uint32]props.Frame    // the frames of the nodes the parts hang on as the model binds them
	local     []props.Shape             // the shapes each in its node's frame (collision.Library.ObjectShapesLocal); nil: none read
	nodeGeoms map[int]contacts.Geometry // the geometries of local's shapes on a node, by shape, made once (place)
	posed     map[uint32]props.Frame    // the frames of those nodes where a clip has them now (slide.poseAt); nil: frames
	trail     []trailed                 // the poses of the last ticks of an object a graph moves (lifts, the cart), oldest first
	ring      []ringEntry               // the records of the last ticks of a carrier the clients place from them, oldest first (sampleAt)
	leafLag   float64                   // the seconds its animation is behind the server's for the command stepped (Match.leafLag)
	lag       float64                   // the ticks the client's copy of it is behind (Match.refresh)
	body      collision.ObjectBody
	off       bool   // what was last logged
	slide     *slide // the clips that pose a door's hulls, nil for a definition without any
	idleStale bool   // idleAt moved the frames and the obstacles are not built with them yet (place clears it)
	wordOn    bool   // a door that stops shots: the clients were last told its shot-candidate word is set (stepDoorWords)
	// held is the record a carrier a graph moves was last built from (buildStepped); stepped says it was.
	held    world.Movement
	stepped bool
	// steps are the shapes where a player's client poses the object for its own predicted step (stepShapes), made once a pose
	// (place clears them); stepsFor is the record they were made from
	steps    []*contacts.StaticShape
	stepsFor world.Movement
	// moves are the obstacles the bodies' moves meet for an object that carries no one and keeps to no route (moveObstacles),
	// made once a record (place clears them); movesFor is the record they were made from
	moves    []contacts.Obstacle
	movesFor world.Movement
	// cut is what the solid last took out of the walkable set (pathCuts)
	cut pathCut
	// waits: buildAt only notes where the shapes go (Match.scannedNear); unbuilt: it did, and the obstacles, the body and the box
	// are those of an earlier pose until settle builds them.
	waits, unbuilt bool
	// extent is how far the shapes in the object's frame and those in their nodes' reach from its origin (solid.away), made once.
	extent   [2]float64
	extended bool
}

// buildAt puts the shapes at a place and a rotation.
func (s *solid) buildAt(at [3]float64, rotation props.Quat, number int) {
	s.at, s.rotation = at, rotation
	if s.unbuilt = s.waits; s.unbuilt {
		return
	}
	s.place(at, rotation, number)
	s.body = s.bodyOf(at, rotation)
	s.measure()
}

// settle builds the shapes where the last refresh put them, when a move's scan left them unbuilt (Match.scannedNear). Whoever reads
// the obstacles, the body or the box of a carrier without a refresh of its own asks it first.
func (s *solid) settle(number int) {
	if s.unbuilt {
		s.buildAt(s.at, s.rotation, number)
	}
}

// away reports whether the box round the shapes, built where the solid is now, would be out of reach of a point, without building
// them: every shape lies within its farthest vertex of its frame's origin, however the frame is turned, and a node's frame within
// its own offset of the object's. The vertex counts twice, as the box of a turned mesh is the box round its turned box, whose corners
// are up to 1.74 times as far.
func (s *solid) away(at [3]float64, reach float64) bool {
	if !s.extended {
		s.extent, s.extended = [2]float64{extentOf(s.shapes, s.object.Scale), extentOf(s.local, s.object.Scale)}, true
	}
	node := 0.0
	for _, f := range s.nodeFrames() {
		node = max(node, math.Hypot(math.Hypot(float64(f.T[0])*s.object.Scale[0], float64(f.T[1])*s.object.Scale[1]), float64(f.T[2])*s.object.Scale[2]))
	}
	const margins = 0.5 // wider than the shapes' skin and the box's margin (contacts.StaticShape.FatLow)
	far := max(s.extent[0], node+s.extent[1]) + margins + reach
	return math.Abs(at[0]-s.at[0]) > far || math.Abs(at[1]-s.at[1]) > far || math.Abs(at[2]-s.at[2]) > far
}

// extentOf is twice the distance from the origin of the farthest point of the shapes.
func extentOf(shapes []props.Shape, scale [3]float64) float64 {
	far := 0.0
	reach := func(v props.Vec, radius float32) {
		x, y, z := float64(v[0])*scale[0], float64(v[1])*scale[1], float64(v[2])*scale[2]
		far = max(far, 2*(math.Sqrt(x*x+y*y+z*z)+math.Abs(float64(radius)*scale[0])))
	}
	for i := range shapes {
		sh := &shapes[i]
		for _, v := range sh.Vertices {
			reach(v, 0)
		}
		reach(sh.A, sh.Radius)
		reach(sh.B, sh.Radius)
		reach(sh.Centre, sh.Radius)
	}
	return far
}

// bodyOf is the solid's body for the rays where it stands. An idle loop's solid (idleLoop) has each shape on a node in that node's
// frame where the loop has it, as obstaclesAt places them: the ground probe of a rider on Volskaya's pit platforms meets the deck
// where the loop has it, and a mesh keeps the one search tree of its points (collision.ObjectBody.Frames).
func (s *solid) bodyOf(at [3]float64, rotation props.Quat) collision.ObjectBody {
	body := collision.ObjectBody{Shapes: s.shapes, Translation: vecOf(at), Scale: vecOf(s.object.Scale), Rotation: rotation}
	if s.idle == nil || len(s.local) != len(s.shapes) {
		return body
	}
	frames := s.nodeFrames()
	shapes, framed := slices.Clone(s.shapes), make([]*props.Frame, len(s.shapes))
	for k, shape := range s.shapes {
		frame, has := frames[shape.Node]
		if shape.Node == 0 || !has || frame == (props.Frame{}) || s.local[k].Node != shape.Node || s.local[k].Kind != shape.Kind {
			continue
		}
		shapes[k], framed[k] = s.local[k], &frame
	}
	body.Shapes, body.Frames = shapes, framed
	return body
}

// A hero standing on a part is kept in the frame of its node as its clip poses it (carrierPose takes nodeFrames). The client's
// mover reads the node inside its rewind scope (s39's "bind" reads: from and,
// ), and that scope holds the pose the door's movement records give it: with no animation layer in them (before s68
// 15cd585b) it held the leaf shut, which s39 read as the client keeping riders in the bind frame.
// nodeFrames are the frames of the nodes the parts hang on where the solid's clip has them now (posed), else as the model binds them.
// Both a hull's collision body (nodeBody) and a hero standing on it (carrierPose: the place is kept in the frame of the node it stands
// on) take the posed frame. MEASURED, playtest 20261107-1032 (Lijiang, door 0x1D0E entity 800008DD, node 137, server 20f9b4a2 which
// kept riders in the posed frame): 680 rider rows where the stock client's place on the open leaf and the server's agree to under
// 5 cm (most to the millimetre) in the posed frame, frames 30022-30215; the 20 rows (30243-30264) where they are 100 degrees apart
// are rows where the client's leaf frame turned back to its shut one in one frame while the server's stayed open (the client
// re-expressed the same place, radius 3.96 m from the node, in the turned frame): a door-state gap, not the rider's frame.
func (s *solid) nodeFrames() map[uint32]props.Frame {
	if s.posed != nil {
		return s.posed
	}
	return s.frames
}

// nodeBody is the rotation of the client's collision body of a part hung on a node (contacts.StaticShape.Body): the object's rotation
// then the node's frame where the shapes are posed; nil for node 0, a node with no frame or one not turned against the object.
func nodeBody(rotation props.Quat, frames map[uint32]props.Frame, node uint32) *contacts.Quat {
	frame, has := frames[node]
	if node == 0 || !has || frame == (props.Frame{}) || frame.Q == (props.Quat{0, 0, 0, 1}) {
		return nil
	}
	q := contacts.Quat(mulQuat(rotation, frame.Q))
	return &q
}

// facing is the rotation that points +z along a direction with +y toward up (a path follower that orients to its path).
func facing(forward, up path.Vec) props.Quat {
	f := [3]float64{float64(forward[0]), float64(forward[1]), float64(forward[2])}
	u := [3]float64{float64(up[0]), float64(up[1]), float64(up[2])}
	r := [3]float64{u[1]*f[2] - u[2]*f[1], u[2]*f[0] - u[0]*f[2], u[0]*f[1] - u[1]*f[0]}
	if n := math.Sqrt(r[0]*r[0] + r[1]*r[1] + r[2]*r[2]); n > 1e-9 {
		r = [3]float64{r[0] / n, r[1] / n, r[2] / n}
	} else {
		return props.Quat{0, 0, 0, 1}
	}
	u = [3]float64{f[1]*r[2] - f[2]*r[1], f[2]*r[0] - f[0]*r[2], f[0]*r[1] - f[1]*r[0]}
	// the matrix with columns r, u, f to a quaternion
	m00, m11, m22 := r[0], u[1], f[2]
	var x, y, z, w float64
	switch trace := m00 + m11 + m22; {
	case trace > 0:
		k := math.Sqrt(trace+1) * 2
		w, x, y, z = k/4, (u[2]-f[1])/k, (f[0]-r[2])/k, (r[1]-u[0])/k
	case m00 > m11 && m00 > m22:
		k := math.Sqrt(1+m00-m11-m22) * 2
		w, x, y, z = (u[2]-f[1])/k, k/4, (u[0]+r[1])/k, (f[0]+r[2])/k
	case m11 > m22:
		k := math.Sqrt(1+m11-m00-m22) * 2
		w, x, y, z = (f[0]-r[2])/k, (u[0]+r[1])/k, k/4, (f[1]+u[2])/k
	default:
		k := math.Sqrt(1+m22-m00-m11) * 2
		w, x, y, z = (r[1]-u[0])/k, (f[0]+r[2])/k, (f[1]+u[2])/k, k/4
	}
	return props.Quat{float32(x), float32(y), float32(z), float32(w)}
}

// build puts the shapes at a place and a turn.
func (s *solid) build(at [3]float64, yaw float64, number int) { s.buildTilted(at, yaw, 0, number) }

// buildTilted is build with the object pitched along its route (solid.tilted).
func (s *solid) buildTilted(at [3]float64, yaw, pitch float64, number int) {
	rotation := s.tilted(yaw, pitch)
	s.turn, s.tilt = yaw, pitch
	s.buildAt(at, rotation, number)
}

// place puts the obstacles at a place and a rotation, making the shapes' geometries once for the shapes the object has now.
func (s *solid) place(at [3]float64, rotation props.Quat, number int) {
	var owner uint32
	if s.carries {
		owner = s.object.Entity()
	}
	s.obstacles, s.steps, s.moves = s.obstaclesAt(at, rotation, number, owner), nil, nil
	s.idleStale = false
}

// obstaclesAt places each shape in the frame used by the mover. A node's local frame preserves the client's rounding
// during triangle casts. On Lijiang's spawn door (s68), the object's frame shifted the mover by one 1/1024 m step.
func (s *solid) obstaclesAt(at [3]float64, rotation props.Quat, number int, owner uint32) []contacts.Obstacle {
	if len(s.geoms) != len(s.shapes) {
		s.geoms = make([]contacts.Geometry, len(s.shapes))
	}
	obstacles := make([]contacts.Obstacle, len(s.shapes))
	base := &contacts.Body{T: contacts.V3(vecOf(at)), Q: contacts.BodyTurn(contacts.Quat(rotation))}
	scale := vecOf(s.object.Scale)
	frames := s.nodeFrames()
	var previousNode uint32
	var previousBody contacts.Body
	var previousTurn props.Quat
	for k, shape := range s.shapes {
		geometry, transform := s.geoms[k], base
		frame, hasFrame := frames[shape.Node]
		hasNodeFrame := shape.Node != 0 && hasFrame && frame != (props.Frame{})
		local := hasNodeFrame && len(s.local) == len(s.shapes) && s.local[k].Node == shape.Node && s.local[k].Kind == shape.Kind
		var nodeTurn props.Quat
		if local {
			// The authored node moves, but its shape in node space does not.
			geometry = s.nodeGeoms[k]
			if geometry == nil {
				geometry = collision.EngineShape(s.local[k], scale)
				if s.nodeGeoms == nil {
					s.nodeGeoms = make(map[int]contacts.Geometry)
				}
				s.nodeGeoms[k] = geometry
			}
			if shape.Node != previousNode {
				nodeAt, turn, _ := nodeFramePose(at, rotation, s.object.Scale, frame, true)
				previousNode, previousTurn = shape.Node, turn
				previousBody = contacts.Body{T: contacts.V3(vecOf(nodeAt)), Q: contacts.BodyTurn(contacts.Quat(turn))}
			}
			// NewObstacleShape copies the frame for each shape.
			transform, nodeTurn = &previousBody, previousTurn
		} else if geometry == nil {
			geometry = collision.EngineShape(shape, scale)
			s.geoms[k] = geometry
		}
		obstacleShape := contacts.NewObstacleShape(geometry, transform, 1<<29+number*16+k)
		obstacleShape.Owner, obstacleShape.Node = owner, shape.Node
		// a prop that stands still: one on a route or carrying riders (its idle loop) moves its ground away unbroken
		obstacleShape.Prop = s.prop && s.route == nil && !s.carries
		obstacleShape.Breakable, obstacleShape.Unscened = s.prop, s.unscened
		if hasNodeFrame && frame.Q != (props.Quat{0, 0, 0, 1}) {
			if !local {
				nodeTurn = mulQuat(rotation, frame.Q)
			}
			turn := contacts.Quat(nodeTurn)
			obstacleShape.Body = &turn
		}
		obstacles[k].Shape = obstacleShape
	}
	return obstacles
}

// stepShapes are the shapes of an object that carries no one where a player's client poses it for its own predicted step: at
// its record's place on the 1/256 grid turned by the record's quaternion (steppedPose), not the place and turn the shapes are
// built at. Only the finder's sweeps meet these (sweepObjects). After glorp-doom's solid.stepShapes. MEASURED there (DOORWATCH,
// check 21 runs 2026-11-02 23:16 and 2026-11-03 01:39): Dorado's door 986's matrix, logged at the record's place (43184F80
// 41300000 41FFAE00) and, in the client's steps, at that place on the 1/256 grid (43185000 41300000 41FFB000), with the record's
// turn (BE886A40 3F76BF0D: yaw 105.45228 degrees, the map's 105.45068); the slam's point at the door's face fits it bit for bit.
// shortcut: a door's parts take its node frames as the clip has them now; the record's own clip time is not modelled.
func (s *solid) stepShapes(number int) []*contacts.StaticShape {
	record := s.clientRecord()
	if s.steps != nil && record == s.stepsFor {
		return s.steps
	}
	at, rotation := s.steppedPose(record)
	obstacles := s.obstaclesAt(at, rotation, number, 0)
	s.steps, s.stepsFor = make([]*contacts.StaticShape, len(obstacles)), record
	for k, o := range obstacles {
		s.steps[k] = o.Shape
	}
	return s.steps
}

// clientRecord is the record the client has of an object that carries no one: its runner's pose, else placedMovement's.
func (s *solid) clientRecord() world.Movement {
	if s.runner != nil {
		at, tangent, moves := s.runner.Pose()
		return movementAt(s.object, s.runner.Orients(), at, tangent, moves)
	}
	return placedRecord(s.object)
}

// moveObstacles are the obstacles of an object that carries no one and keeps to no route where the bodies' moves meet it: at its
// record's place on the 1/1024 grid turned by the record's quaternion (world.Movement.Turn), not by the map's turn, which the
// placed obstacles (place) keep for the finder's view sweep (placement.PlacedSweeper). After glorp-doom's solid.moveObstacles.
// MEASURED there (check 21 run 2026-11-03 02:54, DIVEREC h): the client's own steps of three air slams at Dorado's door 986 from
// the landing on, bit for bit; with the map's turn velocity z at the dive's record +21 was 1/1024 m/s off
// (TestHisAirSlamAtDoradosDoorLandsAsTheClientsStepDoes). With the record's turn on the placed obstacles too, the view sweep met
// the door 0.3 mm off glorp-doom's and the air slam over its edge found nothing (TestHisAirSlamOverDoradosDoorsEdgeFindsTheClientsPoint).
func (s *solid) moveObstacles(number int) []contacts.Obstacle {
	record := s.clientRecord()
	if s.moves != nil && record == s.movesFor {
		return s.moves
	}
	q := record.Turn()
	rotation := props.Quat{q[0], q[1], q[2], q[3]}
	s.moves, s.movesFor = s.obstaclesAt(onGrid(record.Position), rotation, number, 0), record
	return s.moves
}

// turned is the object's rotation at a yaw in degrees: its placed rotation while the yaw is the placed one's, else the yaw alone.
func (s *solid) turned(yaw float64) props.Quat {
	if yaw == yawOf(s.object.Rotation) {
		return quatOf(s.object.Rotation)
	}
	half := yaw * math.Pi / 360
	return props.Quat{0, float32(math.Sin(half)), 0, float32(math.Cos(half))}
}

// tilted is the object's rotation at a yaw and a pitch in degrees (turned when it has no pitch): the turn of the records of an
// object a route orients (runnerMovement: Yaw the tangent's heading, Tilt minus its pitch, no roll; the client's Euler order Y, X,
// Z, world.EulerUnits). MEASURED (s68, our server + stock client on King's Row, runs 20261108-055514 and, with the tilt, -060201;
// movedump memo of the rider's parent 8000028F node 2): the client's frame is pitched 2.8 degrees down along the cart's way (y row
// -0.011, 0.999, 0.047) as the route descends there, from the first frame the cart stands at its start; the server's yaw-only frame
// was flat. With the tilt the frames agree within 0.001 and the ride's move mismatches went 322 -> 219 (5 cm or more: 63 -> 9,
// touch flag: 91 -> 23).
func (s *solid) tilted(yaw, pitch float64) props.Quat {
	if pitch == 0 {
		return s.turned(yaw)
	}
	sy, cy := math.Sincos(yaw * math.Pi / 360)
	sx, cx := math.Sincos(-pitch * math.Pi / 360)
	return props.Quat{float32(cy * sx), float32(sy * cx), float32(-sy * sx), float32(cy * cx)}
}

// measure is the box around the shapes where they stand.
func (s *solid) measure() {
	s.low, s.high = [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}, [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, o := range s.obstacles {
		for k := 0; k < 3; k++ {
			s.low[k] = min(s.low[k], float64(o.Shape.FatLow[k]))
			s.high[k] = max(s.high[k], float64(o.Shape.FatHigh[k]))
		}
	}
}

// hitMargin is how far round its shapes' box a ray may meet a solid (mayHit).
const hitMargin = 0.1

// mayHit reports whether a ray can meet the solid's shapes within length: it crosses the box around them (a margin wider than the
// engine's skin).
func (s *solid) mayHit(origin, direction [3]float64, length float64) bool {
	const margin = hitMargin
	// An axis the ray runs flat along is a test of the origin alone, which the loop below makes when it comes to it, unless it
	// has said false before: first, it spares a level ray (a training bot's wall ray) the divisions at every solid of another height.
	for k := 0; k < 3; k++ {
		if math.Abs(direction[k]) < 1e-12 && (origin[k] < s.low[k]-margin || origin[k] > s.high[k]+margin) {
			return false
		}
	}
	near, far := 0.0, length
	for k := 0; k < 3; k++ {
		lo, hi := s.low[k]-margin, s.high[k]+margin
		if math.Abs(direction[k]) < 1e-12 {
			if origin[k] < lo || origin[k] > hi {
				return false
			}
			continue
		}
		a, b := (lo-origin[k])/direction[k], (hi-origin[k])/direction[k]
		if a > b {
			a, b = b, a
		}
		near, far = max(near, a), min(far, b)
		if near > far {
			return false
		}
	}
	return true
}

// yawOf is the yaw in degrees of a rotation (x y z w) about the vertical.
func yawOf(q [4]float64) float64 { return 2 * math.Atan2(q[1], q[3]) * 180 / math.Pi }

// The runner's lag is how many ticks the client's copy of an object a graph moves is behind the server's: the client draws such
// an object from the records it is sent, interpolated at its render time, the tick's time less its lead over the server and its
// interpolation delay, which it tells the
// server in every command (Match.viewLag). The shapes and the frame a rider keeps its place in are that object's pose of that many
// ticks ago, between the two records around it, after commit c6a7e5c6 (match/layer.go). A lift climbing
// at 8.8 m/s read 20 and 34 ms late in a recording of the client's own hero against the server's (oracle).

// trailed is a pose of a moving object at the end of a tick.
type trailed struct {
	at       [3]float64
	tangent  [3]float32
	rotation [4]float64 // the object's own: a flown one turns (mapobjs.Runner.Flown)
}

// movement is the record of the object at a pose of its trail.
func (s *solid) movement(p trailed) world.Movement {
	o := s.object
	o.Rotation = p.rotation
	return movementAt(o, s.runner.Orients(), p.at, p.tangent, true)
}

// record keeps the object's pose of this tick (once a tick, from stepObjects) and forgets those over ringTicks old: every body has a
// lag of its own, a hero bot none. For a carrier the clients place from its records (stepPosed), the record of the tick in its ring
// (sampleAt).
func (s *solid) record(tick int) {
	if s.runner == nil {
		return
	}
	at, tangent, moves := s.runner.Pose()
	if !moves {
		s.trail, s.ring = s.trail[:0], s.ring[:0]
		return
	}
	if s.stepPosed() {
		s.ring = append(s.ring, ringEntry{tick, movementAt(s.object, s.runner.Orients(), at, tangent, true)})
		if len(s.ring) > ringTicks {
			s.ring = s.ring[1:]
		}
	}
	s.trail = append(s.trail, trailed{at, tangent, s.object.Rotation})
	if len(s.trail) > ringTicks {
		s.trail = s.trail[1:]
	}
}

// ringEntry is the record a carrier's tick sent the clients.
type ringEntry struct {
	tick   int
	record world.Movement
}

// ringTicks is how many ticks of records a carrier's ring keeps (a second, as the bots' views keep).
const ringTicks = 64

// stepPosed reports whether the object is a carrier the clients place from its records (a graph moves it; not a platform that
// follows its route by the client's own clock): its shapes and frame are buildStepped's.
func (s *solid) stepPosed() bool { return s.carries && s.route == nil && s.runner != nil }

// sampleAt is the carrier's pose at a time (seconds) as a client samples the records it was sent (the ring sample, the
// blend; as sampleRing): each record stamped its tick times quanta us (its frame's time) and posed as steppedPose has it
// (its place on the 1/256 grid, its turn); the record before is the newest at or before at and the one after the oldest at or
// after it; the share is (at - before) / (after - before) in double made float (1 when the span is at most 1.19e-7), clamped to
// [0, 1]; within 0.004 of either end that record is taken whole, else the place is (after - before) * share + before lane by
// lane in float32 and the turn the float32 lerp to the after one (negated when their dot is below 0) times rsqrtps of its norm
// refined once ((3 - r r n) (r 0.5)). At or after the newest record it is the newest; false before the oldest. After
// glorp-doom's solid.sample.
func (s *solid) sampleAt(at float64, quanta int) ([3]float64, props.Quat, bool) {
	stamp := func(e ringEntry) float64 { return float64(int64(e.tick)*int64(quanta)) * 1e-6 }
	if len(s.ring) == 0 || at < stamp(s.ring[0]) {
		return [3]float64{}, props.Quat{}, false
	}
	b, a := -1, -1
	for i := len(s.ring) - 1; i >= 0; i-- {
		if stamp(s.ring[i]) >= at {
			a = i
		}
		if stamp(s.ring[i]) <= at {
			b = i
			break
		}
	}
	if a < 0 || a == b {
		pb, qb := s.steppedPose(s.ring[b].record)
		return pb, qb, true
	}
	share := float32(1)
	if span := stamp(s.ring[a]) - stamp(s.ring[b]); math.Abs(span) > 1.1920928955078125e-07 {
		share = float32((at - stamp(s.ring[b])) / span)
	}
	share = min(max(share, 0), 1)
	pb, qb := s.steppedPose(s.ring[b].record)
	pa, qa := s.steppedPose(s.ring[a].record)
	switch {
	case share <= 0.004:
		return pb, qb, true
	case float32(math.Abs(float64(share-1))) <= 0.004:
		return pa, qa, true
	}
	var place [3]float64
	for i := range place {
		place[i] = float64(float32(float32(float32(pa[i])-float32(pb[i]))*share) + float32(pb[i]))
	}
	dot := float32(float32(float32(qa[1]*qb[1])+float32(qa[0]*qb[0]))+float32(qa[2]*qb[2])) + float32(qa[3]*qb[3])
	if dot < 0 {
		qa = props.Quat{-qa[0], -qa[1], -qa[2], -qa[3]}
	}
	var l [4]float32
	for i := range l {
		l[i] = float32(float32(qa[i]-qb[i])*share) + qb[i]
	}
	n := float32(float32(l[2]*l[2])+float32(float32(l[1]*l[1])+float32(l[0]*l[0]))) + float32(l[3]*l[3])
	r := contacts.RsqrtEstimate(n)
	k := float32(float32(3-float32(float32(r*r)*n)) * float32(r*0.5))
	return place, props.Quat{l[0] * k, l[1] * k, l[2] * k, l[3] * k}, true
}

// sample is the trail's pose back ticks before its newest, interpolated between the two records around it (the oldest while
// fewer ticks are kept); the tangent and the rotation are the nearer record's.
func (s *solid) sample(back float64) trailed {
	newest := len(s.trail) - 1
	back = max(0, min(back, float64(newest)))
	whole := int(back)
	later := s.trail[newest-whole]
	share := back - float64(whole)
	if share == 0 {
		return later
	}
	earlier := s.trail[newest-whole-1]
	out := later
	for i := range out.at {
		out.at[i] = later.at[i] + (earlier.at[i]-later.at[i])*share
	}
	if share > 0.5 {
		out.tangent, out.rotation = earlier.tangent, earlier.rotation
	}
	return out
}

// delayedPose is the pose the client has: the one of lag ticks ago, or the oldest kept while fewer ticks have passed.
func (s *solid) delayedPose() (trailed, bool) {
	if len(s.trail) == 0 {
		at, tangent, moves := s.runner.Pose()
		return trailed{at, tangent, s.object.Rotation}, moves
	}
	return s.sample(s.lag), true
}

// poseBefore is where the object stood and how it was turned a tick before its pose now (refresh), as the client has it: a path
// follower's place at the clock less a tick, a graph-moved object's the trail's pose before the delayed one, a still object's its
// pose now. The mover takes a new parent's velocity from the two (mover.Carrier), after commit c6a7e5c6
// (match/layer.go).
func (s *solid) poseBefore(now float64) ([3]float64, props.Quat) {
	if s.route != nil {
		pos, tangent, _ := s.route.Follow(now-world.TickSeconds, s.follower.Speed, s.follower.Mode, s.follower.Pause, s.follower.Offset)
		rotation := quatOf(s.object.Rotation)
		if s.follower.Orient && (tangent != path.Vec{}) {
			rotation = facing(tangent, s.route.Up(0))
		}
		return [3]float64{float64(pos[0]), float64(pos[1]), float64(pos[2])}, rotation
	}
	if s.runner == nil || len(s.trail) == 0 {
		return s.at, s.rotation
	}
	p := s.sample(s.lag + 1)
	if s.carries {
		return s.steppedPose(s.movement(p))
	}
	yaw, pitch := s.turn, s.tilt
	if t := p.tangent; s.runner.Orients() && (t[0] != 0 || t[2] != 0) {
		yaw, pitch = path.Heading(t), path.Pitch(t)
	}
	return p.at, s.tilted(yaw, pitch)
}

// refresh moves the shapes after an object that moves (the cart on its route).
func (s *solid) refresh(number int, now float64) {
	if s.stamped && s.stamp == now {
		return // once a tick: the pose cannot have changed since
	}
	s.stamp, s.stamped = now, true
	s.repose(number, s.leafLag) // a door's leaves where the client's animation has them (solid.repose)
	if s.idleAt(now) {
		defer s.buildIdle(number) // after the moves below, which build it where it goes
	}
	if s.route != nil {
		pos, tangent, _ := s.route.Follow(now, s.follower.Speed, s.follower.Mode, s.follower.Pause, s.follower.Offset)
		at := [3]float64{float64(pos[0]), float64(pos[1]), float64(pos[2])}
		rotation := quatOf(s.object.Rotation)
		if s.follower.Orient && (tangent != path.Vec{}) {
			rotation = facing(tangent, s.route.Up(0))
		}
		if at != s.at || rotation != s.rotation {
			s.buildAt(at, rotation, number)
		}
		return
	}
	if s.runner == nil {
		return
	}
	p, moves := s.delayedPose()
	if !moves {
		return
	}
	if s.carries {
		s.buildStepped(s.movement(p), number)
		return
	}
	at, tangent := p.at, p.tangent
	yaw, pitch := s.turn, s.tilt
	if s.runner.Orients() && (tangent[0] != 0 || tangent[2] != 0) {
		yaw, pitch = path.Heading(tangent), path.Pitch(tangent)
	}
	if at != s.at || yaw != s.turn || pitch != s.tilt {
		s.buildTilted(at, yaw, pitch, number)
	}
}

// steppedPose is where a player's client poses a carrier it places from a record for its own predicted step: the record's place
// on the 1/256 grid (stepGrid of onRecordGrid, the rewind scope's quantized sample) turned by the record's quaternion
// (world.Movement.Turn). After glorp-doom's buildStepped. MEASURED there (check 21, run 2026-11-03 02:54, Dorado's cart, the
// server's run replayed on the bench): the client's #431 of both straight-down slams (FINDORIG 3E0D8A40 404C623B 3AAED000,
// 3E0F48E0 404C624F 3AB3E000) and of the 45-degree one (BEC28910 404C4804 BC2B1800) are the finder's with the cart there, to
// the bit or a few ulps; at the map's place they were 1 to 3 mm off in x and z. And its own landing records (DIVEREC h, frames
// 4147-4149) are the bench's with the cart there and not where the server had it.
func (s *solid) steppedPose(held world.Movement) ([3]float64, props.Quat) {
	q := held.Turn()
	return stepGrid(onRecordGrid(held.Position)), props.Quat{q[0], q[1], q[2], q[3]}
}

// buildStepped builds a carrier a graph moves where steppedPose has it: the bodies meet it there, a rider keeps its place in that
// frame (carrierPose) and every query of the finder meets it there.
func (s *solid) buildStepped(held world.Movement, number int) {
	s.held, s.stepped = held, true
	if at, rotation := s.steppedPose(held); at != s.at || rotation != s.rotation {
		s.buildAt(at, rotation, number)
	}
}

// standing reports whether the object is in the way now: no state of its graphs has switched it off (Set Invisible). A door
// that opens is not switched off: slide takes its hulls aside, and its shapes block where they are.
func (s *solid) standing() bool {
	if s.broken {
		return false
	}
	return s.runner == nil || !s.runner.SwitchedOff()
}

// fixed reports whether the solid never moves: no graph, no route and no idle loop. Its box and shapes are the ones addSolid built,
// it stands while it is not broken, and Match.refresh changes nothing that is read of it (its lag, leaf lag and stamp are read only
// for a runner, a route or an idle loop), so the scans below skip that refresh and test its box first. A prop is mostly fixed: 262
// of Volskaya's 302 solids are.
func (s *solid) fixed() bool { return s.runner == nil && s.route == nil && s.idle == nil }

// objectLayer is the match's solids, as a collision overlay. skipProps leaves the intact breakable props out: a cast whose
// filter does not count them (Match.castCountsProps).
type objectLayer struct {
	m         *Match
	skipProps bool
	// skipUnscened leaves out the props that are not of the scene category alone (solid.unscened).
	skipUnscened bool
}

var _ collision.Overlay = objectLayer{}

// GroundRay is Ray for the ground probe, which meets a mesh face from its front only (collision.ObjectBody.GroundRay) and also
// meets the made entities' static parts (madeGroundRay).
func (l objectLayer) GroundRay(origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	best, tri, found := l.ray(origin, direction, length, category, true)
	if d, t, hit := l.m.madeGroundRay(origin, direction, length, category); hit && (!found || d < best) {
		return d, t, true
	}
	return best, tri, found
}

// Ray is the first face of the standing objects along a ray that stops the category.
func (l objectLayer) Ray(origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	return l.ray(origin, direction, length, category, false)
}

// bodyRay is the body's Ray, or its GroundRay for the ground probe.
func bodyRay(b *collision.ObjectBody, ground bool, origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	if ground {
		return b.GroundRay(origin, direction, length, category)
	}
	return b.Ray(origin, direction, length, category)
}

// ray is Ray, and the ground probe's with ground.
func (l objectLayer) ray(origin, direction [3]float64, length float64, category int, ground bool) (float64, collision.TriInfo, bool) {
	best, tri, found := 0.0, collision.TriInfo{}, false
	if fr := l.m.frozen; fr != nil && !l.skipProps && !l.skipUnscened { // the solids below that stand, refreshed (freezeRays), less those mayHit fails at once
		if !fr.solidsAsked {
			for i := range l.m.solids {
				if s := &l.m.solids[i]; s.standing() {
					l.m.refresh(s, i)
					fr.solids = append(fr.solids, i)
				}
			}
			fr.solidsAsked = true
		}
		for _, i := range fr.along(l.m, origin, direction) {
			s := &l.m.solids[i]
			if !s.mayHit(origin, direction, length) {
				continue
			}
			d, t, ok := bodyRay(&s.body, ground, origin, direction, length, category)
			if !ok || (found && d >= best) {
				continue
			}
			if s.carries {
				t.Owner = s.object.Entity()
			}
			t.Object = s.object.Entity()
			best, tri, found = d, t, true
		}
		return best, tri, found
	}
	// the solids a ray within mayHit's margin of their box can meet: the box round the ray's length, a millimetre wider for rounding
	pad := hitMargin + 1e-3
	endX, endZ := origin[0]+direction[0]*length, origin[2]+direction[2]*length
	order := l.m.scanOrder(min(origin[0], endX)-pad, min(origin[2], endZ)-pad, max(origin[0], endX)+pad, max(origin[2], endZ)+pad)
	defer l.m.scanDone(order)
	for _, i := range order {
		s := &l.m.solids[i]
		if l.skipUnscened && s.unscened {
			continue
		}
		if s.fixed() {
			if !s.fixedScanned(l.skipProps) {
				continue
			}
		} else if !s.unbuilt && l.m.posedHere(s) && !s.mayHit(origin, direction, length) || !l.m.scanned(s, i, l.skipProps) {
			continue // its box first where it is posed: whether it stands is its graphs' to say
		}
		if !s.mayHit(origin, direction, length) {
			continue
		}
		d, t, ok := bodyRay(&s.body, ground, origin, direction, length, category)
		if !ok || (found && d >= best) {
			continue
		}
		if s.carries {
			t.Owner = s.object.Entity()
		}
		t.Object = s.object.Entity()
		best, tri, found = d, t, true
	}
	return best, tri, found
}

// NearBox implements collision.BoxOverlay, with the same margin as solid.mayHit.
func (l objectLayer) NearBox(low, high [3]float64, _ int) bool {
	const margin = 0.1
	if fr := l.m.frozen; fr != nil && !l.skipProps && !l.skipUnscened && fr.solidsAsked { // the solids below that stand, refreshed (freezeRays)
		for _, i := range fr.solids {
			s := &l.m.solids[i]
			off := false
			for k := 0; k < 3; k++ {
				off = off || high[k] < s.low[k]-margin || low[k] > s.high[k]+margin
			}
			if !off {
				return true
			}
		}
		return false
	}
	order := l.m.scanOrder(low[0]-margin-1e-3, low[2]-margin-1e-3, high[0]+margin+1e-3, high[2]+margin+1e-3)
	defer l.m.scanDone(order)
	for _, i := range order {
		s := &l.m.solids[i]
		if l.skipUnscened && s.unscened {
			continue
		}
		if s.fixed() {
			if !s.fixedScanned(l.skipProps) {
				continue
			}
		} else if !l.m.scanned(s, i, l.skipProps) {
			continue
		}
		off := false
		for k := 0; k < 3; k++ {
			off = off || high[k] < s.low[k]-margin || low[k] > s.high[k]+margin
		}
		if !off {
			return true
		}
	}
	return false
}

// sweepObjects are the posed shapes of the standing map objects (where the client has them now) whose box comes within the swept
// points' reach of the move, and the object each belongs to, after commit c6a7e5c6 (match/physics.go).
func (m *Match) sweepObjects(start, end contacts.V3, points []contacts.V3, radius float64, stepped bool) ([]*contacts.StaticShape, map[*contacts.StaticShape]uint32) {
	if m == nil { // a body outside a match (HarnessCollision): no map objects
		return nil, nil
	}
	widest := 0.0
	for _, p := range points {
		widest = math.Max(widest, math.Max(math.Abs(float64(p[0])), math.Max(math.Abs(float64(p[1])), math.Abs(float64(p[2])))))
	}
	reach := radius + widest + 0.1 // a margin wider than the engine's skin, as solid.mayHit's
	var low, high [3]float64
	for k := 0; k < 3; k++ {
		low[k], high[k] = math.Min(float64(start[k]), float64(end[k]))-reach, math.Max(float64(start[k]), float64(end[k]))+reach
	}
	var out []*contacts.StaticShape
	var objects map[*contacts.StaticShape]uint32 // made at the first object met: most sweeps meet none
	order := m.scanOrder(low[0]-1e-3, low[2]-1e-3, high[0]+1e-3, high[2]+1e-3)
	defer m.scanDone(order)
	for _, i := range order {
		s := &m.solids[i]
		if s.fixed() {
			if !s.fixedScanned(false) {
				continue
			}
		} else if !m.scanned(s, i, false) {
			continue
		}
		if high[0] < s.low[0] || low[0] > s.high[0] || high[1] < s.low[1] || low[1] > s.high[1] || high[2] < s.low[2] || low[2] > s.high[2] {
			continue
		}
		if objects == nil {
			objects = map[*contacts.StaticShape]uint32{}
		}
		if stepped && !s.carries && s.route == nil {
			for _, shape := range s.stepShapes(i) {
				out = append(out, shape)
				objects[shape] = s.object.Entity()
			}
			continue
		}
		for _, o := range s.obstacles {
			out = append(out, o.Shape)
			objects[o.Shape] = s.object.Entity()
		}
	}
	return out, objects
}

// objectFrame is where a map object with shapes stands and how it is turned, as the client has it now (solid.refresh): the frame
// a grapple's catch on it is kept in (nodes.grapple.land) and STUConfigVarGetWorldSpacePosition turns a point of it back by; false for an entity that
// is no such object.
func (m *Match) objectFrame(entity uint32) (expr.Frame, bool) {
	for i := range m.solids {
		s := &m.solids[i]
		if s.object.Entity() == entity {
			m.refresh(s, i)
			r := s.rotation
			f := expr.Frame{
				Origin:   expr.Vec3{X: s.at[0], Y: s.at[1], Z: s.at[2]},
				Rotation: [4]float64{float64(r[0]), float64(r[1]), float64(r[2]), float64(r[3])},
			}
			if s.stepped {
				// the client's matrix of a carrier it places from its record (world.Movement.Rows) at the stepped place (steppedPose)
				rows := s.held.Rows()
				rows[3] = [4]float32{float32(s.at[0]), float32(s.at[1]), float32(s.at[2]), 0}
				f.Rows = &rows
			}
			return f, true
		}
	}
	return expr.Frame{}, false
}

// objectStands reports whether an entity is a map object with shapes that stands now (solid.standing): the body world counts it
// as a valid entity (driver.BodyWorld.Objects), after commit c28cde20 (match/others.go).
func (m *Match) objectStands(entity uint32) bool {
	for i := range m.solids {
		if s := &m.solids[i]; s.object.Entity() == entity {
			return s.standing()
		}
	}
	return false
}

// carrierFrame is the frame of an entity a placement aim may name as its floor's (driver.BodyWorld.CarrierFrames), and the first
// part of scriptFrame: a map object's (objectFrame), else a player's body, a body pet or a training bot where it stands, turned by its yaw about +Y; false for any other entity. CODE: its readers,
// STUConfigVarGetWorldSpacePosition and StateMoveTo's destination entity, take the model node's
// transform, not the view component; the body's model turns with the yaw (rp2/wt1 entxf:
// body yaw == aim yaw; the pitch lives in the pose).
func (m *Match) carrierFrame(entity uint32) (expr.Frame, bool) {
	if f, ok := m.objectFrame(entity); ok {
		return f, true
	}
	for _, p := range m.players {
		if !p.gone && p.hasBody && p.body == entity && p.mover != nil {
			f := p.mover.Position
			return expr.YawFrame(expr.Vec3{X: f[0], Y: f[1], Z: f[2]}, radians(float64(p.mover.Yaw))), true
		}
	}
	for _, b := range m.bots {
		if b.Entity == entity {
			return expr.YawFrame(expr.Vec3{X: b.Position[0], Y: b.Position[1], Z: b.Position[2]}, radians(b.Yaw)), true
		}
	}
	// a body pet stands by its own mover as a player's body does (bodyMover): Echo's copy hooking with Roadhog's Chain Hook is
	// the sender 0x1C9 n0 pulls the target to (m_destinationEntity #40); without its frame the pull never began
	if m.made != nil {
		if e := m.made.Get(entity); e != nil && e.Body && !e.Gone() {
			if mv := e.Mover(); mv != nil {
				f := mv.Position
				return expr.YawFrame(expr.Vec3{X: f[0], Y: f[1], Z: f[2]}, radians(float64(mv.Yaw))), true
			}
		}
	}
	return expr.Frame{}, false
}

// scriptFrame is the frame an expression or a node asks of an entity (driver.BodyWorld.Frames): carrierFrame's, else a made
// entity's where it stands, turned as its hit shapes are; false for any other entity. The client's grapple end puts
// its catch in the frame of any entity it finds with a transform (component 1), so a made one the server did not know
// (an Ice Wall piece) got a world point with its id, and the client anchored the rope that point away from the entity. Every
// reader of a frame takes it (localToWorld, worldToLocal, entityDirection, MoveTo's destinationFrame), as on the client for
// the entities it has; an unshown made entity (e.Unshown) is never sent, so the client has no frame for it, and neither here.
func (m *Match) scriptFrame(entity uint32) (expr.Frame, bool) {
	if f, ok := m.carrierFrame(entity); ok {
		return f, true
	}
	if m.made != nil {
		if e := m.made.Get(entity); e != nil && !e.Gone() && !e.Unshown() {
			r := e.HitRotation()
			return expr.Frame{Origin: e.Position, Rotation: [4]float64{float64(r[0]), float64(r[1]), float64(r[2]), float64(r[3])}}, true
		}
	}
	return expr.Frame{}, false
}

// entityFrames is scriptFrame as the mover takes it (mover.EntityFrames): the rope's anchor is put back into the world by the frame
// the grapple wrote its catch in.
func (m *Match) entityFrames(entity uint32) ([3]float64, [4]float64, bool) {
	f, ok := m.scriptFrame(entity)
	return [3]float64{f.Origin.X, f.Origin.Y, f.Origin.Z}, f.Rotation, ok
}

// objectsFunc is the mover's view of the standing objects; nil while the match has none.
func (m *Match) objectsFunc() mover.Objects {
	return m.objectsFor(0)
}

// objectsFor is objectsFunc for the moves of the body self.
func (m *Match) objectsFor(self uint32) mover.Objects {
	if len(m.solids) == 0 && !m.hasMade() {
		return nil
	}
	return m.liveObjectsFor(self)
}

// liveObjectsFor follows the match's current solids, including objects
// created after the mover was made.
func (m *Match) liveObjectsFor(self uint32) mover.Objects {
	return func(at [3]float64, reach float64) []contacts.Obstacle { return m.solidsFor(at, reach, self) }
}

// solidsFor is obstaclesNear for the moves of the body self.
func (m *Match) solidsFor(at [3]float64, reach float64, self uint32) []contacts.Obstacle {
	made := m.madeObstaclesNear(at, reach, self) // the made entities' shapes (madesolid.go)
	out := append(m.solidsScratch[:0], made...)
	m.solidsScratch = nil // a call made while this one runs gathers in a list of its own
	order := m.scanOrder(at[0]-reach-1e-3, at[2]-reach-1e-3, at[0]+reach+1e-3, at[2]+reach+1e-3)
	defer m.scanDone(order)
	for _, i := range order {
		s := &m.solids[i]
		past := func() bool { // the box round all its shapes is out of reach
			return s.low[0]-reach > at[0] || at[0] > s.high[0]+reach || s.low[2]-reach > at[2] || at[2] > s.high[2]+reach ||
				s.low[1]-reach > at[1] || at[1] > s.high[1]+reach
		}
		if s.fixed() {
			if !s.fixedScanned(false) {
				continue
			}
		} else if !s.unbuilt && m.posedHere(s) && past() || !m.scannedNear(s, i, at, reach) {
			continue // as in objectLayer.ray
		}
		if past() {
			continue
		}
		obstacles := s.obstacles
		if !s.carries && s.route == nil {
			obstacles = s.moveObstacles(i)
		}
		for _, o := range obstacles {
			low, high := o.Shape.FatLow, o.Shape.FatHigh
			if float64(low[0])-reach <= at[0] && at[0] <= float64(high[0])+reach &&
				float64(low[2])-reach <= at[2] && at[2] <= float64(high[2])+reach &&
				float64(low[1])-reach <= at[1] && at[1] <= float64(high[1])+reach {
				out = append(out, o)
			}
		}
	}
	m.solidsScratch = out
	if len(out) == len(made) {
		return made
	}
	return slices.Clone(out) // the mover keeps it (Mover.near), and only reads it
}

// onGrid is a map object's place as the client stands its entity: on the 1/1024 m grid (floor(x*1024+0.5)/1024 per axis, as
// mover.quantise). MEASURED with the step oracle (s62, TestStepOracleProbe on stock runs 20261107-215854 and -213927, Lijiang's
// spawn-door leaf 800008DD node 137): the client's frame of the leaf (the memo +0x300 of its decoded states) stands at
// 55.419388,267.559052,336.456573, ours stood at 55.418905,267.558669,336.456597 from the door's place 63.235847,273.4,340.68362;
// the difference is that place put on the grid (63.236328,273.400391,340.683594) under the same 45 degree turn. Off the grid, the
// body boarding the leaf took its local place 0.76 mm lower than the client (frame 4225: y 343.2/1024 against 344/1024), and that
// mismatch started the 7-frame reconcile-and-throw cycle on the open leaf. The hulls stand there too: with only the rider's frame on
// the grid the boarding ticks' spring (the ground under the feet) stayed 1/1024 off and 9 of them kept a place mismatch; with the
// solid built on the grid they agree (spring within 1/1024: the client's open leaf rests a hair short of its clip's end pose).
func onGrid(p [3]float64) [3]float64 {
	for k := range p {
		p[k] = math.Floor(p[k]*1024+0.5) / 1024
	}
	return p
}

// addSolid makes an object a solid of the match when its model has shapes that stop a body or a shot. runner is nil for an object
// that only stands.
func (m *Match) addSolid(o mapobjs.Object, runner *mapobjs.Runner) {
	if m.deps.Collision == nil {
		return
	}
	shapes := m.deps.Collision.ObjectShapes(o.Definition)
	if len(shapes) == 0 {
		return
	}
	table := m.deps.Objects
	route, follower, follows := table.Routes().FollowerRoute(m.maps.MapGUID, o.Placeable)
	if runner != nil {
		if _, door := runner.Runs(0xD32); door {
			shapes = fillStrays(shapes)
		}
	}
	s := solid{object: o, shapes: slices.Clone(shapes), runner: runner, carries: table.Carries(o.Definition)}
	s.frames = m.deps.Collision.ObjectFrames(o.Definition)
	s.local = m.deps.Collision.ObjectShapesLocal(o.Definition)
	// an object that carries no one and keeps to no route stands at the map's place: the bodies' moves meet it on the grid
	// (moveObstacles), the finder's sweeps where the map has it (TestHisAirSlamOverDoradosDoorsEdgeFindsTheClientsPoint: on the
	// grid the view sweep met Dorado's door 986 0.3 mm short of glorp-doom's, whose solids stand at the map's place)
	at := onGrid(o.Position)
	if !s.carries && !follows {
		at = o.Position
	}
	s.build(at, yawOf(o.Rotation), len(m.solids))
	if s.carries && runner != nil && !follows {
		at, tangent, moves := runner.Pose()
		s.buildStepped(movementAt(o, runner.Orients(), at, tangent, moves), len(m.solids))
	}
	if runner != nil && m.deps.Graphs != nil && m.deps.Graphs.HasClips(o.Definition) {
		s.slide = &slide{definition: o.Definition, clips: m.deps.Graphs, library: m.deps.Collision, rest: s.shapes, restLow: s.low, restHigh: s.high}
		if m.stopsShots(o.Definition) && !follows && !runner.Routed() {
			s.wordOn = true // the clients' create says so until stepDoorWords tells them otherwise
			if m.doorSolids == nil {
				m.doorSolids = map[uint32]int{}
			}
			m.doorSolids[o.Entity()] = len(m.solids)
			m.doors = append(m.doors, len(m.solids))
		}
	}
	if s.carries && s.slide == nil && m.deps.Graphs != nil {
		s.idle = m.idleLoopOf(o)
	}
	if follows {
		s.route, s.follower = route, follower
		m.refresh(&s, len(m.solids))
	}
	m.solids = append(m.solids, s)
}

// fillStrays stands a door's stray hulls in its frame. A hull hung on a bone the server does not pose lies away from the model's
// meshes (the mission's breach door 0x20D6: its plug hull 14 m behind the frame, a ring mesh with a round hole), so the shut door
// let bodies through. Such a hull becomes a box over the meshes with the hull's mask, closing the door until it opens.
// shortcut: the box closes every opening of the meshes; pose the bone by the door graph's animation to be exact.
func fillStrays(shapes []props.Shape) []props.Shape {
	low, high, meshes := shapeBounds(shapes, props.Mesh)
	if !meshes {
		return shapes
	}
	out := make([]props.Shape, 0, len(shapes))
	for _, s := range shapes {
		if s.Kind == props.Hull {
			l, h, _ := shapeBounds([]props.Shape{s}, props.Hull)
			if l[0] > high[0]+1 || h[0] < low[0]-1 || l[1] > high[1]+1 || h[1] < low[1]-1 || l[2] > high[2]+1 || h[2] < low[2]-1 {
				s = props.BoxMesh(low, high, s.Mask)
			}
		}
		out = append(out, s)
	}
	return out
}

// shapeBounds is the box round the vertices of the shapes of the kind; false when there are none.
func shapeBounds(shapes []props.Shape, kind props.Kind) (low, high props.Vec, found bool) {
	for _, s := range shapes {
		if s.Kind != kind {
			continue
		}
		for _, v := range s.Vertices {
			for k := range v {
				if !found || v[k] < low[k] {
					low[k] = v[k]
				}
				if !found || v[k] > high[k] {
					high[k] = v[k]
				}
			}
			found = true
		}
	}
	return low, high, found
}

// clock is the time a path follower is posed at, as the client reckons it: the match's tick less the view lag (Match.viewLag).
// The client poses a platform for the tick a step simulates at that tick's time less its lead over the server and its
// interpolation delay (Mover_system_tick_listener Clock_render_time_for_tick: tick time -
// C+0x78 - C+0x7C), which it puts in every command (commands.Command.Extra, MEASURED equal on 2800 frames of three sessions,
// payload.md 18.3), after commit c6a7e5c6 (match/layer.go). The 0.103 s this replaces was one
// session's lead plus the delay.
func (m *Match) clock() float64 { return float64(m.tick)*world.TickSeconds - m.viewLag }

// refresh moves an object's shapes to where the client has it now (solid.refresh at the clock, a graph-moved object the view lag
// in ticks behind).
func (m *Match) refresh(s *solid, number int) {
	s.lag = m.viewLag / world.TickSeconds
	s.leafLag = m.leafLag
	s.refresh(number, m.clock())
	s.settle(number)
}

// posedHere reports whether a refresh of the solid now would write what it holds.
func (m *Match) posedHere(s *solid) bool {
	return s.stamped && s.stamp == m.clock() && s.lag == m.viewLag/world.TickSeconds && s.leafLag == m.leafLag
}

// scanned reports whether a scan of every solid (a ray, a box, a move's reach) takes solid number s, which can move: it stands and it is
// no prop the scan leaves out; it is refreshed first, as each scan refreshed every solid. A fixed solid is fixedScanned.
func (m *Match) scanned(s *solid, number int, skipProps bool) bool {
	if !s.standing() || (skipProps && s.prop) {
		return false
	}
	m.refresh(s, number)
	return true
}

// scannedNear is scanned for a move's reach round a point: a carrier that is out of it is put where it is now without its shapes
// (solid.away), which wait for a reader (settle). Each player's command has its own clock, so every command posed every carrier of
// the map anew and built its shapes, and nearly all of them were then out of reach. A door and a prop have readers that do not
// refresh, and few of them move: they are built as before.
func (m *Match) scannedNear(s *solid, number int, at [3]float64, reach float64) bool {
	if !s.carries || s.prop || s.slide != nil {
		return m.scanned(s, number, false)
	}
	if !s.standing() {
		return false
	}
	s.lag, s.leafLag = m.viewLag/world.TickSeconds, m.leafLag
	s.waits = true
	s.refresh(number, m.clock())
	s.waits = false
	if s.unbuilt && s.away(at, reach) {
		return false
	}
	s.settle(number)
	return true
}

// fixedScanned is scanned for a fixed solid: it stands while it is not broken, and its refresh changes nothing that is read
// (solid.fixed), so it is not refreshed.
func (s *solid) fixedScanned(skipProps bool) bool { return !s.broken && !(skipProps && s.prop) }

// seeCommand sets the view lag to the one of a command about to be stepped: the client's view delay (its lead and interpolation
// delay, ms) and the ticks the match is past the command's frame, so that the clock is the command frame's time less the delay.
//
// The command came in at the match tick received. The client played the door's animation from when the state came to it, on its
// own clock (MEASURED, stock run 20261107-135851, s35 hull probe: Lijiang's spawn-door leaf, world 30 body 2619, follows the
// opening clip from the server's control tick within 10 ms over 0.17-0.87 s; no interpolation delay), and it ran the command just
// before it sent it, so its step met the leaf at about the server's time of the command's arrival: the server's clock (the end of
// the frame of its tick, runtime.Component.RunFrame) less the ticks since the arrival and the end-of-frame part (leafLag).
func (m *Match) seeCommand(c commands.Command, received int) {
	m.viewLag = float64(c.Extra)*0.001 + float64(m.tick-int(c.Frame))*world.TickSeconds
	m.leafLag = hullLagOf(m.tick, received)
}

// raysWorld is what the rays (shots, casts, sight) are cast against: the map's collision with the objects over it, and before the map's
// collision has loaded the objects alone (a shot stops at a door in the first seconds of a match too); nil when there is nothing.
func (m *Match) raysWorld() *collision.World {
	if w := m.collisionView(); w != nil {
		return w
	}
	if len(m.solids) == 0 {
		return nil
	}
	if m.emptyView == nil {
		m.emptyView = collision.NewWorld(nil, nil, nil, "", nil).WithOverlay(objectLayer{m: m})
	}
	return m.emptyView
}

// collisionView is the map's collision with the objects' layer over it; nil while the map loads.
func (m *Match) collisionView() *collision.World {
	base := m.baseWorld()
	if base == nil {
		return nil
	}
	if m.view == nil || m.viewOf != base {
		m.view, m.viewOf = base.WithOverlay(objectLayer{m: m}), base
	}
	return m.view
}

// wayView is collisionView pinned (collision.World.Pinned) for the training bots' way searches whose rays only answer, which
// run on the match's goroutine, and the map's parts of their passages (floor.kept), kept while the view's map stays; nil while
// the map loads.
func (m *Match) wayView() (*collision.World, map[passageKey]passageMap) {
	v := m.collisionView()
	if v == nil {
		return nil, nil
	}
	if m.pinnedOf != v {
		m.pinned, m.pinnedOf, m.kept = v.Pinned(), v, map[passageKey]passageMap{}
	}
	return m.pinned, m.kept
}

// carrierFunc is the mover's view of the objects that carry heroes; nil while there are none.
func (m *Match) carrierFunc() mover.Carrier {
	for i := range m.solids {
		if m.solids[i].carries {
			return m.carrierPose
		}
	}
	if m.madeCarries() {
		return m.carrierPose
	}
	return nil
}

// carrierAtFunc is the mover's view of where a player's client poses the carrying objects it places from their records at a time
// (quanta: its frame's microseconds; mover.CarrierAt); nil while there are none.
func (m *Match) carrierAtFunc(quanta int) mover.CarrierAt {
	if m.carrierFunc() == nil {
		return nil
	}
	return func(entity, node uint32, at float64) ([3]float64, props.Quat, bool) {
		for i := range m.solids {
			s := &m.solids[i]
			if !s.carries || s.object.Entity() != entity {
				continue
			}
			if !s.stepPosed() {
				break // a platform the client moves by its own clock: shortcut: no lead on it; upgrade from its route if one shows resets
			}
			if place, rotation, ok := s.sampleAt(at, quanta); ok {
				frames := s.nodeFrames()
				return nodeFramePose(place, rotation, s.object.Scale, frames[node], node != 0 && frames != nil && frames[node] != (props.Frame{}))
			}
			break
		}
		return [3]float64{}, props.Quat{}, false
	}
}

// carrierPose is where a carrying object stands now and how it is turned: the frame a hero standing on it keeps its place in.
// With before it is the pose a tick earlier (solid.poseBefore).
func (m *Match) carrierPose(entity uint32, node uint32, before bool) (at [3]float64, rotation props.Quat, ok bool) {
	for i := range m.solids {
		s := &m.solids[i]
		if s.carries && s.object.Entity() == entity {
			m.refresh(s, i)
			at, rotation = s.at, s.rotation
			if before {
				at, rotation = s.poseBefore(m.clock())
			}
			// The rider's frame is the node posed as the hull's body is (nodeFrames). The client's mover reads the node in its rewind
			// scope, which the door's
			// movement records fill with its animation layer (s68 15cd585b): without them the rewound leaf stood shut (identity, +1/512),
			// the bind frame the rider was kept in until then. MEASURED (s64 step oracle, stock runs 20261108-044920 and -045048 with the
			// layer sent, Lijiang spawn-door leaf 800008DD:137): the posed frame and hulls agree within 5 mm in 602 and 610 of 621
			// records where the bind frame and hulls did in 577 and 579, none broken.
			frames := s.nodeFrames()
			return nodeFramePose(at, rotation, s.object.Scale, frames[node], node != 0 && frames != nil && frames[node] != (props.Frame{}))
		}
	}
	return m.madeCarrierPose(entity, node, before)
}

// inheritedShare is how much of a carrying object's speed a body on it takes over (mover.SetInherit): its definition's
// STUMovingPlatform m_inheritSurfaceVelocityFactor, 1 without one. The graph data has 0.15 for a platform of Volskaya (0x3CD8) and
// Hollywood's (0x3C40), 0 for the Ilios, Lijiang and Nepal spawn doors and Ice Wall's pillar, 1 for the other 104.
func (m *Match) inheritedShare(entity uint32) float64 {
	var guid uint64
	for i := range m.solids {
		if m.solids[i].object.Entity() == entity {
			guid = m.solids[i].object.Definition
			break
		}
	}
	if guid == 0 && m.made != nil {
		if e := m.made.Get(entity); e != nil {
			guid = e.Definition
		}
	}
	if m.deps.Graphs == nil || guid == 0 {
		return 1
	}
	definition, _ := m.deps.Graphs.Definition(guid)
	if share := definition.ComponentField(stuname.STUMovingPlatform, "m_inheritSurfaceVelocityFactor"); share != nil {
		return data.Float(share)
	}
	return 1
}

// endOfFrame is how far into its frame the server's clock stands after the frame's update: runtime.Component.RunFrame ends at
// 16F+15 ms.
const endOfFrame = world.TickSeconds - 0.001

// leafLagOf is the seconds the client's animation of a door is behind the server's for a command stepped at tick that came in at
// received (Match.seeCommand).
func leafLagOf(tick, received int) float64 {
	return float64(tick-received)*world.TickSeconds + endOfFrame
}

// hullLagOf is the seconds the hulls of a door's leaves that a command's step meets are behind the server's clock: the end-of-frame
// part less than the animation's (leafLagOf), so a command stepped at the tick it came in meets them where the server's frame left
// them. The leaf's node frame (the parent matrix the client's mover caches at +0x14F0) follows leafLagOf (s56, mean under 0.5
// degrees), but its hull bodies stand further on: the frame's entity update gives each kinematic hull body the velocity that takes
// it to its bone's pose, and the scene steps the world before the mover's next step meets it.
// MEASURED with the step oracle (s61, TestStepOracleProbe on stock run 20261107-213927, Lijiang's spawn-door leaf 800008DD node 137):
// the client's state of frame F run through one step of command F+1 agreed with the client's F+1 at frames 4152-4154 and 4193 (the
// body beside and over the swinging leaf) only with the hulls 8 ms or more ahead of leafLagOf (10, 15 ms agree; 4 and 6 ms do not),
// and 16 ms behind it broke 4150, 4151, 4173 and 4174; INFERRED that the step meets the hulls at the server frame's own clip time
// (the client code ordering the entity update, the world step and the predicted step was not read).
func hullLagOf(tick, received int) float64 {
	return float64(tick-received) * world.TickSeconds
}
