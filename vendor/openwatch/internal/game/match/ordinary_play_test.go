// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
)

// The ordinary play of a mission: four players, each a hand at the keyboard, from the hero select to the end, by the commands a
// client sends and nothing else. The test heals no one, moves no one, kills nothing and writes no variable; the mission is won or
// lost by what the server does with those commands.
//
// What the hands know, and how it stands against what a player is shown (the test's honesty):
// - Where to go: the place of every objective marker the server runs for the client's HUD, the active TrackTargets states of the
// graphs of the mode and of the map's objects that lead to a presenter or play a script on the players they track (the go-to
// task 0x127A n11's m_posEntity drives its client-only presenter n23, the marker a player sees; the breach's prompt 0x144E n0
// plays 0x144F). The hands read the state from the server's own instance, not from the bytes the client is sent; a marker the
// server runs and never sends would still guide them. If no TrackTargets marker is available, they use the mode's shared
// objective target, #7595, as authored by the mission's objective graphs and replicated to the client. They do not
// interpret other world bindings. With several markers they walk to the one nearest the first player. With none: to
// the nearest living unit a hand sees within ordinaryFight, else beside the nearest object the map
// turns along its route within ordinaryPayload, unless it stood still ordinaryStill seconds with the team nearby. The
// hands use object route metadata to guess which object is the payload; a gate can also have a route. With neither a
// visible foe nor a payload, they seek the nearest living unit through walls, or hold where they last went. The hands
// never read a director's stage, a count or a wave.
// - The map: they plan their walk over the map's walkable voxels, as a player who knows the map walks it (drivenRun.plan), and
// each time they make no progress toward their goal for handStuck ticks they keep the waypoint they were short of out of their
// later ways and plan by the other search (ordinaryPlan), as a player learns which rail he cannot pass.
// - Whom to shoot: the nearest living unit of the other team whose chest they have a clear line to within handSight. They know
// where every unit is (the server's list), then keep to the ones a line of sight reaches; a player sees only what his client
// draws.
// - When to press interact: whenever they stand within ordinaryPress of a marker, a tap every half second, as a player presses
// the key at a prompt. They do not read the prompt.
// - A downed teammate: they walk to him when a checked route reaches him, then stand by him.
// - Abilities: none but the damaging weapon (Moira's secondary, every other hero's primary). Mercy holds her staff's primary on the
// most hurt teammate in sight instead; Reinhardt swings his hammer at the unit he aims at whatever its distance. No ultimate,
// no movement ability, no reload key (a weapon reloads by its own graph when empty).
// - Timing: they act on every tick (60 a second), with no reaction time and perfect aim at a unit's chest.
//
// Whose fault a stop is: a stop where the hands stand at the marker, alive, and the mission waits for something the data says a
// player's presence, press or kill gives, is the server's; a stop where they never reach the marker, or reach none, is first
// looked at as the hands'.

// ordinaryPress is how near a marker a hand presses interact.
const ordinaryPress = 3.0

// ordinaryPayload is how near the team a routed object (a payload) must stand for the hands to walk beside it when no marker shows.
const ordinaryPayload = 80.0

// ordinaryFight is how near the team a living unit draws the hands to it before a payload when no marker shows.
const ordinaryFight = 40.0

// ordinaryReplan is how many ticks a hand walks its way before it plans again for a goal that moved (a unit it hunts): a search
// that finds no way goes over the whole walkable set, and one on every tick held a run at a crawl.
const ordinaryReplan = 30

// ordinaryAvoid is how many of the waypoints it was stuck short of a hand keeps out of its ways.
const ordinaryAvoid = 6

// ordinaryStill is how long a routed object stands still with the team beside it before the hands no longer take it for a payload.
const ordinaryStill = 20.0

// ordinaryStall is how long the run goes on with neither the mission's stage nor its markers changing before it stops and says
// where it stands.
const ordinaryStall = 240.0

// trackTargetsClass is the class of the state that drives a marker on the client's HUD (its m_posEntity).
const trackTargetsClass = "STUStatescriptStateTrackTargets"

// sharedObjectiveMarker is the mode entity's objective target replicated to the client. For example, Uprising's hack
// director 0xD48 n21, n22 and n23 publish their active terminal here.
const sharedObjectiveMarker = 7595

// ordinaryMission is a mission the hands play.
type ordinaryMission struct {
	name          string
	mapGUID, mode uint64
	hostName      string
	card          uint64
	// stage is the mission's stage for the run's log alone (the hands never read it).
	stage func(a *bench) int
}

var (
	ordinaryStorm = ordinaryMission{name: "Storm Rising", mapGUID: guidname.MapHavanaStormRising, mode: guidname.ModeStormRising,
		hostName: "Storm Rising", card: guidname.CardStormRisingStoryNormal, stage: func(a *bench) int { return a.stormCard() }}
	ordinaryUprising = ordinaryMission{name: "Uprising", mapGUID: guidname.MapKingsRowArchives, mode: guidname.ModeUprising,
		hostName: "Uprising", card: guidname.CardUprisingStoryNormal, stage: func(a *bench) int { return a.uprisingStep() }}
)

// shownMarker is a target for the client's HUD from either TrackTargets or the mode's shared objective target.
type shownMarker struct {
	graph, node int
	at          [3]float64
	shared      bool
}

func (s shownMarker) String() string {
	if s.shared {
		return fmt.Sprintf("objective #%d at (%.1f, %.1f, %.1f)", sharedObjectiveMarker, s.at[0], s.at[1], s.at[2])
	}
	return fmt.Sprintf("0x%X n%d at (%.1f, %.1f, %.1f)", s.graph, s.node, s.at[0], s.at[1], s.at[2])
}

// ordinaryRun is a mission played by the hands.
type ordinaryRun struct {
	*drivenRun
	mission ordinaryMission
	goal    [3]float64 // the marker the team walks to now
	hasGoal bool
	shown   []shownMarker
	hunting bool // no marker shows: the team walks to the nearest living unit
	payload bool // no marker shows: the team walks beside a routed object
	// searches counts each hand's times stuck: an odd count plans by the checked search (ordinaryPlan)
	searches map[*hand]int
	nearest  map[*hand]float64   // how near each hand has come to its goal since the goal was set
	avoid    map[*hand][]nav.Box // the waypoints each hand was stuck short of, the last ordinaryAvoid
	replanAt map[*hand]int       // the tick before which a hand does not plan again for a goal that moved
	watched  map[*mapobjs.Runner]*routedWatch
	revives  map[[2]*hand]ordinaryReviveRoute
}

// newOrdinaryRun is the mission on its card with four players of team 0 on the map's collision and navigation, the script random
// stream seeded and the units' way searches answered on the tick that asked, so the run plays the same every time.
func newOrdinaryRun(t *testing.T, mission ordinaryMission) *ordinaryRun {
	t.Helper()
	if testing.Short() {
		t.Skip("reads the map's collision and plays the whole mission")
	}
	if os.Getenv("OPENWATCH_TEST_GAME") == "" {
		t.Skip("set OPENWATCH_TEST_GAME to the client's executable: the run reads its weapons and models")
	}
	t.Setenv("OW_CLIENT_EXE", os.Getenv("OPENWATCH_TEST_GAME"))
	game, ok := testDeps(t).Maps.Find(mission.mapGUID, mission.mode, mission.hostName, false, []int{4})
	if !ok {
		t.Fatalf("the data cannot host %s", mission.name)
	}
	lib := gameModels(t)
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	if lib.NavigationNow(game.MapGUID) == nil {
		t.Fatalf("%s has no navigation", mission.name)
	}
	inlineOffTick = true
	t.Cleanup(func() { inlineOffTick = false })
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Rand = expr.NewRand(1)
	deps.Collision = lib
	a.m = New(&deps, game, mission.card, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	r := &ordinaryRun{drivenRun: &drivenRun{t: t, a: a}, mission: mission, searches: map[*hand]int{}, nearest: map[*hand]float64{}, avoid: map[*hand][]nav.Box{}, replanAt: map[*hand]int{}, watched: map[*mapobjs.Runner]*routedWatch{}}
	for i := range 4 {
		p := a.join(uint64(i+1), fmt.Sprintf("P%d", i+1), 0)
		a.spawn(p)
		r.hands = append(r.hands, &hand{p: p})
	}
	r.goalOf = r.handGoal
	return r
}

// toPlay runs the match to its play stage: every player holds the skip while a movie plays (the vote is the team's), then each
// picks on the hero select a hero of the mission no teammate has (bench.pickLineup sends the client's pick message).
func (r *ordinaryRun) toPlay() {
	a := r.a
	for waited := 0.0; a.m.stage() < a.m.playStage(); waited += 0.5 {
		if waited > 200 {
			r.t.Fatalf("%s: the mode graph is at stage %d 200 s in", r.mission.name, a.m.stage())
		}
		if a.m.mode.Comp.Running(0x13A6) != nil || a.m.mode.Comp.Running(archives.MovieGraph) != nil {
			for range 30 {
				for _, h := range r.hands {
					h.p.TakeCommands([]commands.Command{{Frame: commandsOf(h.p) + 1, Subframe: commands.NoSubframe, Buttons: skipButton}})
				}
				a.step()
			}
			continue
		}
		a.pickLineup()
		a.run(0.5)
	}
	a.run(1)
	for _, h := range r.hands {
		if !h.p.hasBody {
			r.t.Fatalf("%s has no body at the play stage", h.p.name)
		}
	}
	r.t.Logf("%s: play begins at %.0f s, heroes %s", r.mission.name, a.now-1000, r.heroes())
}

func (r *ordinaryRun) heroes() string {
	var names []string
	for _, h := range r.hands {
		names = append(names, fmt.Sprintf("%s=%016X", h.p.name, h.p.hero.GUID))
	}
	return strings.Join(names, " ")
}

// markers are the markers the server runs for the client's HUD now (see the file's comment).
func (r *ordinaryRun) markers() []shownMarker {
	a := r.a
	comps := []*runtime.Component{a.m.mode.Comp}
	if a.m.objects != nil {
		for _, o := range a.m.objects.Runners {
			if !o.Gone && o.Comp != nil {
				comps = append(comps, o.Comp)
			}
		}
	}
	var out []shownMarker
	for _, c := range comps {
		for _, inst := range c.Instances() {
			for _, st := range inst.States() {
				if !st.Active || st.Node.Class != trackTargetsClass || !drawsOnHUD(inst.Graph, st.Node) {
					continue
				}
				at, ok := a.m.spawnPosition(st.EvalField("m_posEntity", false))
				if !ok || r.onAPlayer(at) {
					continue
				}
				out = append(out, shownMarker{graph: inst.Graph.Index, node: st.Node.Pos, at: at})
			}
		}
	}
	if len(out) == 0 {
		if target := a.m.mode.Comp.EntityVar(sharedObjectiveMarker, false); target != nil {
			if at, ok := a.m.spawnPosition(target.Value()); ok {
				out = append(out, shownMarker{at: at, shared: true})
			}
		}
	}
	return out
}

// drawsOnHUD reports whether a node leads by its plugs to a HUD presenter, or to a PlayScript that plays a script on the players
// it tracks (the breach's prompt 0x144E n0 -> n1 plays the prompt 0x144F, whose presenter n2 the client draws). A TrackTargets
// that only measures, as 0x1B2C n0 before a teleport or 0x1C28 n1 before a message, draws nothing and is no marker.
func drawsOnHUD(g *graph.Graph, from *graph.Node) bool {
	seen := map[int]bool{from.Pos: true}
	queue := []*graph.Node{from}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if n.Presenter() || n.Class == "STUStatescriptStatePlayScript" {
			return true
		}
		for _, plug := range n.Plugs() {
			for _, l := range graph.LinksOf(plug) {
				if next := g.Node(l.Pos); next != nil && !seen[l.Pos] {
					seen[l.Pos] = true
					queue = append(queue, next)
				}
			}
		}
	}
	return false
}

// onAPlayer reports whether a place is where a player stands (a TrackTargets on a player is his own, not a place to go).
func (r *ordinaryRun) onAPlayer(at [3]float64) bool {
	for _, h := range r.hands {
		if h.p.hasBody && unitDist(h.p.feet(), at) < 0.5 {
			return true
		}
	}
	return false
}

// ordinaryReviveRoute keeps the route verdict briefly so a blocked revive
// does not make every command repeat an unsuccessful navigation search.
type ordinaryReviveRoute struct {
	goal    [3]float64
	retry   int
	reaches bool
}

func (r *ordinaryRun) canReachRevive(h, teammate *hand) bool {
	at, goal := h.p.feet(), teammate.p.feet()
	if unitDist(at, goal) <= handArrive {
		return true
	}
	pair := [2]*hand{h, teammate}
	if cached, ok := r.revives[pair]; ok && unitDist(cached.goal, goal) < 0.5 && r.tick < cached.retry {
		return cached.reaches
	}
	reaches := ordinaryReviveReaches(r.ordinaryPlan(h, at, goal, false), goal)
	if r.revives == nil {
		r.revives = make(map[[2]*hand]ordinaryReviveRoute)
	}
	r.revives[pair] = ordinaryReviveRoute{goal: goal, retry: r.tick + handStuck, reaches: reaches}
	return reaches
}

func ordinaryReviveReaches(way [][3]float64, goal [3]float64) bool {
	return len(way) > 0 && unitDist(way[len(way)-1], goal) <= handArrive
}

func TestOrdinaryReviveRequiresARouteToTheTeammate(t *testing.T) {
	goal := [3]float64{6, 11.5, 6}
	if ordinaryReviveReaches(nil, goal) {
		t.Fatal("accepted a missing route to a revive")
	}
	if ordinaryReviveReaches([][3]float64{{6, 6.9, 6}}, goal) {
		t.Fatal("accepted a route ending on the floor below the revive")
	}
	if !ordinaryReviveReaches([][3]float64{{2, 6.9, 2}, {6, 11.5, 6}}, goal) {
		t.Fatal("rejected a route reaching the revive on another floor")
	}
}

// handGoal is where a hand walks: to a reachable downed teammate, else to the marker, spread a little round it.
func (r *ordinaryRun) handGoal(h *hand, slot int) [3]float64 {
	a := r.a
	for _, o := range r.hands {
		if o != h && o.p.hasBody && a.m.combat.IsDead(o.p) && a.m.safeGround(o.p.feet()) && r.canReachRevive(h, o) {
			return o.p.feet()
		}
	}
	if !r.hasGoal {
		return h.p.feet()
	}
	at := r.goal
	at[0] += float64(slot%2) * 1.5
	at[2] += float64(slot/2) * 1.5
	return at
}

// look chooses the team's marker for this tick.
func (r *ordinaryRun) look() {
	r.shown = r.markers()
	from := r.hands[0].p.feet()
	r.hunting, r.payload = false, false
	if len(r.shown) == 0 {
		// no marker: a living unit a hand sees within ordinaryFight of the team first, then the payload (an object the map turns
		// along its route) within ordinaryPayload, then the nearest living unit wherever it is
		nearest, foeAt := math.Inf(1), [3]float64{}
		seen, seenAt := math.Inf(1), [3]float64{}
		for _, f := range r.foes(r.hands[0].p.team) {
			d := unitDist(from, f.feet)
			if d < nearest {
				nearest, foeAt = d, f.feet
			}
			if d < seen && d < ordinaryFight && r.anySees(f.chest) {
				seen, seenAt = d, f.feet
			}
		}
		if seen < ordinaryFight {
			r.goal, r.hasGoal, r.hunting = seenAt, true, true
			return
		}
		near := ordinaryPayload
		if r.a.m.objects != nil {
			for _, o := range r.a.m.objects.Runners {
				if o.Gone || !o.Orients() || o.Flown || r.still(o, from) {
					continue
				}
				if at, _, _ := o.Pose(); unitDist(from, at) < near {
					near, r.goal, r.hasGoal, r.payload = unitDist(from, at), at, true, true
				}
			}
		}
		if !r.payload && !math.IsInf(nearest, 1) {
			r.goal, r.hasGoal, r.hunting = foeAt, true, true
		}
		return
	}
	best := r.shown[0]
	for _, m := range r.shown[1:] {
		if unitDist(from, m.at) < unitDist(from, best.at) {
			best = m
		}
	}
	r.goal, r.hasGoal = best.at, true
}

// still reports whether a routed object the team approached within 8 m has gone no farther from that point (by half a
// metre) for ordinaryStill seconds. The watch is discarded if the team moves more than 20 m away. This lets the hands
// leave a parked truck or a gate that swings in place.
func (r *ordinaryRun) still(o *mapobjs.Runner, team [3]float64) bool {
	at, _, _ := o.Pose()
	w := r.watched[o]
	if d := unitDist(team, at); w == nil && d > 8 || d > 20 {
		// not found yet, or left for good (a hand pacing round an object it cannot reach strays a few metres and comes back)
		delete(r.watched, o)
		return false
	}
	if w == nil {
		w = &routedWatch{from: at, at: r.a.now}
		r.watched[o] = w
	}
	if d := unitDist(w.from, at); d > w.far+0.5 {
		w.far, w.at = d, r.a.now
	}
	return r.a.now-w.at > ordinaryStill
}

// routedWatch is where the team found a routed object, the farthest it has come from there, and when it last came farther.
type routedWatch struct {
	from [3]float64
	far  float64
	at   float64
}

// anySees reports whether a living hand has a clear line to the place within handSight.
func (r *ordinaryRun) anySees(at [3]float64) bool {
	for _, h := range r.hands {
		if !h.p.hasBody || r.a.m.combat.IsDead(h.p) {
			continue
		}
		eye := eyeOf(h.p)
		if d := unitDist(eye, at); d < handSight && r.a.m.clearLine(eye, at, d) {
			return true
		}
	}
	return false
}

// ordinaryCommand is the hand's command for this tick.
func (r *ordinaryRun) ordinaryCommand(h *hand, slot int) commands.Command {
	a, p := r.a, h.p
	c := commands.Command{Frame: commandsOf(p) + 1, Subframe: commands.NoSubframe}
	if !p.hasBody || a.m.combat.IsDead(p) {
		return c
	}
	at := p.feet()
	next, walking := r.ordinaryWalk(h, r.goalOf(h, slot))
	look := next
	look[1] += eyeHeight(p)
	if p.hero.GUID == guidname.HeroMercy {
		if mate, ok := r.mostHurtSeen(p); ok {
			look = mate
			c.Buttons |= handFire
		}
	} else if unit, ok := r.nearestFoeSeen(p); ok {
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
	if r.hasGoal && unitDist(at, r.goal) < ordinaryPress && r.tick%30 < 3 {
		c.Buttons |= handInteract
	}
	return c
}

// ordinaryWalk is drivenRun.walk with the hand's own plan: each time it is stuck it plans by the other of the two searches.
func (r *ordinaryRun) ordinaryWalk(h *hand, goal [3]float64) ([3]float64, bool) {
	at := h.p.feet()
	if across(at, goal) < handArrive && sameFloor(at, goal) {
		h.anchor, h.anchorAt = at, r.tick
		return goal, false
	}
	// progress is coming handProgress nearer the goal than ever since it was set: a hand that paces on a balcony over its way
	// walks, and makes none
	if d := unitDist(at, goal); h.anchorAt == 0 || unitDist(h.goal, goal) > handReplan || d < r.nearest[h]-handProgress {
		h.anchor, h.anchorAt, r.nearest[h] = at, r.tick, d
	}
	stuck := r.tick-h.anchorAt > handStuck && (r.tick-h.anchorAt)%handStuck == 0
	if stuck {
		r.searches[h]++
		if len(h.way) > 0 {
			// the waypoint it could not reach is kept out of its later ways, as a player learns that a rail is not passed
			w := h.way[0]
			if len(r.avoid[h]) >= ordinaryAvoid {
				r.avoid[h] = r.avoid[h][1:]
			}
			r.avoid[h] = append(r.avoid[h], nav.Box{
				Low:  [3]float32{float32(w[0] - 1), float32(w[1] - 0.5), float32(w[2] - 1)},
				High: [3]float32{float32(w[0] + 1), float32(w[1] + 1.5), float32(w[2] + 1)}})
		}
	}
	moved := unitDist(h.goal, goal) > handReplan && r.tick >= r.replanAt[h]
	if (!h.planned || moved || stuck) && !h.p.mover.Airborne() {
		h.way, h.goal, h.planned = r.ordinaryPlan(h, at, goal, r.searches[h]%2 == 0), goal, true
		if len(h.way) == 0 {
			h.way = [][3]float64{goal}
		}
		r.replanAt[h] = r.tick + ordinaryReplan
	}
	for len(h.way) > 1 && across(at, h.way[0]) < handWaypoint && sameFloor(at, h.way[0]) {
		h.way = h.way[1:]
	}
	if len(h.way) == 0 {
		return goal, true
	}
	return h.way[0], true
}

// ordinaryPlan is the hand's way to its goal, round the closed doors and the waypoints it was stuck short of: over the map's
// walkable voxels alone (as drivenRun.plan), or, after an odd number of times stuck, by the search checked against the collision,
// which anchors a start and a goal to the floor a walker stands on. The voxels join the garage's upper floor in Havana (Storm
// Rising) to the street under it by a drop at -88.6, 4.2, -60.4 that a walker does not take: the hands stood over it for good.
func (r *ordinaryRun) ordinaryPlan(h *hand, at, goal [3]float64, voxels bool) [][3]float64 {
	a := r.a
	body, _ := a.m.deps.Movers.Find(h.p.ownBodyGUID(), a.m.deps.Log)
	doors := append(slices.Clone(closedDoors(a.m)), r.avoid[h]...)
	f := floor{w: a.m.collisionWorld(), nav: a.m.navigation(), radius: body.StandRadius + handEdge, doors: doors,
		made: a.m.madeWallRay, madeNear: a.m.madeNearBox, voxels: voxels}
	if !f.voxels {
		f.w = a.m.pathWorld()
	}
	way, ok := f.Way(at, goal)
	if !ok {
		return nil
	}
	return way
}

// nearestFoeSeen is the chest of the nearest living enemy within handSight that the player has a clear line to.
func (r *ordinaryRun) nearestFoeSeen(p *Player) ([3]float64, bool) {
	a := r.a
	eye := eyeOf(p)
	best, found := handSight, false
	var chest [3]float64
	for _, f := range r.foes(p.team) {
		if d := unitDist(eye, f.chest); d < best && a.m.clearLine(eye, f.chest, d) {
			best, chest, found = d, f.chest, true
		}
	}
	return chest, found
}

// foe is a living unit of another team: where it stands and its chest.
type foe struct{ feet, chest [3]float64 }

// foes are the living made bodies on other teams.
func (r *ordinaryRun) foes(team int) []foe {
	a := r.a
	var out []foe
	if a.m.made != nil {
		for e := range a.m.made.Each() {
			if !e.Body || e.Died() || e.Gone() || a.m.madeTeam(e) == team {
				continue
			}
			at := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
			out = append(out, foe{feet: at, chest: [3]float64{at[0], at[1] + a.m.bodyMiddle(e.ID), at[2]}})
		}
	}
	return out
}

// mostHurtSeen is the chest of the living teammate with the least share of his health within 15 m that the player has a clear
// line to; false when every one is whole.
func (r *ordinaryRun) mostHurtSeen(p *Player) ([3]float64, bool) {
	a := r.a
	eye := eyeOf(p)
	least, found := 1.0, false
	var chest [3]float64
	for _, h := range r.hands {
		o := h.p
		if o == p || !o.hasBody || a.m.combat.IsDead(o) {
			continue
		}
		v := a.m.combat.VitalsOf(o)
		most := v.Most[0] + v.Most[1] + v.Most[2]
		if most <= 0 {
			continue
		}
		share := (v.Now[0] + v.Now[1] + v.Now[2]) / most
		c := o.feet()
		c[1] += eyeHeight(o) * 0.8
		if d := unitDist(eye, c); share < least && d < 15 && a.m.clearLine(eye, c, d) {
			least, chest, found = share, c, true
		}
	}
	return chest, found
}

// ordinaryStep gives every hand's command for one tick and runs it.
func (r *ordinaryRun) ordinaryStep() {
	r.look()
	for slot, h := range r.hands {
		h.p.TakeCommands([]commands.Command{r.ordinaryCommand(h, slot)})
	}
	r.a.run(0.016)
	r.tick++
	for _, h := range r.hands {
		if dead := r.a.m.combat.IsDead(h.p); dead != h.down {
			h.down = dead
			r.t.Logf("%.1f s: %s %s at %v", r.a.now-1000, h.p.name, map[bool]string{true: "is down", false: "is up"}[dead], h.p.feet())
		}
	}
}

// ordinaryEnd is how a run ended.
type ordinaryEnd struct {
	won, lost, stalled bool
	stage              int
	at                 float64 // seconds since the match began
}

// play plays the mission until it is over, limit seconds pass, or neither its stage nor its markers change for ordinaryStall
// seconds; it logs every change of the stage and of the markers, and on a stop what each player and unit was doing.
func (r *ordinaryRun) play(limit float64, through int) ordinaryEnd {
	a := r.a
	start := a.now
	stage := r.mission.stage(a)
	var lastShown string
	changed := a.now
	for a.now-start < limit && !a.m.over() && r.mission.stage(a) <= through {
		r.ordinaryStep()
		if s := r.mission.stage(a); s != stage {
			r.t.Logf("%.1f s: %s stage %d -> %d", a.now-1000, r.mission.name, stage, s)
			stage, changed = s, a.now
		}
		if shown := fmt.Sprint(r.shown); shown != lastShown {
			r.t.Logf("%.1f s: markers %s", a.now-1000, shown)
			lastShown, changed = shown, a.now
		}
		if a.now-changed > ordinaryStall {
			break
		}
		if r.tick%(60*60) == 0 {
			r.t.Logf("%.1f s: goal %.1f hunting %v payload %v, P1 at %.1f, living units %d; %s", a.now-1000, r.goal, r.hunting, r.payload,
				r.hands[0].p.feet(), len(r.foes(0)), r.tally())
		}
	}
	end := ordinaryEnd{stage: stage, at: a.now - 1000}
	if a.m.over() {
		team, named := a.m.wonBy()
		end.won = named && team == 0
		end.lost = !end.won
		r.t.Logf("%.1f s: %s over, won %v", end.at, r.mission.name, end.won)
		if end.lost {
			r.describe()
		}
		return end
	}
	if stage > through {
		r.t.Logf("%.1f s: %s past stage %d", end.at, r.mission.name, through)
		return end
	}
	end.stalled = true
	r.describe()
	return end
}

// tally is each player's eliminations, damage done and taken, healing and deaths so far (his stats record).
func (r *ordinaryRun) tally() string {
	var out []string
	for _, h := range r.hands {
		s := h.p.Stats()
		out = append(out, fmt.Sprintf("%s elims %.0f dealt %.0f taken %.0f healed %.0f deaths %.0f", h.p.name,
			s.Value(guidname.StatEliminations), s.Value(guidname.StatHeroDamage), s.Value(guidname.StatDamageTaken),
			s.Value(guidname.StatHealing), s.Value(guidname.StatDeaths)))
	}
	return strings.Join(out, "; ")
}

// describe logs where the run stands: each player, the markers, the units and the mode's running graphs.
func (r *ordinaryRun) describe() {
	a := r.a
	r.t.Logf("%.1f s: %s at stage %d, markers %v; %s", a.now-1000, r.mission.name, r.mission.stage(a), r.shown, r.tally())
	for slot, h := range r.hands {
		r.t.Logf("  %s: at %v down %v goal %v way %v", h.p.name, h.p.feet(), a.m.combat.IsDead(h.p), r.goalOf(h, slot), firstOf(h.way, 3))
	}
	units := 0
	if a.m.made != nil {
		for e := range a.m.made.Each() {
			if e.Body && !e.Died() && !e.Gone() && a.m.madeTeam(e) != 0 {
				units++
				if units <= 12 {
					at := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
					island, located := a.m.navigation().IslandOf(f32x3(at))
					r.t.Logf("  made unit %08X definition %016X hero %016X spawn job %d (set %t) at %.1f, main island %t (located %t)",
						e.ID, e.Definition, e.Hero, e.SpawnJob, e.HasSpawnJob, at, island.Main, located)
					if mv := e.Mover(); mv != nil {
						floor, met := mv.Underfoot()
						r.t.Logf("    mover %.1f airborne %t fell out %t ground y %.1f (met %t), kill marker %q, barred height %.1f",
							mv.Position, mv.Airborne(), mv.FellOut(), floor.Y, met, a.m.inKillMarker(at), a.m.barredHeight)
					}
				}
			}
		}
	}
	if a.m.objects != nil {
		from := r.hands[0].p.feet()
		for _, o := range a.m.objects.Runners {
			if at, _, _ := o.Pose(); !o.Gone && o.Orients() && unitDist(from, at) < ordinaryPayload {
				w := r.watched[o]
				r.t.Logf("  routed object placeable %d (%X) at %.1f, %.1f along its route, watch %+v", o.Placeable, o.Definition, at, o.Distance(), w)
			}
		}
	}
	var graphs []string
	for _, inst := range a.m.mode.Comp.Instances() {
		graphs = append(graphs, fmt.Sprintf("0x%X", inst.Graph.Index))
	}
	slices.Sort(graphs)
	r.t.Logf("  living units %d; the mode runs %s", units, strings.Join(slices.Compact(graphs), " "))
}
