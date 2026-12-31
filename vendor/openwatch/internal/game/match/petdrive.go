// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// A body pet with no player for a master (the tutorial's guide 003:350B, made by the mode entity's 0xB55 n5) is driven as main
// drives its made bodies (from main, entities/drive.go, 1:1 by the user's rule for the Tutorial): while its graphs hold keys
// (AutoInput, STUStatescriptStateAutoInput) it runs, at its playable body's forward run speed, the walkable way on the map's floor to the point
// its launcher's chain dashes it to next (nodes runahead.go: RunToward). The way is the walk's way over the map's walkable
// voxels (floor.Way); where none is found it runs straight only where that way is open (clearRun), else it stands. It runs on
// to the point after the keys end. Its dash with an override point takes it the dash's reach along that way at once and it
// runs on from there; a dash with no way to run puts it at the point, facing the way it went. A face state turns it toward an
// entity at petTurnRate. Its mover only holds its place (never stepped: no gravity, as main's made body has no mover), and its
// movement records show the run (petMovement: the velocity and the forward key while it runs, its last frame with keys after).
// HYPOTHESIS (main's, no stock reading of the server's AI exists): the way, the speed, the reach and the turn rate.

// How a made body walks on the floor (from main: bots.StepUp, bots.Drop, bots.Clearance) and turns (bots.TurnRate, 120 degrees
// a second).
const (
	petStepUp    = 0.6
	petDrop      = 4.0
	petClearance = 0.5
	petTurnRate  = 2 * math.Pi / 3
)

// petSearchLimit is the most voxels the guide's way search looks at (nav.Grid.TowardClearWithin). The search runs on the match's
// tick and asks the geometry about five wall rays a step, and one toward a point it cannot reach looks at every voxel it reaches:
// MEASURED (live match 409C, 2026-12-10) 8011 voxels and a tick of 152 ms. The limit is the server's choice, twice the most a way
// that reached its goal needed: 542 voxels, MEASURED over every leg of the Tutorial
// (TestOnTheTutorialsCollisionTheGuideRunsTheWalkableWayOfEveryLeg) and the replay of 409C.
const petSearchLimit = 1100

// petDrive is what a body pet's graphs ask of its drive (main's entities.drive).
type petDrive struct {
	m *Match
	e *entities.Entity
	// ahead is the point its next held keys run it to (RunToward), nil for none.
	ahead *[3]float64
	// goal is the point whose way is searched now (nil: none), dashed the metres of the dashes taken meanwhile.
	goal   *[3]float64
	dashed float64
	// way is the points it runs through now (the point last; empty while it does not run), from where its segment begins.
	way  [][3]float64
	from [3]float64
	// face is the entity it turns to face (0: none), offset the point above that entity's feet.
	face   uint32
	offset expr.Vec3
	// yaw is its facing in radians; velocity its last step's (zero unless it ran in it); heldAt the last frame it ran in.
	yaw      float64
	velocity [3]float64
	heldAt   *int
	asked    int
	// movedByCommands records which movement source produced the current pose.
	movedByCommands bool
	kitView         kitView
}

var _ nodes.BodyDriver = (*petDrive)(nil)

// RunToward implements nodes.BodyDriver: the body runs all the way to the point, so stop is not used (main).
func (d *petDrive) RunToward(to expr.Vec3, stop float64) {
	d.ahead = &[3]float64{to.X, to.Y, to.Z}
}

// HoldInput implements nodes.BodyDriver: held keys run the body the way to the point it was given (RunToward), once that way is
// found; with no point it takes no keys.
func (d *petDrive) HoldInput(forward, right float64) bool {
	if d.ahead == nil || forward <= 0 || d.fullRun() <= 0 {
		return false
	}
	d.goal, d.ahead, d.way, d.dashed, d.asked = d.ahead, nil, nil, 0, d.m.tick
	d.plan()
	return true
}

// ReleaseInput implements nodes.BodyDriver: the keys' end does not stop a run (it runs on to its point).
func (d *petDrive) ReleaseInput() {}

// FaceEntity implements nodes.BodyDriver.
func (d *petDrive) FaceEntity(entity uint32, offset expr.Vec3) bool {
	d.face, d.offset = entity, offset
	return true
}

// StopFacing implements nodes.BodyDriver.
func (d *petDrive) StopFacing() { d.face = 0 }

// fullRun is the body's definition's forward run.
func (d *petDrive) fullRun() float64 {
	if d.m.deps.Movers == nil {
		return 0
	}
	data, ok := d.m.deps.Movers.Find(d.e.Definition, d.m.deps.Log)
	if !ok {
		return 0
	}
	return data.RunForward
}

// runSpeed is the body's run speed this frame: its full run times the speed scale of the movement mods its graphs hold
// , as the
// mover would walk it. The drive walks the body in the mover's place (MoveBody), so a MovementMod or a slow left it at its
// full run before. A scale of 0 holds it where it is; its keys and its point are kept (HoldInput reads the full run).
func (d *petDrive) runSpeed() float64 {
	run := d.fullRun()
	if mv := d.e.Mover(); mv != nil {
		run *= mv.SpeedScaleAt(d.m.tick)
	}
	return run
}

// at is where the body stands (its mover's place).
func (d *petDrive) at() [3]float64 {
	if mv := d.e.Mover(); mv != nil {
		return mv.Position
	}
	return [3]float64{d.e.Position.X, d.e.Position.Y, d.e.Position.Z}
}

// put moves the body's mover (and entity) to a point, facing yaw.
func (d *petDrive) put(p [3]float64) {
	if mv := d.e.Mover(); mv != nil {
		mv.Position = p
		mv.Velocity = d.velocity
		mv.Yaw = int(math.RoundToEven(d.yaw * 65536 / (2 * math.Pi)))
	}
	d.e.Position = expr.Vec3{X: expr.F32(p[0]), Y: expr.F32(p[1]), Z: expr.F32(p[2])}
	d.e.Yaw = d.yaw
}

// floor is the map's collision the body walks on (nil: none yet).
func (d *petDrive) floor() *floor {
	w := d.m.collisionWorld()
	if w == nil {
		return nil
	}
	return &floor{w: w, nav: d.m.navigation(), radius: petClearance, limit: petSearchLimit}
}

// plan starts the run on its way: with none, it stands, and a dash taken meanwhile takes it to the point.
func (d *petDrive) plan() {
	if d.goal == nil {
		return
	}
	goal, dashed := *d.goal, d.dashed
	d.goal, d.dashed = nil, 0
	way := d.wayTo(d.at(), goal)
	log := d.m.deps.Log
	if len(way) == 0 {
		if log != nil {
			log.Infof("[entities] made body %X finds no way from %.2f to %.2f: it stands", d.e.ID, d.at(), goal)
		}
		if dashed > 0 {
			d.dashTo(goal)
		}
		return
	}
	if log != nil { // as main logs it (entities.plan)
		log.Infof("[entities] made body %X runs from %.2f to %.2f through %d points, found in %d frames", d.e.ID, d.at(), goal, len(way), d.m.tick-d.asked)
	}
	d.way, d.from = way, d.at()
	if dashed > 0 {
		d.advance(dashed)
	}
}

// wayTo is the way the body runs from a point to goal (goal last): the walkable way round the walls, else the straight one
// where it is open, else none.
func (d *petDrive) wayTo(from, goal [3]float64) [][3]float64 {
	f := d.floor()
	if f == nil {
		return [][3]float64{goal}
	}
	// the open straight way first: main's FindPath pulls its way straight where nothing is in the way, which the voxel walk's
	// corners would not; else the walk's way when it reaches the goal (main's search finds a whole way or none: the voxel walk's
	// "as near as the set joins" is no way to it)
	if clearRun(f, from, goal) {
		return [][3]float64{goal}
	}
	if way, ok := f.Way(from, goal); ok && len(way) > 0 {
		if last := way[len(way)-1]; flat(last, goal) < 1 && math.Abs(last[1]-goal[1]) < petStepUp+0.5 {
			way[len(way)-1] = goal
			return way
		}
	}
	return nil
}

// clearRun reports whether the straight way from a point to goal is open to the body: no wall within clearance at its knees or
// chest and a floor it can step to all along (sampled every half metre).
func clearRun(f *floor, from, goal [3]float64) bool {
	length := math.Hypot(goal[0]-from[0], goal[2]-from[2])
	if length == 0 {
		return true
	}
	dx, dz := (goal[0]-from[0])/length, (goal[2]-from[2])/length
	for _, h := range []float64{0.7, 1.4} {
		if _, hit := f.Wall(from[0], from[1]+h, from[2], dx, dz, length+petClearance); hit {
			return false
		}
	}
	y := from[1]
	for gone := 0.5; gone < length+0.5; gone += 0.5 {
		s := math.Min(gone, length)
		next, ok := f.Ground(from[0]+dx*s, from[2]+dz*s, y+petStepUp, y-petDrop)
		if !ok {
			return false
		}
		y = next
	}
	return true
}

// dashOverride is the body's dash with an override point (reach its metres): a body that runs (or is about to run) a way to the
// point dashes the reach along it at once and runs on; another is at the point at once, facing the way it went.
func (d *petDrive) dashOverride(to [3]float64, reach float64) {
	if n := len(d.way); n > 0 && math.Hypot(d.way[n-1][0]-to[0], d.way[n-1][2]-to[2]) < 0.5 {
		d.advance(reach)
		if len(d.way) == 0 { // the dash took it to its point: it stands there (main's script frame runs before its step)
			d.velocity = [3]float64{}
			d.put(d.at())
		}
		return
	}
	if d.goal != nil && math.Hypot(d.goal[0]-to[0], d.goal[2]-to[2]) < 0.5 {
		d.dashed += reach
		return
	}
	d.dashTo(to)
}

// dashTo puts the body at the point at once, facing the way it went; it ends a run.
func (d *petDrive) dashTo(to [3]float64) {
	from := d.at()
	if len(d.way) > 0 && math.Hypot(math.Hypot(to[0]-from[0], to[1]-from[1]), to[2]-from[2]) < 0.01 {
		return
	}
	if to[0] != from[0] || to[2] != from[2] {
		d.yaw = math.Atan2(to[0]-from[0], to[2]-from[2])
	}
	d.goal, d.dashed, d.way, d.velocity = nil, 0, nil, [3]float64{}
	if d.m != nil && d.m.deps != nil && d.m.deps.Log != nil {
		log := d.m.deps.Log
		log.Infof("[entities] made body %X dashes from %.2f to %.2f", d.e.ID, from, to)
	}
	if mv := d.e.Mover(); mv != nil {
		mv.Relocate(to)
	}
	d.put(to)
}

// advance moves the running body distance metres along its way, facing the way it goes, a stride at a time with its feet on the
// floor (up a step from where it stood, or down; else the way's own height there); at the way's end it stops.
func (d *petDrive) advance(distance float64) {
	const stride = 0.25
	f := d.floor()
	at := d.at()
	for distance > 0 && len(d.way) > 0 {
		next := d.way[0]
		left := math.Hypot(next[0]-at[0], next[2]-at[2])
		if left > 1e-9 {
			d.yaw = math.Atan2(next[0]-at[0], next[2]-at[2])
		}
		pace := math.Min(left, math.Min(distance, stride))
		reached := pace == left
		x, z, y := next[0], next[2], next[1]
		if !reached {
			x, z = at[0]+(next[0]-at[0])*pace/left, at[2]+(next[2]-at[2])*pace/left
			if segment := math.Hypot(next[0]-d.from[0], next[2]-d.from[2]); segment > 1e-9 {
				y = d.from[1] + (next[1]-d.from[1])*math.Hypot(x-d.from[0], z-d.from[2])/segment
			}
		}
		if f != nil && !(reached && len(d.way) == 1) { // its point is where it stands at the end
			if ground, ok := f.Ground(x, z, at[1]+petStepUp, at[1]-petDrop); ok {
				y = ground
			} else if ground, ok := f.Ground(x, z, y+petStepUp, y-petDrop); ok {
				y = ground
			}
		}
		at, distance = [3]float64{x, y, z}, distance-pace
		if reached {
			d.from, d.way = next, d.way[1:]
		}
	}
	d.put(at)
}

// step walks and turns the body for one frame of seconds: a running body runs its way, facing the way it goes; another turns to
// the entity it faces.
func (d *petDrive) step(seconds float64) {
	d.plan()
	d.velocity = [3]float64{}
	if len(d.way) > 0 && seconds > 0 {
		speed := d.runSpeed()
		if speed <= 0 {
			return // a mod holds it: it keeps its way for when the hold ends
		}
		from := d.at()
		d.advance(speed * seconds)
		to := d.at()
		switch {
		case len(d.way) == 0: // at its point
		case to == from: // it cannot run: it stands
			d.way = nil
		default:
			d.velocity = [3]float64{(to[0] - from[0]) / seconds, (to[1] - from[1]) / seconds, (to[2] - from[2]) / seconds}
			frame := d.m.tick
			d.heldAt = &frame
			d.put(to)
		}
		return
	}
	if d.face != 0 && d.e.Script() != nil {
		p, at := d.e.Script().World.Position(d.face), d.at()
		if dx, dz := p.X+d.offset.X-at[0], p.Z+d.offset.Z-at[2]; dx != 0 || dz != 0 {
			turn := math.Remainder(math.Atan2(dx, dz)-d.yaw, 2*math.Pi)
			most := petTurnRate * seconds
			if math.Abs(turn) > 1e-6 {
				d.yaw = math.Remainder(d.yaw+math.Max(-most, math.Min(most, turn)), 2*math.Pi)
				d.put(at)
			}
		}
	}
}

// held are the keys the body holds now (forward, right): forward in a frame it ran in, none in one it stood.
func (d *petDrive) held() (forward, right float64) {
	if d.velocity != ([3]float64{}) {
		return 1, 0
	}
	return 0, 0
}

// petMovement is a body pet's movement record: its mover's, and for a pet its own drive runs (no player its master), the run as
// main's madeMovement shows it: the velocity and the forward key while it runs, its last frame with keys after a run.
func (m *Match) petMovement(e *entities.Entity) *world.Movement {
	state := m.movementOf(e.Mover(), e.Definition, e.Died())
	d := m.madeDrives[e.ID]
	if d == nil || m.masterOf(e.Master) != nil {
		return state
	}
	if d.movedByCommands && !e.Died() {
		return state
	}
	state.Velocity, state.Throttles, state.InputThrottles = [3]float64{}, [2]int{}, [2]int{}
	state.InputFrame = world.FramePtr(world.NoInput)
	if forward, right := d.held(); forward != 0 || right != 0 {
		state.Velocity = d.velocity
		state.Throttles = [2]int{int(math.Round(right * 127)), int(math.Round(forward * 127))}
		state.InputFrame = nil // keys held now: the state's own frame
	} else if d.heldAt != nil {
		// keys let go after a run, as a training bot's: its last frame with keys and their throttles, not "never", which
		// leaves the client's run animation on
		state.InputFrame, state.InputThrottles = nil, [2]int{0, 127}
		if *d.heldAt < m.tick {
			state.InputFrame = world.FramePtr(*d.heldAt)
		}
	}
	return state
}

// petDrive is the body pet's drive, made on first use.
func (m *Match) petDrive(e *entities.Entity) *petDrive {
	if m.madeDrives == nil {
		m.madeDrives = map[uint32]*petDrive{}
	}
	d := m.madeDrives[e.ID]
	if d == nil {
		d = &petDrive{m: m, e: e, yaw: e.Yaw}
		m.madeDrives[e.ID] = d
	}
	return d
}

// masterlessMover is the mover of a body pet no player is master of: its definition's movement values, colliding as its team's
// proxy bit when the creating node gave it one, else as the common category (HYPOTHESIS: the category is not read for it).
func (m *Match) masterlessMover(e *entities.Entity) *mover.Mover {
	if m.deps.Movers == nil {
		return nil
	}
	data, ok := m.deps.Movers.Find(e.Definition, m.deps.Log)
	if !ok {
		return nil
	}
	category := collision.Mover
	if team, given := e.TeamIndex(); given && !m.maps.FreeForAll && (team == 0 || team == 1) {
		category = [2]int{collision.Team0, collision.Team1}[team]
	}
	return m.deps.Movers.New([3]float64{e.Position.X, e.Position.Y, e.Position.Z}, petYaw(e), m.collisionWorld(), data, category)
}

// firstTagged is the entity of a tag (STUConfigVarFindEntity) as the mode's world finds it (the map's markers, the made entities): the
// client's tag index answers whatever entity's graph asks, so a body pet's graphs find the markers
// too (0x992 n2 reads the place of the marker its parameter 0x2BE tags into 5974, its dash's override point n6 m_overrideDstPos).
// false while the mode's world is no directory.
func (m *Match) firstTagged(anyOf, allOf, noneOf []uint64) (uint32, bool) {
	if m.mode == nil {
		return 0, false
	}
	dir, ok := m.mode.Comp.World.(runtime.Directory)
	if !ok {
		return 0, false
	}
	if found := runtime.TaggedBy(dir, anyOf, allOf, noneOf); len(found) > 0 {
		return found[0], true
	}
	return 0, true
}
