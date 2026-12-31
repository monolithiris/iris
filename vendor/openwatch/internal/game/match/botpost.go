// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"sync"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/tasks"
)

// How a team of fillers takes a place (docs/BOT-AI-NOTES.md, positioning): the server's own design, hand tuned, for the levels that strafe.
//
// - A teamPlan looks at the ground round the objective once for each objective and side, off the tick (makeTeamPlan): the way the enemy comes
// (the watch point), the way the team comes (the stage point), and the spots over the floor joined to the objective, each with what it sees and
// whether a step to the side hides it (a corner). Rays asked once for the team, so that a bot only reads them.
// - Defenders hold spots by their part: tanks in front of the objective, the others at corners and off angles on the enemy's way, supports and
// snipers behind it and high. They look down the way the enemy comes, and tanks and damage heroes step on to the objective when foes are on it.
// - Attackers gather at the stage point and go in together (stepWave): the push starts when most have gathered or the wait runs out, the ones behind
// the tank keep behind it on the way, and a team that was wiped gathers again. Damage heroes, snipers and supports take angles on the objective.

const (
	planMoved    = 10.0 // metres the objective moves before the ground is looked at again
	planFar      = 30.0 // metres it moves that make it another objective: attackers gather again
	planReach    = 42.0 // metres walked from the objective the spots lie within
	planSpots    = 500  // the most spots looked at, nearest first
	watchBack    = 20.0 // metres back along the enemy's way the watch point lies
	homeBack     = 14.0 // metres back along the team's way the point it comes from lies
	stageBack    = 30.0 // metres back along the team's way the stage point lies
	stageShort   = 12.0 // metres further the way must be for a stage point: a spawn this near walks straight in
	stageGather  = 14.0 // metres from the stage point that count as gathered
	stageNear    = 10.0 // metres from the stage point a spot may be
	stageMost    = 15.0 // seconds attackers wait at most, from the moment they may go (30 stood them in the spawn's yard half a minute)
	quietMost    = 8.0  // seconds at a post with no foe seen before a bot takes another (quietAtPost)
	stageOpen    = 10.0 // the same on a map with no sides: the other team is on its way too
	waveShare    = 0.7  // the share of a team's living bots that makes a push
	waveLost     = 2    // living bots at which a push is over
	waveFewest   = 4    // bots a team needs for a push to be lost
	waveMinimum  = 10.0 // seconds a push lasts before it can be lost
	waveKeepUp   = 25.0 // seconds into a push that the others keep behind the tank
	keepBehind   = 8.0  // metres ahead of the tank on the way to the objective at which the others wait for it
	threatRing   = 6.0  // metres from the objective that count as being on it
	holdLeash    = 18.0 // metres from its post a defender's target may be for it to chase
	postTenure   = 25.0 // seconds at least a bot holds a spot before it may take another angle
	postTenureTo = 45.0 // seconds at most
	postGiveUp   = 372  // ticks (6 s) of a walk that got no metre nearer its post before it takes another
	postWalkGap  = 8    // ticks with no walk that end a walk to a post
	joinMost     = 20.0 // seconds from its coming back a bot looks for company at most
	strandBelow  = 25.0 // metres under its objective at which a filler may be stranded
	strandMost   = 5.0  // seconds it stays so before it gives up
	spotSpacing  = 3.5  // metres from a team mate's post below which a spot counts for less
	spotJitter   = 0.35 // the chance in a bot's choice, so that bots differ and a match differs
	spotDrop     = 3.0  // metres of drop a spot may have beside it
	spotChest    = 1.0  // metres over the feet its wall rays run
	spotWall     = 1.5  // metres within which a wall counts as beside it
	spotEye      = 1.5  // metres over the feet its sight rays run from
	spotStep     = 1.75 // metres to the side a corner's step takes it
	spotHigh     = 3.0  // metres over the objective's floor at which high ground stops counting more
	spotFlood    = 0.5  // metres a way keeps from an edge: floor.radius
	coverBelow   = 0.45 // the health under which a bot at a corner steps behind it
	coverBack    = 0.7  // the health at which it steps out
	coverMost    = 4.0  // seconds behind it at most
	coverPause   = 8.0  // seconds before it goes behind it again
	lookNear     = 2.0  // metres to the point it looks at under which it does not turn
	lookSway     = 0.25 // radians it looks to either side of that point
	lookSwaySecs = 2.5  // seconds a look takes
)

// A team's side in the mode.
const (
	sideOpen = iota // no sides: Control
	sideAttack
	sideDefend
)

// postSpot is a place over the floor joined to the objective, with what the rays said of it.
type postSpot struct {
	at                  [3]float64
	cover               [3]float64 // where a step to the side hides it
	corner              bool       // it has one
	walled              float64    // the share of the ways round it with a wall beside it
	seesGoal, seesWatch bool
}

// teamPlan is what a team knows of the ground round an objective.
type teamPlan struct {
	goal     [3]float64 // the objective, on its floor
	watch    [3]float64 // the way the enemy comes
	home     [3]float64 // the way the team comes
	stage    [3]float64 // where the team gathers
	hasStage bool
	spots    []postSpot
}

// alongWay is the point the metres back from a way's end; false when it is shorter than that.
func alongWay(way [][3]float64, back float64) ([3]float64, bool) {
	for i := len(way) - 1; i > 0; i-- {
		a, b := way[i-1], way[i]
		d := flat(a, b)
		if d >= back && d > 0 {
			t := back / d
			return [3]float64{b[0] + (a[0]-b[0])*t, b[1] + (a[1]-b[1])*t, b[2] + (a[2]-b[2])*t}, true
		}
		back -= d
	}
	if len(way) > 0 {
		return way[0], false
	}
	return [3]float64{}, false
}

// spotGround is what the rays say of the ground round an objective whatever the side: the objective on its floor and its spots, each with its
// walls, its drops and whether it sees the objective. Both teams plan for the same objective, so the second takes the first's (groundCache).
type spotGround struct {
	once  sync.Once
	goal  [3]float64
	spots []postSpot
}

// groundCache keeps the grounds of the last few objectives, by the objective on a groundGrid metre grid, for the plans made off the tick.
type groundCache struct {
	mu      sync.Mutex
	grounds map[[4]int]*spotGround
	order   [][4]int
	Made    int // grounds looked at, for the simulator
	Reused  int
}

const (
	groundGrid = 2.0 // metres of the grid an objective is kept by
	groundKept = 8   // grounds kept
	groundFew  = 8   // spots joined to an objective below which it is looked at from round it too
	groundRing = 3.0 // metres round it, and twice that
)

// ground is the objective's ground: the one kept for its grid cell, else looked at now (once, however many plans ask at the same time).
func (g *groundCache) ground(f floor, goal [3]float64, sight int) *spotGround {
	key := [4]int{int(math.Floor(goal[0] / groundGrid)), int(math.Floor(goal[1] / groundGrid)), int(math.Floor(goal[2] / groundGrid)), sight}
	g.mu.Lock()
	if g.grounds == nil {
		g.grounds = map[[4]int]*spotGround{}
	}
	gr, kept := g.grounds[key]
	if kept {
		g.Reused++
	} else {
		gr = &spotGround{}
		g.grounds[key] = gr
		g.order = append(g.order, key)
		if len(g.order) > groundKept {
			delete(g.grounds, g.order[0])
			g.order = g.order[1:]
		}
		g.Made++
	}
	g.mu.Unlock()
	gr.once.Do(func() { gr.goal, gr.spots = lookAtGround(f, goal, sight) })
	return gr
}

// lookAtGround floods the floor joined to the objective and asks each spot's side-free rays (groundOfSpot's walls, drops and sight of the objective).
func lookAtGround(f floor, goal [3]float64, sight int) ([3]float64, []postSpot) {
	reached := f.nav.Flood(f32x3(goal), planReach, f.nav.MapBridge(f.gap))
	// a prop on the objective leaves a patch inside it that no walk gets out of (Hanamura's A: one spot, which the whole team took)
	for turn := 0; turn < 16 && len(reached) < groundFew; turn++ {
		sin, cos := math.Sincos(float64(turn) * math.Pi / 4)
		ring := groundRing * float64(1+turn/8)
		if round := f.nav.Flood(f32x3([3]float64{goal[0] + sin*ring, goal[1], goal[2] + cos*ring}), planReach, f.nav.MapBridge(f.gap)); len(round) > len(reached) {
			reached = round
		}
	}
	if len(reached) == 0 {
		return goal, nil
	}
	if p := reached[0].V.Point(); math.Abs(float64(p[1])-goal[1]) < 12 {
		goal = [3]float64{goal[0], float64(p[1]), goal[2]}
	}
	if len(reached) > planSpots {
		reached = reached[:planSpots]
	}
	spots := make([]postSpot, 0, len(reached))
	for _, r := range reached {
		p := r.V.Point()
		if spot, ok := groundOfSpot(f, goal, [3]float64{float64(p[0]), float64(p[1]), float64(p[2])}, sight); ok {
			spots = append(spots, spot)
		}
	}
	return goal, spots
}

// makeTeamPlan looks at the ground: it runs off the tick, on the map alone, as a way's search does. The side-free part of it comes from the cache
// when the other team looked at this objective already; nil cache looks at it all.
func makeTeamPlan(f floor, goal, ownFrom, foeFrom [3]float64, sight int, cache *groundCache) *teamPlan {
	plan := &teamPlan{goal: goal, watch: goal, home: goal}
	if cache == nil {
		cache = &groundCache{}
	}
	ground := cache.ground(f, goal, sight)
	if len(ground.spots) == 0 {
		return plan
	}
	plan.goal = ground.goal
	if way, ok := f.Way(foeFrom, goal); ok {
		plan.watch, _ = alongWay(way, watchBack)
	}
	if way, ok := f.Way(ownFrom, goal); ok {
		plan.home, _ = alongWay(way, homeBack)
		if _, far := alongWay(way, stageBack+stageShort); far {
			plan.stage, plan.hasStage = alongWay(way, stageBack)
		}
	}
	plan.spots = make([]postSpot, len(ground.spots))
	for i, sp := range ground.spots {
		plan.spots[i] = sideOfSpot(f, plan, sp, sight)
	}
	return plan
}

// groundOfSpot asks the rays of a spot that do not depend on the side: its walls, the drops beside it and its sight of the objective; false for one
// with a drop beside it, from which a strafe falls.
func groundOfSpot(f floor, goal, at [3]float64, sight int) (postSpot, bool) {
	spot := postSpot{at: at}
	walls := 0
	for i := range 8 {
		angle := float64(i) * math.Pi / 4
		dx, dz := math.Sin(angle), math.Cos(angle)
		if _, hit := f.Wall(at[0], at[1]+spotChest, at[2], dx, dz, spotWall); hit {
			walls++
			continue
		}
		if _, ok := f.Ground(at[0]+dx*spotWall, at[2]+dz*spotWall, at[1]+spotChest, at[1]-spotDrop); !ok {
			return spot, false
		}
	}
	spot.walled = float64(walls) / 8
	spot.seesGoal = f.sightClear([3]float64{at[0], at[1] + spotEye, at[2]}, [3]float64{goal[0], goal[1] + spotEye, goal[2]}, sight)
	return spot, true
}

// sideOfSpot adds the rays of a spot that depend on the side: its sight of the way the enemy comes, and the corner a step to the side gives it.
func sideOfSpot(f floor, plan *teamPlan, spot postSpot, sight int) postSpot {
	at := spot.at
	eye := [3]float64{at[0], at[1] + spotEye, at[2]}
	mid := func(p [3]float64) [3]float64 { return [3]float64{p[0], p[1] + spotEye, p[2]} }
	spot.seesWatch = f.sightClear(eye, mid(plan.watch), sight)
	if !spot.seesGoal && !spot.seesWatch {
		return spot
	}
	seen := plan.goal
	if spot.seesWatch {
		seen = plan.watch
	}
	d := flat(at, seen)
	if d < 1 {
		return spot
	}
	sideX, sideZ := (seen[2]-at[2])/d, -(seen[0]-at[0])/d
	for _, way := range [2]float64{1, -1} {
		dx, dz := sideX*way, sideZ*way
		if _, hit := f.Wall(at[0], at[1]+spotChest, at[2], dx, dz, spotStep); hit {
			continue
		}
		step := [3]float64{at[0] + dx*spotStep, at[1], at[2] + dz*spotStep}
		ground, ok := f.Ground(step[0], step[2], at[1]+spotChest, at[1]-spotChest)
		if !ok {
			continue
		}
		step[1] = ground
		if !f.sightClear([3]float64{step[0], step[1] + spotEye, step[2]}, mid(seen), sight) {
			spot.cover, spot.corner = step, true
			break
		}
	}
	return spot
}

// sightClear reports whether nothing of the map stops a sight ray between two points.
func (f floor) sightClear(from, to [3]float64, category int) bool {
	dx, dy, dz := to[0]-from[0], to[1]-from[1], to[2]-from[2]
	d := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if d < 1e-6 {
		return true
	}
	_, _, hit := f.w.RayHit(from, [3]float64{dx / d, dy / d, dz / d}, d, category, nil)
	return !hit
}

// band is 1 inside the bounds, falling off by a sixth for each metre out of them.
func band(x, low, high float64) float64 {
	switch {
	case x < low:
		return max(0, 1-(low-x)/6)
	case x > high:
		return max(0, 1-(x-high)/6)
	}
	return 1
}

func worth(yes bool, score float64) float64 {
	if yes {
		return score
	}
	return 0
}

// spotScore is how much a bot of the part wants the spot: higher is better. facing is what its place round the objective is measured against: the
// way the enemy comes for a defender (nearer that is further forward), the way the team comes for the others (nearer that is on its own side).
func spotScore(sp *postSpot, side int, class botClass, goal, facing [3]float64) float64 {
	return spotScoreBy(sp, side, class, goal, facing, 1)
}

// spotScoreBy is spotScore with the weight of the terms that make a spot an angle: its bearing round the objective and its corner (botSkill.angles).
// At 0 a part still keeps its distance from the objective, what it sees, its height, and for tanks and supports their side of it (in front, behind):
// level 1 stands where its part stands but takes no off-angles and no corners.
func spotScoreBy(sp *postSpot, side int, class botClass, goal, facing [3]float64, angles float64) float64 {
	d := flat(sp.at, goal)
	angle := math.Pi / 2
	if flat(goal, facing) > 1 && d > 0.5 {
		a := math.Atan2(sp.at[0]-goal[0], sp.at[2]-goal[2])
		b := math.Atan2(facing[0]-goal[0], facing[2]-goal[2])
		angle = math.Abs(math.Remainder(a-b, 2*math.Pi))
	}
	degrees := angle * 180 / math.Pi
	high := max(0, min(sp.at[1]-goal[1], spotHigh)) / spotHigh
	if side == sideDefend {
		switch class {
		case classFront:
			return band(d, 3, 9) + 0.4*band(degrees, 0, 80) + worth(sp.seesGoal, 0.5) + worth(sp.seesWatch, 0.4) + 0.2*sp.walled
		case classBack:
			return band(d, 12, 24) + 0.6*band(degrees, 100, 180) + worth(sp.seesGoal, 0.7) + 0.5*high + angles*worth(sp.corner, 0.3)
		case classFlank:
			return band(d, 8, 22) + angles*0.7*band(degrees, 50, 120) + angles*worth(sp.corner, 0.7) + worth(sp.seesWatch, 0.4) + 0.2*high
		}
		return band(d, 6, 16) + angles*0.6*band(degrees, 30, 110) + angles*worth(sp.corner, 0.6) + worth(sp.seesWatch, 0.5) + worth(sp.seesGoal, 0.2) + 0.2*high
	}
	switch class {
	case classBack:
		return band(d, 9, 20) + 0.6*band(degrees, 0, 70) + worth(sp.seesGoal, 0.7) + 0.4*high + angles*worth(sp.corner, 0.2)
	case classFlank:
		return band(d, 7, 18) + angles*0.8*band(degrees, 60, 130) + worth(sp.seesGoal, 0.5) + 0.4*high + angles*worth(sp.corner, 0.3)
	}
	return band(d, 4, 12) + angles*0.5*band(degrees, 0, 90) + worth(sp.seesGoal, 0.7) + angles*worth(sp.corner, 0.3) + 0.2*high
}

// sideOf is the team's side in the mode now.
func (m *Match) sideOf(team int) int {
	attack, ok := m.sideTeam(gamehost.SideAttack)
	switch {
	case !ok:
		return sideOpen
	case attack == team:
		return sideAttack
	}
	return sideDefend
}

// stepTeamPlan takes a plan that was being made, and starts one when the side or the objective changed.
func (m *Match) stepTeamPlan(team int, s *teamSense) {
	if s.planning {
		select {
		case plan := <-s.planFound:
			s.planning, s.plan = false, plan
		default:
		}
	}
	var lead *Player
	for _, p := range m.players {
		if p.team == team && p.bot != nil && p.bot.fill && p.hasBody && p.mover != nil && !m.combat.IsDead(p) {
			lead = p
			break
		}
	}
	if lead == nil {
		return
	}
	side := m.sideOf(team)
	goal, _, ok := m.driveGoal(lead)
	if !ok {
		return
	}
	moved := flat(s.planGoal, goal)
	if s.hasPlanGoal && side == s.side && moved <= planMoved {
		return
	}
	if !s.hasPlanGoal || side != s.side || moved > planFar {
		s.pushing, s.stagedAt = false, m.tick // a new objective: attackers gather for it
	}
	if s.planning {
		return // the next look starts it, for where the objective is by then
	}
	w, grid := m.baseWorld(), m.navigation()
	own, ownOK := m.waitPoint(team)
	foe, foeOK := m.waitPoint(1 - team)
	if w == nil || grid == nil || !ownOK || !foeOK {
		return
	}
	s.side, s.planGoal, s.hasPlanGoal = side, goal, true
	if s.planFound == nil {
		s.planFound = make(chan *teamPlan, 1)
	}
	if m.waySearches == nil {
		m.waySearches = make(chan struct{}, maxWaySearches)
	}
	s.planning = true
	plan := func(f floor, gate chan struct{}, out chan<- *teamPlan, sight int, ground *groundCache) {
		gate <- struct{}{}
		defer func() { <-gate }()
		var found *teamPlan // nil from a plan that panicked: the team then plays without one
		tasks.Contain(m.deps.Log, "a team's plan", func() {
			found = makeTeamPlan(f, goal, own.position, foe.position, sight, ground)
		})
		out <- found
	}
	f, gate, out, sight, ground := floor{w: w, nav: grid, radius: spotFlood, mapOnly: true, ends: &m.wayEnds}, m.waySearches, s.planFound, m.deps.castCategory(m.deps.Names.SightFilter()), &m.grounds
	offTick(func() { plan(f, gate, out, sight, ground) })
}

// waveFacts are what a team's wait to go in looks at.
type waveFacts struct {
	bots, gathered int     // its living bots, and those at the stage point
	waited, most   float64 // seconds it has waited, and may
	foesOnGoal     bool    // on a map with no sides: the other team is taking it
	side           int
}

// waveGoes reports whether a team that is gathering goes in now.
func waveGoes(f waveFacts) bool {
	if f.waited >= f.most || f.side == sideOpen && f.foesOnGoal {
		return true
	}
	return f.bots > 0 && float64(f.gathered) >= math.Ceil(float64(f.bots)*waveShare)
}

// waveLostNow reports whether a push is over: down to a couple of bots, or half the team down and outnumbered, when walking on is walking in one by one.
func waveLostNow(bots, alive, foes, size int) bool {
	if size < waveFewest {
		return false
	}
	return bots <= waveLost || alive*2 <= size && foes > alive
}

// stepWave moves the team's wait and push, and counts what its plans ask for: who holds the objective, whether foes are on it.
func (m *Match) stepWave(team int, s *teamSense) {
	s.onGoal, s.frontAlive, s.threat = 0, 0, false
	plan := s.plan
	if plan == nil {
		return
	}
	bots, gathered := 0, 0
	for _, p := range m.players {
		if !p.hasBody || p.mover == nil || m.combat.IsDead(p) {
			continue
		}
		on := flat(p.mover.Position, plan.goal) <= threatRing
		if p.team != team {
			s.threat = s.threat || on
			continue
		}
		if on {
			s.onGoal++
		}
		if classOf(p.hero.Name, p.hero.Role) == classFront {
			s.frontAlive++
		}
		if p.bot != nil && p.bot.fill {
			bots++
			if plan.hasStage && flat(p.mover.Position, plan.stage) <= stageGather {
				gathered++
			}
		}
	}
	if s.side == sideDefend || !plan.hasStage {
		s.pushing = true
		return
	}
	if !m.controlReleased() {
		s.pushing, s.stagedAt = false, m.tick
		return
	}
	seconds := func(from int) float64 { return float64(m.tick-from) * world.TickSeconds }
	if s.pushing {
		if waveLostNow(bots, s.alive, s.foes, s.teamSize) && seconds(s.pushedAt) >= waveMinimum {
			s.pushing, s.stagedAt = false, m.tick
		}
		return
	}
	most := stageMost
	if s.side == sideOpen {
		most = stageOpen
	}
	if waveGoes(waveFacts{bots: bots, gathered: gathered, waited: seconds(s.stagedAt), most: most, foesOnGoal: s.threat, side: s.side}) {
		s.pushing, s.pushedAt = true, m.tick
		s.waves++
		s.waveGathered += gathered
	}
}

// tacticalPost is where the bot stands by its team's plan, how near is near enough and what it looks at; false with no plan, or for a level that
// does not play one (postFor then has it).
func (m *Match) tacticalPost(p *Player, goal [3]float64, arrive float64) (post [3]float64, near float64, look [3]float64, ok bool) {
	s := p.bot.skill()
	if !botTactics || s == nil || s.strafe == 0 && !botOnePost {
		return post, 0, look, false
	}
	simple := s.strafe == 0 // level 1 takes its part's spot from the plan, but does not gather for a push: it is always on its way
	team := m.senseOf(p.team)
	plan := team.plan
	if plan == nil {
		return post, 0, look, false
	}
	mi := m.mindOf(p)
	class := classOf(p.hero.Name, p.hero.Role)
	pushing := team.pushing || simple
	switch {
	case team.side == sideDefend && team.threat && (class == classFront || class == classMid && m.contests(p, team, plan)):
		return goal, arrive, goal, true // they are on it: the tanks contest it, and a damage hero when no one else does
	case team.side != sideDefend && pushing && class == classFront:
		return goal, arrive, goal, true
	case team.side != sideDefend && pushing && team.frontAlive == 0 && class == classMid && m.contests(p, team, plan):
		return goal, arrive, goal, true // with no tank alive someone has to take it
	}
	staging := !simple && team.side != sideDefend && plan.hasStage && (!team.pushing || m.joinsLater(p, mi, team, plan, goal))
	if mi.spotPlan == plan && mi.hasSpot && !staging && m.quietAtPost(p, mi) {
		// a spot that showed it nothing for quietMost: it takes another angle now, not the one it stands on, rather than holding
		// it out to its tenure (25 to 45 s): in the all-map run of 2026-11-05 the long idles were bots standing 10 to 30 s at a post
		// with no target, which in game looks like a bot doing nothing
		if mi.spotBad == nil {
			mi.spotBad = map[int]bool{}
		}
		left := mi.spotIndex
		mi.spotBad[left] = true
		m.pickSpot(p, mi, team, plan, class, staging)
		delete(mi.spotBad, left) // passed over once, not given up: it may come back to it
		mi.quietFrom = m.tick    // the new spot gets its own quietMost
	} else if mi.spotPlan != plan || mi.spotStaging != staging || !mi.hasSpot || m.tick >= mi.spotUntil {
		m.pickSpot(p, mi, team, plan, class, staging)
	}
	if !mi.hasSpot {
		return post, 0, look, false
	}
	look = goal
	if team.side == sideDefend {
		look = plan.watch
	}
	return mi.post, postArrive, look, true
}

// quietAtPost reports whether the bot stands at its post with no target and has seen none for quietMost seconds.
func (m *Match) quietAtPost(p *Player, mi *botMind) bool {
	if br := p.bot.brain; br != nil && br.target != 0 {
		return false
	}
	if flat(p.mover.Position, mi.post) > mi.postArrive+1 {
		mi.quietFrom = m.tick // still on its way: its quiet starts when it gets there
		return false
	}
	return float64(m.tick-max(mi.seen, mi.quietFrom))*world.TickSeconds >= quietMost
}

// contests reports whether the bot should be the one on the objective: no one is, or it is, which keeps it there rather than leaving as soon as it counts.
func (m *Match) contests(p *Player, team *teamSense, plan *teamPlan) bool {
	return team.onGoal == 0 || flat(p.mover.Position, plan.goal) <= threatRing
}

// pickSpot gives the bot the spot it wants most, keeping off those its team mates hold and those it could not walk to.
func (m *Match) pickSpot(p *Player, mi *botMind, team *teamSense, plan *teamPlan, class botClass, staging bool) {
	facing := plan.home
	if team.side == sideDefend {
		facing = plan.watch
	}
	angles := 1.0
	if s := p.bot.skill(); s != nil {
		angles = s.angles
	}
	best, bestScore := -1, math.Inf(-1)
	for i := range plan.spots {
		sp := &plan.spots[i]
		if mi.spotPlan == plan && mi.spotBad[i] {
			continue
		}
		score := 0.0
		if staging {
			d := flat(sp.at, plan.stage)
			if d > stageNear {
				continue
			}
			score = 1 - d/stageNear + 0.3*sp.walled
		} else {
			score = spotScoreBy(sp, team.side, class, plan.goal, facing, angles)
		}
		if m.inHostileRoom(p.team, sp.at) || m.inServedRoom(p.team, sp.at) {
			continue
		}
		for _, e := range m.players {
			if e != p && !p.hostileTo(e) && e.bot != nil && e.bot.mind != nil && e.bot.mind.hasSpot && flat(e.bot.mind.post, sp.at) < spotSpacing {
				score -= 0.6
			}
		}
		if score += mi.rng.Float64() * spotJitter; score > bestScore {
			best, bestScore = i, score
		}
	}
	if mi.spotPlan != plan {
		mi.spotBad = nil
	}
	mi.spotPlan, mi.spotStaging = plan, staging
	mi.spotUntil = m.tick + int((postTenure+mi.rng.Float64()*(postTenureTo-postTenure))/world.TickSeconds)
	mi.hasSpot = best >= 0
	if !mi.hasSpot {
		return
	}
	sp := &plan.spots[best]
	mi.spotIndex, mi.spotCorner, mi.spotCover = best, sp.corner, sp.cover
	mi.post, mi.postArrive, mi.hasPost, mi.postBase, mi.postTick = sp.at, postArrive, true, plan.goal, m.tick
	mi.postBest, mi.postBestTick = math.Inf(1), m.tick
}

// postProgress is the walk's check on its post: one that came no metre nearer in postGiveUp ticks of walking is one it cannot get to (what the
// walkable set does not know of, a drop it cannot climb back), and it takes another.
func (m *Match) postProgress(p *Player, mi *botMind) {
	if !mi.hasSpot || !m.controlReleased() { // behind a spawn's shut door no walk gets nearer
		mi.postWalked = 0
		return
	}
	if m.tick-mi.postWalked > postWalkGap { // it stopped to fight or stood: only walking counts
		mi.postBest, mi.postBestTick = math.Inf(1), m.tick
	}
	mi.postWalked = m.tick
	d := flat(p.mover.Position, mi.post)
	if d < mi.postBest-1 {
		mi.postBest, mi.postBestTick = d, m.tick
		return
	}
	if m.tick-mi.postBestTick < postGiveUp {
		return
	}
	if d := p.bot.drive; d != nil && m.tick-d.anchorTick >= postGiveUp {
		// it has not walked a metre at all: it is held where it stands (a prop, a ledge an unstick jump put it on), which another post does
		// not mend. A new post is a new goal and a new search from the start of the way, which undid the drive's stuck skip and kept a
		// Hanamura Ashe in her spawn all match (OW_SIM_STUCK, level 1): the drive's unstick and its skip of a waypoint get it free
		return
	}
	if mi.spotBad == nil {
		mi.spotBad = map[int]bool{}
	}
	mi.spotBad[mi.spotIndex] = true
	mi.spotUntil, mi.postBestTick = m.tick, m.tick
	mi.gaveUp++
}

// joinsLater reports whether a bot that came back from the dead waits at the stage point for company, rather than walking into the fight alone: until
// another bot is there with it, or joinMost has gone. A bot already nearer the objective than the stage point goes on.
func (m *Match) joinsLater(p *Player, mi *botMind, team *teamSense, plan *teamPlan, goal [3]float64) bool {
	if !mi.joining {
		return false
	}
	seconds := float64(m.tick-mi.joinFrom) * world.TickSeconds
	if flat(p.mover.Position, goal) <= stageBack-stageGather || seconds >= joinMost {
		mi.joining = false
		return false
	}
	if flat(p.mover.Position, plan.stage) > stageGather {
		return true
	}
	for _, e := range m.players {
		if e != p && !p.hostileTo(e) && e.hasBody && e.mover != nil && !m.combat.IsDead(e) && flat(e.mover.Position, p.mover.Position) <= stageGather {
			mi.joining = false
			return false
		}
	}
	return true
}

// keepsBehindTank reports whether the bot waits for its tank on the way in: early in a push, a part that does not go first, ahead of the living tank
// nearest the objective by keepBehind.
func (m *Match) keepsBehindTank(p *Player, goal [3]float64) bool {
	team := m.senseOf(p.team)
	if s := p.bot.skill(); s == nil || s.strafe == 0 {
		return false // level 1 does not wait for its tank
	}
	if !botTactics || team.side == sideDefend || !team.pushing || float64(m.tick-team.pushedAt)*world.TickSeconds > waveKeepUp {
		return false
	}
	class := classOf(p.hero.Name, p.hero.Role)
	if class == classFront || class == classFlank {
		return false
	}
	lead, found := math.Inf(1), false
	for _, e := range m.players {
		if e != p && !p.hostileTo(e) && e.hasBody && e.mover != nil && !m.combat.IsDead(e) && classOf(e.hero.Name, e.hero.Role) == classFront {
			lead, found = min(lead, flat(e.mover.Position, goal)), true
		}
	}
	if found && flat(p.mover.Position, goal) < lead-keepBehind {
		m.mindOf(p).keptBack = m.tick
		return true
	}
	return false
}

// stagePoint is where the bot's team gathers when it falls back, for a team that has one.
func (m *Match) stagePoint(p *Player) ([3]float64, bool) {
	team := m.senseOf(p.team)
	if !botTactics || team.plan == nil || team.side == sideDefend || !team.plan.hasStage {
		return [3]float64{}, false
	}
	return team.plan.stage, true
}

// stranded reports whether a filler stands under the map with no way back: far under its objective and off all the walkable set. The kill floors do not
// reach everything (MEASURED: a D.Va on Route 66 walked at y -151.8 for all of a match, a team a body short), so it gives its life up as a player would.
func (m *Match) stranded(p *Player, mi *botMind, objective [3]float64) bool {
	at := p.mover.Position
	grid := m.navigation()
	if grid == nil || at[1] >= objective[1]-strandBelow {
		mi.strandedAt = 0
		return false
	}
	if _, on := grid.Nearest(f32x3(at)); on {
		mi.strandedAt = 0
		return false
	}
	if mi.strandedAt == 0 {
		mi.strandedAt = m.tick
	}
	return float64(m.tick-mi.strandedAt)*world.TickSeconds >= strandMost
}

// lookWhileHolding turns a bot that holds its post to the point it watches, swaying a little to either side as a player checks an angle.
func (m *Match) lookWhileHolding(p *Player, c *commands.Command, look [3]float64) {
	s, mi := p.bot.skill(), m.mindOf(p)
	if s == nil || p.mover == nil || flat(p.mover.Position, look) < lookNear {
		return
	}
	if br := p.bot.brain; br != nil && br.target != 0 || mi.pressAim != nil {
		return
	}
	if sound, heard := m.heard(p); heard && flat(p.mover.Position, sound) >= lookNear {
		look = sound // gunfire it does not see: it looks where it came from, as a player turns to it (botevents.go)
		m.events.HeardTurn++
	}
	eye := p.mover.Position
	eye[1] += eyeHeight(p)
	yaw, pitch := wayAngles(eye, [3]float64{look[0], look[1] + spotEye, look[2]})
	yaw += lookSway * math.Sin(float64(m.tick)*world.TickSeconds*2*math.Pi/lookSwaySecs+float64(p.entity))
	dt := mi.turnTime(m.tick)
	nowYaw, nowPitch := float64(p.mover.Yaw)*2*math.Pi/65536, -float64(p.mover.Pitch)*2*math.Pi/65536
	yaw, pitch = skilledTurn(s, nowYaw, nowPitch, yaw, pitch, 0, 0, dt)
	c.Yaw, c.Pitch = commandAngles(yaw, pitch)
}

// botTactics is the team plans' switch: the simulator turns them off to compare (OW_SIM_NOTACTICS).
var botTactics = true

// botOnePost puts level 1 on the team plan's spots too (spotScoreBy, its angles 0), so that one system places every level: postFor
// (botrole.go) is then only the place a bot takes before its team has a plan. The simulator turns it off to compare (OW_SIM_OFF=posts).
var botOnePost = true
