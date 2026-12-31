// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/server"
)

// The command-driven run of the whole mission: four players with the story's heroes, on the map's own collision and navigation,
// from the match's start to the ending, by ordinary commands alone. Each player is a hand at the keyboard: it picks its hero
// on the hero select (the client's pick message), walks with the movement keys along a way it plans over the map's walkable
// voxels, turns with the mouse, fires at the units it sees, presses interact at the breach's prompt and walks to a downed
// teammate to raise him. Nothing is placed, healed, killed or written by the test.

// The hands' buttons (commands.Command.Buttons, the client's logical buttons as the server reads them).
const (
	handFire      = 0x01
	handSecondary = 0x02
	handInteract  = 0x04
	handJump      = 0x40
)

// The hands' walk.
const (
	handWaypoint = 0.7  // metres within which a waypoint on the same floor counts as passed
	handArrive   = 1.5  // metres from its goal where a hand stops walking
	handSight    = 35.0 // metres within which it fires at a unit it sees
	handStuck    = 124  // ticks with no handProgress metres walked before it jumps and plans its way again
	handProgress = 0.75 // metres of walk that count as progress
	handReplan   = 1.5  // metres the goal may move before the way is planned again
	handEdge     = 0.3  // metres a hand keeps off an edge beyond its body's radius
)

// hand is one player's hand: its goal, the way to it and how far along the walk is.
type hand struct {
	p        *Player
	goal     [3]float64
	way      [][3]float64
	planned  bool
	anchor   [3]float64 // where its walk last made progress from
	anchorAt int        // the tick it did
	down     bool       // the player was down at the last tick (for the run's log)
}

// drivenRun is the mission played by hands.
type drivenRun struct {
	t     *testing.T
	a     *bench
	hands []*hand
	tick  int
	// goalOf is where a hand walks now (the mission's place for its phase, or a downed teammate).
	goalOf func(h *hand, slot int) [3]float64
}

// TestARetributionIsWonByOrdinaryCommands plays the whole story on Normal by the hands' commands, from the hero select to the
// ending: the breach's prompt, the arming, every director of the route, the rendezvous, the hold and the boarding of the
// dropship, and the win the mode graph names.
func TestARetributionIsWonByOrdinaryCommands(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision and plays the whole mission")
	}
	r := newDrivenRun(t, guidname.CardRetributionStoryNormal)
	r.play()
}

func TestRetributionStagesTheHandsOnSafeGroundAtTheCanal(t *testing.T) {
	r := newDrivenRun(t, guidname.CardRetributionStoryNormal)
	r.selectHeroes()
	box, _ := routeStop(t, r.a.m, 461)
	at := r.stagingPoint(box)
	for slot := range r.hands {
		goal := handPosition(at, slot)
		if !handCanStand(r.a.m, goal) {
			t.Errorf("hand %d has no safe room to stand at %v", slot, goal)
		}
	}
}

func newDrivenRun(t *testing.T, card uint64) *drivenRun {
	t.Helper()
	r := newWatchedDrivenRun(t, card, nil)
	// This run checks gameplay. The outboxes still check creates and acknowledge the mode's create as they arrive.
	r.a.onTick = func() {
		for _, box := range r.a.boxes {
			clear(box.entities)
			clear(box.sent)
			box.entities = box.entities[:0]
			box.sent = box.sent[:0]
			box.reliable = box.reliable[:0]
			box.ticks = box.ticks[:0]
		}
	}
	return r
}

// newWatchedDrivenRun is newDrivenRun with watch, when not nil, called once the first player has joined, before he spawns
// (the snapshots' tape starts there, so that it sees every update the first player's client is sent).
func newWatchedDrivenRun(t *testing.T, card uint64, watch func(a *bench, first *Player)) *drivenRun {
	t.Helper()
	lib := gameModels(t)
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("Rialto (Retribution) is not hostable")
	}
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	if lib.NavigationNow(game.MapGUID) == nil {
		t.Fatal("Rialto (Retribution) has no navigation")
	}
	// the units' way searches and field answer on the tick that asked, so the run plays the same every time
	inlineOffTick = true
	t.Cleanup(func() { inlineOffTick = false })
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, card, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	r := &drivenRun{t: t, a: a}
	for i := range archives.StoryHeroes {
		p := a.join(uint64(i+1), fmt.Sprintf("P%d", i+1), 0)
		if i == 0 && watch != nil {
			watch(a, p)
		}
		a.spawn(p)
		r.hands = append(r.hands, &hand{p: p})
	}
	return r
}

func (r *drivenRun) play() {
	a, t := r.a, r.t
	r.selectHeroes()
	if a.m.baseWorld() == nil || a.m.navigation() == nil {
		t.Fatal("the map's collision or navigation did not load")
	}
	for _, h := range r.hands {
		if !h.p.hasBody {
			t.Fatalf("%s has no body at the play stage", h.p.name)
		}
	}
	place := archives.Rendezvous
	r.goalOf = func(h *hand, slot int) [3]float64 {
		for _, o := range r.hands {
			// a teammate down on safe ground is raised by standing by him; one down in a lethal volume (the canal) is not
			// walked into: the down graph 0x125E brings him back to his last safe ground by itself
			if o != h && o.p.hasBody && a.m.combat.IsDead(o.p) && a.m.safeGround(o.p.feet()) {
				return o.p.feet()
			}
		}
		if a.m.objectivePhase(a.m.waves) == archives.PhaseBreach {
			return place
		}
		return handPosition(place, slot)
	}
	t.Logf("players at %v %v %v %v", r.hands[0].p.feet(), r.hands[1].p.feet(), r.hands[2].p.feet(), r.hands[3].p.feet())

	place = breachPrompt
	r.until("the breach is placed", 180, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseArming })
	r.until("the breach goes off", 300, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseRendezvous })
	for _, index := range routeDirectors {
		start, done := routeStop(t, a.m, index)
		place = r.stagingPoint(start)
		r.until(fmt.Sprintf("director %d ends", index), 300, done)
		t.Logf("director %d done at %.0f s", index, a.now-1000)
	}
	place = archives.Rendezvous
	r.until("the rendezvous is reached", 180, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseHold })
	hold, _ := routeStop(t, a.m, holdDirector)
	place = r.stagingPoint(hold)
	r.until("the hold is survived", 600, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseDropship })
	place = archives.Extraction // the marker at the terrace's edge, where the ship comes
	r.until("the ship is down", 60, func() bool { return a.m.mode.Comp.Running(boardingGraph) != nil })
	place = aboard // the boarding box 0x1457 counts, not the marker beside it
	r.until("the players board", 180, func() bool { return a.m.over() })
	if team, named := a.m.wonBy(); !named || team != 0 {
		t.Fatalf("the mission ended without the players' win (%d, %v)", team, named)
	}
	t.Logf("won at %.0f s", a.now-1000)
	r.until("the ending comic begins", 40, func() bool { return a.m.mode.Comp.Running(archives.MovieGraph) != nil })
	r.until("the ending comic ends", 60, func() bool { return a.m.mode.Comp.Running(archives.MovieGraph) == nil })
	t.Logf("the ending comic ended at %.0f s", a.now-1000)
}

func (r *drivenRun) stagingPoint(box archives.Box) [3]float64 {
	return walkableInWhere(r.t, r.a.m, box, func(at [3]float64) bool {
		for slot := range r.hands {
			if !handCanStand(r.a.m, handPosition(at, slot)) {
				return false
			}
		}
		return true
	})
}

func handPosition(at [3]float64, slot int) [3]float64 {
	at[0] += float64(slot%2) * 1.5
	at[2] += float64(slot/2) * 1.5
	return at
}

func handCanStand(m *Match, at [3]float64) bool {
	const kneeHeight = 0.65
	g, ok := m.collisionWorld().Ground(at[0], at[2], at[1]+kneeHeight, at[1]-kneeHeight, collision.Mover)
	if !ok || g.Normal[1] < 0.6 || !m.bodySafeGround([3]float64{at[0], g.Y, at[2]}) {
		return false
	}
	grid := m.navigation()
	v, located := grid.LocateFloor(f32x3(at))
	return located && grid.Roomy(v, handArrive+handEdge)
}

// breachPrompt is where the breach's prompt (placeable 2580, 0x144E) is taken, on the mansion's lower floor.
var breachPrompt = [3]float64{-92.25, 1.75, -100.5}

// routeDirectors are the directors of the phase "Head to the Extraction Point", in the order the route meets their start areas,
// and holdDirector the one of "Survive Until Extraction" (DATA: the encounter's directors, docs/RETRIBUTION.md).
var routeDirectors = []int{1422, 1105, 472, 1668, 1606, 461, 834}

const holdDirector = 2195

// selectHeroes runs the match to its play stage, each player picking a story hero no teammate has on the hero select once the
// opening movie is over (bench.pickLineup sends the client's pick message).
func (r *drivenRun) selectHeroes() {
	r.a.runToPlay()
	r.a.run(1)
}

// until plays the hands until done, at most seconds; it fails the test with what each player and unit was doing otherwise.
func (r *drivenRun) until(what string, seconds float64, done func() bool) {
	a := r.a
	for end := a.now + seconds; a.now < end && !done() && !r.lost(); {
		r.step()
	}
	if done() {
		return
	}
	for slot, h := range r.hands {
		r.t.Logf("%s: at %v dead %v goal %v way %v", h.p.name, h.p.feet(), a.m.combat.IsDead(h.p), r.goalOf(h, slot), firstOf(h.way, 3))
	}
	for _, u := range madeFoes(a, 0) {
		r.t.Logf("unit %s at %v", u.Name(), a.unitFeet(u))
	}
	r.t.Fatalf("%s: not within %.0f s (phase %d, over %v, living units %d)", what, seconds, a.m.objectivePhase(a.m.waves), a.m.over(), livingUnits(a))
}

// lost reports whether the mission is over without the players' win.
func (r *drivenRun) lost() bool {
	team, named := r.a.m.wonBy()
	return r.a.m.over() && !(named && team == 0)
}

func firstOf(way [][3]float64, n int) [][3]float64 { return way[:min(n, len(way))] }

// step gives every hand's command for one tick and runs it.
func (r *drivenRun) step() {
	for slot, h := range r.hands {
		h.p.TakeCommands([]commands.Command{r.command(h, slot)})
	}
	r.a.run(0.016)
	r.tick++
	for _, h := range r.hands {
		if dead := r.a.m.combat.IsDead(h.p); dead != h.down {
			h.down = dead
			r.t.Logf("%.1f s: %s %s at %v (health %v)", r.a.now-1000, h.p.name, map[bool]string{true: "is down", false: "is up"}[dead],
				h.p.feet(), r.a.m.combat.VitalsOf(h.p).Total())
		}
	}
}

// command is the hand's command for this tick: the walk to its goal, the aim at the nearest unit it sees (else along the walk)
// and its buttons.
func (r *drivenRun) command(h *hand, slot int) commands.Command {
	a, p := r.a, h.p
	c := commands.Command{Frame: commandsOf(p) + 1, Subframe: commands.NoSubframe}
	if !p.hasBody || a.m.combat.IsDead(p) {
		return c
	}
	at := p.feet()
	next, walking := r.walk(h, r.goalOf(h, slot))
	look := next
	look[1] += eyeHeight(p)
	if unit, ok := r.nearestSeen(p); ok {
		look = unit
		c.Buttons |= fireButtonOf(p)
	}
	yaw, pitch := aimAt(eyeOf(p), look)
	c.Yaw, c.Pitch = wrapYaw(int(math.Round(yaw))), int(math.Round(pitch))
	if walking {
		throttle(yaw, &c, at, next)
		if r.tick-h.anchorAt > handStuck && r.tick%64 == 0 && !p.mover.Airborne() {
			c.Buttons |= handJump
		}
	}
	if a.m.objectivePhase(a.m.waves) == archives.PhaseBreach && p.bodyScript != nil && p.bodyScript.Comp.Running(breachPromptGraph) != nil && r.tick%32 < 4 {
		c.Buttons |= handInteract
	}
	return c
}

// breachPromptGraph is the graph the breach's prompt runs on a player's body while he may place the device (0x144F).
const breachPromptGraph = 0x144F

// fireButtonOf is the button that fires the hero's damaging weapon: Moira's damage is her secondary, every other story hero's
// his primary.
func fireButtonOf(p *Player) int {
	if p.hero.GUID == guidname.HeroMoira {
		return handSecondary
	}
	return handFire
}

// nearestSeen is the chest of the nearest living unit within handSight that the player sees.
func (r *drivenRun) nearestSeen(p *Player) ([3]float64, bool) {
	a := r.a
	best, found := handSight, false
	var chest [3]float64
	for _, u := range madeFoes(a, p.team) {
		c := madeChest(a, u)
		if d := unitDist(eyeOf(p), c); d < best && a.m.clearLine(eyeOf(p), c, d) {
			best, chest, found = d, c, true
		}
	}
	return chest, found
}

// walk is the waypoint the hand walks to now and whether it walks: it plans its way when it has none, its goal moved, or it
// made no progress for handStuck ticks.
func (r *drivenRun) walk(h *hand, goal [3]float64) ([3]float64, bool) {
	at := h.p.feet()
	if across(at, goal) < handArrive && sameFloor(at, goal) {
		h.anchor, h.anchorAt = at, r.tick
		return goal, false
	}
	if unitDist(h.anchor, at) > handProgress || h.anchorAt == 0 {
		h.anchor, h.anchorAt = at, r.tick
	}
	stuck := r.tick-h.anchorAt > handStuck && (r.tick-h.anchorAt)%handStuck == 0
	if (!h.planned || unitDist(h.goal, goal) > handReplan || stuck) && !h.p.mover.Airborne() {
		h.way, h.goal, h.planned = r.plan(h, at, goal), goal, true
	}
	for len(h.way) > 1 && across(at, h.way[0]) < handWaypoint && sameFloor(at, h.way[0]) {
		h.way = h.way[1:]
	}
	if len(h.way) == 0 {
		return goal, true
	}
	return h.way[0], true
}

// closedDoors are what a hand walks round that the map's walkable voxels do not know of: what the server's walkers keep off
// (Match.pathCuts), the arrival props that still stand among them (0xF65's doors and windows the units come through, closed until a
// unit kicks one open: the quay's door 1328 at 1.9, -62 stood across the hands' way to the bridge).
func closedDoors(m *Match) []nav.Box { return m.pathCuts() }

// plan is the hand's way to its goal over the map's walkable voxels, keeping its body's radius and handEdge off an edge (the
// canal's quays) and round the closed doors. It never jumps up a ledge: a jump took the hands onto the upper balcony over the
// atrium, which the walkable voxels join to the floor under it only by drops over its balustrade (map object 745, 1 m high, which
// no step takes and the voxels do not know of), and they stood at it for good.
func (r *drivenRun) plan(h *hand, at, goal [3]float64) [][3]float64 {
	a := r.a
	body, _ := a.m.deps.Movers.Find(h.p.ownBodyGUID(), a.m.deps.Log)
	f := floor{w: a.m.collisionWorld(), nav: a.m.navigation(), radius: body.StandRadius + handEdge, doors: closedDoors(a.m),
		made: a.m.madeWallRay, madeNear: a.m.madeNearBox, voxels: true}
	to := goal
	if _, walkable := f.nav.Nearest(f32x3(goal)); !walkable { // in the ship, off the terrace's edge: from the marker straight in
		to = archives.Extraction
	}
	way, ok := f.Way(at, to)
	if !ok || len(way) == 0 {
		return [][3]float64{goal}
	}
	if to != goal {
		way = append(way, goal)
	}
	return way
}
