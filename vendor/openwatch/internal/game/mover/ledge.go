// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
	"openwatch/internal/vec"
)

// The ledge climb is the client's mover controller of class 2 (LedgeGrabMod, vtable RVA 0x265A4B8). It belongs to the state class
// STUStatescriptStateLedgeClimb, whose vtable answers the controller's type at +0x1b8 (2) and configures it once at the state's
// begin at +0x1c0 (0xd28ce0: LedgeConfigFrom, HangLedge), and it is there as long as such a state is on. No hero, graph or ability
// matters to it: the graphs turn the state on by the wall contact, the ledge bit and being in the air.
//
// The finder 0xC4E220 (findLedge) looks for a ledge, and the hook 0xC43130 with the path's step 0xC43FD0 takes the body along the
// way to it at the configured speed (ledgeStage). The finder's constants are the client code's, the other numbers the state's.

// LedgeStateClass is the state class whose states hang the ledge controller.
const LedgeStateClass = stuname.STUStatescriptStateLedgeClimb

// LedgeFields are a ledge state's values as its fields give them, 0 for one it lacks. Its outputs, which it writes (the edge, the
// yaw, the height), are not among them.
type LedgeFields struct {
	FanAngle   float64 // m_searchAngleDegrees: the fan's degrees to each side
	ReachExtra float64 // m_findWallDistance: the fan's reach past the body's radius
	WallAngle  float64 // m_minSlopeDegrees: how far a wall may lean from upright
	HeightDrop float64 // m_searchHeightMin: the fan's height over the stand height
	Headroom   float64 // m_searchHeightMax: the cast up over the head
	TopReach   float64 // m_searchDepth: the cast in over the wall's top
	Speed      float64 // m_climbSpeed
}

// LedgeConfig is the controller's configuration as 0xd28ce0 leaves it at the client's offsets, each a float32's value.
type LedgeConfig struct {
	Arc        float64 // +0x1c: the whole fan, radians
	FaceCos    float64 // +0x20: the cosine of half of it, the least for facing the wall
	ReachExtra float64 // +0x24
	WallNormal float64 // +0x28: the cosine of the wall angle, which a wall's normal keeps its y under
	HeightDrop float64 // +0x2c
	Headroom   float64 // +0x30: over the stand height, at least HeightDrop
	TopReach   float64 // +0x34: past the radius
	Speed      float64 // +0x38: the path speed, m/s: the field, at least mover.ledge.speed_min
}

// LedgeConfigFrom is the client's 0xd28ce0: the state's values as the finder uses them. The degrees become radians by the float32
// pi/180 (0x260FC98), the fan's angle to one side becomes the whole fan's and the facing limit the
// cosine of half of that, and the limit for a wall's normal is the cosine
// of the absolute wall angle, the headroom raised to the height drop and the speed to mover.ledge.speed_min.
func (m *Mover) LedgeConfigFrom(f LedgeFields) LedgeConfig {
	radians := func(degrees float64) float64 { return f32(degrees * ledgeDegrees) }
	arc := f32(radians(f.FanAngle) + radians(f.FanAngle))
	return LedgeConfig{
		Arc: arc, FaceCos: f32(math.Cos(f32(arc * 0.5))), ReachExtra: f32(f.ReachExtra),
		WallNormal: f32(math.Cos(math.Abs(radians(f.WallAngle)))), HeightDrop: f32(f.HeightDrop),
		Headroom: max(f32(f.Headroom), f32(f.HeightDrop)), TopReach: f32(f.TopReach), Speed: max(f32(f.Speed), m.r.ledge.speedMin),
	}
}

// ledgeDegrees is pi / 180 as float32 (0x260FC98); the finder's other constants are the table's (rules.ledge).
const ledgeDegrees = 0.017453292

// HangLedge hangs the ledge controller from the next step on. The key (the state's instance, its number and its activation) names
// what was read, so that a state is read once for each time it is on.
func (m *Mover) HangLedge(key [3]int, config LedgeConfig) {
	m.ledgeOn, m.ledgeKey, m.ledgeConfig = true, key, config
}

// DropLedge takes the controller away with the next step.
func (m *Mover) DropLedge() {
	m.ledgeOn, m.ledgeKey, m.ledgeConfig = false, [3]int{}, LedgeConfig{}
}

// LedgeHung reports whether the state of that key hangs the controller.
func (m *Mover) LedgeHung(key [3]int) bool { return m.ledgeOn && m.ledgeKey == key }

const (
	// The block's statuses (+0x0e).
	ledgeIdle     uint16 = 0 // after any reset
	ledgeGrabbing uint16 = 1 // on its way along the path
	ledgeNothing  uint16 = 2 // the last look found no ledge

	ledgeFlag      = 0x20 // the state flag that announces the block (0xc43cb0 sets it, 0xc43a40 takes it away)
	ledgeFastSpeed = 100  // the path speed when the path's duration is 0.004 s or less (0xc478b0)
)

// LedgeBlock is a copy of the block for the movement state, nil with the ledge flag off.
func (m *Mover) LedgeBlock() *world.LedgeBlock {
	if m.flags&ledgeFlag == 0 {
		return nil
	}
	b := m.ledge
	b.Path = slices.Clone(b.Path)
	return &b
}

// LedgeGrabbing reports whether the body is on its way up a ledge (TrackMovement's bit 7).
func (m *Mover) LedgeGrabbing() bool {
	return m.flags&ledgeFlag != 0 && m.ledge.Status == ledgeGrabbing
}

func (m *Mover) ledgeBegin() { m.flags |= ledgeFlag }

func (m *Mover) ledgeEnd() {
	if m.flags&ledgeFlag == 0 {
		return
	}
	m.ledgeReset()
	m.flags &^= ledgeFlag
}

// ledgeReset empties the block (0xc66150), at a grab's end and when the body is put elsewhere.
func (m *Mover) ledgeReset() { m.ledge = world.LedgeBlock{} }

// ledgeStage is the controller's step (0xc43130), before the wall's, which a grab leaves out. True: it moves the body, and the tick
// has no friction, acceleration, cap or gravity of its own. With no grab it looks for a ledge at every step (+0x98): one it finds
// starts the path (+0xa0), none is status 2 and false. A grab (0xc43fd0) heads for the point of the path at the share of the time
// gone, to be there at the step's end, no faster than the block's speed, or than a quarter of it once the path is done and
// forward is let go; the step that finishes the path ends the grab (status 2, then the hook at +0xa8: the ledge's resets the
// block, status 0; the timed move's is empty). MEASURED (Widowmaker's one-point mantle paths, game run 2026-11-14 frames 2073
// and 6025): the client's next record holds the block at status 2 with its one-point path.
func (m *Mover) ledgeStage(dt, forward float64, axes [2]float64) bool {
	if m.flags&ledgeFlag == 0 {
		return false
	}
	b := &m.ledge
	if b.Status != ledgeGrabbing {
		if m.timedOn && !m.ledgeOn { // the timed move's finder (timedmove.go), no start hook
			if !m.timedFind() {
				b.Status = ledgeNothing
				return false
			}
		} else {
			found, ok := m.findLedge(forward, axes)
			if !ok {
				b.Status = ledgeNothing
				return false
			}
			m.startGrab(found)
		}
	}
	if b.Status == ledgeNothing { // CODE 0xc43130: the timed finder's status-2 answer (timedFind); the step is taken, the velocity left, the end hook empty
		return true
	}
	// CODE 0xc43fd0: a path of one point (the body's voxel is the point's) is done at once at that point, its time gone not
	// advanced; any other path adds the step to the time gone and is done when the share reaches 1. MEASURED (Widowmaker's pull
	// ends on Workshop Expanse, game run 2026-11-14 frames 2010/5962 and 2073/6025): the client's next move has no flag 0x20
	// after a one-point path, and its block's time gone stays 0.
	var target [3]float64
	var done bool
	if len(b.Path) == 1 {
		target, done = b.Path[0], true
	} else {
		b.Elapsed = f32(b.Elapsed + dt)
		share := max(min(f32(b.Elapsed/b.Duration), 1), 0)
		target, done = pathPoint(b.Path, share), share >= 1
	}
	var v [3]float64
	for i := range v {
		v[i] = (target[i] - m.Position[i]) / dt
	}
	limit := b.Speed
	if done && forward <= 0 {
		limit *= m.r.ledge.backSlow
	}
	if speed := vec.Length(v); speed > limit {
		scale := limit / speed
		v[0], v[1], v[2] = v[0]*scale, v[1]*scale, v[2]*scale
	}
	m.Velocity = [3]float64{f32(v[0]), f32(v[1]), f32(v[2])}
	if done { // CODE 0xc43130: the status is 2 (0xc43202..0xc43209), then the end hook (+0xa8)
		b.Status = ledgeNothing
		if m.ledgeOn || !m.timedOn {
			m.ledgeReset() // the ledge's end hook resets the block; the timed move's is empty (timedmove.go), its block and path stay
		}
	}
	return true
}

// ledgeFound is what the finder answers: the way to the landing, the wall's edge point and the yaw that faces the wall.
type ledgeFound struct {
	path [][3]float64
	edge [3]float64
	yaw  float64
}

// startGrab stores the finder's path and begins the grab (0xc478b0, then the start 0xc3a940): the
// path takes its length over the configured speed, and the block's speed is that length over that time again. A body on the
// ground is lifted off it with no air ticks. The edge and the yaw go into the block (0xc4b170).
func (m *Mover) startGrab(f ledgeFound) {
	b := &m.ledge
	b.Status, b.Path, b.Elapsed, b.Edge, b.Yaw = ledgeGrabbing, f.path, 0, f.edge, f.yaw
	m.storeDuration(f32(pathLength(b.Path) / m.ledgeConfig.Speed))
	m.pathStart()
}

// storeDuration is the path's store (0xc478b0) with its duration: the block's speed is the path's length over the duration,
// ledgeFastSpeed when the path takes no time.
func (m *Mover) storeDuration(duration float64) {
	b := &m.ledge
	b.Duration = duration
	b.Speed = ledgeFastSpeed
	if b.Duration > m.r.climb.small {
		b.Speed = f32(pathLength(b.Path) / b.Duration)
	}
}

// pathStart is the start (0xc3a940): a body on the ground is lifted off it (0xbc0370) and its air ticks are 0.
func (m *Mover) pathStart() {
	if m.flags&m.r.inAir == 0 {
		m.liftOff()
	}
	m.AirTicks = 0
}

// pathLength is the length of a path (0xc441e0).
func pathLength(points [][3]float64) float64 {
	sum := 0.0
	for i := 1; i < len(points); i++ {
		sum += vec.Length(vec.Sub(points[i], points[i-1]))
	}
	return sum
}

// pathPoint is the point at a share of a path's length (0xc43fd0).
func pathPoint(points [][3]float64, share float64) [3]float64 {
	last := len(points) - 1
	if share >= 1 || last == 0 {
		return points[last]
	}
	left := pathLength(points) * share
	for i := 1; i <= last; i++ {
		start := points[i-1]
		d := vec.Sub(points[i], start)
		segment := vec.Length(d)
		if left < segment || i == last {
			k := 0.0
			if segment > 0 {
				k = left / segment
			}
			return [3]float64{start[0] + d[0]*k, start[1] + d[1]*k, start[2] + d[2]*k}
		}
		left -= segment
	}
	return points[last]
}

// findLedge is the client's finder (0xC4E220). It needs the forward key; it casts a fan along the view at 1.5 m, wants a wall squarely
// ahead, room above the head, no wall at 2.25 m, and a walkable surface 1.5 to 2.25 m above the feet just past the wall's face. Then the
// navigation's voxel search must join the feet to that landing (nav.Grid.LedgePath); its way is the grab's path. A mover with no
// navigation takes a landing the body fits in and the straight line to it. It returns the path, the wall's edge point and the yaw
// facing the wall (ledgeEdge).
func (m *Mover) findLedge(forward float64, axes [2]float64) (ledgeFound, bool) {
	if m.world == nil || forward <= m.r.ledge.throttle {
		return ledgeFound{}, false
	}
	height, radius := m.data.StandHeight, m.data.StandRadius
	if m.Crouched() {
		height, radius = m.data.CrouchHeight, m.data.CrouchRadius
	}
	radius = math.Max(radius, m.r.ledge.minRadius)
	feet := m.Position
	c := &m.ledgeConfig
	reach := radius + c.ReachExtra
	origin := [3]float64{feet[0], feet[1] + height + c.HeightDrop, feet[2]}

	wall, ok := m.ledgeFan(origin, reach, axes)
	if !ok {
		return ledgeFound{}, false
	}
	nx, nz := wall.nx, wall.nz

	// 2. facing the wall within 45 degrees.
	if -(axes[0]*nx + axes[1]*nz) < c.FaceCos {
		return ledgeFound{}, false
	}
	up := [3]float64{0, 1, 0}
	// 3. room above the head.
	headTop := height + c.Headroom
	if _, _, hit := m.world.RayHit([3]float64{feet[0], feet[1] + height, feet[2]}, up, headTop, m.category, nil); hit {
		return ledgeFound{}, false
	}
	// 4. the wall must not go on at 2.25 m: a cast into it.
	top := [3]float64{feet[0], feet[1] + headTop, feet[2]}
	into := [3]float64{-nx, 0, -nz}
	deep := radius + c.TopReach
	if _, _, hit := m.world.RayHit(top, into, deep, m.category, nil); hit {
		return ledgeFound{}, false
	}
	// 5. a walkable surface just below: 0.75 m down from there.
	past := [3]float64{top[0] + into[0]*deep, top[1], top[2] + into[2]*deep}
	drop := c.Headroom - c.HeightDrop
	dist, tri, ok := m.world.RayHit(past, [3]float64{0, -1, 0}, drop, m.category, nil)
	if !ok || collision.TriangleNormal(tri, [3]float64{0, -1, 0})[1] < m.slopeCos {
		return ledgeFound{}, false
	}
	land := [3]float64{past[0], past[1] - dist, past[2]}
	edge, yaw := m.ledgeEdge(wall, feet, height)
	// 6. the navigation's way from the feet to the landing.
	if p, ok := m.nav.(ledgePather); ok && m.nav != nil {
		way, found := p.LedgePath(f32x3(feet), f32x3(land))
		if !found {
			return ledgeFound{}, false
		}
		path := make([][3]float64, len(way))
		for i, w := range way {
			path[i] = [3]float64{float64(w[0]), float64(w[1]), float64(w[2])}
		}
		return ledgeFound{path: path, edge: edge, yaw: yaw}, true
	}
	if _, _, blocked := m.world.RayHit([3]float64{land[0], land[1] + 0.05, land[2]}, up, height-0.05, m.category, nil); blocked {
		return ledgeFound{}, false
	}
	return ledgeFound{path: [][3]float64{feet, land}, edge: edge, yaw: yaw}, true
}

// ledgePather is the navigation's way query of the ledge finder (nav.Grid.LedgePath).
type ledgePather interface {
	LedgePath(feet, land [3]float32) ([][3]float32, bool)
}

// ledgeWall is the wall the fan found: its horizontal normal, toward the body, and the middle of the hits that counted.
type ledgeWall struct {
	nx, nz float64
	point  [3]float64
}

// ledgeFan is the finder's fan: 0, +s, -s, +2s, -2s ... around the view, each ray's hit counts when it is a wall facing the
// body. The wall's normal is the hits' added up, horizontal and of length 1, its point the hits' average; false when no ray
// counted.
func (m *Mover) ledgeFan(origin [3]float64, reach float64, axes [2]float64) (ledgeWall, bool) {
	step := m.ledgeConfig.Arc / float64(m.r.ledge.rays)
	var sum [2]float64
	var first [2]float64
	var points [3]float64
	hits := 0
	angle := 0.0
	for i := 0; i <= m.r.ledge.rays; i++ {
		direction := [3]float64{axes[0]*math.Cos(angle) + axes[1]*math.Sin(angle), 0, axes[1]*math.Cos(angle) - axes[0]*math.Sin(angle)}
		if dist, tri, ok := m.world.RayHit(origin, direction, reach, m.category, nil); ok {
			n := collision.TriangleNormal(tri, direction)
			if n[1] < m.ledgeConfig.WallNormal {
				if h := math.Hypot(n[0], n[2]); h > 1e-9 {
					nx, nz := n[0]/h, n[2]/h
					// from the hit back to the ray's start, as the client takes it (the ray is horizontal)
					if nx*-direction[0]+nz*-direction[2] > m.r.ledge.hitFacing {
						if hits == 0 {
							first = [2]float64{nx, nz}
						}
						sum[0], sum[1] = sum[0]+nx, sum[1]+nz
						for k := range points {
							points[k] += origin[k] + direction[k]*dist
						}
						hits++
					}
				}
			}
		}
		sign := 1.0
		if i%2 == 1 {
			sign = -1
		}
		angle += sign * step * float64(i+1)
	}
	if hits == 0 {
		return ledgeWall{}, false
	}
	n := float64(hits)
	wall := ledgeWall{point: [3]float64{points[0] / n, points[1] / n, points[2] / n}}
	if size := math.Hypot(sum[0], sum[1]); size > 1e-9 {
		wall.nx, wall.nz = sum[0]/size, sum[1]/size
	} else { // the hits' normals cancel
		wall.nx, wall.nz = first[0], first[1]
	}
	return wall, true
}

// The edge's casts: how deep each goes, as a share of ReachExtra (with the data's 0.6 from 0.6 m before the wall's face to 0.06 m
// behind it), and how much higher each is than the one before, metres (0x2D17B20, 0x2D17B24).
const (
	ledgeEdgeDepth = 1.1
	ledgeEdgeRise  = 0.05
)

// ledgeEdge is the wall's edge point and the yaw that faces it, taken when a grab starts (0xc4b170): casts into the wall go up
// from the fan's point until one passes over the top or the headroom ends, and the last that met the wall has the edge. When none
// does, the edge is the fan's point.
func (m *Mover) ledgeEdge(wall ledgeWall, feet [3]float64, height float64) ([3]float64, float64) {
	c := &m.ledgeConfig
	normal, edge := [3]float64{wall.nx, 0, wall.nz}, wall.point
	start, end := wall.point, [3]float64{}
	for k, n := range normal {
		start[k] += c.ReachExtra * n
		end[k] = start[k] - c.ReachExtra*ledgeEdgeDepth*n
	}
	for top := feet[1] + height + c.Headroom; start[1] < top; {
		start[1], end[1] = start[1]+ledgeEdgeRise, end[1]+ledgeEdgeRise
		way := vec.Sub(end, start)
		length := vec.Length(way)
		if length <= 0 {
			break
		}
		direction := [3]float64{way[0] / length, way[1] / length, way[2] / length}
		dist, tri, ok := m.world.RayHit(start, direction, length, m.category, nil)
		if !ok {
			break
		}
		for k := range edge {
			edge[k] = start[k] + direction[k]*dist
		}
		normal = collision.TriangleNormal(tri, direction)
	}
	yaw := 0.0
	if normal[0] != 0 || normal[2] != 0 {
		yaw = f32(math.Atan2(-normal[0], -normal[2]))
	}
	return edge, yaw
}
