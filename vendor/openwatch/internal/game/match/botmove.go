// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// The abilities a filler gets about with. Which hero has which, with its buttons and reach, is data (bot_heroes.json, "move"); no code here
// names a hero. All of them serve the walk the filler is on (botDrive): a hook and a gate are for a place further along its way that it sees
// and that is much nearer straight than on foot, the ball for a long stretch with no enemy near.

const (
	moveHook = iota + 1 // Widowmaker's: thrown under a ledge, it pulls her up
	moveGate            // Symmetra's: an exit where she looks, an entrance at her feet
	moveBall            // Wrecking Ball's: a form that rolls, with a claw that swings it and a slam from the air
)

var moveKinds = map[string]int{"hook": moveHook, "gate": moveGate, "ball": moveBall}

type botMove struct {
	kind         int
	button       int
	place, enter int     // a gate: the button that places it and the one that goes through
	claw, slam   int     // a ball: its claw and its slam
	form         int     // a ball: the body variable that is set while it is one
	reach        float64 // metres the hook, the exit or the claw goes
	rise         float64 // metres a hook's ledge is over its feet at least
	saves        float64 // metres of walking it must save; a ball: metres of way ahead at least
	every        int     // ticks between two
}

type botMoveFile struct {
	Kind   string  `json:"kind"`
	Button string  `json:"button"`
	Place  string  `json:"place"`
	Enter  string  `json:"enter"`
	Claw   string  `json:"claw"`
	Slam   string  `json:"slam"`
	Form   int     `json:"form"`
	Reach  float64 `json:"reach"`
	Rise   float64 `json:"rise"`
	Saves  float64 `json:"saves"`
	Every  float64 `json:"every"`
}

var heroMoves map[string]*botMove

func (f *botMoveFile) move() (*botMove, error) {
	mv := &botMove{kind: moveKinds[f.Kind], form: f.Form, reach: f.Reach, rise: f.Rise, saves: f.Saves, every: int(f.Every / world.TickSeconds)}
	type need struct {
		name string
		to   *int
	}
	needs := []need{{f.Button, &mv.button}}
	switch mv.kind {
	case moveHook:
	case moveGate:
		needs = append(needs, need{f.Place, &mv.place}, need{f.Enter, &mv.enter})
	case moveBall:
		needs = append(needs, need{f.Claw, &mv.claw}, need{f.Slam, &mv.slam})
		if mv.form == 0 {
			return nil, fmt.Errorf("move: a ball with no form")
		}
	default:
		return nil, fmt.Errorf("move: kind %q", f.Kind)
	}
	for _, n := range needs {
		b, ok := botButtons[n.name]
		if !ok {
			return nil, fmt.Errorf("move: button %q", n.name)
		}
		*n.to = b
	}
	if mv.reach <= 0 || mv.saves <= 0 || mv.every <= 0 {
		return nil, fmt.Errorf("move: reach %v, saves %v, every %v", mv.reach, mv.saves, f.Every)
	}
	return mv, nil
}

// What a filler is at with its move.
const (
	moveNone   = iota
	moveAims   // it turns to the place
	movePulls  // the hook has it, or is on its way
	moveEnters // it walks into the gate
	moveSwings // the claw holds
)

// moveState is a filler's use of its move.
type moveState struct {
	phase       int
	body        uint32     // whose
	at          [3]float64 // what it aims at: under the ledge, the exit's place, the claw's hold
	to          [3]float64 // where it wants to be
	last        [3]float64 // where it stood a tick before
	since, next int        // the tick the phase began, and the tick of its next look
	pressed     bool       // the slam's button since it left the ground
	dive        int        // the tick from which it may dive again
	gate        uint32     // the entrance it goes into
	enter       int        // the button that goes through it
}

// botGate is a gate a team mate may take.
type botGate struct {
	entrance uint32
	at, exit [3]float64
	enter    int
}

const (
	moveLook     = 16    // ticks between looks for a place to go
	moveSample   = 1.5   // metres between the places of the way it looks at
	moveOff      = 0.015 // radians off its place its aim may be when it presses: 0.3 m at 20 m
	moveAimMost  = 93    // ticks (1.5 s) it turns at most
	hookMost     = 155   // ticks (2.5 s) a pull takes at most
	hookSlack    = 93    // ticks the throw and the pull have to get it off the floor: MEASURED, the pull begins 40 ticks after the press
	hookUnder    = 0.6   // metres under a ledge's edge it aims
	gatePreview  = 25    // ticks the gate's preview is up at least before it places it
	gateMost     = 434   // ticks (7 s) it takes to go through at most, with the time a gate builds
	gateMade     = 124   // ticks (2 s) after the press by when the gate is there
	gateNear     = 6.0   // metres from an entrance a team mate may be to take it
	gateOn       = 1.6   // metres from its middle where it presses
	gateJump     = 2.5   // metres of one tick that are the way through
	gateMate     = 155   // ticks a team mate tries to go through one that stands
	ballFoe      = 16.0  // metres from an enemy it sees where it leaves the ball
	ballSettle   = 31    // ticks after a press of the form's button before the next
	clawEvery    = 310   // ticks between claws
	clawNear     = 11.0  // metres to a hold at least
	clawLow      = 1.5   // metres over its eye a hold is at least
	clawOff      = 5.0   // metres from the hold, on the ground, where it lets go
	clawMost     = 74    // ticks it holds at most
	slamOver     = 3.7   // metres over the floor a slam needs: the graph's own ray is 3.5 from 0.25 over the feet
	slamNear     = 7.0   // metres from an enemy, on the ground
	diveFar      = 14.0  // metres on the ground to an enemy below it that it rolls off an edge for
	diveEvery    = 620   // ticks between two: the slam's cooldown of 10 s
	slamDrop     = 14.0  // metres under it the floor is looked for
	moveChest    = 1.0   // metres over a place its middle is
	moveEdgeStep = 0.4   // metres of each step to a ledge's edge
)

// travel gets a filler along its way with its hero's move, after its walk (drive) has the command.
func (m *Match) travel(p *Player, c *commands.Command, tick int) {
	s := p.bot.skill()
	mi := p.bot.mind
	if s == nil || mi == nil {
		return
	}
	st, mv := &mi.travel, heroMoves[p.hero.Name]
	if !p.hasBody || p.mover == nil || p.bodyScript == nil || st.body != p.body {
		*st = moveState{body: p.body} // another life, or another hero
	}
	if !p.hasBody || p.mover == nil || p.bodyScript == nil || m.combat.IsDead(p) || !m.fillerMayFight(p) || mi.steer != nil || p.driven() != nil {
		st.phase = moveNone
		return
	}
	switch st.phase {
	case moveAims:
		m.moveAim(p, mv, c, s, tick)
		return
	case movePulls:
		m.movePull(p, mv, c, s, tick)
		return
	case moveEnters:
		m.moveEnter(p, c, tick)
		return
	}
	if mv != nil && mv.kind == moveBall {
		m.ball(p, mv, c, s, tick)
		return
	}
	d := p.bot.walk(tick)
	busy := tick < mi.pressUntil || mi.combo != nil || p.mover.Airborne() || m.seesTarget(p)
	if tick < st.next || busy || d == nil || d.paused || d.waiting || len(d.way) == 0 {
		return
	}
	st.next = tick + moveLook
	if g := m.gateAhead(p, d); g != nil {
		*st = moveState{body: p.body, phase: moveEnters, at: g.at, to: g.exit, last: p.mover.Position, since: tick - gateMost + gateMate, gate: g.entrance, enter: g.enter}
		return
	}
	if mv == nil {
		return
	}
	if at, to, ok := m.shortcut(p, mv, d); ok {
		*st = moveState{body: p.body, phase: moveAims, at: at, to: to, last: p.mover.Position, since: tick}
	}
}

func (m *Match) seesTarget(p *Player) bool {
	br := p.bot.brain
	return br != nil && br.target != 0 && p.bot.mind != nil && p.bot.mind.visible
}

// along calls f with the places of the rest of the walk's way and how far it is on foot to each, until f answers false.
func (d *botDrive) along(at [3]float64, f func(place [3]float64, walked float64) bool) {
	walked := 0.0
	for _, to := range d.way[min(d.next, len(d.way)):] {
		far := unitDist(at, to)
		for gone := moveSample; gone < far; gone += moveSample {
			t := gone / far
			if !f([3]float64{at[0] + (to[0]-at[0])*t, at[1] + (to[1]-at[1])*t, at[2] + (to[2]-at[2])*t}, walked+gone) {
				return
			}
		}
		if walked += far; !f(to, walked) {
			return
		}
		at = to
	}
}

// shortcut is the place furthest along the way that the move takes the filler to, with what to aim at for it.
func (m *Match) shortcut(p *Player, mv *botMove, d *botDrive) (aim, to [3]float64, ok bool) {
	w := m.baseWorld()
	if w == nil {
		return aim, to, false
	}
	f, at := floor{w: w}, p.mover.Position
	eye := [3]float64{at[0], at[1] + eyeHeight(p), at[2]}
	d.along(at, func(place [3]float64, walked float64) bool {
		if walked-unitDist(at, place) < mv.saves || unitDist(eye, place) > mv.reach || m.inHostileRoom(p.team, place) {
			return true
		}
		look := place
		if mv.kind == moveHook {
			if place[1]-at[1] < mv.rise {
				return true
			}
			edge, found := ledgeTo(f, place, at)
			if !found {
				return true
			}
			look = [3]float64{edge[0], edge[1] - hookUnder, edge[2]}
		}
		if m.meets(eye, look, mv.reach) {
			aim, to, ok = look, place, true
		}
		return true
	})
	return aim, to, ok
}

// ledgeTo is the edge of a place's floor on the side of a body under it.
func ledgeTo(f floor, place, from [3]float64) ([3]float64, bool) {
	far := flat(place, from)
	if far < 1 {
		return place, false
	}
	dx, dz := (from[0]-place[0])/far, (from[2]-place[2])/far
	last := place
	for gone := moveEdgeStep; gone < far; gone += moveEdgeStep {
		next := [3]float64{place[0] + dx*gone, last[1], place[2] + dz*gone}
		y, ok := f.Ground(next[0], next[2], last[1]+moveChest, last[1]-moveChest)
		if !ok {
			return last, true
		}
		next[1] = y
		last = next
	}
	return place, false
}

// meets reports whether a ray from the eye through a place first meets the world there.
func (m *Match) meets(eye, place [3]float64, reach float64) bool {
	w := m.combatCollision()
	far := unitDist(eye, place)
	if w == nil || far < 1 {
		return false
	}
	way := [3]float64{(place[0] - eye[0]) / far, (place[1] - eye[1]) / far, (place[2] - eye[2]) / far}
	hit, ok := combat.RayWorldIn(w, eye, way, reach, m.deps.castCategory(m.deps.Names.SightFilter()))
	return ok && math.Abs(hit-far) < 1
}

// moveAim turns to the place and presses there. A gate's preview is up while it turns.
func (m *Match) moveAim(p *Player, mv *botMove, c *commands.Command, s *botSkill, tick int) {
	st := &p.bot.mind.travel
	held := tick - st.since
	c.Buttons, c.Forward, c.Right = 0, 0, 0
	off := m.turnTo(p, c, s, st.at)
	if mv.kind == moveGate && held < tacticTap {
		c.Buttons = mv.button
		return
	}
	if held > moveAimMost || m.seesTarget(p) {
		st.phase, st.next = moveNone, tick+mv.every/4
		if mv.kind == moveGate {
			c.Buttons = commands.Secondary // puts the preview away
		}
		return
	}
	if off > moveOff || mv.kind == moveGate && held < gatePreview {
		return
	}
	p.bot.mind.note("move begins")
	st.since, st.next = tick, tick+mv.every
	if mv.kind == moveHook {
		st.phase, c.Buttons = movePulls, mv.button
		return
	}
	st.phase, c.Buttons, st.enter = moveEnters, mv.place, mv.enter
}

// movePull goes with the hook: at the wall, and on over the ledge.
func (m *Match) movePull(p *Player, mv *botMove, c *commands.Command, s *botSkill, tick int) {
	st := &p.bot.mind.travel
	held := tick - st.since
	c.Buttons, c.Forward, c.Right = 0, 127, 0
	look := [3]float64{st.to[0], st.at[1], st.to[2]}
	if held < tacticTap {
		c.Buttons, c.Forward, look = mv.button, 0, st.at // the throw reads the aim of its own ticks
	}
	m.turnTo(p, c, s, look)
	up := p.mover.Position[1] >= st.to[1]-floorApart/2
	if up && !p.mover.Airborne() || held > hookMost || held > hookSlack && !p.mover.Airborne() {
		if up {
			p.bot.mind.note("move there")
		}
		st.phase, p.bot.drive, p.bot.graphWalk.drive = moveNone, nil, nil // it is somewhere else: another way from there
	}
}

// turnTo turns the command's aim to a place, as fast as the filler turns, and answers how far off it still is.
func (m *Match) turnTo(p *Player, c *commands.Command, s *botSkill, place [3]float64) float64 {
	mi, at := p.bot.mind, p.mover.Position
	wantYaw, wantPitch := wayAngles([3]float64{at[0], at[1] + eyeHeight(p), at[2]}, place)
	dt := mi.turnTime(m.tick)
	yaw, pitch := skilledTurn(s, float64(p.mover.Yaw)*2*math.Pi/65536, -float64(p.mover.Pitch)*2*math.Pi/65536, wantYaw, wantPitch, 0, 0, dt)
	c.Yaw, c.Pitch = commandAngles(yaw, pitch)
	return math.Hypot(math.Remainder(wantYaw-yaw, 2*math.Pi), wantPitch-pitch)
}

// moveEnter waits for the gate, walks onto it and goes through. The one that placed it tells the team of it once it was through.
func (m *Match) moveEnter(p *Player, c *commands.Command, tick int) {
	st := &p.bot.mind.travel
	at := p.mover.Position
	c.Buttons = 0
	last := st.last
	st.last = at
	if unitDist(at, last) > gateJump {
		p.bot.mind.note("move there")
		if m.gateStands(st.gate) {
			team := m.senseOf(p.team)
			gates := team.gates[:0]
			for _, g := range team.gates {
				if g.entrance != st.gate && m.gateStands(g.entrance) {
					gates = append(gates, g)
				}
			}
			team.gates = append(gates, botGate{entrance: st.gate, at: st.at, exit: at, enter: st.enter})
		}
		st.phase, p.bot.drive, p.bot.graphWalk.drive = moveNone, nil, nil
		return
	}
	if tick-st.since > gateMost || st.gate == 0 && tick-st.since > gateMade || m.seesTarget(p) || st.gate != 0 && !m.gateStands(st.gate) {
		st.phase, st.next = moveNone, max(st.next, tick+gateMost)
		return
	}
	if st.gate == 0 { // its own, not made yet
		c.Forward, c.Right = 0, 0
		if tick-st.since < tacticTap {
			c.Buttons = heroMoves[p.hero.Name].place
			return
		}
		for _, e := range m.made.Entities() {
			if (e.Master == p.entity || e.Master == p.body) && !e.Died() && unitDist(at, ballVector(e.Position)) < 3 {
				st.gate, st.at = e.ID, ballVector(e.Position)
			}
		}
		return
	}
	far := flat(at, st.at)
	if far > gateOn/2 {
		yaw := float64(c.Yaw) * 2 * math.Pi / 65536
		c.Forward, c.Right = walkAxes(st.at[0]-at[0], st.at[2]-at[2], math.Sin(yaw), math.Cos(yaw), 127)
	} else {
		c.Forward, c.Right = 0, 0
	}
	if far <= gateOn && tick%(tacticTap+pressGap) < tacticTap {
		c.Buttons = st.enter
	}
}

func (m *Match) gateStands(entrance uint32) bool {
	if m.made == nil {
		return false
	}
	e := m.made.Get(entrance)
	return e != nil && !e.Died()
}

// walksTo reports whether nothing stands between a filler and a place near it.
func (m *Match) walksTo(p *Player, to [3]float64) bool {
	at, w := p.mover.Position, m.baseWorld()
	far := flat(at, to)
	if w == nil || far < 0.1 {
		return w != nil
	}
	_, wall := (floor{w: w}).Wall(at[0], at[1]+moveChest, at[2], (to[0]-at[0])/far, (to[2]-at[2])/far, far)
	return !wall
}

// gateAhead is a gate of the team's near the filler whose exit is on its way and saves it a walk; nil for none.
func (m *Match) gateAhead(p *Player, d *botDrive) *botGate {
	if p.team < 0 || p.team > 1 || m.maps.FreeForAll {
		return nil
	}
	gates := m.senses[p.team].gates
	for i := range gates {
		g := &gates[i]
		near := unitDist(p.mover.Position, g.at)
		if near > gateNear || !m.gateStands(g.entrance) || !sameFloor(p.mover.Position, g.at) || !m.walksTo(p, g.at) {
			continue
		}
		saves := false
		d.along(p.mover.Position, func(place [3]float64, walked float64) bool {
			saves = unitDist(place, g.exit) < moveSample*2 && walked-near > gateNear*2
			return !saves
		})
		if saves {
			return g
		}
	}
	return nil
}

// ball rolls a long way with no enemy near, throws the claw at a wall ahead for its speed, and slams from the air onto an enemy.
func (m *Match) ball(p *Player, mv *botMove, c *commands.Command, s *botSkill, tick int) {
	mi, d := p.bot.mind, p.bot.walk(tick)
	st := &mi.travel
	v := p.bodyScript.Comp.EntityVar(mv.form, false)
	rolls := v != nil && expr.Truthy(v.Value())
	at := p.mover.Position
	foe := math.Inf(1) // to the nearest enemy it sees
	if br := p.bot.brain; m.seesTarget(p) {
		if facts, ok := (searchWorld{m}).Facts(br.target); ok {
			foe = flat(at, facts.Position)
		}
	}
	ahead := 0.0
	if d != nil && !d.paused && !d.waiting && len(d.way) > 0 && (c.Forward != 0 || c.Right != 0) {
		d.along(at, func(_ [3]float64, walked float64) bool { ahead = walked; return walked < mv.saves })
	}
	if rolls && p.mover.Airborne() && m.slams(p) {
		if !st.pressed {
			mi.note("move slam")
		}
		st.phase, st.pressed, st.dive = moveNone, true, tick+diveEvery
		c.Buttons = mv.slam
		return
	}
	if !p.mover.Airborne() {
		st.pressed = false
	}
	under, dives := m.divesAt(p, tick >= st.dive)
	if st.phase == moveSwings {
		c.Buttons, c.Forward, c.Right = mv.claw, 127, 0
		m.turnTo(p, c, s, st.at)
		if flat(at, st.at) < clawOff || tick-st.since > clawMost || !rolls && tick-st.since > ballSettle {
			st.phase, c.Buttons = moveNone, 0
			p.bot.mind.note("move swung")
		}
		return
	}
	if tick < mi.pressUntil {
		return
	}
	if rolls {
		c.Buttons &^= commands.Fire | commands.Secondary // a shot takes it out of the ball
	}
	if dives && rolls {
		c.Buttons, c.Right, c.Forward = 0, 0, 127
		c.Yaw, c.Pitch = wayYaw(under[0]-at[0], under[2]-at[2]), 0
		return
	}
	want := dives || rolls && foe > ballFoe && !(d == nil || d.paused) || !rolls && ahead >= mv.saves && foe > ballFoe*1.5
	if want != rolls && !p.mover.Airborne() {
		if tick >= st.since+ballSettle {
			st.since = tick
			if want {
				p.bot.mind.note("move roll")
			}
		}
		if tick < st.since+tacticTap {
			c.Buttons = mv.button
		}
		return
	}
	if !rolls || tick < st.next || foe <= mv.reach || ahead < mv.saves || p.mover.Airborne() {
		return
	}
	st.next = tick + moveLook
	if hold, ok := m.clawHold(p, mv, d); ok {
		st.phase, st.at, st.since, st.next = moveSwings, hold, tick, tick+clawEvery
	}
}

// divesAt is an enemy it sees far enough below it, with floor to land on all the way, for it to roll off its edge and slam.
func (m *Match) divesAt(p *Player, ready bool) ([3]float64, bool) {
	w := m.baseWorld()
	if !ready || w == nil || !m.seesTarget(p) {
		return [3]float64{}, false
	}
	facts, ok := searchWorld{m}.Facts(p.bot.brain.target)
	at, to := p.mover.Position, facts.Position
	far := flat(at, to)
	if !ok || at[1]-to[1] < slamOver || at[1]-to[1] > slamDrop || far > diveFar || far < 1 {
		return to, false
	}
	for gone := moveChest; gone < far; gone += moveChest {
		x, z := at[0]+(to[0]-at[0])*gone/far, at[2]+(to[2]-at[2])*gone/far
		y, floors := (floor{w: w}).Ground(x, z, at[1]+moveChest, at[1]-slamDrop)
		if place := [3]float64{x, y, z}; !floors || !m.safeGround(place) || m.inHostileRoom(p.team, place) {
			return to, false
		}
	}
	return to, m.walksTo(p, to)
}

// slams reports whether a slam now would come down on an enemy.
func (m *Match) slams(p *Player) bool {
	w := m.baseWorld()
	at := p.mover.Position
	if w == nil {
		return false
	}
	if y, ok := (floor{w: w}).Ground(at[0], at[2], at[1], at[1]-slamDrop); !ok || at[1]-y < slamOver {
		return false
	}
	for _, e := range m.players {
		if p.hostileTo(e) && e.hasBody && e.mover != nil && !m.combat.IsDead(e) && flat(at, e.mover.Position) <= slamNear &&
			e.mover.Position[1] < at[1] && at[1]-e.mover.Position[1] < slamDrop {
			return true
		}
	}
	return false
}

// clawHold is a wall over the way ahead to swing at: the way has to go straight to under it.
func (m *Match) clawHold(p *Player, mv *botMove, d *botDrive) ([3]float64, bool) {
	w, at := m.combatCollision(), p.mover.Position
	to := d.way[d.next]
	far := flat(at, to)
	if w == nil || far < clawNear || math.Abs(to[1]-at[1]) > floorApart {
		return at, false
	}
	eye := [3]float64{at[0], at[1] + eyeHeight(p), at[2]}
	dx, dz := (to[0]-at[0])/far, (to[2]-at[2])/far
	for _, pitch := range [...]float64{0.6, 0.45, 0.3, 0.15} {
		sin, cos := math.Sincos(pitch)
		hit, ok := combat.RayWorldIn(w, eye, [3]float64{dx * cos, sin, dz * cos}, mv.reach, m.deps.castCategory(m.deps.Names.SightFilter()))
		if ok && hit*cos >= clawNear && hit*cos <= far+clawOff && hit*sin >= clawLow {
			return [3]float64{eye[0] + dx*cos*hit, eye[1] + sin*hit, eye[2] + dz*cos*hit}, true
		}
	}
	return at, false
}
