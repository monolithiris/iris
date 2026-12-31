// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
)

// tutorialWalker plays the Tutorial as its player does: every frame is a command with keys and an aim. It sets no variable of a
// graph and never names a step: what moves a step on is what the player did. Walking is steered with the keys, and a leg the keys
// do not finish is logged (blocked) before the player is put at its end, so that a wall in the way is a finding and not a stop.
type tutorialWalker struct {
	*bench
	t       *testing.T
	p       *Player
	blocked []string // the legs the keys did not finish
	noWay   []string // the legs no way on the map's floor and past its standing objects leads along
	late    float64  // the seconds he waits before doing what each line asks
	mash    bool     // before doing what a line asks he presses every other button
	asked   map[string]bool
}

// ask is the moment a line asks for something, once for each thing asked: a player who is late or does something else first (late, mash).
func (w *tutorialWalker) ask(what string) {
	if w.asked[what] {
		return
	}
	if w.asked == nil {
		w.asked = map[string]bool{}
	}
	w.asked[what] = true
	w.idle(w.late, nil)
	if w.mash {
		for _, b := range []int{btnPrimary, btnSecondary, btnShift, btnAbility2, btnUltimate, btnMelee, btnReload, btnJump} {
			for range 40 {
				w.send(0, 0, b, 0, 0)
			}
		}
	}
}

// send plays one frame.
func (w *tutorialWalker) send(forward, right, buttons, yaw, pitch int) {
	w.p.TakeCommands([]commands.Command{{Frame: uint32(w.tick + 1), Forward: forward, Right: right, Buttons: buttons, Yaw: yaw, Pitch: pitch,
		Subframe: commands.NoSubframe}})
	w.step()
}

// aim is the yaw from the player to a point.
func (w *tutorialWalker) aim(at [3]float64) int {
	from := w.p.mover.Position
	return int(math.Round(math.Atan2(at[0]-from[0], at[2]-from[2]) * 65536 / (2 * math.Pi)))
}

// pitch is the command's pitch from the player's eye to a point.
func (w *tutorialWalker) pitch(at [3]float64) int {
	from := w.p.mover.Position
	return int(math.RoundToEven(-math.Atan2(at[1]-(from[1]+1.6), math.Hypot(at[0]-from[0], at[2]-from[2])) * 65536 / (2 * math.Pi)))
}

// on reports whether a state of one of the node positions is active in the step graph.
func (w *tutorialWalker) on(graph int, positions ...int) bool {
	inst := w.m.mode.Comp.Running(graph)
	if inst == nil {
		return false
	}
	for _, s := range inst.States() {
		if s.Active && s.Node != nil {
			for _, pos := range positions {
				if s.Node.Pos == pos {
					return true
				}
			}
		}
	}
	return false
}

// bodyVar is the truth of a variable of the player's body.
func (w *tutorialWalker) bodyVar(id int) bool {
	v := w.p.bodyScript.Comp.EntityVar(id, false)
	return v != nil && expr.Truthy(v.Value())
}

// lookStates are the player's 0xB40 states on.
func (w *tutorialWalker) lookStates() []int {
	var on []int
	if inst := w.p.bodyScript.Comp.Running(0x0B40); inst != nil {
		for _, st := range inst.States() {
			if st.Active && st.Node != nil {
				on = append(on, st.Node.Pos)
			}
		}
	}
	return on
}

// bodyGraphs are the graphs the player's body runs.
func (w *tutorialWalker) bodyGraphs() []string {
	var on []string
	for _, inst := range w.p.bodyScript.Comp.Instances() {
		on = append(on, fmt.Sprintf("%04X", inst.Graph.Index))
	}
	return on
}

// stuck fails the walk naming the wait it stands on.
func (w *tutorialWalker) stuck(what string, seconds float64) {
	w.t.Helper()
	graph := 0x0B55 + w.phase() - 1
	w.t.Logf("blocked legs: %v", w.blocked)
	for _, b := range w.m.bots {
		health := -1.0
		if v := w.m.combat.Vitals(b.Entity); v != nil {
			health = v.Total()
		}
		w.t.Logf("bot %X body %X at %v dead %v health %v", b.Entity, b.Body&0xFFFFF, b.Position, b.Dead, health)
	}
	w.t.Logf("deaths 6286 %v, ammo %v, 19AC %v 19AD %v, body 0B40 on %v, body graphs %v", w.stepVar(0x0B57, 6286), ammo(w.p), w.stepVar(0x0B57, 0x19AC), w.stepVar(0x0B57, 0x19AD), w.lookStates(), w.bodyGraphs())
	w.t.Logf("player at %v, bots %d, guide at %v", w.p.mover.Position, len(w.m.bots), w.guideAt())
	if inst := w.p.bodyScript.Comp.Running(0x0B40); inst != nil {
		if v := inst.FindVar(0, 375, false); v != nil {
			w.t.Logf("0B40 #375 = %v, command %+v, view %v", v.Value(), w.p.lastCommand, w.lookStates())
		}
	}
	w.t.Fatalf("step %d: %s: no change in %.0f s; %04X stands on %v", w.phase(), what, seconds, graph, w.stepStates(graph))
}

// walkTo walks the player to a point with the forward key along the way the floor search finds, at most seconds; a leg with no way or
// that does not arrive is logged and he is put there, so that the walk goes on and names every such leg.
func (w *tutorialWalker) walkTo(at [3]float64, seconds float64, buttons int) {
	from := w.p.mover.Position
	way, whole := w.wayTo(from, at)
	for waited := 0.0; !whole; waited += 0.5 { // a door ahead: he walks up to it and waits
		if waited > 25 {
			w.noWay = append(w.noWay, fmt.Sprintf("step %d: (%.1f %.1f %.1f) -> (%.1f %.1f %.1f) doors %v; %04X on %v", w.phase(), from[0], from[1], from[2], at[0], at[1], at[2], w.doorsNear(w.p.mover.Position), 0x0B55+w.phase()-1, w.stepStates(0x0B55+w.phase()-1)))
			w.p.mover.Relocate(at)
			w.send(0, 0, 0, 0, 0)
			return
		}
		w.follow(way, 0.5, buttons)
		w.idle(0.5, nil)
		way, whole = w.wayTo(w.p.mover.Position, at)
	}
	w.follow(append(way, at), seconds, buttons)
	here := w.p.mover.Position
	for try := 0; try < 4 && math.Hypot(at[0]-here[0], at[2]-here[2]) >= 1; try++ { // caught on a corner: he looks for the way again
		w.send(-127, 0, 0, w.aim(at), 0)
		if again, ok := w.wayTo(here, at); ok {
			w.follow(append(again, at), seconds, buttons)
		}
		here = w.p.mover.Position
	}
	if math.Hypot(at[0]-here[0], at[2]-here[2]) < 1 {
		return
	}
	near := []string{}
	for i := range w.m.solids {
		sol := &w.m.solids[i]
		if here[0] > sol.low[0]-2 && here[0] < sol.high[0]+2 && here[2] > sol.low[2]-2 && here[2] < sol.high[2]+2 && sol.standing() {
			near = append(near, fmt.Sprintf("%d %X prop %v open %v %.1f %.1f %.1f..%.1f %.1f %.1f", sol.object.Placeable, sol.object.Definition&0xFFFFF, sol.prop, w.doorOpen(sol.object.Placeable), sol.low[0], sol.low[1], sol.low[2], sol.high[0], sol.high[1], sol.high[2]))
		}
	}
	w.blocked = append(w.blocked, fmt.Sprintf("step %d: stood at (%.1f %.1f %.1f) on the way to (%.1f %.1f %.1f) solids %v", w.phase(), here[0], here[1], here[2], at[0], at[1], at[2], near))
	w.p.mover.Relocate(at)
	w.send(0, 0, 0, 0, 0)
}

// follow walks the way's points with the forward key, for at most seconds and a little per point.
func (w *tutorialWalker) follow(way [][3]float64, seconds float64, buttons int) {
	end := w.now + seconds + float64(len(way))*0.2
	frames, last := 0, w.p.mover.Position
	for i := 0; i < len(way) && w.now < end; {
		here := w.p.mover.Position
		if math.Hypot(way[i][0]-here[0], way[i][2]-here[2]) < 0.6 {
			i++
			continue
		}
		pressed := buttons
		frames++
		if frames%20 == 0 { // he has not got on in a third of a second: he jumps
			if math.Hypot(last[0]-here[0], last[2]-here[2]) < 0.5 {
				pressed |= btnJump
			}
			last = here
		}
		if frames%20 != 0 {
			pressed &^= btnJump // a jump is a press
		}
		w.send(127, 0, pressed, w.aim(way[i]), 0)
	}
}

// wayTo searches the floor from a place to another in half metre cells; with no whole way it is the way to the cell nearest the place: a step goes on where a body-high ray meets no wall or
// standing object and a floor lies at most 1.3 m above (a jump) or 4 m below. It is what tells a leg the straight line could not
// walk from a leg nothing can walk: a shut door or a wall the Tutorial should have opened.
func (w *tutorialWalker) wayTo(from, to [3]float64) (way [][3]float64, whole bool) {
	base := w.m.baseWorld()
	if base == nil {
		return nil, true
	}
	type cell struct{ x, z int }
	const size = 0.5
	cellOf := func(at [3]float64) cell { return cell{int(math.Round(at[0] / size)), int(math.Round(at[2] / size))} }
	blockedBy := func(at, next [3]float64) bool {
		for _, s := range w.m.solids {
			if !w.doorOpen(s.object.Placeable) && s.standing() && next[0] > s.low[0] && next[0] < s.high[0] && next[2] > s.low[2] && next[2] < s.high[2] && next[1]+1 > s.low[1] && next[1]+1 < s.high[1] {
				return true
			}
		}
		for _, side := range [][3]float64{{1, 0, 0}, {-1, 0, 0}, {0, 0, 1}, {0, 0, -1}} { // a body's width from any wall
			for _, height := range []float64{0.6, 1, 1.6} {
				if _, _, hit := base.RayHit([3]float64{next[0], next[1] + height, next[2]}, side, 0.45, collision.Mover, nil); hit {
					return true
				}
			}
		}
		d := [3]float64{next[0] - at[0], 0, next[2] - at[2]}
		length := math.Hypot(d[0], d[2])
		if length == 0 {
			return false
		}
		_, _, hit := base.RayHit([3]float64{at[0], at[1] + 1, at[2]}, [3]float64{d[0] / length, 0, d[2] / length}, length+0.45, collision.Mover, nil)
		return hit
	}
	goal := cellOf(to)
	seen := map[cell]bool{cellOf(from): true}
	cameFrom := map[cell]cell{}
	places := map[cell][3]float64{}
	best, bestGap := cellOf(from), math.Inf(1)
	queue := [][3]float64{from}
	for len(queue) > 0 && len(seen) < 60000 {
		at := queue[0]
		queue = queue[1:]
		c := cellOf(at)
		gap := math.Hypot(float64(c.x-goal.x), float64(c.z-goal.z))
		if gap < bestGap {
			best, bestGap = c, gap
		}
		if gap <= 2 {
			break
		}
		for _, step := range []cell{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			nc := cell{c.x + step.x, c.z + step.z}
			if seen[nc] {
				continue
			}
			x, z := float64(nc.x)*size, float64(nc.z)*size
			d, _, floor := base.RayHit([3]float64{x, at[1] + 1.5, z}, [3]float64{0, -1, 0}, 5.5, collision.Mover, nil)
			if !floor {
				continue
			}
			next := [3]float64{x, at[1] + 1.5 - d, z}
			if blockedBy(at, next) {
				continue
			}
			seen[nc] = true
			cameFrom[nc] = c
			places[nc] = next
			queue = append(queue, next)
		}
	}
	for k, ok := best, true; ok; k, ok = cameFrom[k] {
		if place, known := places[k]; known {
			way = append([][3]float64{place}, way...)
		}
	}
	return way, bestGap <= 2
}

// doorOpen reports whether the placeable is a swinging door standing open.
func (w *tutorialWalker) doorOpen(placeable int) bool {
	for _, r := range w.m.objects.Runners {
		if r.Placeable == placeable {
			for _, inst := range r.Roots {
				if inst.Graph.Index == swingDoor {
					v := inst.FindVar(0, 0x192, false)
					return v != nil && expr.Int(v.Value()) == 1
				}
			}
		}
	}
	return false
}

// doorsNear are the swinging doors of the map: placeable, place, tags, state, distance from a place.
func (w *tutorialWalker) doorsNear(at [3]float64) []string {
	var out []string
	for _, o := range w.m.deps.Objects.Objects(w.m.maps.MapGUID, w.m.maps.ModeGUID) {
		gap := math.Hypot(o.Position[0]-at[0], o.Position[2]-at[2])
		if !hasGraph(o, swingDoor) {
			continue
		}
		state := expr.Value(nil)
		for _, r := range w.m.objects.Runners {
			if r.Placeable == o.Placeable {
				for _, inst := range r.Roots {
					if inst.Graph.Index == swingDoor {
						if v := inst.FindVar(0, 0x192, false); v != nil {
							state = v.Value()
						}
					}
				}
			}
		}
		out = append(out, fmt.Sprintf("%d def %X %v tags %x state %v at %.1f m", o.Placeable, o.Definition, o.Position, o.Tags, state, gap))
	}
	return out
}

// idle plays frames with no key, aimed at a point (nil: straight on).
func (w *tutorialWalker) idle(seconds float64, at *[3]float64) {
	for end := w.now + seconds; w.now < end; {
		yaw := 0
		if at != nil {
			yaw = w.aim(*at)
		}
		w.send(0, 0, 0, yaw, 0)
	}
}

func (w *tutorialWalker) guideAt() *[3]float64 {
	e := w.tutorialGuide()
	if e == nil {
		return nil
	}
	return &[3]float64{e.Position.X, e.Position.Y, e.Position.Z}
}

// liveBot is the nearest standing bot of the match, nil for none.
func (w *tutorialWalker) liveBot() *bots.Bot {
	var best *bots.Bot
	bestGap := math.Inf(1)
	for _, b := range w.m.bots {
		if b.Dead {
			continue
		}
		gap := math.Hypot(b.Position[0]-w.p.mover.Position[0], b.Position[2]-w.p.mover.Position[2])
		if gap < bestGap {
			best, bestGap = b, gap
		}
	}
	return best
}

// The range: the player stands at the marker tagged 0x2A6, where step 2 left him, behind the map's mover-only wall (z 12, x -58 to
// -32, which shots pass). The first bot's melee is done at the wall, where that bot comes (its hint point 0x1CB8).
var (
	firingSpot = [3]float64{-45.019684, 5, 9.521404}
	meleeSpot  = [3]float64{-44.8451, 5, 11.4}
)

// fightBot stands the player at his spot for the distance and holds the buttons for frames, aimed at the bot.
func (w *tutorialWalker) fightBot(b *bots.Bot, distance float64, buttons, frames int) {
	spot := firingSpot
	if distance < 2 {
		spot = meleeSpot
	}
	for range frames {
		w.p.mover.Relocate(spot)
		chest := [3]float64{b.Position[0], b.Position[1] + 1, b.Position[2]}
		w.send(0, 0, buttons, w.aim(chest), w.pitch(chest))
	}
}

// shoot fires at the bot, reloading a dry clip.
func (w *tutorialWalker) shoot(b *bots.Bot) {
	w.fightBot(b, 4, btnPrimary, 20)
	if ammo(w.p) == 0 {
		w.fightBot(b, 4, btnReload, 1)
		w.fightBot(b, 4, 0, 100)
	}
}

func (w *tutorialWalker) stepOne() {
	for start := w.now; w.phase() == 1 && !w.m.combat.IsDead(w.p); {
		if w.now-start > 120 {
			w.stuck("looking at the guide", 120)
		}
		w.idle(0.1, w.guideAt())
	}
}

func (w *tutorialWalker) stepTwo() {
	start := w.now
	for _, k := range [][2]int{{127, 0}, {-127, 0}, {0, -127}, {0, 127}} { // the keys Athena asks for
		for end := w.now + 2; w.now < end && w.phase() == 2; {
			yaw := 0
			if g := w.guideAt(); g != nil {
				yaw = w.aim(*g)
			}
			w.send(k[0], k[1], 0, yaw, 0)
		}
	}
	joined := 0
	for w.phase() == 2 && !w.m.combat.IsDead(w.p) {
		if w.now-start > 300 {
			w.stuck(fmt.Sprintf("following the guide (spots joined %d)", joined), 300)
		}
		if joined < len(followWays) {
			spot := followWays[joined]
			if g := w.guideAt(); g != nil && math.Hypot(g[0]-spot[0], g[2]-spot[2]) < 0.5 {
				w.idle(1, g)
				w.walkTo([3]float64{spot[0] + 1, spot[1], spot[2]}, 12, 0)
				joined++
				continue
			}
			w.idle(0.1, w.guideAt())
			continue
		}
		if !w.on(0x0B56, 166) { // she has not done talking: the ledge's gate 0xB5E stands from her line 4C4 on
			w.idle(0.2, w.guideAt())
			continue
		}
		w.walkTo(jumpArea, 8, btnJump)
		w.idle(2, nil)
		w.walkTo([3]float64{-45.019684, 5, 9.521404}, 15, 0) // the marker tagged 0x2A6
		w.idle(0.5, nil)
	}
}

func (w *tutorialWalker) stepThree() {
	start := w.now
	for w.phase() == 3 && !w.m.combat.IsDead(w.p) {
		if w.now-start > 400 {
			w.stuck("the weapon step", 400)
		}
		b := w.liveBot()
		switch {
		case b == nil:
			w.idle(0.25, nil)
		case expr.Truthy(w.stepVar(0x0B57, 0x19AC)) && !expr.Truthy(w.stepVar(0x0B57, 0x19AD)): // the melee's turn
			w.ask("melee")
			w.fightBot(b, 1.5, btnMelee, 1)
			w.fightBot(b, 1.5, 0, 45)
		default:
			w.ask("rifle")
			w.shoot(b)
		}
	}
}

func (w *tutorialWalker) marker(placeable int) [3]float64 {
	for _, o := range w.m.deps.Objects.Markers(w.m.maps.MapGUID, w.m.maps.ModeGUID) {
		if o.Placeable == placeable {
			return o.Position
		}
	}
	w.t.Fatalf("no marker %d", placeable)
	return [3]float64{}
}

// block is the first standing target block (the objects running 0xB5C).
func (w *tutorialWalker) block() *mapobjs.Object {
	for _, o := range w.m.deps.Objects.Objects(w.m.maps.MapGUID, w.m.maps.ModeGUID) {
		if hasGraph(o, 0xB5C) && !objectDead(w.m, o.Entity()) {
			return &o
		}
	}
	return nil
}

func (w *tutorialWalker) stepFour() {
	start := w.now
	for w.phase() == 4 && !w.m.combat.IsDead(w.p) {
		if w.now-start > 500 {
			w.stuck("the ability step", 500)
		}
		w.abilityStepOnce()
	}
}

// abilityStepOnce does once what the ability step (0xB58) asks for now.
func (w *tutorialWalker) abilityStepOnce() {
	const graph = 0x0B58
	switch {
	case w.on(graph, 202) && !w.bodyVar(7403): // the sprint area
		w.ask("sprint area")
		w.walkTo(w.marker(sprintAreaMarker), 10, 0)
		w.idle(0.25, nil)
	case w.on(graph, 37, 39) && !expr.Truthy(w.stepVar(graph, 6335)): // Sprint
		w.ask("sprint")
		for range 120 {
			w.send(127, 0, btnShift, 0, 0)
		}
		w.idle(1, nil)
	case w.on(graph, 4) && !w.bodyVar(6340): // Biotic Field
		w.ask("field")
		w.send(0, 0, btnAbility2, 0, 0)
		w.idle(0.5, nil)
	case expr.Truthy(w.stepVar(graph, 7499)) && !expr.Truthy(w.stepVar(graph, 6409)) && w.block() != nil: // Helix Rockets at a block
		w.ask("rockets")
		o := w.block()
		w.p.mover.Relocate(firingSpot)
		yaw, pitch := w.aim(o.Position), w.pitch(o.Position)
		w.send(0, 0, btnSecondary, yaw, pitch)
		for range 60 {
			w.send(0, 0, 0, yaw, pitch)
		}
	case w.liveBot() != nil:
		b := w.liveBot()
		if w.on(graph, 14, 192, 193, 194) && !w.bodyVar(842) { // Tactical Visor
			w.ask("visor")
			w.fightBot(b, 4, btnUltimate, 1)
			w.fightBot(b, 4, 0, 30)
		}
		w.shoot(b)
	default:
		w.idle(0.25, nil)
	}
}

func (w *tutorialWalker) stepFive() {
	start := w.now
	for !w.m.over() && w.phase() == 5 && !w.m.combat.IsDead(w.p) {
		if w.now-start > 300 {
			w.stuck("the last step", 300)
		}
		if w.stepVar(0x0B59, 0x19F6) != true {
			w.ask("mark")
			w.walkTo([3]float64{-74.333496, 5, 4.5756884}, 12, 0) // the marker tagged 0x2AC
			w.idle(0.5, nil)
			continue
		}
		w.ask("point")
		w.walkTo([3]float64{-86.46647, 5, 21.943089}, 12, 0) // in the point's area
		w.idle(0.25, nil)
	}
}

// walk plays the Tutorial to its end card, whichever step it is at; first runs once at the start of each step (nil: nothing).
func (w *tutorialWalker) walk(first func(step int)) {
	seen := map[int]bool{}
	for start := w.now; !w.m.over(); {
		if w.now-start > 1500 {
			w.stuck("the whole Tutorial", 1500)
		}
		if w.m.combat.IsDead(w.p) {
			w.idle(0.25, nil)
			continue
		}
		step := w.phase()
		if !seen[step] {
			seen[step] = true
			if first != nil {
				first(step)
				continue
			}
		}
		from := w.now
		switch step {
		case 1:
			w.stepOne()
		case 2:
			w.stepTwo()
		case 3:
			w.stepThree()
		case 4:
			w.stepFour()
		case 5:
			w.stepFive()
		default:
			w.t.Fatalf("step %d", step)
		}
		w.t.Logf("step %d: %.0f s, then step %d", step, w.now-from, w.phase())
	}
}

// walkBench is the Tutorial as the matchmaker seats it, on the install's collision, its player spawned; it skips where the game's files are out of reach.
func walkBench(t *testing.T) *tutorialWalker {
	t.Helper()
	lib, err := installedLibrary(t)
	if err != nil {
		t.Fatal(err)
	}
	mode := uint64(guidname.ModeTutorial)
	if lib.WorldFor(guidname.MapTutorial, "Tutorial", true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{0, 1})
	if !ok {
		t.Fatal("the data has no tutorial")
	}
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = lib })
	p := a.join(1, "A", 1)
	a.spawn(p)
	w := &tutorialWalker{bench: a, t: t, p: p}
	w.idle(2, nil)
	return w
}

// done fails a walk that did not end as the Tutorial's end does, or that found a leg nobody can walk.
func (w *tutorialWalker) done() {
	w.t.Helper()
	if !w.m.TutorialDone() {
		w.t.Fatal("the tutorial's match is over but not reported done")
	}
	if len(w.noWay)+len(w.blocked) > 0 {
		w.t.Fatalf("no way on foot: %v; stood on the way: %v", w.noWay, w.blocked)
	}
}

// The whole Tutorial is played from its first line to its end card on the game's data and the install's collision by the input of a
// player alone: no graph variable is set and no step is started by its number. The walk fails at the first step that does not move on
// within its time, naming the states it stands on.
// Catches: any wait of the Tutorial nothing answers for a player doing what is asked.
func TestTheTutorialIsWalkedFromItsFirstLineToItsEndCard(t *testing.T) {
	t.Parallel()
	w := walkBench(t)
	w.walk(nil)
	w.done()
}

// voidEdge is a floor of the map with nothing under the next step, voidBeyond a place past it: the install's collision has no wall there
// and no kill volume (the map holds none), so that a walk off it falls past the abyss (Mover.FellOut). A player reaches such a drop only
// in the first room, by its ledge at (-6, 4, -9): a floor search with the doors as they stand at each step's start finds none after it.
var voidEdge, voidBeyond = [3]float64{-78.5, 3, 3}, [3]float64{-78.5, 3, -30}

// Every step's other branches: whatever the player does at the start of a step, the walk still reaches the end card.
// Catches: a wait with no answer once the player left the way the step expects (a dead player's body made again, a player who stood,
// left or ran ahead).
func TestTheTutorialIsWalkedToItsEndWhateverThePlayerDoesAtEachStep(t *testing.T) {
	t.Parallel()
	branches := map[string]func(w *tutorialWalker, step int){
		"falls off the map": func(w *tutorialWalker, step int) {
			if step > 2 {
				return // the guide 0xB55's step 1 looks for is gone (0xB56 n201, 0x4BF), and from step 2's door on no floor reaches a drop (see voidEdge)
			}
			w.idle(3, nil)
			w.p.mover.Relocate(voidEdge)
			w.idle(0.2, nil)
			for end := w.now + 30; !w.m.combat.IsDead(w.p) && w.now < end; {
				w.send(127, 0, 0, w.aim(voidBeyond), 0)
			}
			if !w.m.combat.IsDead(w.p) {
				w.t.Fatalf("step %d: he fell and is not dead: at %v, health %v", step, w.p.mover.Position, w.m.combat.VitalsOf(w.p).Total())
			}
			for end := w.now + 40; w.m.combat.IsDead(w.p) && w.now < end; {
				w.idle(0.25, nil)
			}
			if w.m.combat.IsDead(w.p) {
				w.t.Fatalf("step %d: he did not come back in 40 s", step)
			}
			w.idle(1, nil)
			if w.phase() != 1 {
				w.t.Fatalf("step %d: he came back at step %d: the player graph's 0x1DC starts the Tutorial again at 1", step, w.phase())
			}
		},
		"stands still": func(w *tutorialWalker, _ int) { w.idle(45, nil) },
		"goes back on foot as far as the doors let him": func(w *tutorialWalker, _ int) {
			home := [3]float64{0, 0, -7}
			if _, whole := w.wayTo(w.p.mover.Position, home); whole {
				w.walkTo(home, 40, 0)
			}
			w.idle(10, nil)
		},
		"does what each line asks late": func(w *tutorialWalker, _ int) { w.late = 35 },
		"presses everything else first": func(w *tutorialWalker, _ int) { w.mash = true },
		"walks back to the start": func(w *tutorialWalker, _ int) {
			back := w.p.mover.Position
			w.p.mover.Relocate([3]float64{0, 0, -7})
			w.idle(15, nil)
			w.p.mover.Relocate(back)
		},
		"runs ahead": func(w *tutorialWalker, _ int) {
			back := w.p.mover.Position
			w.p.mover.Relocate(firingSpot)
			w.idle(5, nil)
			w.p.mover.Relocate(back)
		},
		"fires everything": func(w *tutorialWalker, _ int) {
			for _, b := range []int{btnPrimary, btnSecondary, btnShift, btnAbility2, btnUltimate, btnMelee, btnReload, btnJump} {
				for range 60 {
					w.send(0, 0, b, 0, 0)
				}
			}
		},
	}
	for name, branch := range branches {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := walkBench(t)
			w.walk(func(step int) { branch(w, step) })
			if !w.m.TutorialDone() {
				t.Fatal("not reported done")
			}
			if len(w.noWay) > 0 {
				t.Fatalf("no way on foot: %v", w.noWay)
			}
		})
	}
}

// The ability step takes a button the player already holds when its prompt starts (the speedrun guide's "pre-holding works"):
// Shift held with the forward key from the step's first frame ends the sprint lesson (0xB58's 6335), E held from then on ends
// the Biotic Field lesson once Athena's damage came (6339), and the secondary fire held at a target block from then on breaks
// one (its 0xB5C's 0x5A3 -> 6409). Each ability's lock (the mode's 0x171C..0x171E) lets go while the button is down.
// Catches: an ability that starts only on a press after its lock let go, so a held button leaves the lesson standing.
func TestTheTutorialsAbilityStepTakesButtonsHeldFromBeforeItsPrompts(t *testing.T) {
	t.Parallel()
	w := walkBench(t)
	w.stepOne()
	w.stepTwo()
	w.stepThree()
	if w.phase() != 4 {
		t.Fatalf("step %d after the weapon step, want 4", w.phase())
	}
	const graph = 0x0B58
	area := w.marker(sprintAreaMarker)
	for end := w.now + 40; !expr.Truthy(w.stepVar(graph, 6335)); {
		if w.now > end {
			t.Fatalf("Shift held from the step's start did not end the sprint lesson: %v", w.stepStates(graph))
		}
		w.p.mover.Relocate(area)
		w.send(127, 0, btnShift, 0, 0)
	}
	for end := w.now + 40; !expr.Truthy(w.stepVar(graph, 6339)); {
		if w.now > end {
			t.Fatalf("E held from the sprint's end did not end the Biotic Field lesson: %v", w.stepStates(graph))
		}
		w.send(0, 0, btnAbility2, 0, 0)
	}
	for end := w.now + 120; !expr.Truthy(w.stepVar(graph, 6409)); {
		if w.now > end {
			t.Fatalf("the secondary fire held at a block did not end the Helix lesson (7499 %v): %v", w.stepVar(graph, 7499), w.stepStates(graph))
		}
		o := w.block()
		if o == nil {
			t.Fatal("no target block stands")
		}
		w.p.mover.Relocate(firingSpot)
		w.send(0, 0, btnSecondary, w.aim(o.Position), w.pitch(o.Position))
	}
}
