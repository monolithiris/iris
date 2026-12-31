// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"math"
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server"
)

// The players' bodies: who plays what, where each body is and how it walks about, so that a rule that fails names a fault of the
// server and not of the script. The script picks only heroes its team may play, waits until the bodies have left their rooms (each
// mode opens them at its own time), and walks where the map has ground.

const (
	trackEvery = 31    // ticks between two looks at where the bodies are
	roomReach  = 20.0  // metres from its first place at which a body has left its spawn room (assumed: no room is wider)
	leaveWait  = 150.0 // seconds the bodies may take to leave: more than a hero selection of 60 s and a setup of 45 s

	strollOut    = 45.0 // metres a leg outward goes from the body's first place
	strollNear   = 3.0  // metres from its end at which a leg is walked
	strollLeg    = 1500 // ticks a leg, or a walk with no leg, may take
	strollCheck  = 124  // ticks between two looks whether the walker has passed a waypoint
	detourTicks  = 90
	detourJump   = 12
	blockedTicks = 1900 // a door in the way opens in time
	wanderTurn   = 40   // yaw a tick
	wanderAvoid  = 2000 // yaw a tick before a drop
	wanderDrop   = 2.0  // metres down that still count as ground ahead

	quarterTurn = 0x4000
	freeForAll  = 4 // the team number of every player of a free for all
)

// yawTo is the yaw that faces from one point to another, in the signed 16-bit units of a command (0x8000 is a half turn).
func yawTo(from, to [3]float64) int {
	return int(int16(int(math.Round(math.Atan2(to[0]-from[0], to[2]-from[2]) * 32768 / math.Pi))))
}

// groundDistance is the distance of two points on the ground plane.
func groundDistance(a, b [3]float64) float64 { return math.Hypot(a[0]-b[0], a[2]-b[2]) }

// ticksOf is a time in ticks.
func ticksOf(seconds float64) int { return int(math.Round(seconds / server.TickSeconds)) }

// followPath moves next past the waypoints the feet are at and is the yaw to the one it then names. The last one stays.
func followPath(path [][3]float64, next *int, feet [3]float64) int {
	for *next < len(path)-1 && groundDistance(path[*next], feet) < fallOnPath {
		*next++
	}
	return yawTo(feet, path[*next])
}

// teamNumber is the team of the run's i-th game.
func (r *run) teamNumber(i int) int {
	if r.spec.FreeForAll {
		return freeForAll
	}
	return r.first + i%r.teams
}

// heroFor is the hero like, or, when the game's team may not play him in this mode (Snowball Deathmatch plays Mei alone), the first
// one of the table it may.
func (r *run) heroFor(g *game, like string) string {
	mode, ok := r.s.deps.Graphs.Mode(r.spec.ModeGUID)
	if !ok || len(mode.Teams) == 0 {
		return like
	}
	heroes, team := mode.Teams[0].Heroes, r.teamNumber(slices.Index(r.games, g))
	if i := slices.IndexFunc(mode.Teams, func(t graph.ModeTeam) bool { return t.Team == team }); i >= 0 {
		heroes = mode.Teams[i].Heroes
	}
	if heroes.Allows(r.hero(like)) {
		return like
	}
	for _, h := range r.s.deps.Heroes.All() {
		if heroes.Allows(h.GUID) {
			r.note("%s's team may not play %s in this mode: %s in his place", g.name, like, h.Name)
			return h.Name
		}
	}
	return like
}

// placeOf is where the i-th game's body is as the next game has it: a client predicts its own body and is sent little of it.
func (r *run) placeOf(i int) ([3]float64, bool) {
	own, ok := r.games[i].ownBody()
	if !ok {
		return [3]float64{}, false
	}
	seen := r.games[(i+1)%len(r.games)].World[own.ID]
	if seen == nil || seen.Last == nil {
		return [3]float64{}, false
	}
	return seen.Last.Position, true
}

// trail is where a game's body has been.
type trail struct {
	first, last [3]float64
	far         float64 // the greatest ground distance from first
	at          int     // the tick it was first seen
}

// track keeps the trails.
func (r *run) track() {
	if r.tick%trackEvery != 0 {
		return
	}
	if r.trails == nil {
		r.trails = map[*game]*trail{}
	}
	for i, g := range r.games {
		place, ok := r.placeOf(i)
		if !ok {
			continue
		}
		t := r.trails[g]
		if t == nil {
			t = &trail{first: place, at: r.tick}
			r.trails[g] = t
		}
		t.last, t.far = place, max(t.far, groundDistance(t.first, place))
	}
}

// out reports whether every game's body has left its spawn room.
func (r *run) out() bool {
	for _, g := range r.games {
		if t := r.trails[g]; t == nil || t.far < roomReach {
			return false
		}
	}
	return len(r.games) > 0 // while the match is made there is none
}

// leaveSpawn walks the bodies until all have left their rooms. Bodies that stay are no error of the script: checkBodies judges
// them.
func (r *run) leaveSpawn(w *collision.World) error {
	if len(r.games) < 2 {
		return nil
	}
	for end := r.seconds() + leaveWait; !r.out(); {
		if r.seconds() >= end {
			r.note("a body is still in its spawn room after %.0f s", leaveWait)
			return nil
		}
		r.stroll(w)
		if err := r.step(); err != nil {
			return err
		}
	}
	r.note("every body has left its spawn room")
	return nil
}

// stroll is one game's walk: legs out from its first place and back.
type stroll struct {
	back  bool // the leg goes back to the first place
	path  [][3]float64
	next  int // the waypoint it walks to
	until int // the tick the leg, or the wandering without one, is over

	wanders bool // no leg was found
	mark    int  // the waypoint at the last look, -1 for none
	stuck   int  // looks in a row that found it at the same one

	detour  detour
	blocked []blockedPlace
}

// blockedPlace is a waypoint a walker did not get to.
type blockedPlace struct {
	at    [3]float64
	until int // the tick it is tried again from
}

// detour is a walker's way round what it does not get past: a while a quarter turn aside, with jumps, to the other side each time.
type detour struct {
	until, yaw int
	left       bool
}

func (d *detour) begin(g *game, tick int) {
	turn := quarterTurn
	if d.left {
		turn = -quarterTurn
	}
	d.left = !d.left
	d.until, d.yaw = tick+detourTicks, int(int16(g.command.Yaw+turn))
	for range detourJump { // not run.press: these are no presses of the script's, which the rules read
		g.press = append(g.press, jump)
	}
}

// steer reports whether the walker is on its detour, and then walks it.
func (d *detour) steer(g *game, tick int) bool {
	if tick >= d.until {
		return false
	}
	g.command.Yaw, g.command.Forward = d.yaw, 127
	return true
}

// stroll steers every game's body for one tick.
func (r *run) stroll(w *collision.World) {
	if len(r.strolls) != len(r.games) {
		r.strolls = make([]stroll, len(r.games))
	}
	for i, g := range r.games {
		s := &r.strolls[i]
		place, ok := r.placeOf(i)
		home := r.trails[g]
		if g.left || !ok || home == nil {
			s.path, s.wanders = nil, false // the next body starts somewhere else
			continue
		}
		s.walk(g, w, place, home.first, r.tick)
	}
}

func (s *stroll) walk(g *game, w *collision.World, place, home [3]float64, tick int) {
	if s.detour.steer(g, tick) {
		return
	}
	if s.path != nil && groundDistance(place, s.path[len(s.path)-1]) <= strollNear {
		s.path, s.back = nil, !s.back
	} else if tick >= s.until { // a leg that took too long is searched again from here, the same way
		s.path = nil
	}
	if s.wanders && tick >= s.until {
		s.wanders = false
	}
	if s.path == nil && !s.wanders {
		s.plan(w, place, home, tick)
	}
	if s.wanders {
		wander(g, w, place)
		return
	}
	g.command.Yaw, g.command.Forward = followPath(s.path, &s.next, place), 127
	if tick%strollCheck != 0 {
		return
	}
	if s.next != s.mark {
		s.mark, s.stuck = s.next, 0
		return
	}
	s.stuck++
	s.detour.begin(g, tick)
	if s.stuck%2 == 0 {
		s.blocked = append(s.blocked, blockedPlace{s.path[s.next], tick + blockedTicks})
		s.path = nil
	}
}

// plan searches the next leg; with none it turns round and wanders for a leg's time.
func (s *stroll) plan(w *collision.World, place, home [3]float64, tick int) {
	var avoid [][3]float64
	kept := s.blocked[:0]
	for _, b := range s.blocked {
		if tick < b.until {
			kept, avoid = append(kept, b), append(avoid, b.at)
		}
	}
	s.blocked = kept
	goal := func(x, _, z float64) bool { return groundDistance([3]float64{x, 0, z}, home) >= strollOut }
	if s.back {
		goal = func(x, _, z float64) bool { return groundDistance([3]float64{x, 0, z}, home) <= strollNear }
	}
	path, ok := pathSearch(w, place, goal, 0, avoid...)
	if !ok && len(avoid) > 0 { // the only way leads through a blocked place: a door there may be open by now
		s.blocked = nil
		path, ok = pathSearch(w, place, goal, 0)
	}
	s.path, s.next, s.mark, s.stuck, s.until = path, 0, -1, 0, tick+strollLeg
	if !ok || len(path) == 0 {
		s.path, s.wanders, s.back = nil, true, !s.back
	}
}

// wander walks on in a slow turn and turns on the spot before a drop.
func wander(g *game, w *collision.World, place [3]float64) {
	angle := float64(g.command.Yaw) * math.Pi / 32768
	for _, ahead := range []float64{2, 4} {
		x, z := place[0]+math.Sin(angle)*ahead, place[2]+math.Cos(angle)*ahead
		if _, ok := w.Ground(x, z, place[1]+1, place[1]-wanderDrop, collision.Mover); !ok {
			g.command.Yaw, g.command.Forward = int(int16(g.command.Yaw+wanderAvoid)), 0
			return
		}
	}
	g.command.Yaw, g.command.Forward = int(int16(g.command.Yaw+wanderTurn)), 127
}

// checkBodies: every game was given a body, and in a run that walks each body left its spawn room. Catches: a mode whose doors never
// opened because the StopScript of a SubScript's child was ignored (Elimination, Freezethaw Elimination and Yeti Hunter, before
// 2026-10-17), and a pick the server refused.
func (rep *report) checkBodies() *rule {
	r := &rule{name: "body_leaves_spawn", client: "a player's pick makes him a body, and once the mode has let the heroes out nothing keeps it in its spawn room: its own movement runs into the room's doors only while the server keeps them shut. A body that walks for the whole run gets 20 m from where it was made (that no room is wider is an assumption)"}
	walks := rep.walks && len(rep.games) > 1
	for _, g := range rep.games {
		r.checked++
		t := rep.trails[g]
		switch {
		case t == nil:
			r.fail("%s was never given a body", g.name)
		case walks && t.far < roomReach:
			r.fail("%s's body, first seen at tick %d at (%.1f, %.1f, %.1f), never got farther than %.1f m from there (last at (%.1f, %.1f, %.1f))",
				g.name, t.at, t.first[0], t.first[1], t.first[2], t.far, t.last[0], t.last[1], t.last[2])
		}
	}
	return r
}
