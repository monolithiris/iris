// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/jamcodec"
)

// The mechanisms run: two players on opposite teams make two things fire that the common script (run.play) never does: a push along
// a given direction, and a state that its own transition begins again.

// mechanismsMode is the mode of the run.
const mechanismsMode = "Team Deathmatch"

const (
	mechanismsStart = 42.0 // seconds: the mode has assembled and let the heroes out

	meetWait   = 120.0 // seconds
	meetNear   = 3.0   // metres on the ground
	meetHeight = 1.0
	meetSearch = 125 // ticks between two searches of a walker
	meetNote   = 625 // ticks between two notes of the places
	meetStill  = 0.5 // metres in strollCheck ticks below which a walker is stuck

	pushSettle = 45 // ticks: a walker slides on after it stops
	pushJudged = 90 // ticks after the press in which the push must show
	pushSpeed  = 2.0
	pushRise   = 0.5
	pushAngle  = 30.0 // degrees
	pushWall   = 1.5  // metres along the aim in which a wall may turn the push

	eyeHeight  = 1.6
	floorPitch = 5000 // 27 degrees down
	floorRoom  = 8.0

	reentryButton = 36 // the logical button of ability 2
	reentryTicks  = 90
)

// push is one directed push as it was played.
type push struct {
	by, on     *game
	body       uint32 // the target's
	tick       int
	yaw, pitch int
	what       string
	asked      bool // the mode lets the pusher play the hero whose push this is
}

// reentry is Reaper's Shadow Step as it was played: the ticks of its three presses.
type reentry struct {
	game    *game
	hero    string
	presses [3]int
}

func (r *run) playMechanisms() error {
	for _, g := range r.games {
		if err := g.queue(messages.MapLoadedID, jamcodec.Message{}); err != nil {
			return err
		}
	}
	if err := r.until(1); err != nil {
		return err
	}
	a, b := r.games[0], r.games[1]
	for i, hero := range []string{"Lúcio", "Brigitte"} {
		r.games[i].sending = true
		r.pick(r.games[i], r.heroFor(r.games[i], hero))
	}
	if err := r.until(mechanismsStart); err != nil {
		return err
	}
	mode := r.spec.ModeGUID
	w := r.s.deps.Collision.WorldFor(r.spec.MapGUID, r.name, true, &mode)
	for _, p := range []struct {
		by, on     int
		hero, what string
		button     int
		pitched    bool
	}{
		{0, 1, "Lúcio", "the sound wave", secondary, false},
		{1, 0, "Brigitte", "the whip shot", shift, true},
	} {
		why, err := r.meet(w)
		if err != nil {
			return err
		}
		if why != "" {
			r.unmet = append(r.unmet, p.what+": "+why)
			break
		}
		if err := r.pushOn(p.by, p.on, p.hero, p.what, p.button, p.pitched); err != nil {
			return err
		}
	}
	if err := r.playReentry(w, b); err != nil {
		return err
	}
	return r.leave(a)
}

// playReentry presses Shadow Step once, again in its cooldown, and again when it is ready.
func (r *run) playReentry(w *collision.World, g *game) error {
	hero := r.heroFor(g, "Reaper")
	r.pick(g, hero)
	if err := r.until(r.seconds() + 4); err != nil {
		return err
	}
	yaw := g.command.Yaw
	if place, ok := r.placeOf(slices.Index(r.games, g)); ok {
		yaw = roomiest(w, place)
	}
	g.command = servertest.Command{Yaw: yaw, Pitch: floorPitch}
	if err := r.until(r.seconds() + 0.5); err != nil {
		return err
	}
	var presses [3]int
	count := 0
	for _, act := range []struct {
		button int
		what   string
		after  float64
	}{
		{ability2, "Shadow Step", 1},
		{fire, "fire, which confirms the place", 4},
		{ability2, "Shadow Step in its cooldown", 12},
		{ability2, "Shadow Step, ready again", 3},
	} {
		if act.button == ability2 {
			presses[count] = r.tick
			count++
		}
		r.press(g, act.button, 2, act.what)
		if err := r.until(r.seconds() + act.after); err != nil {
			return err
		}
	}
	if hero == "Reaper" {
		r.reentry = &reentry{game: g, hero: hero, presses: presses}
	}
	return nil
}

// walker is a body on its way to the other one.
type walker struct {
	path            [][3]float64
	next, due       int // the waypoint it walks to, and the tick of the next search
	searches, found int
	last            [3]float64 // where it was at the last look
	stuck           int
	detour          detour
	blocked         [][3]float64
}

// meet walks the two bodies to each other. why says what kept them apart; empty when they met.
func (r *run) meet(w *collision.World) (why string, err error) {
	walkers := make([]walker, 2)
	var places []string
	stand := func() {
		for _, g := range r.games {
			g.command = servertest.Command{Yaw: g.command.Yaw}
		}
	}
	defer stand()
	where := func() string {
		var parts []string
		for i, g := range r.games {
			place, ok := r.placeOf(i)
			if !ok {
				parts = append(parts, g.name+" has no body")
				continue
			}
			own, _ := g.ownBody()
			parts = append(parts, fmt.Sprintf("%s at (%.1f, %.1f, %.1f), %d records", g.name, place[0], place[1], place[2], r.games[(i+1)%len(r.games)].World[own.ID].Records))
		}
		return strings.Join(parts, ", ")
	}
	for end := r.seconds() + meetWait; r.seconds() < end; {
		here, ok := r.placeOf(0)
		there, both := r.placeOf(1)
		if ok && both {
			if groundDistance(here, there) < meetNear && math.Abs(here[1]-there[1]) < meetHeight {
				r.note("the bodies meet: %s", where())
				return "", nil
			}
			walkers[0].approach(r.games[0], w, here, there, r.tick)
			walkers[1].approach(r.games[1], w, there, here, r.tick)
		} else {
			stand()
		}
		if r.tick%meetNote == 0 {
			places = append(places, fmt.Sprintf("tick %d: %s", r.tick, where()))
		}
		if err := r.step(); err != nil {
			return "", err
		}
	}
	r.note("the bodies did not meet in %.0f s: %s; %d of %d and %d of %d searches found a path; on the way: %s", meetWait, where(),
		walkers[0].found, walkers[0].searches, walkers[1].found, walkers[1].searches, strings.Join(places, "; "))
	return fmt.Sprintf("the bodies did not meet in %.0f s (%s)", meetWait, where()), nil
}

// approach steers one body for one tick: by a path to the other's place, else straight at it.
func (k *walker) approach(g *game, w *collision.World, place, to [3]float64, tick int) {
	if k.detour.steer(g, tick) {
		return
	}
	if tick >= k.due {
		k.due = tick + meetSearch
		k.searches++
		path, ok := pathSearch(w, place, func(x, y, z float64) bool {
			return groundDistance([3]float64{x, y, z}, to) <= 1.5 && math.Abs(y-to[1]) <= 1
		}, 0, k.blocked...)
		k.path, k.next = nil, 0
		if ok && len(path) > 0 {
			k.path = path
			k.found++
		}
	}
	aim, yaw := to, yawTo(place, to)
	if k.path != nil {
		yaw = followPath(k.path, &k.next, place)
		aim = k.path[k.next]
	}
	g.command.Yaw, g.command.Forward = yaw, 127
	if tick%strollCheck == 0 {
		k.unstick(g, place, aim, tick)
	}
}

// unstick begins a detour for a body that has hardly moved since the last look; the second time in a row its aim is a place no path
// may take.
func (k *walker) unstick(g *game, place, aim [3]float64, tick int) {
	still := groundDistance(place, k.last) < meetStill
	k.last = place
	if !still {
		k.stuck = 0
		return
	}
	k.stuck++
	k.detour.begin(g, tick)
	if k.stuck%2 == 0 {
		k.blocked = append(k.blocked, aim)
		k.due = tick
	}
}

// pushOn plays one push: both bodies stand, the pusher faces the target and presses.
func (r *run) pushOn(by, on int, hero, what string, button int, pitched bool) error {
	g, target := r.games[by], r.games[on]
	for range pushSettle {
		target.command = servertest.Command{Yaw: target.command.Yaw}
		g.command = servertest.Command{Yaw: g.command.Yaw, Pitch: g.command.Pitch}
		from, ok := r.placeOf(by)
		at, both := r.placeOf(on)
		if ok && both {
			g.command.Yaw, g.command.Pitch = yawTo(from, at), 0
			if pitched {
				g.command.Pitch = int(math.Round(math.Atan2(from[1]+eyeHeight-(at[1]+1), groundDistance(from, at)) * 32768 / math.Pi))
			}
		}
		if err := r.step(); err != nil {
			return err
		}
	}
	body, ok := target.ownBody()
	if !ok {
		return fmt.Errorf("%s: %s has no body to push at tick %d", what, target.name, r.tick)
	}
	asked := r.heroFor(g, hero) == hero // by the mode's list: a hero it allows and the server did not give is no excuse
	r.pushes = append(r.pushes, push{by: g, on: target, body: body.ID, tick: r.tick, yaw: g.command.Yaw, pitch: g.command.Pitch, what: what, asked: asked})
	r.press(g, button, 2, what)
	return r.until(r.seconds() + 2)
}

// roomiest is the yaw with the most room ahead, among those that look down at a flat floor of the feet's height when there are any:
// the teleport's confirm is refused at any other place, and the ability then stays on.
func roomiest(w *collision.World, feet [3]float64) int {
	const headings = 16
	eye := [3]float64{feet[0], feet[1] + eyeHeight, feet[2]}
	best, bestRoom, bestFlat := 0, -1.0, false
	for i := range headings {
		yaw := int(int16(i * 0x10000 / headings))
		room, flat := roomAhead(w, eye, yaw), flatAhead(w, eye, feet[1], yaw)
		if flat && !bestFlat || flat == bestFlat && room > bestRoom {
			best, bestRoom, bestFlat = yaw, room, flat
		}
	}
	return best
}

// lookingAt is the direction of a yaw and a pitch.
func lookingAt(yaw, pitch int) [3]float64 {
	v := driver.ViewVector(yaw, pitch)
	return [3]float64{v.X, v.Y, v.Z}
}

func roomAhead(w *collision.World, eye [3]float64, yaw int) float64 {
	if d, _, hit := w.RayHit(eye, lookingAt(yaw, 0), floorRoom, collision.Kept, nil); hit {
		return d
	}
	return floorRoom
}

func flatAhead(w *collision.World, eye [3]float64, feet float64, yaw int) bool {
	down := lookingAt(yaw, floorPitch)
	d, _, hit := w.RayHit(eye, down, floorRoom, collision.Kept, nil)
	if !hit {
		return false
	}
	at := [3]float64{eye[0] + down[0]*d, eye[1] + down[1]*d, eye[2] + down[2]*d}
	if math.Abs(at[1]-feet) > 0.3 {
		return false
	}
	for _, step := range pathSteps[:4] { // a metre off on each side, with no crate on it
		ground, ok := w.Ground(at[0]+float64(step[0]), at[2]+float64(step[1]), at[1]+0.5, at[1]-0.5, collision.Mover)
		if !ok || math.Abs(ground.Y-at[1]) >= 0.2 {
			return false
		}
	}
	return true
}

// checkDirectedPushes judges the direction of each push alone, as the pusher's client sees the target's records.
func (rep *report) checkDirectedPushes() *rule {
	r := &rule{name: "directed_push", client: "a ModifyHealth package with m_knockbackOverrideVec pushes along that vector and not away from the source (client 0xd6b3c0, the flag at record +0x70, which 0xd853a0 sets). Lúcio's sound wave (graph 0x776 pos 30) gives a direction clamped at 90 and 25 degrees from the aim + 0.5 up and the facing + 1 up, times 17 and a ruleset factor, in a cone of 7 m; Brigitte's whip shot (0x1259 pos 32) its travel direction, for a target on the ground plus 2 up, at least 3 up. So the target goes off along the aim and rises"}
	for _, why := range rep.unmet {
		r.cannot("not met", "%s", why)
	}
	for _, p := range rep.pushes {
		rep.judgePush(r, p)
	}
	if len(rep.pushes) == 0 && len(rep.unmet) == 0 {
		r.cannot("no push", "the run ended before a push")
	}
	return r
}

func (rep *report) judgePush(r *rule, p push) {
	if !p.asked {
		r.cannot("another hero", "%s, tick %d: %s may not play the hero of %s", p.by.name, p.tick, p.by.name, p.what)
		return
	}
	var before *servertest.Moved // the target's last record when the button went down
	var first *servertest.Moved  // the first that shows a push
	firstTick, rose, listed := 0, false, 0
	speed := func(m *servertest.Moved) float64 { return math.Hypot(m.Velocity[0], m.Velocity[2]) }
	rep.mechanismLines = append(rep.mechanismLines, fmt.Sprintf("%7.2f s  %s of %s at %s, yaw %d, pitch %d", float64(p.tick)*server.TickSeconds, p.what, p.by.name, p.on.name, p.yaw, p.pitch))
	for _, f := range p.by.frames {
		if f.tick > p.tick+pushJudged {
			break
		}
		for _, e := range f.frame.Entities {
			if e.Entity != p.body {
				continue
			}
			m := e.Movement
			if m == nil && e.Create != nil {
				m = e.Create.Movement
			}
			if m == nil {
				continue
			}
			if f.tick <= p.tick {
				before = m
				continue
			}
			if listed++; listed <= 25 {
				rep.mechanismLines = append(rep.mechanismLines, fmt.Sprintf("%7.2f s    at (%.2f, %.2f, %.2f), velocity (%.2f, %.2f, %.2f)",
					float64(f.tick)*server.TickSeconds, m.Position[0], m.Position[1], m.Position[2], m.Velocity[0], m.Velocity[1], m.Velocity[2]))
			}
			rose = rose || m.Velocity[1] > pushRise
			if first == nil && speed(m) >= pushSpeed {
				first, firstTick = m, f.tick
			}
		}
	}
	if before != nil && speed(before) > 1 {
		r.cannot("moving", "%s, tick %d: the target %08X moved at %.1f m/s before %s", p.by.name, p.tick, p.body, speed(before), p.what)
		return
	}
	off := 180.0
	if first != nil {
		off = math.Abs(float64(int16(yawTo([3]float64{}, first.Velocity)-p.yaw))) * 180 / 32768
	}
	if first != nil && off <= pushAngle && rose {
		r.checked++
		return
	}
	mode := rep.spec.ModeGUID
	if before != nil && rose && wallAlong(rep.s.deps.Collision.WorldFor(rep.spec.MapGUID, rep.name, true, &mode), before.Position, p.yaw) {
		r.cannot("a wall", "%s, tick %d: %s lifted the target %08X, and a wall within %.1f m along the aim may have turned it", p.by.name, p.tick, p.what, p.body, pushWall)
		return
	}
	r.checked++
	switch {
	case first == nil:
		r.fail("%s, tick %d: %s did not push the target %08X: no record of %.0f m/s in %d ticks", p.by.name, p.tick, p.what, p.body, pushSpeed, pushJudged)
	case off > pushAngle:
		r.fail("%s, tick %d: %s aimed at yaw %d sent the target %08X off at %.0f degrees from it, velocity (%.2f, %.2f, %.2f)",
			p.by.name, firstTick, p.what, p.yaw, p.body, off, first.Velocity[0], first.Velocity[1], first.Velocity[2])
	default:
		r.fail("%s, tick %d: %s did not lift the target %08X: no record rises faster than %.1f m/s", p.by.name, p.tick, p.what, p.body, pushRise)
	}
}

// wallAlong reports whether the map stands in the way of a body pushed from its feet along the yaw.
func wallAlong(w *collision.World, feet [3]float64, yaw int) bool {
	ahead, aside := lookingAt(yaw, 0), lookingAt(yaw+quarterTurn, 0)
	for _, side := range []float64{0, 0.5, -0.5} {
		for _, height := range []float64{0.5, eyeHeight} {
			from := [3]float64{feet[0] + aside[0]*side, feet[1] + height, feet[2] + aside[2]*side}
			if _, _, hit := w.RayHit(from, ahead, pushWall, collision.Mover, nil); hit {
				return true
			}
		}
	}
	return false
}

// buttonLoop is a state whose own transition, through a logical button condition, leads back to its own begin.
type buttonLoop struct {
	state  int // its m_states index
	button int
	begins []int // the other states the way begins
}

// buttonLoops reads a graph's loops from its links.
func buttonLoops(g *graph.Graph) []buttonLoop {
	var out []buttonLoop
	for _, state := range g.States {
		if state == nil {
			continue
		}
		loop, returns := buttonLoop{state: state.State, button: -1}, false
		var open []graph.Link
		for path, plug := range state.Plugs() {
			if strings.HasPrefix(path, "m_transitionPlug") {
				open = append(open, graph.LinksOf(plug)...)
			}
		}
		passed := map[int]bool{}
		for len(open) > 0 {
			l := open[0]
			open = open[1:]
			node := g.Node(l.Pos)
			switch {
			case node == nil || passed[l.Pos]:
			case node.IsState(): // the way ends at a state's begin
				if !strings.HasSuffix(l.Input, "m_beginPlug") {
					break
				}
				if node.Pos == state.Pos {
					returns = true
				} else if node.State != graph.NoState && !slices.Contains(loop.begins, node.State) {
					loop.begins = append(loop.begins, node.State)
				}
			default:
				passed[l.Pos] = true
				if node.Class == stuname.STUStatescriptCondition_LogicalButton {
					if v, ok := expr.Constant(node.Field("m_logicalButton")); ok {
						loop.button = expr.Int(v)
					}
				}
				for _, plug := range node.Plugs() {
					open = append(open, graph.LinksOf(plug)...)
				}
			}
		}
		if returns && loop.button >= 0 {
			slices.Sort(loop.begins)
			out = append(out, loop)
		}
	}
	return out
}

// loopSeen is a loop of an instance in the owner's copy.
type loopSeen struct {
	graph int
	loop  buttonLoop
	on    flag
	begun []flag // of loop.begins
}

// changed reports a change to on within the ticks (from, to].
func (f flag) changed(on bool, from, to int) bool {
	return slices.ContainsFunc(f, func(c struct {
		tick int
		on   bool
	}) bool {
		return c.on == on && c.tick > from && c.tick <= to
	})
}

func (l *loopSeen) begins(from, to int) bool {
	return slices.ContainsFunc(l.begun, func(f flag) bool { return f.changed(true, from, to) })
}

// checkReentry judges Reaper's Shadow Step. Catches: a state that ends on its own begin, so that a press in the cooldown leaves
// the ability with no state that listens for the next press.
func (rep *report) checkReentry() *rule {
	r := &rule{name: "button_reentry", client: "a state whose transition asked for its own begin stays on: the client's TryComplete (0x1B71570, the test 0x1B71632) keeps it when the transition set flag 8 (0x1B73D80). Shadow Step's state that waits for the button (graph 0xF2 pos 5) comes back that way from a press in the cooldown (10 s, pos 22), and must still be on for the press after it"}
	p := rep.reentry
	if p == nil {
		r.cannot("no Reaper", "the mode allows no Reaper, or the run ended before his presses")
		return r
	}
	g := p.game
	body, ok := g.bodyAt(p.presses[0])
	if !ok || body.hero != rep.hero(p.hero) { // a player away from its spawn room keeps the hero it has
		r.cannot("no Reaper", "%s, tick %d: no body of %s's when the button went down", g.name, p.presses[0], p.hero)
		return r
	}
	loops := map[int][]buttonLoop{}
	seen := map[[2]int]*loopSeen{}
	err := rep.bodyChunks(g, body.entity, forHero(body.hero), func(tick int, b *decode.ClientBody) {
		for instance, index := range b.Instances {
			if _, ok := loops[index]; !ok {
				loops[index] = nil
				if of := rep.s.deps.Graphs.Graph(index); of != nil {
					loops[index] = slices.DeleteFunc(buttonLoops(of), func(l buttonLoop) bool { return l.button != reentryButton })
				}
			}
			for _, l := range loops[index] {
				if key := [2]int{instance, l.state}; seen[key] == nil {
					seen[key] = &loopSeen{graph: index, loop: l, begun: make([]flag, len(l.begins))}
				}
			}
		}
		for key, s := range seen {
			there := b.Instances[key[0]] == s.graph
			s.on.set(tick, there && b.States[key])
			for i, state := range s.loop.begins {
				s.begun[i].set(tick, there && b.States[[2]int{key[0], state}])
			}
		}
	})
	if err != nil {
		r.fail("%s's own copy of body %08X cannot be followed to its end: %v", g.name, body.entity, err)
		return r
	}
	if len(seen) == 0 {
		r.cannot("no loop", "%s: no graph of body %08X has a state that button %d begins again", g.name, body.entity, reentryButton)
	}
	for _, key := range slices.SortedFunc(maps.Keys(seen), func(a, b [2]int) int { return slices.Compare(a[:], b[:]) }) {
		s := seen[key]
		rep.listLoop(g, s)
		s.judge(r, g, p.presses)
	}
	return r
}

func (rep *report) listLoop(g *game, s *loopSeen) {
	list := func(state int, f flag) {
		for _, c := range f {
			rep.mechanismLines = append(rep.mechanismLines, fmt.Sprintf("%7.2f s  %s: graph %04X state %d on: %v", float64(c.tick)*server.TickSeconds, g.name, s.graph, state, c.on))
		}
	}
	list(s.loop.state, s.on)
	for i, state := range s.loop.begins {
		list(state, s.begun[i])
	}
}

func (l *loopSeen) judge(r *rule, g *game, presses [3]int) {
	first, second, third := presses[0], presses[1], presses[2]
	name := fmt.Sprintf("graph %04X state %d", l.graph, l.loop.state)
	r.checked++
	if !l.begins(first, first+reentryTicks) {
		r.fail("%s, tick %d: the first press began none of the states %v that %s leads to", g.name, first, l.loop.begins, name)
		return
	}
	r.checked++
	if !l.on.changed(true, first, third) {
		r.fail("%s, tick %d: %s never came on again between the first press and the third (tick %d)", g.name, first, name, third)
		return
	}
	switch {
	case !l.on.at(second):
		r.cannot("not on", "%s, tick %d: %s is not on yet at the second press", g.name, second, name)
		return
	case l.begins(second, second+reentryTicks):
		r.cannot("no cooldown", "%s, tick %d: the second press began the ability: there was no cooldown to press in", g.name, second)
		return
	}
	r.checked++
	if l.on.changed(false, second, third) {
		r.fail("%s, tick %d: %s went off between the press in the cooldown and the third press (tick %d)", g.name, second, name, third)
	}
	r.checked++
	if !l.begins(third, third+reentryTicks) {
		r.fail("%s, tick %d: the third press, with the cooldown over, began none of the states %v", g.name, third, l.loop.begins)
	}
}
