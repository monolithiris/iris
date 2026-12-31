// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

type heroGraphWalk struct {
	body      uint32
	move      [3]int
	repaths   int
	active    bool
	ownsMove  bool
	following bool
	retry     int
	drive     *botDrive
	goal      *madeGoal
}

func (w *heroGraphWalk) current(in driver.AIIntent) bool {
	return w.active && in.Move && w.move == in.MoveKey && w.repaths == in.Repaths
}

func (w *heroGraphWalk) follow(engine *driver.AIEngine, on bool) {
	if w.following == on {
		return
	}
	w.following = on
	if w.current(engine.Intent()) {
		engine.Following(on)
	}
}

func (m *Match) stopHeroGraphMove(p *Player, engine *driver.AIEngine) {
	w := p.bot.graphWalk
	p.bot.graphWalk = heroGraphWalk{}
	if engine != nil {
		engine.Heading(expr.Vec3{}, false)
		engine.ClearWay()
		w.follow(engine, false)
	}
}

func (w *heroGraphWalk) failed(engine *driver.AIEngine, tick int, in driver.AIIntent, found bool) {
	w.drive = nil
	w.retry = tick + int(math.Ceil(in.GoalRetrySeconds/world.TickSeconds))
	w.follow(engine, false)
	if !w.current(engine.Intent()) {
		return
	}
	if found {
		engine.FollowFailed()
	} else {
		engine.Failed()
	}
}

// heroGraphMove follows an authored move using the match navigator and the hero's command mover.
func (m *Match) heroGraphMove(p *Player, br *botBrain, c *commands.Command, tick int) {
	w, engine, in := &p.bot.graphWalk, br.engine, br.intent
	w.ownsMove = false
	if !in.Move || m.combat.IsDead(p) {
		if w.active {
			m.stopHeroGraphMove(p, engine)
		}
		return
	}
	if w.body != p.body || !w.current(in) {
		m.stopHeroGraphMove(p, engine)
		*w = heroGraphWalk{body: p.body, move: in.MoveKey, repaths: in.Repaths, active: true}
	}
	if m.mapLoading() {
		w.ownsMove = true
		return
	}
	at := p.mover.Position
	envelopes, los := engine.PathGoals()
	var capture []capturePointGoal
	if !in.TargetEnds && len(envelopes) != 0 {
		capture = m.heroCaptureGoals(engine)
		in.Target, in.HasTarget = m.heroEnvelopeGoal(p, w, at, in, engine, envelopes, los, capture)
	}
	engine.Heading(in.Target, in.HasTarget)
	if !in.HasTarget {
		if len(envelopes) != 0 && tick >= w.retry {
			w.failed(engine, tick, in, false)
		} else if w.drive != nil {
			w.drive = nil
			engine.ClearWay()
			w.follow(engine, false)
		}
		return
	}
	w.ownsMove = true
	_, facing := br.graphFace(p.body)
	faceWalk := !facing && br.target == 0 && (!in.HasAim || in.Aim.X == 0 && in.Aim.Z == 0)
	if mind := p.bot.mind; faceWalk && mind != nil && tick < mind.pressUntil {
		faceWalk = !m.pressAimStands(mind)
	}
	if faceWalk {
		c.Yaw = p.mover.Yaw
	}
	goal := [3]float64{in.Target.X, in.Target.Y, in.Target.Z}
	arrive := authoredArriveRadius(in.Arrive, p.mover.WalkSpeed())
	_, insideCapture := captureFit(capture, at)
	if insideCapture && reachedAuthoredGoal(at, goal, arrive) {
		w.drive = nil
		w.follow(engine, false)
		if w.current(engine.Intent()) {
			engine.ArrivedAt(in.Target)
		}
		return
	}
	if tick < w.retry {
		w.ownsMove = false // it found no way and looks again then: until it does, the bot walks as one whose AI names no place (drive)
		return
	}
	if w.drive == nil {
		w.drive = &botDrive{keepWay: true, rules: func() *nav.Rules { return m.heroGraphRulesOf(p) }, pastObstacles: engine.IgnoresStaticObstacles}
	}
	d := w.drive
	if d.way != nil && !d.searching && !d.waiting && tick-d.bestTick >= d.stuckAfter {
		w.failed(engine, tick, in, true)
		return
	}
	to := d.toward(m, at, goal, tick)
	told := d.takeTold()
	if told.notFound || told.stuck {
		w.failed(engine, tick, in, !told.notFound)
		return
	}
	if d.waiting {
		return
	}
	if end, ok := d.wayEnd(); ok {
		if current, known := engine.PathDestination(); !known || current != end {
			engine.WayFound(end)
		}
		if told.found || !w.following {
			engine.PathFoundAt(in.Target)
			if w.drive != d || !w.current(engine.Intent()) {
				return
			}
			w.follow(engine, true)
			if w.drive != d || !w.current(engine.Intent()) {
				return
			}
		}
	}
	if d.reachedPartialWaypoint(at, to, goal, arrive, math.Abs(at[1]-to[1]) <= authoredArriveClimb) {
		w.failed(engine, tick, in, true)
		return
	}
	dx, dz := to[0]-at[0], to[2]-at[2]
	if dx == 0 && dz == 0 {
		return
	}
	if faceWalk {
		c.Yaw = orientedYaw(engine, p.mover.Yaw, wayYaw(dx, dz))
		if p.bot.skill() != nil { // and no faster than a filler turns
			c.Yaw, c.Pitch = commandAngles(m.turnAim(p, br, float64(c.Yaw)*2*math.Pi/65536, 0))
		}
	}
	yaw := c.Yaw
	if p.mover.SteeringAt(tick) {
		yaw = p.mover.Yaw
	}
	sin, cos := math.Sincos(float64(yaw) * 2 * math.Pi / 65536)
	c.Forward, c.Right = walkAxes(dx, dz, sin, cos, 127)
	m.hop(d, c, at, to, tick)
}

// heroGraphRulesOf are the rules of the filler's controller and body graphs now.
func (m *Match) heroGraphRulesOf(p *Player) *nav.Rules {
	br := p.bot.brain
	var controller, body *driver.Aspects
	if br.script != nil {
		controller = &br.script.World.Aspects
	}
	if p.bodyScript != nil {
		body = &p.bodyScript.World.Aspects
	}
	return m.heroGraphRules(br.engine, controller, body)
}

// heroGraphRules keeps the filler's traversal limits where its graphs name none.
func (m *Match) heroGraphRules(engine *driver.AIEngine, aspects ...*driver.Aspects) *nav.Rules {
	rules := m.aiRules(engine, aspects...)
	hasHeight := func(class string) bool {
		for _, aspect := range aspects {
			if aspect != nil {
				if _, ok := aspect.Height(class); ok {
					return true
				}
			}
		}
		return false
	}
	if !hasHeight(nodes.JumpDownClass) {
		rules.Leaps.Down = nav.StandInLeaps.Down
	}
	if !hasHeight(nodes.JumpUpClass) {
		rules.Leaps.Up = nav.StandInLeaps.Up
	}
	return rules
}

func (m *Match) heroEnvelopeGoal(p *Player, w *heroGraphWalk, at [3]float64, in driver.AIIntent, engine *driver.AIEngine, envelopes []driver.PathEnvelope, los float64, capture []capturePointGoal) (expr.Vec3, bool) {
	if w.goal != nil && w.goal.ok {
		if _, inside := captureFit(capture, w.goal.point); !inside {
			w.goal = nil
		}
	}
	if goalHeld(w.goal, in, m.tick) {
		return expr.Vec3{X: w.goal.point[0], Y: w.goal.point[1], Z: w.goal.point[2]}, w.goal.ok
	}
	random, traveled, zones := engine.PathScorers()
	scorers := pathScorers{random: random, traveled: traveled, zones: zones, volumes: engine.VolumeGoals()}
	if grid := m.navigation(); grid != nil && grid.HasTactical() {
		volumes := driver.Volumes{Grid: grid}
		scorers.volumeOf = func(p [3]float64) (int, bool) {
			return volumes.TacticalVolumeID(expr.Vec3{X: p[0], Y: p[1], Z: p[2]})
		}
	}
	var objective *[3]float64
	if at, ok := m.objectivePoint(p); ok {
		objective = &at
	}
	w.goal = m.solveActorGoal(w.body, at, in, actorGoals{
		envelopes: envelopes, lineOfSight: los, sights: engine.SightGoals(), spatial: engine.SpatialGoals(),
		reservations: engine.Reservations(), scorers: scorers, capture: capture, objective: objective,
	}, w.goal)
	goal := w.goal.point
	return expr.Vec3{X: goal[0], Y: goal[1], Z: goal[2]}, w.goal.ok
}

var capturePointGoalClass = map[string]bool{"STUStatescriptStatePathGoal_CapturePoint": true}

type capturePointGoal struct {
	area       []graph.Box
	preference float64
}

// BA7 n10 and 6D9 n5 can restrict the destination to the round point's capture area.
func (m *Match) heroCaptureGoals(engine *driver.AIEngine) []capturePointGoal {
	if m.objects == nil {
		return nil
	}
	var goals []capturePointGoal
	for _, state := range engine.StatesOf(capturePointGoalClass) {
		if state.Read == nil || !expr.Truthy(state.Read("m_limitToCapture", 0, nil)) || !expr.Truthy(state.Read("m_rejectOutside", 0, nil)) {
			continue
		}
		point := m.objects.Runner(expr.ToEntity(state.Read("m_capturePointID", 0, nil)))
		if point == nil || point.Gone || point.SwitchedOff() || len(point.Area) == 0 || point.Instance(m.deps.Names.ControlPoint()) == nil {
			continue
		}
		goals = append(goals, capturePointGoal{area: point.Area, preference: expr.Float(state.Read("m_maxPreference", 0, nil))})
	}
	return goals
}

func captureFit(goals []capturePointGoal, at [3]float64) (float64, bool) {
	at[1] += zoneHeight
	score := 0.0
	for _, goal := range goals {
		if !graph.ContainedIn(goal.area, at) {
			return 0, false
		}
		score += goal.preference
	}
	return score, true
}

func (g capturePointGoal) bounds(box sampleBox) sampleBox {
	area := sampleBox{math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)}
	for _, shape := range g.area {
		radius := shape.Radius + shape.Length*0.5
		if shape.Shape == graph.BoxShape {
			radius = math.Hypot(math.Hypot(shape.Half[0], shape.Half[1]), shape.Half[2])
		}
		area.minX, area.maxX = min(area.minX, shape.Centre[0]-radius), max(area.maxX, shape.Centre[0]+radius)
		area.minZ, area.maxZ = min(area.minZ, shape.Centre[2]-radius), max(area.maxZ, shape.Centre[2]+radius)
	}
	return sampleBox{max(box.minX, area.minX), min(box.maxX, area.maxX), max(box.minZ, area.minZ), min(box.maxZ, area.maxZ)}
}
