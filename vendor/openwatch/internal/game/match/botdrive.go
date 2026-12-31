// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/tasks"
)

// A filler's drive (Play vs AI): the walk a bot of the AI's team makes when its AI controller asks for no move. The hero AI's
// graphs run for the fillers (heroThink), but their order 0x456 n83 holds the pawn while the
// controller's fire control (component 70) has no engaged target in slot 0, and the writer of that slot is the stock server's AI
// alone (OPEN.md tb13 (2): no client writer), so the graphs ask for nothing and the bots stood at their spawn points.
//
// HYPOTHESIS (the stock server's navigation and objective choice are not in the client): a filler walks over the map's
// walkable voxels (nav.Grid.Path, floor.Way) to the objective that is on the map (an escort's payload: the routed object's
// pose), else to the nearest living enemy, stops within driveArrive of it, and never steps into a room that serves another team
// (inHostileRoom). Refuted by a recording of a stock Play vs AI bot that goes elsewhere.

const (
	regroupPauseTicks = 937  // regroupPause in ticks
	retreatPauseTicks = 625  // retreatPause in ticks
	driveReplan       = 310  // ticks (5 s) between ways found again: at 2 s, 11 bots' searches took a third of the server's CPU
	driveRegoal       = 4.0  // metres the goal may move before the way is found again at once
	driveWaypoint     = 0.8  // metres within which a waypoint counts as passed
	driveOn           = 0.2  // metres within which the walker stands on it: a walked tick and some
	driveArrive       = 3.0  // metres from the payload where a filler stops
	driveEngage       = 10.0 // metres from an enemy where a filler stops
	followArrive      = 2.5  // metres from its owner where a following test bot stops: inside the 3.2 m reach of a revive (Retribution)
	driveStuck        = 124  // ticks with no metre of progress before the waypoint is skipped and the way found again
	driveStuckMost    = 372  // ticks (6 s) the wait for a stuck walk's next search grows to
	driveUnstick      = 75   // ticks (1.2 s) with no metre walked before it tries to get free
	unstickPhase      = 31   // ticks of each way it tries
	unstickJump       = 4    // ticks of each that it holds jump
	mateApart         = 2.5  // metres from a team mate below which a walking filler bears off
	mateTurn          = 1.2  // how much of its walk goes to the side with a team mate on its own place
	driveLookAhead    = 1.0  // metres ahead a hostile room is looked for
	doorClear         = 0.25 // metres around a door's hulls a way keeps off
	doorBelow         = 1.0  // metres under them, as a door's hulls may stop over its sill
	driveDoorLook     = 16   // ticks between looks at the doors while it waits at the end of a way a shut one cut short
	maxWaySearches    = 2    // ways searched at once, so that a team's searches do not take the machine from the match and the game
)

// botDrive is a filler's walk: the way to its goal and how far along it is.
type botDrive struct {
	goal     [3]float64
	way      [][3]float64
	next     int
	planned  int     // the tick the way was found
	best     float64 // the nearest it has been to the next waypoint
	bestTick int     // when it got that near
	// found takes the way a search off the match's tick finds (a search takes 0.2-0.7 s on a large map, so it never runs on
	// the tick); searching says one is out, skip that the walk was stuck when it went out.
	found     chan [][3]float64
	searching bool
	skip      bool
	// paused says it stood still by choice since it last walked (it stopped to fight, or is at its goal): no progress in that time is
	// not a walk that is stuck.
	paused     bool
	atDoor     bool       // it waits at the end of a way that stops short of the goal, as a shut door's does
	doorLook   int        // ticks between its looks at the doors then: driveDoorLook, doubled by each search that did not help
	warned     bool       // the log has said it found no way
	anchor     [3]float64 // where its walk last was a metre from (unstick)
	anchorTick int
	hopFrom    int     // the tick it jumped at a ledge, while it is on the way up (Match.hop); 0 for none
	hopTo      float64 // the height of the waypoint it jumped for
	hops       int     // the jumps it made at a ledge
	hopsUp     int     // and those that got it up
	stuckAfter int     // ticks with no progress that count as stuck now: driveStuck, doubled by each search that did not help
	doors      uint64  // the shut doors its way was found with (nav.BoxesKey)
	// waiting pauses the walk until the first route, or a mission unit's retry, succeeds.
	waiting bool
	// keepWay makes mission units wait for a route when pathfinding fails.
	keepWay bool
	// sineSeconds is how long a mission unit's sine move mutator has run (mutatedWay).
	sineSeconds float64
	// edges is what its edge move mutator keeps between frames (mutateWay).
	edges edgeWatch
	// follow is its formation and mirror move mutators' push this frame (followPush, mirrorPush), which mutateWay adds.
	follow [2]float64
	// told is what the walk has to tell its AI since it was last asked (takeTold): a search's result and a stuck walk.
	told driveTold
	// rules are what the walker's own data asks of its way (nav.Rules: its leaps and path constraints), asked when a search starts;
	// nil: a walker no data gives any, which the search's stand-ins serve (nav.StandInLeaps).
	rules func() *nav.Rules
	// pastObstacles says whether its way goes through static obstacles, by the walker's own data; nil: it goes round them.
	pastObstacles func() bool
}

// driveTold is what a walk tells the AI that asked for it: the move's events 2, 1 and 4 (driver.AIEngine).
type driveTold struct {
	found, notFound, stuck bool
}

// takeTold is what the walk has to tell since it was last asked, once.
func (d *botDrive) takeTold() driveTold {
	t := d.told
	d.told = driveTold{}
	return t
}

// wayEnd is the last point of the way the walk follows; false with none.
func (d *botDrive) wayEnd() (expr.Vec3, bool) {
	if len(d.way) == 0 {
		return expr.Vec3{}, false
	}
	end := d.way[len(d.way)-1]
	return expr.Vec3{X: end[0], Y: end[1], Z: end[2]}, true
}

// authoredArriveClimb is nav.Grid.Locate's reach of three voxels.
const authoredArriveClimb = 3 * float64(nav.VoxelY)

func authoredArriveRadius(request, walkSpeed float64) float64 {
	return math.Max(request, walkSpeed*world.TickSeconds)
}

func reachedAuthoredGoal(at, goal [3]float64, arrive float64) bool {
	return flat(at, goal) <= arrive && math.Abs(at[1]-goal[1]) <= authoredArriveClimb
}

func (d *botDrive) reachedPartialWaypoint(at, to, goal [3]float64, arrive float64, onFloor bool) bool {
	return d.next == len(d.way)-1 && onFloor && flat(at, to) < driveWaypoint &&
		(flat(to, goal) > arrive || math.Abs(to[1]-goal[1]) > authoredArriveClimb)
}

func walkAxes(dx, dz, sin, cos, throttle float64) (forward, right int) {
	f, r := dx*sin+dz*cos, -dx*cos+dz*sin
	scale := throttle / math.Max(math.Abs(f), math.Abs(r))
	return int(math.Round(f * scale)), int(math.Round(r * scale))
}

// driveGoal is where a filler walks: the payload when the map has one on its route that its graph moves now, else the live
// control point (a Hybrid's first point while its cart's movement state is off: King's Row's cart stands still at distance 0
// until the point is taken, and the fillers stood at it), else the nearest living enemy body; with the distance at which it
// stops. A test bot that follows (heroBot.follow) walks to its owner instead, living or down: a downed owner is the one to revive.
func (m *Match) driveGoal(p *Player) ([3]float64, float64, bool) {
	if p.bot.follow {
		if o := p.bot.owner; o != nil && !o.gone && o.hasBody && o.mover != nil {
			return o.mover.Position, followArrive, true
		}
		return [3]float64{}, 0, false
	}
	if at, ok := m.objectiveGoal(p); ok {
		return at, driveArrive, true
	}
	var goal [3]float64
	best, found := math.Inf(1), false
	for _, e := range m.players {
		if !p.hostileTo(e) || !e.hasBody || e.mover == nil {
			continue
		}
		if v := m.combat.Vitals(e.body); v != nil && v.Dead() {
			continue
		}
		if d := flat(p.mover.Position, e.mover.Position); d < best {
			goal, best, found = e.mover.Position, d, true
		}
	}
	return goal, driveEngage, found
}

// objectiveGoal is driveGoal's payload or point; false on a map with neither.
func (m *Match) objectiveGoal(p *Player) ([3]float64, bool) {
	if m.objects != nil {
		payload := m.deps.Names.Objective().PayloadGraph
		for _, r := range m.objects.Runners {
			if r.Gone || !r.Routed() || !hasGraph(r.Object, payload) || !r.Following() {
				continue
			}
			at, _, _ := r.Pose()
			return at, true
		}
	}
	return m.objectivePoint(p)
}

// defendingTeamInSetup uses attack mode graph 0xF4A's setup stage and its current defending side.
func (m *Match) defendingTeamInSetup() (int, bool) {
	if m.modePlay.stage != 2 {
		return 0, false
	}
	switch m.maps.ModeGUID {
	case guidname.ModeAssault, guidname.ModeEscort, guidname.ModeHybrid:
		return m.sideTeam(gamehost.SideDefend)
	default:
		return 0, false
	}
}

// sameFloor reports whether two places are within a storey of each other.
func sameFloor(a, b [3]float64) bool { return math.Abs(a[1]-b[1]) < floorApart }

// offTick runs what a match does beside its tick (a way's search, a team's plan) on a goroutine of its own; with inlineOffTick, at once on the
// tick, so that a test's match plays the same every time (its answers then come on a fixed tick, not whenever the goroutine ends).
func offTick(work func()) {
	if inlineOffTick {
		inlineOffTickRun(work)
		return
	}
	go work()
}

// inlineOffTick is set by tests alone; inlineOffTickRun runs the work on the tick then (a test that judges the tick's cost
// measures the work apart: the whole-mission check).
var (
	inlineOffTick    bool
	inlineOffTickRun = func(work func()) { work() }
)

// floorApart is the metres of height that make two places different floors: over a step or a jump, under a storey (HYPOTHESIS, the server's choice).
const floorApart = 3.0

// flat is the level distance between two points.
func flat(a, b [3]float64) float64 { return math.Hypot(b[0]-a[0], b[2]-a[2]) }

// reachedDriveGoal measures arrival on the goal's floor. A goal can itself
// be airborne, so use the floor anchor the walking search would aim for.
func (m *Match) reachedDriveGoal(at, goal [3]float64, arrive float64) bool {
	if flat(at, goal) > arrive {
		return false
	}
	return sameFloor(at, goal) || sameFloor(at, (floor{w: m.collisionWorld()}).walkAnchor(goal))
}

// drive walks a filler (or a test bot that follows its owner) towards its goal when its AI asks for no move: the command faces the
// next waypoint and throttles forward.
func (m *Match) drive(p *Player, c *commands.Command, tick int) {
	if !p.bot.fill && !p.bot.follow && !p.bot.roams || !p.hasBody || p.mover == nil {
		return
	}
	plan := m.planFor(p)
	roam := m.roamOf(p)
	away := m.leavesCharge(p) || roam.first
	if plan == planRetreat || plan == planCover || plan == planRevive || p.bot.pocket {
		c.Forward, c.Right = 0, 0 // going back for health, to revive, or beside the one it guards goes before the AI's own move
		if away && heroAttacks[p.hero.Name] == attackMeleeShield {
			c.Buttons &^= commands.Secondary // a raised shield walks too slowly to catch up
		}
	} else {
		if c.Forward != 0 || c.Right != 0 {
			return
		}
		walk := p.bot.graphWalk
		unresolved := walk.active && !walk.ownsMove && p.bot.press.until <= tick
		if br := p.bot.brain; br != nil && !br.failed && br.intent.Move && br.intent.HasTarget && !unresolved {
			return // the AI's own move goes first
		}
	}
	if v := m.combat.Vitals(p.body); v != nil && v.Dead() {
		p.bot.drive = nil
		return
	}
	goal, arrive, ok := m.driveGoal(p)
	posted := !p.bot.pocket
	if p.bot.roams || roam.ok {
		goal, arrive, posted, ok = roam.at, roam.arrive, roam.posted, roam.ok
	}
	objective, look, tactical := goal, goal, false
	_, facing := p.bot.brain.graphFace(p.body)
	if ok && p.bot.skill() != nil && !p.bot.pocket && m.stranded(p, m.mindOf(p), goal) {
		if m.killByWorld(p) {
			m.logf("a filler stranded under the map gives up: %s at %.1f %.1f %.1f", p.name, p.mover.Position[0], p.mover.Position[1], p.mover.Position[2])
		}
		return
	}
	switch {
	case plan == planRetreat:
		goal, ok = m.nearestPack(p)
		arrive = packArrive
	case plan == planRevive:
		if e := m.mindOf(p).reviveAt; e != nil && e.hasBody && e.mover != nil {
			goal, arrive, ok = e.mover.Position, reviveNear/2, true
		}
	case plan == planCover:
		goal, arrive = m.mindOf(p).spotCover, postArrive/2
	case plan == planRegroup:
		if stage, found := m.stagePoint(p); found {
			goal, arrive = stage, stageNear/2
		} else if back, found := m.fallback(p, goal); found {
			goal, arrive = back, postArrive
		}
	case ok && p.bot.pocket && plan == planFight && !away && standsLikeUnit(p):
		if m.unitStep(p, c) {
			p.bot.pauseDrive()
			return
		}
		goal, arrive = m.unitGoal(p, goal, arrive)
	case ok && !posted:
		if target, closes := m.closesIn(p); plan == planFight && closes && (p.bot.roams && !away || !p.bot.roams && flat(target, goal) <= chargeLeash+closeDistance(p)) {
			goal, arrive = target, closeDistance(p)
		}
	case ok && p.bot.skill() != nil:
		if post, near, watch, yes := m.tacticalPost(p, goal, arrive); yes {
			goal, arrive, look, tactical = post, near, watch, true
		} else {
			goal, arrive = m.postFor(p, goal, arrive)
		}
		if plan == planFight {
			if target, closes := m.closesIn(p); closes {
				goal, arrive = target, closeDistance(p)
			}
		}
	}
	at := p.mover.Position
	there := !ok || m.reachedDriveGoal(at, goal, arrive)
	if mi := p.bot.mind; mi != nil {
		if !there && plan == planFight && mi.fightsAt && flat(mi.walkingTo, goal) < postArrive {
			there = m.reachedDriveGoal(at, goal, arrive+strafeRoom) // its strafing took it off its place, not a new place to go to
		}
		mi.fightsAt = there && ok && plan == planFight
		mi.walkingTo, mi.walkingArrive, mi.walkingOK = goal, arrive, ok
	}
	if plan == planFight && !away && m.stopsToFight(p, there) && (there || !standsLikeUnit(p)) {
		if s := p.bot.skill(); s != nil && s.strafe > 0 && !standsLikeUnit(p) {
			c.Right = m.strafeSide(p, m.mindOf(p), c.Yaw, s)
		}
		p.bot.pauseDrive()
		return
	}
	if there {
		p.bot.pauseDrive()
		if tactical && !facing {
			m.lookWhileHolding(p, c, look)
		}
		return
	}
	if roam.straight {
		sin, cos := math.Sincos(float64(c.Yaw) * 2 * math.Pi / 65536)
		c.Forward, c.Right = walkAxes(goal[0]-at[0], goal[2]-at[2], sin, cos, 127)
		p.bot.pauseDrive()
		return
	}
	if tactical && plan == planObjective && m.keepsBehindTank(p, objective) {
		p.bot.pauseDrive()
		if !facing {
			m.lookWhileHolding(p, c, objective)
		}
		return
	}
	d := p.bot.drive
	if d == nil {
		d = &botDrive{}
		p.bot.drive = d
	}
	to := d.toward(m, at, goal, tick)
	dist := flat(at, to)
	if tactical && !d.waiting && plan == planObjective && goal == m.mindOf(p).post {
		m.postProgress(p, m.mindOf(p))
	}
	if d.waiting {
		d.paused = true
		return
	}
	if d.next == len(d.way)-1 && dist < driveWaypoint && sameFloor(at, to) && !m.reachedDriveGoal(to, goal, arrive) {
		d.paused, d.atDoor = true, true // as near as it gets while a door is shut: it waits there, and the next search looks again
		return
	}
	dx, dz := to[0]-at[0], to[2]-at[2]
	if dist == 0 {
		return
	}
	ahead := [3]float64{at[0] + dx/dist*driveLookAhead, at[1], at[2] + dz/dist*driveLookAhead}
	if m.inHostileRoom(p.team, ahead) {
		return
	}
	defend, setup := m.defendingTeamInSetup()
	if !m.controlReleased() && (!setup || p.team != defend) && m.inServedRoom(p.team, at) && !m.inServedRoom(p.team, ahead) {
		p.bot.pauseDrive()
		return
	}
	if br := p.bot.brain; br != nil && !br.failed && (facing || br.target != 0 || p.bot.mind != nil && p.bot.mind.pressAim != nil) {
		// it keeps its aim on what it engages (aimEngaged) and walks the way by the throttles, as heroCommand's move does: facing the
		// waypoint here undid the aim every frame it walked
		yaw := float64(c.Yaw) * 2 * math.Pi / 65536
		fx, fz := math.Sin(yaw), math.Cos(yaw)
		c.Forward, c.Right = walkAxes(dx, dz, fx, fz, 127)
		m.hop(d, c, at, to, tick)
		m.unstick(p, d, c, tick)
		return
	}
	m.walkFacing(p, c, dx, dz)
	m.hop(d, c, at, to, tick)
	m.unstick(p, d, c, tick)
}

// keepApart turns a walking filler's throttles a little to the side of a team mate within mateApart metres of it, so that bots on one way do not walk
// inside each other: more the nearer they are, and never towards a wall, an edge or a room that hurts it, nor to where the straight line on to
// its waypoint meets one (a narrow bridge or door ahead).
func (m *Match) keepApart(p *Player, c *commands.Command) {
	if !p.bot.fill && !p.bot.roams || c.Forward == 0 && c.Right == 0 || !p.hasBody || p.mover == nil {
		return
	}
	d := p.bot.walk(m.tick)
	if d != nil && d.hopFrom != 0 {
		return // in a jump up a ledge
	}
	at := p.mover.Position
	var mate *Player
	near := mateApart
	for _, e := range m.players {
		if e == p || p.hostileTo(e) || e.bot == nil || !e.hasBody || e.mover == nil || m.combat.IsDead(e) || !sameFloor(at, e.mover.Position) {
			continue
		}
		if d := flat(at, e.mover.Position); d < near {
			mate, near = e, d
		}
	}
	if mate == nil {
		return
	}
	yaw := float64(c.Yaw) * 2 * math.Pi / 65536
	sin, cos := math.Sin(yaw), math.Cos(yaw)
	dx, dz := sin*float64(c.Forward)-cos*float64(c.Right), cos*float64(c.Forward)+sin*float64(c.Right)
	long := math.Hypot(dx, dz)
	dx, dz = dx/long, dz/long
	sx, sz := -dz, dx // its right as it walks
	across := (at[0]-mate.mover.Position[0])*sx + (at[2]-mate.mover.Position[2])*sz
	if across < 0 || math.Abs(across) < 0.05 && p.entity < mate.entity { // in line: one takes each side
		sx, sz = -sx, -sz
	}
	if !m.sideFree(p, sx, sz) {
		return
	}
	if d != nil && d.next < len(d.way) {
		to := d.way[d.next]
		wx, wz := to[0]-at[0], to[2]-at[2]
		side := [3]float64{at[0] + sx*strafeLook, at[1], at[2] + sz*strafeLook}
		if (wx*dx+wz*dz) > towardWay*math.Hypot(wx, wz) && !m.walksOn(side, to, sx, sz) {
			return
		}
	}
	w := mateTurn * (1 - near/mateApart)
	dx, dz = dx+sx*w, dz+sz*w
	c.Forward, c.Right = walkAxes(dx, dz, sin, cos, math.Max(math.Abs(float64(c.Forward)), math.Abs(float64(c.Right))))
}

const (
	towardWay = 0.9 // the cosine from which a filler's step counts as one to its waypoint: a strafe in a fight is none
	bodySide  = 0.4 // metres from a body's middle to its side
)

// walk is the drive that moves the bot this tick: its AI graphs' own (heroGraphMove), else the server's.
func (b *heroBot) walk(tick int) *botDrive {
	if b.graphWalk.ownsMove && b.press.until <= tick && (b.mind == nil || b.mind.plan != planRevive) { // goesToRevive
		return b.graphWalk.drive
	}
	return b.drive
}

// walksOn reports whether the map lets a body walk the straight line, followed metre by metre over ramps and stairs: floor all along it, and no
// wall at the body's side (sx, sz).
func (m *Match) walksOn(from, to [3]float64, sx, sz float64) bool {
	w := m.baseWorld()
	if w == nil {
		return true
	}
	f, long := floor{w: w}, flat(from, to)
	dx, dz := (to[0]-from[0])/long, (to[2]-from[2])/long
	for y, gone := from[1], 0.0; gone < long; {
		step := min(long-gone, 1)
		if _, hit := f.Wall(from[0]+dx*gone+sx*bodySide, y+strafeChest, from[2]+dz*gone+sz*bodySide, dx, dz, step); hit {
			return false
		}
		gone += step
		ground, ok := f.Ground(from[0]+dx*gone, from[2]+dz*gone, y+strafeChest, y-strafeDrop)
		if !ok {
			return false
		}
		y = ground
	}
	return true
}

// walkFacing walks the bot along (dx, dz) with nothing else to look at: it turns to face the way as fast as its aim turns (turnAim), and
// throttles along the way whatever it faces meanwhile.
func (m *Match) walkFacing(p *Player, c *commands.Command, dx, dz float64) {
	yaw, pitch := math.Atan2(dx, dz), 0.0
	if br := p.bot.brain; br != nil && !br.failed && br.engine != nil {
		yaw, pitch = m.turnAim(p, br, yaw, pitch)
	}
	c.Yaw, c.Pitch = commandAngles(yaw, pitch)
	sin, cos := math.Sincos(yaw)
	c.Forward, c.Right = walkAxes(dx, dz, sin, cos, 127)
}

// hop presses jump at a ledge the way goes up (nav.Grid.jumpUp): the next waypoint is over what a step takes and near, with a wall at the walker's
// shins on the way to it. A stair's waypoint rises as much only farther off, and has no wall. It presses in pulses: a press held from the air does
// not jump again on landing.
func (m *Match) hop(d *botDrive, c *commands.Command, at, to [3]float64, tick int) {
	if d.hopFrom != 0 && tick-d.hopFrom > hopWithin {
		d.hopFrom = 0
	}
	if d.hopFrom != 0 && at[1] >= d.hopTo-hopLanded {
		d.hopFrom = 0
		d.hopsUp++
	}
	rise, dist := to[1]-at[1], flat(at, to)
	if rise < hopRiseLow || rise > hopRiseTop || dist > hopFrom || dist < 0.01 {
		return
	}
	w := m.baseWorld()
	if w == nil {
		return
	}
	if _, hit := (floor{w: w}).Wall(at[0], at[1]+bridgeShin, at[2], (to[0]-at[0])/dist, (to[2]-at[2])/dist, dist+hopBody); !hit {
		return
	}
	if tick%hopEvery < hopHeld {
		c.Buttons |= commands.Jump
		if d.hopFrom == 0 {
			d.hopFrom, d.hopTo = tick, to[1]
			d.hops++
		}
	}
}

const (
	hopRiseLow = 0.6  // metres over its feet a waypoint is for it to jump
	hopRiseTop = 1.7  // and at most
	hopFrom    = 1.6  // metres from the waypoint it jumps within
	hopBody    = 0.6  // metres past the waypoint a ledge may start: its body stops against one that far off
	hopEvery   = 20   // ticks between its presses
	hopHeld    = 4    // ticks of each press
	hopWithin  = 62   // ticks a jump has to get it up
	hopLanded  = 0.35 // metres under the waypoint that count as up
)

// unstick gets a walk that has made no metre for driveUnstick ticks off what holds it: as a player would, it jumps and tries each way
// in turn, each for unstickPhase ticks. Most of what holds a filler is what the walkable set does not know of: a kerb, a prop, another
// body (MEASURED: a Lúcio on King's Row pressed against a prop for 115 s). Only a skilled filler and a following test bot do (other test bots are left).
func (m *Match) unstick(p *Player, d *botDrive, c *commands.Command, tick int) {
	if flat(p.mover.Position, d.anchor) > 1 {
		d.anchor, d.anchorTick = p.mover.Position, tick
	}
	held := tick - d.anchorTick
	if p.bot.skill() == nil && !p.bot.follow || held < driveUnstick {
		return
	}
	phase := (held - driveUnstick) / unstickPhase
	if (held-driveUnstick)%unstickPhase < unstickJump {
		c.Buttons |= commands.Jump
	}
	switch phase % 4 {
	case 1:
		c.Forward, c.Right = 0, 127
	case 2:
		c.Forward, c.Right = -127, 0
	case 3:
		c.Forward, c.Right = 0, -127
	}
}

// pauseDrive marks the bot's walk as stopped by choice (botDrive.paused).
func (b *heroBot) pauseDrive() {
	if b.drive != nil {
		b.drive.paused = true
	}
}

// planFor is the filler's plan for the tick (choosePlan), decided again every decideEvery ticks.
func (m *Match) planFor(p *Player) botPlan {
	s, mi := p.bot.skill(), m.mindOf(p)
	v := m.combat.Vitals(p.body)
	if s == nil || v != nil && v.Dead() {
		mi.plan = planObjective
		mi.wasDead = true
		return mi.plan
	}
	if mi.wasDead {
		mi.wasDead, mi.joining, mi.joinFrom, mi.noCover = false, true, m.tick, 0
	}
	if m.tick < mi.nextPlan {
		return mi.plan
	}
	mi.nextPlan = m.tick + decideEvery
	c := m.senseBot(p)
	if m.tick >= mi.noPacks && (!p.bot.pocket || p.bot.roams) {
		_, c.hasPack = m.nearestPack(p)
	}
	c.mayRegroup = m.tick >= mi.noRegroup && !p.bot.pocket
	c.mayCover = botTactics && s.strafe > 0 && mi.hasSpot && mi.spotCorner && m.tick >= mi.noCover
	c.revive = m.reviveGoal(p, c.health)
	was := mi.plan
	mi.plan = choosePlan(c)
	mi.reviveAt = c.revive
	seconds := func(from int) float64 { return float64(m.tick-from) * world.TickSeconds }
	switch {
	case mi.plan == planRetreat && was != planRetreat:
		mi.retreated = m.tick
	case mi.plan == planRetreat && seconds(mi.retreated) >= retreatMost:
		mi.noPacks = m.tick + retreatPauseTicks
		c.hasPack = false
		mi.plan = choosePlan(c)
	case mi.plan == planRegroup && was != planRegroup:
		mi.regrouped = m.tick
	case mi.plan == planRevive && was != planRevive:
		mi.reviving = m.tick
	case mi.plan == planRevive && seconds(mi.reviving) >= reviveMost:
		mi.noRevive = m.tick + int(revivePause/world.TickSeconds)
		c.revive = nil
		mi.plan = choosePlan(c)
	case mi.plan == planCover && was != planCover:
		mi.covered = m.tick
	case mi.plan == planCover && seconds(mi.covered) >= coverMost:
		mi.noCover = m.tick + int(coverPause/world.TickSeconds)
		c.mayCover = false
		mi.plan = choosePlan(c)
	case mi.plan == planRegroup && seconds(mi.regrouped) >= regroupMost:
		mi.noRegroup = m.tick + regroupPauseTicks
		c.mayRegroup = false
		mi.plan = choosePlan(c)
	}
	return mi.plan
}

// stopsToFight reports whether a fighting filler stands and strafes rather than walking on: a level that strafes, with its target
// within its reach or with nowhere further to walk. A level that does not walks on and shoots as it goes.
func (m *Match) stopsToFight(p *Player, there bool) bool {
	s, br := p.bot.skill(), p.bot.brain
	if s == nil || s.strafe == 0 || br == nil {
		return false
	}
	if there {
		return true
	}
	facts, ok := searchWorld{m}.Facts(br.target)
	if !ok {
		return false
	}
	reach := fightReach
	if classOf(p.hero.Name, p.hero.Role) == classBack {
		reach = backReach
	}
	if r, named := br.engine.EngageReach(); named && r > 0 {
		reach = min(reach, r*fightShare)
	}
	if swings(p) {
		reach = meleeReach // a flail does not fight from a gun's range: it walks on into its swing
	}
	if p.bot.pocket && swings(p) {
		reach = closeDistance(p) // from the edge of its reach a hammer met nothing (botpocket_test.go)
	}
	mi := m.mindOf(p)
	if mi.stoodAt == br.target && !swings(p) { // no swing reaches further because it stood
		reach *= stoodReach
	}
	stops := flat(p.mover.Position, facts.Position) <= reach
	mi.stoodAt = 0
	if stops {
		mi.stoodAt = br.target
	}
	return stops
}

// searchWay answers what find finds, nil for no way. It runs off the tick, where a panic would end the process: one here fails
// only this search, and the walk goes on with the way it has.
func searchWay(log tasks.Warner, find func() ([][3]float64, bool), out chan<- [][3]float64) {
	var way [][3]float64
	tasks.Contain(log, "a bot's way search", func() {
		if found, ok := find(); ok {
			way = found
		}
	})
	out <- way
}

// toward is the waypoint a walk from at to the goal heads for now: the way over the map's walkable voxels (floor.Way, searched
// off the tick), found again every driveReplan ticks, when the goal moves driveRegoal
// metres or changes floors, or when the walk made no metre of progress in driveStuck ticks.
func (d *botDrive) toward(m *Match, at, goal [3]float64, tick int) [3]float64 {
	if d.paused {
		d.paused = false
		d.anchorTick = tick
		d.best, d.bestTick = math.Inf(1), tick
	}
	if d.searching {
		select {
		case way := <-d.found:
			d.searching = false
			d.told.found, d.told.notFound = way != nil, way == nil
			d.waiting = false
			if way != nil {
				if d.atDoor && flat(d.way[len(d.way)-1], way[len(way)-1]) < driveWaypoint {
					d.doorLook = min(max(d.doorLook, driveDoorLook)*2, driveReplan)
				} else {
					d.doorLook = 0
				}
				d.way, d.next, d.atDoor = way, 0, false
				if d.skip && len(d.way) > 1 && d.clearMissionSegment(m, at, d.way[1]) {
					d.next = 1 // stuck on the way's first corner: go for the one after
				}
				d.best, d.bestTick = math.Inf(1), tick
			} else {
				d.way, d.next = [][3]float64{d.goal}, 0
				d.waiting = d.keepWay
				if !d.keepWay && !d.warned {
					d.warned = true
					m.logf("a filler finds no way from %.1f %.1f %.1f to %.1f %.1f %.1f: it walks straight at it", at[0], at[1], at[2], goal[0], goal[1], goal[2])
				}
			}
		default:
		}
	}
	again := false
	look := driveReplan
	if d.atDoor {
		look = max(d.doorLook, driveDoorLook) // its door opens: at driveReplan alone a team stood up to 5 s behind its open spawn door
	}
	if !d.searching && d.way != nil && tick-d.planned >= look {
		// the same goal and the same doors give the same way: looked at every driveReplan ticks, found again only when a door changed
		// (11 bots searching on a timer kept half a core busy in a live game, and a way a shut door cuts short floods the map)
		again = nav.BoxesKey(d.cuts(m)) != d.doors
		d.planned = tick
	}
	if d.stuckAfter == 0 {
		d.stuckAfter = driveStuck
	}
	stuck := tick-d.bestTick >= d.stuckAfter
	moved := flat(d.goal, goal) > driveRegoal || !sameFloor(d.goal, goal) ||
		d.atDoor && flat(d.goal, goal) > postArrive // it did not get to the old goal: it may to one beside it
	if !d.searching && (d.way == nil || again || moved || stuck) {
		// A stalled final segment also fails, even though no corner can be skipped.
		failed := d.way != nil && !d.waiting && stuck
		d.skip = failed && d.next < len(d.way)-1
		d.told.stuck = d.told.stuck || failed
		if stuck {
			d.stuckAfter = min(d.stuckAfter*2, driveStuckMost) // a walk that stays stuck searches less and less: it took a core on Gibraltar
		}
		w, grid := m.baseWorld(), m.navigation()
		searches := w != nil && grid != nil
		first := d.way == nil // a goal that moved: it keeps to the way it has until the new one is found, if one will be
		if first || !searches && moved {
			d.way, d.next = [][3]float64{goal}, 0 // straight at the goal, if no way can be searched for
		}
		d.goal, d.planned = goal, tick
		d.best, d.bestTick = math.Inf(1), tick
		// The search runs off the tick, so it gets the map alone (baseWorld): the match's overlay reads its objects and made
		// entities, which the tick changes as it goes (a made entity removed mid-search crashed the server, 2026-11-03 05:35).
		// The tick's own drive still stops at and walks round them (floor.made).
		if searches {
			if d.found == nil {
				d.found = make(chan [][3]float64, 1)
			}
			if m.waySearches == nil {
				m.waySearches = make(chan struct{}, maxWaySearches)
			}
			d.searching = true
			d.waiting = first || (d.keepWay && d.waiting)
			doors := d.cuts(m)
			d.doors = nav.BoxesKey(doors)
			search := func(f floor, from, to [3]float64, out chan<- [][3]float64) {
				m.waySearches <- struct{}{}
				defer func() { <-m.waySearches }()
				searchWay(m.deps.Log, func() ([][3]float64, bool) { return f.Way(from, to) }, out)
			}
			var rules *nav.Rules
			if d.rules != nil {
				rules = d.rules()
			}
			f, from, to, out := floor{w: w, nav: grid, radius: 0.5, doors: doors, mapOnly: true, jumps: true, rules: rules, ends: &m.wayEnds}, at, goal, d.found
			offTick(func() { search(f, from, to, out) })
		}
	}
	// a goal that moved less than driveRegoal: the way that reached the old one ends at the new one. Left alone, a walker got to the old end and
	// waited there for good, as near as it thought it could get (a post moved by a metre or two, a payload's creep).
	if last := len(d.way) - 1; last >= 0 && !d.searching && !moved && d.goal != goal &&
		flat(d.way[last], d.goal) < driveWaypoint && sameFloor(d.way[last], d.goal) && d.clearMissionSegment(m, d.way[last], goal) {
		d.way[last] = goal
		d.goal = goal
	}
	// a waypoint on another floor is not passed by walking over it: a way down from a deck pulled straight runs under the deck's edge, and the walker
	// stood over the last point, thinking it had arrived, until something else moved it (MEASURED, Hollywood's pack at -35, 9)
	for d.next < len(d.way)-1 && flat(at, d.way[d.next]) < driveWaypoint && sameFloor(at, d.way[d.next]) &&
		(flat(at, d.way[d.next]) < driveOn || d.clearMissionSegment(m, at, d.way[d.next+1])) { // standing on it, the way itself goes on from here
		d.next++
		d.best, d.bestTick, d.stuckAfter = math.Inf(1), tick, driveStuck
	}
	to := d.way[d.next]
	if dist := flat(at, to); dist < d.best-1 || math.IsInf(d.best, 1) {
		if !math.IsInf(d.best, 1) {
			d.stuckAfter = driveStuck
		}
		d.best, d.bestTick = dist, tick
	}
	return to
}

// cuts are the boxes its way goes round.
func (d *botDrive) cuts(m *Match) []nav.Box {
	return m.pathCutsOf(d.pastObstacles != nil && d.pastObstacles())
}

func (d *botDrive) clearMissionSegment(m *Match, from, to [3]float64) bool {
	if !d.keepWay || m.deps == nil {
		return true
	}
	// Shortcutting a mission waypoint must obey the same ground and
	// body clearance as the planned route, including current map objects.
	f := floor{w: m.collisionWorld(), radius: 0.5}
	clear := f.pathGeometry()
	return clear == nil || clear(f32x3(from), f32x3(to))
}
